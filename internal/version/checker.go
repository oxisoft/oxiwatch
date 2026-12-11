package version

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	githubAPIURL = "https://api.github.com/repos/oxisoft/oxiwatch/releases/latest"
)

type Release struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type Checker struct {
	currentVersion string
	httpClient     *http.Client

	// Install layout; fields so tests can point them at temp files.
	executable func() (string, error) // the running binary (os.Executable)
	debBinary  string                 // where the .deb installs the binary
	dpkgList   string                 // dpkg's file list of the oxiwatch package
	manPage    string                 // install.sh's manual page
	stderr     io.Writer              // warnings (always printed)
}

func NewChecker(currentVersion string) *Checker {
	return &Checker{
		currentVersion: currentVersion,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		executable: os.Executable,
		debBinary:  defaultDebBinary,
		dpkgList:   defaultDpkgList,
		manPage:    defaultManPage,
		stderr:     os.Stderr,
	}
}

func (c *Checker) GetLatestRelease() (*Release, error) {
	req, err := http.NewRequest("GET", githubAPIURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", "oxiwatch/"+c.currentVersion)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned status %d", resp.StatusCode)
	}

	var release Release
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, err
	}

	return &release, nil
}

func (c *Checker) IsUpdateAvailable() (bool, string, error) {
	release, err := c.GetLatestRelease()
	if err != nil {
		return false, "", err
	}

	latestVersion := strings.TrimPrefix(release.TagName, "v")

	if c.currentVersion == "dev" {
		return true, latestVersion, nil
	}

	currentClean := strings.TrimPrefix(c.currentVersion, "v")
	if compareVersions(latestVersion, currentClean) > 0 {
		return true, latestVersion, nil
	}

	return false, latestVersion, nil
}

func (c *Checker) GetAssetURL(release *Release) (string, error) {
	expectedName := fmt.Sprintf("oxiwatch-%s-%s", runtime.GOOS, runtime.GOARCH)

	for _, asset := range release.Assets {
		if asset.Name == expectedName {
			return asset.BrowserDownloadURL, nil
		}
	}

	return "", fmt.Errorf("no binary found for %s/%s", runtime.GOOS, runtime.GOARCH)
}

func (c *Checker) GetChecksumURL(release *Release) (string, error) {
	for _, asset := range release.Assets {
		if asset.Name == "checksums.txt" {
			return asset.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("checksums.txt not found in release")
}

func (c *Checker) fetchChecksums(url string) (map[string]string, error) {
	resp, err := c.httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch checksums: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	checksums := make(map[string]string)
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			checksums[parts[1]] = parts[0]
		}
	}
	return checksums, nil
}

