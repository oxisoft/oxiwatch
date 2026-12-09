package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oxisoft/oxiwatch/internal/config"
	"github.com/oxisoft/oxiwatch/internal/geoip"
	"github.com/oxisoft/oxiwatch/internal/geoip/geoiptest"
	"github.com/oxisoft/oxiwatch/internal/notifier"
)

// TestMain keeps the package offline: every notifier.Manager the daemon
// builds would otherwise ask the real ipify endpoints for the public IPs.
func TestMain(m *testing.M) {
	notifier.PublicIPEndpoints = nil
	os.Exit(m.Run())
}

// fakeUpdater stands in for *geoip.Updater. Update "downloads" by writing
// payload to path (nothing when payload is nil) or fails with updateErr.
type fakeUpdater struct {
	path      string
	needs     bool
	needsErr  error
	updateErr error
	payload   []byte

	needsCalls, updateCalls int
}

func (f *fakeUpdater) DatabaseExists() bool {
	_, err := os.Stat(f.path)
	return err == nil
}

func (f *fakeUpdater) NeedsUpdate() (bool, error) {
	f.needsCalls++
	return f.needs, f.needsErr
}

func (f *fakeUpdater) Update() error {
	f.updateCalls++
	if f.updateErr != nil {
		return f.updateErr
	}
	if f.payload != nil {
		return os.WriteFile(f.path, f.payload, 0o600)
	}
	return nil
}

// geoDaemon returns a daemon whose GeoIP database lives at a temp path.
// With city != "" a valid database resolving every IPv4 to city is
// installed and opened first, as after a normal start.
func geoDaemon(t *testing.T, city string) (*Daemon, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "geo.mmdb")
	d := &Daemon{
		cfg:    &config.Config{GeoIPDatabasePath: path},
		logger: discardLogger(),
	}
	if city != "" {
		if err := os.WriteFile(path, geoiptest.BuildMMDB("Poland", city), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := geoip.NewResolver(path)
		if err != nil {
			t.Fatal(err)
		}
		d.geoip = r
	}
	t.Cleanup(func() {
		if d.geoip != nil {
			_ = d.geoip.Close()
		}
	})
	return d, path
}

func cityOf(t *testing.T, d *Daemon) string {
	t.Helper()
	if d.geoip == nil {
		return ""
	}
	loc, err := d.geoip.Lookup("83.6.42.41")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	return loc.City
}

func TestCheckGeoIPUpdate(t *testing.T) {
	t.Run("check error keeps the database and is not fatal", func(t *testing.T) {
		d, path := geoDaemon(t, "Bialystok")
		fu := &fakeUpdater{path: path, needsErr: errors.New("db-ip unreachable")}
		d.geoUpdate = fu
		if err := d.checkGeoIPUpdate(context.Background()); err != nil {
			t.Fatalf("checkGeoIPUpdate() = %v, want nil", err)
		}
		if fu.updateCalls != 0 {
			t.Error("Update called after a failed check")
		}
		if got := cityOf(t, d); got != "Bialystok" {
			t.Errorf("city = %q, want Bialystok", got)
		}
	})

	t.Run("not due does nothing", func(t *testing.T) {
		d, path := geoDaemon(t, "Bialystok")
		fu := &fakeUpdater{path: path, needs: false}
		d.geoUpdate = fu
		if err := d.checkGeoIPUpdate(context.Background()); err != nil {
			t.Fatal(err)
		}
		if fu.needsCalls != 1 || fu.updateCalls != 0 {
			t.Errorf("calls: needs=%d update=%d, want 1/0", fu.needsCalls, fu.updateCalls)
		}
		if got := cityOf(t, d); got != "Bialystok" {
			t.Errorf("city = %q, want Bialystok", got)
		}
	})

	t.Run("download error keeps the old database", func(t *testing.T) {
		d, path := geoDaemon(t, "Bialystok")
		d.geoUpdate = &fakeUpdater{path: path, needs: true, updateErr: errors.New("HTTP 503")}
		err := d.checkGeoIPUpdate(context.Background())
		if err == nil || !strings.Contains(err.Error(), "503") {
			t.Fatalf("checkGeoIPUpdate() = %v, want the download error", err)
		}
		if got := cityOf(t, d); got != "Bialystok" {
			t.Errorf("old resolver lost after a failed download: city = %q", got)
		}
	})

	t.Run("due update swaps in the new database", func(t *testing.T) {
		d, path := geoDaemon(t, "Bialystok")
		d.geoUpdate = &fakeUpdater{path: path, needs: true, payload: geoiptest.BuildMMDB("Germany", "Berlin")}
		if err := d.checkGeoIPUpdate(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := cityOf(t, d); got != "Berlin" {
			t.Errorf("city = %q, want Berlin from the new database", got)
		}
	})

	t.Run("first database when none was loaded", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		d.geoUpdate = &fakeUpdater{path: path, needs: true, payload: geoiptest.BuildMMDB("Germany", "Berlin")}
		if err := d.checkGeoIPUpdate(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := cityOf(t, d); got != "Berlin" {
			t.Errorf("city = %q, want Berlin", got)
		}
	})

	t.Run("unreadable new database is reported", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		d.geoUpdate = &fakeUpdater{path: path, needs: true, payload: []byte("not an mmdb")}
		if err := d.checkGeoIPUpdate(context.Background()); err == nil {
			t.Fatal("checkGeoIPUpdate() = nil, want an error for a broken database")
		}
	})
}

