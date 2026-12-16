package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oxisoft/oxiwatch/internal/config"
	"github.com/oxisoft/oxiwatch/internal/journal"
	"github.com/oxisoft/oxiwatch/internal/notifier"
)

func TestMain(m *testing.M) {
	// Never signal a real oxiwatch service from the tests.
	notifyDaemon = func(io.Writer) {}
	// Never ask the real public-IP services (send-test builds a notifier).
	notifier.PublicIPEndpoints = nil
	os.Exit(m.Run())
}

type cliResult struct {
	out, err string
	code     int
}

// runCLIFull runs one command line in-process against configPath.
func runCLIFull(t *testing.T, configPath string, args ...string) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, configPath, &stdout, &stderr)
	return cliResult{out: stdout.String(), err: stderr.String(), code: code}
}

// runCLI runs a command that must succeed and returns its stdout.
func runCLI(t *testing.T, configPath string, args ...string) string {
	t.Helper()
	r := runCLIFull(t, configPath, args...)
	if r.code != 0 {
		t.Fatalf("%v: exit %d, stderr %q", args, r.code, r.err)
	}
	return r.out
}

func writeConfig(t *testing.T, extra map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	cfg := map[string]any{
		"server_name":    "test-box",
		"timezone":       "Europe/Warsaw",
		"database_path":  filepath.Join(dir, "oxiwatch.db"),
		"geoip_enabled":  false,
		"retention_days": 30,
	}
	for k, v := range extra {
		cfg[k] = v
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, b, 0o660); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeRaw(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(content), 0o660); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustContain(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
}

func TestQuietCLI_Lifecycle(t *testing.T) {
	cfgPath := writeConfig(t, nil)

	mustContain(t, runCLI(t, cfgPath, "quiet", "list"), "quiet list is empty")

	// Flags after the positional argument, IP normalised from a host CIDR.
	out := runCLI(t, cfgPath, "quiet", "add", "45.155.149.185/32", "--user", "oxi", "--label", "Office")
	mustContain(t, out, "Normalised", "Added: 45.155.149.185, user oxi, label \"Office\", expires never")
	// Flags before the positional argument; no user = warning about root.
	out = runCLI(t, cfgPath, "quiet", "add", "--label", "Home net", "--expires", "30d", "10.0.0.0/8")
	mustContain(t, out, "Added: 10.0.0.0/8, user (any)", "ANY user (root included)")
	// Already expired entry, kept for prune.
	runCLI(t, cfgPath, "quiet", "add", "192.0.2.7", "--user", "bob", "--expires", "2020-01-01")

	entries, err := config.LoadQuietIPs(cfgPath)
	if err != nil || len(entries) != 3 {
		t.Fatalf("stored entries = %v, %v; want 3", entries, err)
	}
	// The rest of the config file must survive quiet edits.
	if cfg, _ := config.Load(cfgPath); cfg.ServerName != "test-box" || cfg.Timezone != "Europe/Warsaw" {
		t.Errorf("config lost keys after quiet add: %+v", cfg)
	}

	out = runCLI(t, cfgPath, "quiet", "list")
	mustContain(t, out, "Office", "Home net", "(any)", "never", "(expired)")

	// The decision the daemon makes for an alert.
	mustContain(t, runCLI(t, cfgPath, "quiet", "check", "45.155.149.185", "--user", "oxi"), "Quiet: matches \"Office\"")
	mustContain(t, runCLI(t, cfgPath, "quiet", "check", "--user", "root", "45.155.149.185"), "Not quiet")
	mustContain(t, runCLI(t, cfgPath, "quiet", "check", "10.20.30.40", "--user", "root"), "Quiet: matches \"Home net\"")
	mustContain(t, runCLI(t, cfgPath, "quiet", "check", "192.0.2.7", "--user", "bob"), "Not quiet")

	mustContain(t, runCLI(t, cfgPath, "quiet", "prune"), "Removed expired: 192.0.2.7, user bob")
	mustContain(t, runCLI(t, cfgPath, "quiet", "prune"), "No expired entries.")

	mustContain(t, runCLI(t, cfgPath, "quiet", "remove", "Home net"), "Removed: 10.0.0.0/8")
	mustContain(t, runCLI(t, cfgPath, "quiet", "rm", "1"), "Removed: 45.155.149.185, user oxi")
	if entries, _ := config.LoadQuietIPs(cfgPath); len(entries) != 0 {
		t.Errorf("entries left after removes: %v", entries)
	}

	runCLI(t, cfgPath, "quiet", "add", "2001:db8::1", "--user", "deploy")
	mustContain(t, runCLI(t, cfgPath, "quiet", "remove", "2001:db8::1"), "Removed: 2001:db8::1, user deploy")

	mustContain(t, runCLI(t, cfgPath, "quiet", "help"), "Usage: oxiwatch quiet")
}

func TestQuietCLI_Notify(t *testing.T) {
	var called int
	old := notifyDaemon
	notifyDaemon = func(w io.Writer) {
		called++
		io.WriteString(w, "reloaded\n")
	}
	defer func() { notifyDaemon = old }()

	cfgPath := writeConfig(t, nil)
	mustContain(t, runCLI(t, cfgPath, "quiet", "add", "192.0.2.1", "--user", "a"), "reloaded")
	runCLI(t, cfgPath, "quiet", "remove", "1")
	runCLI(t, cfgPath, "quiet", "prune") // nothing expired: no save, no reload
	if called != 2 {
		t.Errorf("notifyDaemon called %d times, want 2", called)
	}
}

func TestQuietCLI_ListShowsInvalidWarning(t *testing.T) {
	cfgPath := writeConfig(t, map[string]any{
		"quiet_ips": []map[string]string{{"ip": "192.0.2.1", "user": "a", "expires": "not-a-date"}},
	})
	r := runCLIFull(t, cfgPath, "quiet", "list")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.err)
	}
	mustContain(t, r.out, "192.0.2.1")
	mustContain(t, r.err, "Warning: the list is invalid")

	r = runCLIFull(t, cfgPath, "quiet", "check", "192.0.2.1")
	if r.code != 1 || !strings.HasPrefix(r.err, "Error: quiet list is invalid") {
		t.Errorf("check on invalid list: %+v", r)
	}
}

