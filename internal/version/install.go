package version

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Default locations. The .deb (packaging/nfpm.yaml) installs the binary as
// /usr/bin/oxiwatch and dpkg records it in its file list; install.sh puts the
// binary in /usr/local/bin and the manual page in /usr/local/share/man/man1.
const (
	defaultDebBinary = "/usr/bin/oxiwatch"
	defaultDpkgList  = "/var/lib/dpkg/info/oxiwatch.list"
	defaultManPage   = "/usr/local/share/man/man1/oxiwatch.1.gz"
	manPageAsset     = "oxiwatch.1.gz"
	releaseDownload  = "https://github.com/oxisoft/oxiwatch/releases/download"
)

// InstallMethod says how the running binary was installed.
type InstallMethod int

const (
	// InstallBinary: install.sh or a manually copied binary; self-upgrade works.
	InstallBinary InstallMethod = iota
	// InstallDeb: the Debian package; dpkg owns the binary, apt upgrades it.
	InstallDeb
)

func (m InstallMethod) String() string {
	if m == InstallDeb {
		return "deb"
	}
	return "binary"
}

// ErrPackageManaged is returned by Upgrade on a .deb install: replacing a
// file dpkg owns would leave dpkg with a stale version and a modified file.
var ErrPackageManaged = errors.New("oxiwatch was installed from the Debian package")

// executablePath returns the resolved path of the running binary.
func (c *Checker) executablePath() (string, error) {
	p, err := c.executable()
	if err != nil {
		return "", fmt.Errorf("failed to get executable path: %w", err)
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("failed to resolve symlinks: %w", err)
	}
	return p, nil
}

// InstallMethod detects how the running binary was installed. It is a .deb
// install when the binary is the package's path and dpkg's file list for
// oxiwatch names that path. Any doubt (unreadable list, other path) counts as
// a binary install, which is the old behaviour.
func (c *Checker) InstallMethod() InstallMethod {
	p, err := c.executablePath()
	if err != nil {
		return InstallBinary
	}
	return detectInstall(p, c.debBinary, c.dpkgList)
}

func detectInstall(execPath, debBinary, dpkgList string) InstallMethod {
	if filepath.Clean(execPath) != filepath.Clean(debBinary) {
		return InstallBinary
	}
	f, err := os.Open(dpkgList)
	if err != nil {
		return InstallBinary
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if filepath.Clean(strings.TrimSpace(sc.Text())) == filepath.Clean(debBinary) {
			return InstallDeb
		}
	}
	return InstallBinary
}

// DebUpgradeCommands returns the commands that upgrade a .deb install to
// version (without the leading "v") on this machine's architecture.
func DebUpgradeCommands(version string) string {
	v := strings.TrimPrefix(version, "v")
	deb := fmt.Sprintf("oxiwatch_%s_%s.deb", v, runtime.GOARCH)
	return fmt.Sprintf("  curl -fLO %s/v%s/%s\n  sudo apt install ./%s\n", releaseDownload, v, deb, deb)
}

// UpgradeHint is the line(s) `oxiwatch version` prints when a newer release
// exists, matching how this binary was installed.
func (c *Checker) UpgradeHint(latest string) string {
	if c.InstallMethod() == InstallDeb {
		return "Installed from the .deb: upgrade with apt (not 'oxiwatch upgrade'):\n" +
			DebUpgradeCommands(latest) + "  sudo systemctl restart oxiwatch\n"
	}
	return "Run 'sudo oxiwatch upgrade' to update\n"
}

func debRefusal(debBinary, latest string) error {
	return fmt.Errorf("%w (dpkg owns %s); upgrade it with apt instead:\n%s",
		ErrPackageManaged, debBinary, DebUpgradeCommands(latest))
}