func (c *Checker) Upgrade(verbose bool) error {
	log := func(format string, args ...any) {
		if verbose {
			fmt.Printf(format+"\n", args...)
		}
	}

	log("Fetching release information...")
	release, err := c.GetLatestRelease()
	if err != nil {
		return fmt.Errorf("failed to fetch latest release: %w", err)
	}

	latestVersion := strings.TrimPrefix(release.TagName, "v")
	log("Latest version: %s", latestVersion)

	if c.currentVersion != "dev" {
		currentClean := strings.TrimPrefix(c.currentVersion, "v")
		if compareVersions(latestVersion, currentClean) <= 0 {
			return fmt.Errorf("already at latest version (%s)", c.currentVersion)
		}
	}

	execPath, err := c.executablePath()
	if err != nil {
		return err
	}
	if detectInstall(execPath, c.debBinary, c.dpkgList) == InstallDeb {
		return debRefusal(c.debBinary, latestVersion)
	}

	log("Fetching checksums...")
	checksumURL, err := c.GetChecksumURL(release)
	if err != nil {
		return fmt.Errorf("failed to get checksum URL: %w", err)
	}

	checksums, err := c.fetchChecksums(checksumURL)
	if err != nil {
		return fmt.Errorf("failed to fetch checksums: %w", err)
	}

	assetName := fmt.Sprintf("oxiwatch-%s-%s", runtime.GOOS, runtime.GOARCH)
	expectedChecksum, ok := checksums[assetName]
	if !ok {
		return fmt.Errorf("no checksum found for %s", assetName)
	}
	log("Expected checksum: %s", expectedChecksum)

	assetURL, err := c.GetAssetURL(release)
	if err != nil {
		return err
	}

	log("Downloading binary...")
	resp, err := c.httpClient.Get(assetURL)
	if err != nil {
		return fmt.Errorf("failed to download binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	execDir := filepath.Dir(execPath)
	tempPath := filepath.Join(execDir, ".oxiwatch.new")

	tempFile, err := os.OpenFile(tempPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}

	hasher := sha256.New()
	writer := io.MultiWriter(tempFile, hasher)

	_, err = io.Copy(writer, resp.Body)
	if err == nil {
		// Flush to disk before the rename; a failed Sync or Close means the
		// new binary may be incomplete, so it must not replace the old one.
		err = tempFile.Sync()
	}
	if cerr := tempFile.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("failed to write binary: %w", err)
	}

	actualChecksum := hex.EncodeToString(hasher.Sum(nil))
	log("Downloaded checksum: %s", actualChecksum)

	log("Verifying checksum...")
	if actualChecksum != expectedChecksum {
		os.Remove(tempPath)
		return fmt.Errorf("checksum mismatch: expected %s, got %s", expectedChecksum, actualChecksum)
	}
	log("Checksum verified successfully")

	log("Replacing binary...")
	if err := os.Rename(tempPath, execPath); err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("failed to replace binary: %w", err)
	}

	// The binary is replaced: from here on nothing fails the upgrade.
	switch updated, err := c.refreshManPage(release, checksums); {
	case err != nil:
		fmt.Fprintf(c.stderr, "Warning: manual page not refreshed (%s kept): %v\n", c.manPage, err)
	case updated:
		log("Manual page refreshed: %s", c.manPage)
	}

	log("Upgrade complete")
	return nil
}

// refreshManPage replaces install.sh's manual page with the release's
// oxiwatch.1.gz after checking it against checksums.txt. It does nothing
// (false, nil) when no page is installed there: the .deb has its own, and a
// system without /usr/local/share/man never got one. On any error the old
// page stays untouched.
func (c *Checker) refreshManPage(release *Release, checksums map[string]string) (bool, error) {
	if _, err := os.Stat(c.manPage); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	expected, ok := checksums[manPageAsset]
	if !ok {
		return false, fmt.Errorf("release has no checksum for %s", manPageAsset)
	}
	var url string
	for _, a := range release.Assets {
		if a.Name == manPageAsset {
			url = a.BrowserDownloadURL
		}
	}
	if url == "" {
		return false, fmt.Errorf("release has no %s", manPageAsset)
	}

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return false, fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("download failed with status %d", resp.StatusCode)
	}
	// A gzipped man page is a few KB; cap it so a bad response cannot fill the disk.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false, fmt.Errorf("download: %w", err)
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); got != expected {
		return false, fmt.Errorf("checksum mismatch: expected %s, got %s", expected, got)
	}

	tmp := filepath.Join(filepath.Dir(c.manPage), ".oxiwatch.1.gz.new")
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		os.Remove(tmp)
		return false, err
	}
	// WriteFile honours the umask; the page must be world-readable.
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return false, err
	}
	if err := os.Rename(tmp, c.manPage); err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}

func compareVersions(v1, v2 string) int {
	parts1 := strings.Split(v1, ".")
	parts2 := strings.Split(v2, ".")

	maxLen := max(len(parts1), len(parts2))

	for i := 0; i < maxLen; i++ {
		var n1, n2 int
		if i < len(parts1) {
			fmt.Sscanf(parts1[i], "%d", &n1)
		}
		if i < len(parts2) {
			fmt.Sscanf(parts2[i], "%d", &n2)
		}

		if n1 > n2 {
			return 1
		}
		if n1 < n2 {
			return -1
		}
	}

	return 0
}