func TestInitGeoIP(t *testing.T) {
	t.Run("missing database is downloaded and loaded", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		fu := &fakeUpdater{path: path, payload: geoiptest.BuildMMDB("Poland", "Warsaw")}
		d.geoUpdate = fu
		if err := d.initGeoIP(); err != nil {
			t.Fatal(err)
		}
		if fu.updateCalls != 1 {
			t.Errorf("Update calls = %d, want 1", fu.updateCalls)
		}
		if got := cityOf(t, d); got != "Warsaw" {
			t.Errorf("city = %q, want Warsaw", got)
		}
	})

	t.Run("failed first download continues without GeoIP", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		d.geoUpdate = &fakeUpdater{path: path, updateErr: errors.New("offline")}
		if err := d.initGeoIP(); err != nil {
			t.Fatalf("initGeoIP() = %v, want nil", err)
		}
		if d.geoip != nil {
			t.Error("resolver set although nothing was downloaded")
		}
	})

	t.Run("download that installs nothing leaves GeoIP off", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		d.geoUpdate = &fakeUpdater{path: path}
		if err := d.initGeoIP(); err != nil {
			t.Fatal(err)
		}
		if d.geoip != nil {
			t.Error("resolver set without a database file")
		}
	})

	t.Run("existing database is opened without a download", func(t *testing.T) {
		d, path := geoDaemon(t, "")
		if err := os.WriteFile(path, geoiptest.BuildMMDB("Poland", "Gdansk"), 0o600); err != nil {
			t.Fatal(err)
		}
		fu := &fakeUpdater{path: path}
		d.geoUpdate = fu
		if err := d.initGeoIP(); err != nil {
			t.Fatal(err)
		}
		if fu.updateCalls != 0 {
			t.Error("Update called although the database exists")
		}
		if got := cityOf(t, d); got != "Gdansk" {
			t.Errorf("city = %q, want Gdansk", got)
		}
	})
}

func TestBuildNotifierChannelErrors(t *testing.T) {
	t.Run("telegram with matrix", func(t *testing.T) {
		cfg := &config.Config{ServerName: "s", TelegramBotToken: "123:abc", TelegramChatID: "42"}
		matrixCfg(cfg)
		mgr, err := BuildNotifier(cfg, discardLogger())
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(mgr.Names(), ","); got != "telegram,matrix" {
			t.Errorf("Names() = %q, want telegram,matrix", got)
		}
	})

	t.Run("bad telegram chat id", func(t *testing.T) {
		cfg := &config.Config{ServerName: "s", TelegramBotToken: "123:abc", TelegramChatID: "not-a-number"}
		if _, err := BuildNotifier(cfg, discardLogger()); err == nil || !strings.Contains(err.Error(), "telegram") {
			t.Fatalf("BuildNotifier() = %v, want telegram error", err)
		}
	})

	t.Run("bad smtp url", func(t *testing.T) {
		cfg := &config.Config{ServerName: "s"}
		emailCfg(cfg)
		cfg.EmailSMTPURL = "smtp://\x7f"
		if _, err := BuildNotifier(cfg, discardLogger()); err == nil || !strings.Contains(err.Error(), "email") {
			t.Fatalf("BuildNotifier() = %v, want email error", err)
		}
	})
}