func TestQuietCLI_ReadOnlyConfig(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	cfgPath := writeConfig(t, nil)
	dir := filepath.Dir(cfgPath)
	if err := os.Chmod(cfgPath, 0o440); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o550); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o750)
	r := runCLIFull(t, cfgPath, "quiet", "add", "192.0.2.1", "--user", "a")
	if r.code != 1 || !strings.Contains(r.err, "Error: ") {
		t.Errorf("read-only config: %+v", r)
	}
}

func TestConfigCLI(t *testing.T) {
	cfgPath := writeConfig(t, map[string]any{
		"telegram_bot_token":  "123:SECRET",
		"telegram_chat_id":    "42",
		"matrix_homeserver":   "https://m.example",
		"matrix_room_id":      "!r:m.example",
		"matrix_access_token": "syt_SECRET",
		"email_password":      "hunter2",
	})
	out := runCLI(t, cfgPath, "config", "show")
	for _, secret := range []string{"123:SECRET", "syt_SECRET", "hunter2"} {
		if strings.Contains(out, secret) {
			t.Errorf("config show leaks %q", secret)
		}
	}
	mustContain(t, out, `"***"`, "test-box")

	valid := writeConfig(t, map[string]any{"telegram_bot_token": "123:abc", "telegram_chat_id": "42"})
	mustContain(t, runCLI(t, valid, "config", "validate"), "Configuration is valid")
}

func TestStatsAndCleanupCLI(t *testing.T) {
	cfgPath := writeConfig(t, nil)
	mustContain(t, runCLI(t, cfgPath, "stats", "today"), "test-box")
	mustContain(t, runCLI(t, cfgPath, "stats", "report", "-d", "7"), "test-box")
	runCLI(t, cfgPath, "stats", "logins", "-d", "3")
	mustContain(t, runCLI(t, cfgPath, "cleanup"), "Deleted 0 records older than 30 days")
}

