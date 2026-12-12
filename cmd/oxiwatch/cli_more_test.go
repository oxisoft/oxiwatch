package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oxisoft/oxiwatch/internal/geoip/geoiptest"
)

// githubRedirect sends requests for api.github.com and github.com to srv and
// lets every other host through, so the version checker (which has a
// hard-coded GitHub URL and the default transport) talks to a fake server.
type githubRedirect struct {
	target *url.URL
	next   http.RoundTripper
}

func (g githubRedirect) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "api.github.com" || r.URL.Host == "github.com" {
		r2 := r.Clone(r.Context())
		r2.URL.Scheme = g.target.Scheme
		r2.URL.Host = g.target.Host
		r2.Host = g.target.Host
		return g.next.RoundTrip(r2)
	}
	return g.next.RoundTrip(r)
}

// fakeReleases serves /repos/oxisoft/oxiwatch/releases/latest with tag (or
// status when non-zero) and swaps http.DefaultTransport for the test.
func fakeReleases(t *testing.T, tag string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": []any{}})
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	old := http.DefaultTransport
	http.DefaultTransport = githubRedirect{target: u, next: old}
	t.Cleanup(func() { http.DefaultTransport = old })
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	old := Version
	Version = v
	t.Cleanup(func() { Version = old })
}

func TestVersionCLI(t *testing.T) {
	setVersion(t, "0.4.0")

	t.Run("update available", func(t *testing.T) {
		fakeReleases(t, "v0.5.0", 0)
		out := runCLI(t, "", "version")
		mustContain(t, out, "oxiwatch version 0.4.0", "Update available: 0.4.0 -> 0.5.0")
	})
	t.Run("up to date", func(t *testing.T) {
		fakeReleases(t, "v0.4.0", 0)
		out := runCLI(t, "", "version")
		if out != "oxiwatch version 0.4.0\n" {
			t.Errorf("up to date output = %q", out)
		}
	})
	t.Run("check fails quietly", func(t *testing.T) {
		fakeReleases(t, "", http.StatusInternalServerError)
		r := runCLIFull(t, "", "version")
		if r.code != 0 || r.out != "oxiwatch version 0.4.0\n" || r.err != "" {
			t.Errorf("failed check: %+v", r)
		}
	})
}

func TestUpgradeCLI(t *testing.T) {
	setVersion(t, "0.4.0")

	t.Run("check error", func(t *testing.T) {
		fakeReleases(t, "", http.StatusBadGateway)
		r := runCLIFull(t, "", "upgrade")
		if r.code != 1 || !strings.Contains(r.err, "Error: failed to check for updates: GitHub API returned status 502") {
			t.Errorf("check error: %+v", r)
		}
		mustContain(t, r.out, "Checking for updates...")
	})
	t.Run("already latest", func(t *testing.T) {
		fakeReleases(t, "v0.4.0", 0)
		out := runCLI(t, "", "upgrade")
		mustContain(t, out, "Already at latest version (0.4.0)")
	})
	t.Run("release without checksums", func(t *testing.T) {
		// Fails before anything is downloaded or written: the release has no
		// checksums.txt asset.
		fakeReleases(t, "v0.9.0", 0)
		r := runCLIFull(t, "", "upgrade")
		if r.code != 1 || !strings.Contains(r.err, "Error: upgrade failed: failed to get checksum URL") {
			t.Errorf("upgrade failure: %+v", r)
		}
		mustContain(t, r.out, "Upgrading from 0.4.0 to 0.9.0...")
	})
}

