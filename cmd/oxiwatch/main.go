package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/oxisoft/oxiwatch/internal/config"
	"github.com/oxisoft/oxiwatch/internal/daemon"
	"github.com/oxisoft/oxiwatch/internal/geoip"
	"github.com/oxisoft/oxiwatch/internal/journal"
	"github.com/oxisoft/oxiwatch/internal/report"
	"github.com/oxisoft/oxiwatch/internal/storage"
	"github.com/oxisoft/oxiwatch/internal/version"
)

// Version is set at build time via -ldflags "-X main.Version=x.y.z"
var Version = "dev"

func main() {
	configPath := os.Getenv("OXIWATCH_CONFIG")
	if configPath == "" {
		configPath = config.DefaultConfigPath
	}
	os.Exit(run(os.Args[1:], configPath, os.Stdout, os.Stderr))
}

// cli holds what every command handler needs. Handlers write to stdout and
// stderr and return an error instead of exiting, so they can be tested
// in-process; run turns the error into the message and exit code.
type cli struct {
	stdout     io.Writer
	stderr     io.Writer
	configPath string
}

// exitError ends the program with code after msg (already formatted, may be
// empty) is written to stderr.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string {
	if e.msg == "" {
		return fmt.Sprintf("exit status %d", e.code)
	}
	return strings.TrimSuffix(e.msg, "\n")
}

// fail is the "Error: ..." message used for every runtime failure.
func fail(format string, args ...any) error {
	return &exitError{code: 1, msg: fmt.Sprintf("Error: "+format, args...) + "\n"}
}

// failRaw prints the message as is (usage texts, unknown subcommands).
func failRaw(format string, args ...any) error {
	return &exitError{code: 1, msg: fmt.Sprintf(format, args...)}
}

// exitCode exits with code and prints nothing more (the handler already did).
func exitCode(code int) error {
	return &exitError{code: code}
}

// run executes one command line (without the program name) and returns the
// process exit code.
func run(args []string, configPath string, stdout, stderr io.Writer) int {
	c := &cli{stdout: stdout, stderr: stderr, configPath: configPath}
	if len(args) < 1 {
		printUsage(stdout)
		return 1
	}
	return exitStatus(c.dispatch(args[0], args[1:]), stderr)
}

func exitStatus(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		io.WriteString(stderr, ee.msg)
		return ee.code
	}
	fmt.Fprintf(stderr, "Error: %v\n", err)
	return 1
}