func TestGeoIPCLI(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "dbip.mmdb")
	cfgPath := writeConfig(t, map[string]any{"geoip_database_path": db})

	out := runCLI(t, cfgPath, "geoip", "status")
	mustContain(t, out, "GeoIP database: not found", "Path: "+db, "oxiwatch geoip update")

	r := runCLIFull(t, cfgPath, "geoip", "lookup", "192.0.2.1")
	if r.code != 1 || r.err != "" {
		t.Errorf("lookup with missing db: %+v", r)
	}
	mustContain(t, r.out, "=== GeoIP Lookup ===", "IP address:    192.0.2.1", "GeoIP enabled: false", "Database file: NOT FOUND")

	if err := os.WriteFile(db, []byte("not an mmdb file"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = runCLIFull(t, cfgPath, "geoip", "lookup", "192.0.2.1")
	if r.code != 1 {
		t.Errorf("lookup with corrupt db: exit %d", r.code)
	}
	mustContain(t, r.out, "Database size:", "FAILED to open database", "corrupt or truncated")
}

// TestGeoIPLookupUnreadableDB: a root-owned 0600 database read by a normal
// user is not corrupt; the CLI must point to sudo, not to a re-download (OW-63).
func TestGeoIPLookupUnreadableDB(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 000 file")
	}
	db := filepath.Join(t.TempDir(), "dbip.mmdb")
	if err := os.WriteFile(db, []byte("not an mmdb file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(db, 0); err != nil {
		t.Fatal(err)
	}
	cfgPath := writeConfig(t, map[string]any{"geoip_database_path": db})

	r := runCLIFull(t, cfgPath, "geoip", "lookup", "192.0.2.1")
	if r.code != 1 {
		t.Errorf("lookup with unreadable db: exit %d, want 1", r.code)
	}
	mustContain(t, r.out, "FAILED to open database", "Permission denied", "sudo oxiwatch geoip lookup 192.0.2.1")
	for _, bad := range []string{"corrupt", "re-download"} {
		if strings.Contains(r.out, bad) {
			t.Errorf("unreadable db output mentions %q:\n%s", bad, r.out)
		}
	}
}

// TestCLIErrors covers every error path: the message on stderr and the exit
// code must stay what the os.Exit based handlers printed before OW-28.
func TestCLIErrors(t *testing.T) {
	good := writeConfig(t, nil)
	invalid := writeRaw(t, `{"database_path": "", "retention_days": 0}`)
	broken := writeRaw(t, `{not json`)
	missing := filepath.Join(t.TempDir(), "nope.json")
	noDB := writeConfig(t, map[string]any{"database_path": filepath.Join(t.TempDir(), "no", "such", "dir", "x.db")})

	tests := []struct {
		name    string
		cfg     string
		args    []string
		code    int
		errHas  string // substring of stderr
		errFull string // exact stderr, when set
		outHas  string
	}{
		{name: "no args", cfg: good, args: nil, code: 1, outHas: "Usage: oxiwatch <command>"},
		{name: "unknown command", cfg: good, args: []string{"bogus"}, code: 1, errFull: "Unknown command: bogus\n", outHas: "Usage: oxiwatch <command>"},
		{name: "stats usage", cfg: good, args: []string{"stats"}, code: 1, errFull: "Usage: oxiwatch stats <today|report|logins> [options]\n"},
		{name: "stats unknown", cfg: good, args: []string{"stats", "bogus"}, code: 1, errFull: "Unknown stats command: bogus\n"},
		{name: "stats bad flag", cfg: good, args: []string{"stats", "report", "-x"}, code: 2, errHas: "flag provided but not defined: -x"},
		{name: "stats logins help", cfg: good, args: []string{"stats", "logins", "-h"}, code: 0, errHas: "Number of days"},
		{name: "stats broken config", cfg: broken, args: []string{"stats", "today"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "stats no db", cfg: noDB, args: []string{"stats", "today"}, code: 1, errHas: "Error: failed to open database: "},
		{name: "cleanup broken config", cfg: broken, args: []string{"cleanup"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "cleanup no db", cfg: noDB, args: []string{"cleanup"}, code: 1, errHas: "Error: failed to open database: "},
		{name: "config usage", cfg: good, args: []string{"config"}, code: 1, errFull: "Usage: oxiwatch config <validate|show>\n"},
		{name: "config unknown", cfg: good, args: []string{"config", "bogus"}, code: 1, errFull: "Unknown config command: bogus\n"},
		{name: "config validate invalid", cfg: invalid, args: []string{"config", "validate"}, code: 1, errHas: "Error: validation failed: "},
		{name: "config validate broken", cfg: broken, args: []string{"config", "validate"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "config show broken", cfg: broken, args: []string{"config", "show"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "geoip usage", cfg: good, args: []string{"geoip"}, code: 1, errFull: "Usage: oxiwatch geoip <update|status|lookup>\n"},
		{name: "geoip unknown", cfg: good, args: []string{"geoip", "bogus"}, code: 1, errFull: "Unknown geoip command: bogus\n"},
		{name: "geoip broken config", cfg: broken, args: []string{"geoip", "status"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "geoip lookup usage", cfg: good, args: []string{"geoip", "lookup"}, code: 1, errFull: "Usage: oxiwatch geoip lookup <ip>\n"},
		{name: "geoip lookup broken", cfg: broken, args: []string{"geoip", "lookup", "1.2.3.4"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "daemon broken config", cfg: broken, args: []string{"daemon"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "daemon invalid config", cfg: invalid, args: []string{"daemon", "-f"}, code: 1, errHas: "Error: invalid config: "},
		{name: "daemon bad flag", cfg: good, args: []string{"daemon", "--nope"}, code: 2, errHas: "flag provided but not defined"},
		{name: "send-test broken", cfg: broken, args: []string{"send-test"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "send-test invalid", cfg: invalid, args: []string{"send-test"}, code: 1, errHas: "Error: invalid config: "},
		{name: "journal bad flag", cfg: good, args: []string{"journal", "test", "-z"}, code: 2, errHas: "flag provided but not defined: -z"},
		{name: "quiet usage", cfg: good, args: []string{"quiet"}, code: 1, errFull: quietUsage + "\n"},
		{name: "quiet unknown", cfg: good, args: []string{"quiet", "bogus"}, code: 1, errFull: "Unknown quiet command: bogus\n\n" + quietUsage + "\n"},
		{name: "quiet list missing file", cfg: missing, args: []string{"quiet", "list"}, code: 1, errHas: "the quiet list lives in the config file"},
		{name: "quiet list broken", cfg: broken, args: []string{"quiet", "list"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "quiet add no ip", cfg: good, args: []string{"quiet", "add"}, code: 1, errFull: "Error: usage: oxiwatch quiet add <ip|cidr> [--user U] [--label L] [--expires 30d|2026-12-31]\n"},
		{name: "quiet add bad flag", cfg: good, args: []string{"quiet", "add", "1.2.3.4", "--bogusflag"}, code: 2, errHas: "flag provided but not defined: -bogusflag"},
		{name: "quiet add bad ip", cfg: good, args: []string{"quiet", "add", "notanip"}, code: 1, errHas: "Error: "},
		{name: "quiet add bad expiry", cfg: good, args: []string{"quiet", "add", "1.2.3.4", "--expires", "nonsense"}, code: 1, errHas: "Error: "},
		{name: "quiet add broken", cfg: broken, args: []string{"quiet", "add", "1.2.3.4"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "quiet remove usage", cfg: good, args: []string{"quiet", "remove"}, code: 1, errHas: "Error: usage: oxiwatch quiet remove"},
		{name: "quiet remove number", cfg: good, args: []string{"quiet", "remove", "9"}, code: 1, errFull: "Error: no entry number 9 (the list has 0)\n"},
		{name: "quiet remove nomatch", cfg: good, args: []string{"quiet", "remove", "nomatch"}, code: 1, errFull: "Error: no quiet list entry matches \"nomatch\"\n"},
		{name: "quiet remove broken", cfg: broken, args: []string{"quiet", "remove", "1"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "quiet prune broken", cfg: broken, args: []string{"quiet", "prune"}, code: 1, errHas: "Error: failed to load config: "},
		{name: "quiet check usage", cfg: good, args: []string{"quiet", "check"}, code: 1, errFull: "Error: usage: oxiwatch quiet check <ip> [--user U]\n"},
		{name: "quiet check bad flag", cfg: good, args: []string{"quiet", "check", "1.2.3.4", "-q"}, code: 2, errHas: "flag provided but not defined: -q"},
		{name: "quiet check broken", cfg: broken, args: []string{"quiet", "check", "1.2.3.4"}, code: 1, errHas: "Error: failed to load config: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runCLIFull(t, tt.cfg, tt.args...)
			if r.code != tt.code {
				t.Errorf("exit = %d, want %d (stderr %q)", r.code, tt.code, r.err)
			}
			if tt.errFull != "" && r.err != tt.errFull {
				t.Errorf("stderr = %q, want %q", r.err, tt.errFull)
			}
			if tt.errHas != "" && !strings.Contains(r.err, tt.errHas) {
				t.Errorf("stderr %q missing %q", r.err, tt.errHas)
			}
			if tt.outHas != "" && !strings.Contains(r.out, tt.outHas) {
				t.Errorf("stdout missing %q:\n%s", tt.outHas, r.out)
			}
		})
	}
}

func TestQuietAddDuplicate(t *testing.T) {
	cfgPath := writeConfig(t, nil)
	runCLI(t, cfgPath, "quiet", "add", "192.0.2.9", "--user", "oxi", "--label", "Office")
	r := runCLIFull(t, cfgPath, "quiet", "add", "192.0.2.9/32", "--user", "oxi")
	want := "Error: 192.0.2.9 (user oxi) is already on the quiet list as \"Office\"; remove it first to change it\n"
	if r.code != 1 || r.err != want {
		t.Errorf("duplicate add: %+v", r)
	}
}

func TestExitStatus(t *testing.T) {
	var buf bytes.Buffer
	if exitStatus(nil, &buf) != 0 || buf.Len() != 0 {
		t.Error("nil error")
	}
	if code := exitStatus(errors.New("plain"), &buf); code != 1 || buf.String() != "Error: plain\n" {
		t.Errorf("plain error: %d %q", code, buf.String())
	}
	buf.Reset()
	if code := exitStatus(exitCode(2), &buf); code != 2 || buf.Len() != 0 {
		t.Errorf("exitCode(2): %d %q", code, buf.String())
	}
	if exitCode(3).Error() != "exit status 3" || fail("x %d", 1).Error() != "Error: x 1" {
		t.Errorf("Error(): %q %q", exitCode(3).Error(), fail("x %d", 1).Error())
	}
}

func TestPrintJournalResults(t *testing.T) {
	var buf bytes.Buffer
	long := strings.Repeat("m", 120)
	printJournalResults(&buf, []journal.TestResult{
		{Status: "success", Identifier: "sshd", Message: "Accepted publickey"},
		{Status: "failure", Identifier: "sshd", Message: long},
		{Status: "skipped", Identifier: "cron", Message: "x"},
		{Status: "unrecognized", Identifier: "sshd", Message: "odd line"},
		{Status: "json_error", Message: "bad json"},
	})
	out := buf.String()
	mustContain(t, out,
		"[SUCCESS] sshd", "Accepted publickey",
		"[FAILURE]", strings.Repeat("m", 100)+"...",
		"[UNKNOWN]", "[JSONERR] bad json",
		"Summary (5 entries):", "Parsed as success:    1", "Skipped (non-sshd):   1", "JSON parse errors:    1")
	if strings.Contains(out, long) {
		t.Error("message not truncated")
	}

	buf.Reset()
	printJournalResults(&buf, nil)
	if strings.Contains(buf.String(), "JSON parse errors") {
		t.Error("JSON line printed with no json errors")
	}
}

func TestHelpersCLI(t *testing.T) {
	mustContain(t, runCLI(t, "", "help"), "Usage: oxiwatch <command>")
	mustContain(t, runCLI(t, "", "--help"), "Usage: oxiwatch <command>")
	if truncate("abc", 5) != "abc" || truncate("abcdef", 3) != "abc..." {
		t.Error("truncate")
	}
	if emptyDash("") != "(none)" || emptyDash("x") != "x" {
		t.Error("emptyDash")
	}
	if orAny("") != "(any)" || orNever("") != "never" || orNever("2026-12-31") != "2026-12-31" {
		t.Error("orAny/orNever")
	}
	for _, lvl := range []string{"debug", "warn", "error", "info", ""} {
		if setupLogger(io.Discard, lvl) == nil {
			t.Errorf("setupLogger(%q) = nil", lvl)
		}
	}
}