// fakeTool puts an executable shell script called name first on PATH.
func fakeTool(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestJournalCLI(t *testing.T) {
	cfgPath := writeConfig(t, nil)

	t.Run("parses entries", func(t *testing.T) {
		fakeTool(t, "journalctl", `cat <<'EOF'
{"SYSLOG_IDENTIFIER":"sshd","MESSAGE":"Accepted publickey for oxi from 192.0.2.7 port 50000 ssh2: ED25519 SHA256:abc"}
{"SYSLOG_IDENTIFIER":"sshd","MESSAGE":"Failed password for invalid user admin from 198.51.100.4 port 4242 ssh2"}
{"SYSLOG_IDENTIFIER":"cron","MESSAGE":"job ran"}
not json
EOF`)
		out := runCLI(t, cfgPath, "journal", "test", "-n", "4")
		mustContain(t, out, "[SUCCESS] sshd", "[FAILURE] sshd", "Summary (4 entries):", "Skipped (non-sshd):   1", "JSON parse errors:    1")
	})
	t.Run("journalctl fails", func(t *testing.T) {
		fakeTool(t, "journalctl", "echo boom >&2; exit 3")
		r := runCLIFull(t, cfgPath, "journal")
		if r.code != 1 || !strings.Contains(r.err, "Error: failed to read journal: ") {
			t.Errorf("journal failure: %+v", r)
		}
	})
	t.Run("help", func(t *testing.T) {
		r := runCLIFull(t, cfgPath, "journal", "-h")
		if r.code != 0 || !strings.Contains(r.err, "Number of recent entries") {
			t.Errorf("journal -h: %+v", r)
		}
	})
}

func TestNotifySystemd(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   string
	}{
		{"inactive", `[ "$1" = is-active ] && exit 3; exit 0`, ""},
		{"reloaded", `exit 0`, "Running daemon reloaded the quiet list.\n"},
		{"kill fails", `[ "$1" = kill ] && exit 1; exit 0`, "The running daemon picks up the change within 5 seconds.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeTool(t, "systemctl", tt.script)
			var b strings.Builder
			notifySystemd(&b)
			if b.String() != tt.want {
				t.Errorf("notifySystemd = %q, want %q", b.String(), tt.want)
			}
		})
	}
	t.Run("no systemctl", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		var b strings.Builder
		notifySystemd(&b)
		if b.Len() != 0 {
			t.Errorf("without systemctl: %q", b.String())
		}
	})
}

func TestSendTestCLI(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPut || !strings.Contains(r.URL.Path, "/send/m.room.message/") || r.Header.Get("Authorization") != "Bearer syt_test" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		if fail.Load() {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"errcode":"M_FORBIDDEN"}`)
			return
		}
		_, _ = io.WriteString(w, `{"event_id":"$e"}`)
	}))
	defer srv.Close()

	cfgPath := writeConfig(t, map[string]any{
		"matrix_homeserver":   srv.URL,
		"matrix_room_id":      "!room:test",
		"matrix_access_token": "syt_test",
	})
	out := runCLI(t, cfgPath, "send-test")
	mustContain(t, out, "Test message sent via: matrix")
	if hits.Load() != 1 {
		t.Errorf("matrix hits = %d, want 1", hits.Load())
	}

	fail.Store(true)
	r := runCLIFull(t, cfgPath, "send-test")
	if r.code != 1 || !strings.Contains(r.err, "Error: failed to send test message: ") {
		t.Errorf("send-test failure: %+v", r)
	}
}

func TestGeoIPLookupFound(t *testing.T) {
	db := filepath.Join(t.TempDir(), "dbip.mmdb")
	if err := os.WriteFile(db, geoiptest.BuildMMDB("Poland", "Białystok"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := writeConfig(t, map[string]any{"geoip_database_path": db, "geoip_enabled": true})

	out := runCLI(t, cfgPath, "geoip", "lookup", "192.0.2.1")
	mustContain(t, out, "GeoIP enabled: true", "Database size:", "Database type:", "=== Result (",
		"Country: Poland", "City:    Białystok", "Raw record:")

	r := runCLIFull(t, cfgPath, "geoip", "lookup", "not-an-ip")
	if r.code != 1 || !strings.Contains(r.out, "Raw lookup error: ") {
		t.Errorf("lookup of an invalid IP: %+v", r)
	}
}

func TestDaemonInitError(t *testing.T) {
	cfgPath := writeConfig(t, map[string]any{
		"telegram_bot_token": "123:abc",
		"telegram_chat_id":   "42",
		"database_path":      filepath.Join(t.TempDir(), "no", "such", "dir", "x.db"),
	})
	r := runCLIFull(t, cfgPath, "daemon", "--foreground")
	if r.code != 1 || !strings.Contains(r.err, "Error: failed to initialize daemon: ") {
		t.Errorf("daemon init error: %+v", r)
	}
}

func TestStatsLoginsHelpAndBadDays(t *testing.T) {
	cfgPath := writeConfig(t, nil)
	r := runCLIFull(t, cfgPath, "stats", "logins", "-d", "x")
	if r.code != 2 || !strings.Contains(r.err, "invalid value") {
		t.Errorf("stats logins -d x: %+v", r)
	}
	r = runCLIFull(t, cfgPath, "stats", "report", "-h")
	if r.code != 0 || !strings.Contains(r.err, "Number of days") {
		t.Errorf("stats report -h: %+v", r)
	}
}
