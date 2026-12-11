package version

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeLayout points a Checker at a temp install: a binary at bin, an
// optional dpkg file list and an optional installed man page.
type fakeLayout struct {
	dir, bin, list, man string
}

func newLayout(t *testing.T, c *Checker, debListed bool, withMan bool) fakeLayout {
	t.Helper()
	dir := t.TempDir()
	l := fakeLayout{
		dir:  dir,
		bin:  filepath.Join(dir, "usr/bin/oxiwatch"),
		list: filepath.Join(dir, "dpkg/oxiwatch.list"),
		man:  filepath.Join(dir, "man1/oxiwatch.1.gz"),
	}
	for _, d := range []string{filepath.Dir(l.bin), filepath.Dir(l.list), filepath.Dir(l.man)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(l.bin, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if debListed {
		list := "/.\n/usr\n/usr/bin\n" + l.bin + "\n/usr/share/man/man1/oxiwatch.1.gz\n"
		if err := os.WriteFile(l.list, []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withMan {
		if err := os.WriteFile(l.man, []byte("old page"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c.executable = func() (string, error) { return l.bin, nil }
	c.debBinary = l.bin
	c.dpkgList = l.list
	c.manPage = l.man
	return l
}

func TestDetectInstall(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "oxiwatch.list")
	os.WriteFile(list, []byte("/.\n/usr/bin\n/usr/bin/oxiwatch\n/usr/lib/systemd/system/oxiwatch.service\n"), 0o644)
	other := filepath.Join(dir, "other.list")
	os.WriteFile(other, []byte("/usr/lib/systemd/system/oxiwatch.service\n"), 0o644)

	cases := []struct {
		name, exe, list string
		want            InstallMethod
	}{
		{"deb: path listed", "/usr/bin/oxiwatch", list, InstallDeb},
		{"deb path, not listed", "/usr/bin/oxiwatch", other, InstallBinary},
		{"deb path, no dpkg list", "/usr/bin/oxiwatch", filepath.Join(dir, "missing"), InstallBinary},
		{"install.sh path", "/usr/local/bin/oxiwatch", list, InstallBinary},
		{"unclean path", "/usr/bin/../bin/oxiwatch", list, InstallDeb},
	}
	for _, tc := range cases {
		if got := detectInstall(tc.exe, "/usr/bin/oxiwatch", tc.list); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if InstallDeb.String() != "deb" || InstallBinary.String() != "binary" {
		t.Errorf("String: %q %q", InstallDeb, InstallBinary)
	}
}

func TestInstallMethodAndHint(t *testing.T) {
	c := NewChecker("0.4.13")
	newLayout(t, c, true, false)
	if c.InstallMethod() != InstallDeb {
		t.Fatal("listed binary: want deb")
	}
	hint := c.UpgradeHint("0.5.0")
	deb := fmt.Sprintf("oxiwatch_0.5.0_%s.deb", runtime.GOARCH)
	for _, want := range []string{
		"releases/download/v0.5.0/" + deb,
		"sudo apt install ./" + deb,
		"not 'oxiwatch upgrade'",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("deb hint lacks %q:\n%s", want, hint)
		}
	}

	c = NewChecker("0.4.13")
	newLayout(t, c, false, false)
	if c.InstallMethod() != InstallBinary {
		t.Fatal("unlisted binary: want binary")
	}
	if hint := c.UpgradeHint("0.5.0"); !strings.Contains(hint, "sudo oxiwatch upgrade") {
		t.Errorf("binary hint = %q", hint)
	}

	c.executable = func() (string, error) { return "", errors.New("no exe") }
	if c.InstallMethod() != InstallBinary {
		t.Error("unknown executable: want binary (old behaviour)")
	}
}

// On a .deb install Upgrade refuses before downloading anything and leaves
// the dpkg-owned binary as it was.
func TestUpgrade_RefusesDebInstall(t *testing.T) {
	f := &fakeGitHub{tag: "v0.5.0", withSums: true, withBinary: true, binary: []byte("new binary")}
	c := f.start(t)
	l := newLayout(t, c, true, false)
	err := c.Upgrade(false)
	if !errors.Is(err, ErrPackageManaged) {
		t.Fatalf("Upgrade err = %v, want ErrPackageManaged", err)
	}
	if !strings.Contains(err.Error(), "sudo apt install ./oxiwatch_0.5.0_") {
		t.Errorf("refusal lacks the apt command: %v", err)
	}
	if got, _ := os.ReadFile(l.bin); string(got) != "old binary" {
		t.Errorf("binary changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(l.bin), ".oxiwatch.new")); !os.IsNotExist(err) {
		t.Errorf("temp file written: %v", err)
	}
}

func TestUpgrade_ExecutableError(t *testing.T) {
	c := (&fakeGitHub{tag: "v0.5.0"}).start(t)
	c.executable = func() (string, error) { return "", errors.New("boom") }
	if err := c.Upgrade(false); err == nil || !strings.Contains(err.Error(), "executable path") {
		t.Errorf("err = %v", err)
	}
	c.executable = func() (string, error) { return filepath.Join(t.TempDir(), "gone"), nil }
	if err := c.Upgrade(false); err == nil || !strings.Contains(err.Error(), "symlinks") {
		t.Errorf("err = %v", err)
	}
}

// manRelease serves a release with the binary, a man page and checksums.txt.
type manRelease struct {
	binary, page []byte
	sums         string // override; empty = correct sums for both
	noPageAsset  bool
	pageStatus   int
}

func (m *manRelease) start(t *testing.T) *Checker {
	t.Helper()
	asset := fmt.Sprintf("oxiwatch-%s-%s", runtime.GOOS, runtime.GOARCH)
	sha := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/oxisoft/oxiwatch/releases/latest":
			rel := Release{TagName: "v0.5.0", Assets: []Asset{
				{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/dl/checksums.txt"},
				{Name: asset, BrowserDownloadURL: srv.URL + "/dl/" + asset},
			}}
			if !m.noPageAsset {
				rel.Assets = append(rel.Assets, Asset{Name: manPageAsset, BrowserDownloadURL: srv.URL + "/dl/" + manPageAsset})
			}
			json.NewEncoder(w).Encode(rel)
		case "/dl/checksums.txt":
			body := m.sums
			if body == "" {
				body = sha(m.binary) + "  " + asset + "\n" + sha(m.page) + "  " + manPageAsset + "\n"
			}
			w.Write([]byte(body))
		case "/dl/" + asset:
			w.Write(m.binary)
		case "/dl/" + manPageAsset:
			if m.pageStatus != 0 {
				w.WriteHeader(m.pageStatus)
				return
			}
			w.Write(m.page)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	c := NewChecker("0.4.13")
	c.httpClient = &http.Client{Transport: redirectTransport{target}}
	return c
}

func TestUpgrade_ManPage(t *testing.T) {
	asset := fmt.Sprintf("oxiwatch-%s-%s", runtime.GOOS, runtime.GOARCH)
	sha := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	bin, page := []byte("new binary"), []byte("new page")

	cases := []struct {
		name     string
		m        *manRelease
		withMan  bool
		wantPage string // "" = no page file expected
		wantWarn string // "" = no warning
	}{
		{"refreshed", &manRelease{binary: bin, page: page}, true, "new page", ""},
		{"no page installed: skipped", &manRelease{binary: bin, page: page}, false, "", ""},
		{"checksum mismatch keeps old page", &manRelease{binary: bin, page: page,
			sums: sha(bin) + "  " + asset + "\n" + strings.Repeat("0", 64) + "  " + manPageAsset + "\n"},
			true, "old page", "checksum mismatch"},
		{"release without page checksum", &manRelease{binary: bin, page: page,
			sums: sha(bin) + "  " + asset + "\n"}, true, "old page", "no checksum for"},
		{"release without page asset", &manRelease{binary: bin, page: page, noPageAsset: true},
			true, "old page", "has no oxiwatch.1.gz"},
		{"page download 404", &manRelease{binary: bin, page: page, pageStatus: 404},
			true, "old page", "status 404"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.m.start(t)
			l := newLayout(t, c, false, tc.withMan)
			var warn bytes.Buffer
			c.stderr = &warn
			if err := c.Upgrade(false); err != nil {
				t.Fatalf("Upgrade: %v (a man page problem must never fail it)", err)
			}
			if got, _ := os.ReadFile(l.bin); string(got) != "new binary" {
				t.Errorf("binary = %q, want replaced", got)
			}
			got, err := os.ReadFile(l.man)
			switch {
			case tc.wantPage == "" && !os.IsNotExist(err):
				t.Errorf("page created where none was installed: %q %v", got, err)
			case tc.wantPage != "" && string(got) != tc.wantPage:
				t.Errorf("page = %q, want %q", got, tc.wantPage)
			}
			if tc.wantPage == "new page" {
				if fi, _ := os.Stat(l.man); fi.Mode().Perm() != 0o644 {
					t.Errorf("page mode = %v, want 0644", fi.Mode().Perm())
				}
			}
			if tc.wantWarn == "" && warn.Len() > 0 || tc.wantWarn != "" && !strings.Contains(warn.String(), tc.wantWarn) {
				t.Errorf("warning = %q, want %q", warn.String(), tc.wantWarn)
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(l.man), ".*.new")); len(left) > 0 {
				t.Errorf("temp files left: %v", left)
			}
		})
	}
}