func (c *cli) dispatch(cmd string, args []string) error {
	switch cmd {
	case "daemon":
		return c.runDaemon(args)
	case "stats":
		return c.runStats(args)
	case "geoip":
		return c.runGeoIP(args)
	case "journal":
		return c.runJournal(args)
	case "cleanup":
		return c.runCleanup()
	case "config":
		return c.runConfig(args)
	case "quiet":
		return c.runQuiet(args)
	case "send-test":
		return c.runSendTest()
	case "upgrade":
		return c.runUpgrade()
	case "version":
		return c.runVersion()
	case "help", "-h", "--help":
		printUsage(c.stdout)
		return nil
	default:
		fmt.Fprintf(c.stderr, "Unknown command: %s\n", cmd)
		printUsage(c.stdout)
		return exitCode(1)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: oxiwatch <command> [options]

Commands:
  daemon [-f|--foreground]     Run monitoring daemon
  stats today                  Show today's statistics
  stats report [-d N]          Generate report (last N days, default 1)
  stats logins [-d N]          Show successful logins (last N days, default 7)
  journal test [-n 50]         Test journal parsing (diagnostic)
  geoip update                 Download/update GeoIP database
  geoip status                 Show GeoIP database info
  geoip lookup <ip>            Test location detection for an IP (verbose)
  quiet list                   Show the quiet list (logins that send no alert)
  quiet add <ip|cidr> [--user U] [--label L] [--expires 30d|2026-12-31]
                               Add an address or range to the quiet list
  quiet remove <n|ip|label>    Remove quiet list entries
  quiet prune                  Remove expired quiet list entries
  quiet check <ip> [--user U]  Show whether a login would be quiet
  cleanup                      Manually run retention cleanup
  config validate              Validate configuration
  config show                  Show active configuration
  send-test                    Send test message to all configured channels
  upgrade                      Self-upgrade to latest release
  version                      Show version
  help                         Show this help

Environment:
  OXIWATCH_CONFIG              Path to config file (default: /etc/oxiwatch/config.json)`)
}

// newFlagSet returns a flag set that reports errors instead of exiting;
// parseFlags maps them to the exit codes flag.ExitOnError used (0 for -h, 2).
func (c *cli) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitCode(0)
		}
		return exitCode(2)
	}
	return nil
}

func (c *cli) loadConfig() (*config.Config, error) {
	cfg, err := config.Load(c.configPath)
	if err != nil {
		return nil, fail("failed to load config: %v", err)
	}
	return cfg, nil
}

func (c *cli) runDaemon(args []string) error {
	fs := c.newFlagSet("daemon")
	foreground := fs.Bool("f", false, "Run in foreground")
	fs.BoolVar(foreground, "foreground", false, "Run in foreground")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return fail("invalid config: %v", err)
	}

	logger := setupLogger(c.stderr, cfg.LogLevel)

	d, err := daemon.New(cfg, logger, Version)
	if err != nil {
		return fail("failed to initialize daemon: %v", err)
	}

	d.WatchConfig(c.configPath)

	if err := d.Run(); err != nil {
		return fail("daemon error: %v", err)
	}
	return nil
}

func (c *cli) runStats(args []string) error {
	if len(args) < 1 {
		return failRaw("Usage: oxiwatch stats <today|report|logins> [options]\n")
	}

	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}

	store, err := storage.New(cfg.DatabasePath)
	if err != nil {
		return fail("failed to open database: %v", err)
	}
	defer store.Close()

	gen := report.NewGenerator(store, cfg.ServerName, Version)

	switch args[0] {
	case "today":
		output, err := gen.GenerateStats(1)
		if err != nil {
			return fail("failed to generate stats: %v", err)
		}
		fmt.Fprint(c.stdout, output)

	case "report":
		fs := c.newFlagSet("report")
		days := fs.Int("d", 1, "Number of days")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}

		output, err := gen.GenerateStats(*days)
		if err != nil {
			return fail("failed to generate report: %v", err)
		}
		fmt.Fprint(c.stdout, output)

	case "logins":
		fs := c.newFlagSet("logins")
		days := fs.Int("d", 7, "Number of days")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}

		output, err := gen.GenerateLoginsReport(*days)
		if err != nil {
			return fail("failed to generate logins report: %v", err)
		}
		fmt.Fprint(c.stdout, output)

	default:
		return failRaw("Unknown stats command: %s\n", args[0])
	}
	return nil
}

func (c *cli) runJournal(args []string) error {
	fs := c.newFlagSet("journal")
	n := fs.Int("n", 50, "Number of recent entries to read")

	if len(args) > 0 && args[0] == "test" {
		args = args[1:]
	}
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	results, err := journal.ReadRecent(*n)
	if err != nil {
		return fail("failed to read journal: %v", err)
	}
	printJournalResults(c.stdout, results)
	return nil
}

func printJournalResults(w io.Writer, results []journal.TestResult) {
	var success, failure, skipped, unrecognized, jsonErr int

	for _, r := range results {
		switch r.Status {
		case "success":
			fmt.Fprintf(w, "  [SUCCESS] %-20s %s\n", r.Identifier, truncate(r.Message, 100))
			success++
		case "failure":
			fmt.Fprintf(w, "  [FAILURE] %-20s %s\n", r.Identifier, truncate(r.Message, 100))
			failure++
		case "skipped":
			skipped++
		case "unrecognized":
			fmt.Fprintf(w, "  [UNKNOWN] %-20s %s\n", r.Identifier, truncate(r.Message, 100))
			unrecognized++
		case "json_error":
			fmt.Fprintf(w, "  [JSONERR] %s\n", truncate(r.Message, 100))
			jsonErr++
		}
	}

	fmt.Fprintf(w, "\nSummary (%d entries):\n", len(results))
	fmt.Fprintf(w, "  Parsed as success:    %d\n", success)
	fmt.Fprintf(w, "  Parsed as failure:    %d\n", failure)
	fmt.Fprintf(w, "  Skipped (non-sshd):   %d\n", skipped)
	fmt.Fprintf(w, "  Unrecognized message: %d\n", unrecognized)
	if jsonErr > 0 {
		fmt.Fprintf(w, "  JSON parse errors:    %d\n", jsonErr)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func (c *cli) runGeoIP(args []string) error {
	if len(args) < 1 {
		return failRaw("Usage: oxiwatch geoip <update|status|lookup>\n")
	}

	if args[0] == "lookup" {
		return c.runGeoIPLookup(args[1:])
	}

	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}

	logger := setupLogger(c.stderr, cfg.LogLevel)
	updater := geoip.NewUpdater(cfg.GeoIPDatabasePath, logger)
	w := c.stdout

	switch args[0] {
	case "update":
		if err := updater.Update(); err != nil {
			return fail("failed to update GeoIP database: %v", err)
		}
		fmt.Fprintln(w, "GeoIP database updated successfully")

	case "status":
		if !updater.DatabaseExists() {
			fmt.Fprintln(w, "GeoIP database: not found")
			fmt.Fprintf(w, "Path: %s\n", cfg.GeoIPDatabasePath)
			fmt.Fprintln(w)
			fmt.Fprintln(w, "Run 'oxiwatch geoip update' to download the database")
			return nil
		}

		modTime, size, err := updater.GetDatabaseInfo()
		if err != nil {
			return fail("failed to get database info: %v", err)
		}

		localYear, localMonth, _ := updater.GetLocalVersion()

		fmt.Fprintln(w, "GeoIP database: installed")
		fmt.Fprintf(w, "Path: %s\n", cfg.GeoIPDatabasePath)
		fmt.Fprintf(w, "Size: %.2f MB\n", float64(size)/1024/1024)
		fmt.Fprintf(w, "Local version: %d-%02d\n", localYear, localMonth)
		fmt.Fprintf(w, "Last modified: %s\n", modTime.Format("2006-01-02 15:04:05"))
		fmt.Fprintln(w)

		fmt.Fprintln(w, "Remote check:")
		remoteYear, remoteMonth, err := updater.GetLatestRemoteVersion()
		if err != nil {
			fmt.Fprintf(w, "  Failed to check remote: %v\n", err)
		} else {
			fmt.Fprintf(w, "  Latest available: %d-%02d\n", remoteYear, remoteMonth)
			if remoteYear > localYear || (remoteYear == localYear && remoteMonth > localMonth) {
				fmt.Fprintln(w, "  Status: Update available")
				fmt.Fprintln(w, "  Run 'oxiwatch geoip update' to download the latest version")
			} else {
				fmt.Fprintln(w, "  Status: Up to date")
			}
		}

	default:
		return failRaw("Unknown geoip command: %s\n", args[0])
	}
	return nil
}

func (c *cli) runGeoIPLookup(args []string) error {
	if len(args) < 1 {
		return failRaw("Usage: oxiwatch geoip lookup <ip>\n")
	}
	ip := args[0]

	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}
	w := c.stdout

	fmt.Fprintln(w, "=== GeoIP Lookup ===")
	fmt.Fprintf(w, "IP address:    %s\n", ip)
	fmt.Fprintf(w, "GeoIP enabled: %v\n", cfg.GeoIPEnabled)
	fmt.Fprintf(w, "Database path: %s\n", cfg.GeoIPDatabasePath)

	info, err := os.Stat(cfg.GeoIPDatabasePath)
	if err != nil {
		fmt.Fprintf(w, "Database file: NOT FOUND (%v)\n", err)
		fmt.Fprintln(w, "\nRun 'sudo oxiwatch geoip update' to download the database.")
		return exitCode(1)
	}
	fmt.Fprintf(w, "Database size: %.2f MB\n", float64(info.Size())/1024/1024)
	fmt.Fprintf(w, "Last modified: %s\n", info.ModTime().Format("2006-01-02 15:04:05"))

	resolver, err := geoip.NewResolver(cfg.GeoIPDatabasePath)
	if err != nil {
		fmt.Fprintf(w, "\nFAILED to open database: %v\n", err)
		if errors.Is(err, fs.ErrPermission) {
			// The production database is root-owned with mode 0600: the
			// file is fine, this user just cannot read it.
			fmt.Fprintln(w, "Permission denied: the database is not readable by this user.")
			fmt.Fprintln(w, "Run the command with sudo: 'sudo oxiwatch geoip lookup "+ip+"'.")
			return exitCode(1)
		}
		fmt.Fprintln(w, "The database is likely corrupt or truncated.")
		fmt.Fprintln(w, "Run 'sudo oxiwatch geoip update' to re-download it.")
		return exitCode(1)
	}
	defer resolver.Close()

	fmt.Fprintf(w, "Database type: %s\n", resolver.DatabaseType())
	fmt.Fprintf(w, "Database built: %s\n", resolver.BuildTime().Format("2006-01-02"))

	start := time.Now()
	loc, err := resolver.Lookup(ip)
	elapsed := time.Since(start)
	if err != nil {
		fmt.Fprintf(w, "\nLookup error: %v\n", err)
		return exitCode(1)
	}

	fmt.Fprintf(w, "\n=== Result (%.3f ms) ===\n", float64(elapsed.Microseconds())/1000)
	fmt.Fprintf(w, "Country: %s\n", emptyDash(loc.Country))
	fmt.Fprintf(w, "City:    %s\n", emptyDash(loc.City))

	raw, err := resolver.LookupRaw(ip)
	if err != nil {
		fmt.Fprintf(w, "\nRaw lookup error: %v\n", err)
		return exitCode(1)
	}
	if len(raw) == 0 {
		fmt.Fprintln(w, "\nNo record for this IP in the database.")
		fmt.Fprintln(w, "The free DB-IP Lite database has coverage gaps; this may be expected for some IPs.")
		return nil
	}
	pretty, _ := json.MarshalIndent(raw, "", "  ")
	fmt.Fprintf(w, "\nRaw record:\n%s\n", pretty)
	return nil
}

func emptyDash(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func (c *cli) runCleanup() error {
	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}

	store, err := storage.New(cfg.DatabasePath)
	if err != nil {
		return fail("failed to open database: %v", err)
	}
	defer store.Close()

	deleted, err := store.Cleanup(cfg.RetentionDays)
	if err != nil {
		return fail("cleanup failed: %v", err)
	}

	fmt.Fprintf(c.stdout, "Cleanup completed. Deleted %d records older than %d days.\n", deleted, cfg.RetentionDays)
	return nil
}

func (c *cli) runConfig(args []string) error {
	if len(args) < 1 {
		return failRaw("Usage: oxiwatch config <validate|show>\n")
	}

	switch args[0] {
	case "validate":
		cfg, err := c.loadConfig()
		if err != nil {
			return err
		}
		if err := cfg.Validate(); err != nil {
			return fail("validation failed: %v", err)
		}
		fmt.Fprintln(c.stdout, "Configuration is valid")

	case "show":
		cfg, err := c.loadConfig()
		if err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, maskedConfigJSON(cfg))

	default:
		return failRaw("Unknown config command: %s\n", args[0])
	}
	return nil
}

// maskedConfigJSON renders the config with every secret replaced by "***".
func maskedConfigJSON(cfg *config.Config) string {
	masked := *cfg
	if masked.TelegramBotToken != "" {
		masked.TelegramBotToken = "***"
	}
	if masked.MatrixAccessToken != "" {
		masked.MatrixAccessToken = "***"
	}
	if masked.EmailPassword != "" {
		masked.EmailPassword = "***"
	}
	output, _ := json.MarshalIndent(masked, "", "  ")
	return string(output)
}

func (c *cli) runSendTest() error {
	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return fail("invalid config: %v", err)
	}

	logger := setupLogger(c.stderr, cfg.LogLevel)

	mgr, err := daemon.BuildNotifier(cfg, logger)
	if err != nil {
		return fail("failed to create notifiers: %v", err)
	}
	if err := mgr.SendTestMessage(); err != nil {
		return fail("failed to send test message: %v", err)
	}

	fmt.Fprintf(c.stdout, "Test message sent via: %s\n", strings.Join(mgr.Names(), ", "))
	return nil
}

func (c *cli) runVersion() error {
	fmt.Fprintf(c.stdout, "oxiwatch version %s\n", Version)

	checker := version.NewChecker(Version)
	available, latest, err := checker.IsUpdateAvailable()
	if err != nil {
		return nil
	}

	if available {
		fmt.Fprintf(c.stdout, "\nUpdate available: %s -> %s\n", Version, latest)
		fmt.Fprint(c.stdout, checker.UpgradeHint(latest))
	}
	return nil
}

func (c *cli) runUpgrade() error {
	checker := version.NewChecker(Version)

	fmt.Fprintln(c.stdout, "Checking for updates...")
	available, latest, err := checker.IsUpdateAvailable()
	if err != nil {
		return fail("failed to check for updates: %v", err)
	}

	if !available {
		fmt.Fprintf(c.stdout, "Already at latest version (%s)\n", Version)
		return nil
	}

	fmt.Fprintf(c.stdout, "Upgrading from %s to %s...\n\n", Version, latest)

	if err := checker.Upgrade(true); err != nil {
		if errors.Is(err, version.ErrPackageManaged) {
			// Nothing was written; the message carries the apt commands.
			return failRaw("%v", err)
		}
		return fail("upgrade failed: %v", err)
	}

	fmt.Fprintf(c.stdout, "\nSuccessfully upgraded to v%s\n", latest)
	fmt.Fprintln(c.stdout, "Restart the service: sudo systemctl restart oxiwatch")
	return nil
}

func setupLogger(w io.Writer, level string) *slog.Logger {
	var logLevel slog.Level
	switch level {
	case "debug":
		logLevel = slog.LevelDebug
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: logLevel,
	}))
}
