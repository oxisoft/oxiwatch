package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/oxisoft/oxiwatch/internal/config"
	"github.com/oxisoft/oxiwatch/internal/geoip"
	"github.com/oxisoft/oxiwatch/internal/journal"
	"github.com/oxisoft/oxiwatch/internal/metrics"
	"github.com/oxisoft/oxiwatch/internal/notifier"
	"github.com/oxisoft/oxiwatch/internal/parser"
	"github.com/oxisoft/oxiwatch/internal/quiet"
	"github.com/oxisoft/oxiwatch/internal/report"
	"github.com/oxisoft/oxiwatch/internal/scheduler"
	"github.com/oxisoft/oxiwatch/internal/storage"
)

type Daemon struct {
	cfg       *config.Config
	logger    *slog.Logger
	storage   *storage.Storage
	journal   *journal.Reader
	notifier  *notifier.Manager
	scheduler *scheduler.Scheduler
	geoip     *geoip.Resolver
	geoUpdate geoUpdater
	report    *report.Generator
	metrics   *metrics.Metrics
	version   string

	// quiet is swapped atomically on reload; processEvent reads it.
	quiet      atomic.Pointer[quiet.List]
	configPath string
	reloadMu   sync.Mutex
	cfgStamp   fileStamp
}

// geoUpdater is the part of *geoip.Updater the daemon uses; tests replace it
// so the GeoIP download paths run without network access.
type geoUpdater interface {
	DatabaseExists() bool
	NeedsUpdate() (bool, error)
	Update() error
}

// QuietPollInterval is how often the daemon checks config.json for changes
// to the quiet list.
var QuietPollInterval = 5 * time.Second

type fileStamp struct {
	mod  time.Time
	size int64
}

func New(cfg *config.Config, logger *slog.Logger, version string) (*Daemon, error) {
	store, err := storage.New(cfg.DatabasePath)
	if err != nil {
		return nil, err
	}

	notify, err := BuildNotifier(cfg, logger)
	if err != nil {
		return nil, err
	}

	d := &Daemon{
		cfg:       cfg,
		logger:    logger,
		storage:   store,
		journal:   journal.New(logger),
		notifier:  notify,
		scheduler: scheduler.New(logger),
		geoUpdate: geoip.NewUpdater(cfg.GeoIPDatabasePath, logger),
		report:    report.NewGenerator(store, cfg.ServerName, version),
		version:   version,
	}

	ql, err := quiet.Compile(cfg.QuietIPs, cfg.Location())
	if err != nil {
		return nil, err
	}
	d.quiet.Store(ql)

	if cfg.MetricsEnabled {
		d.metrics = metrics.New(cfg.ServerName, logger)
		d.metrics.SetBuildInfo(version)
	}

	if cfg.GeoIPEnabled {
		if err := d.initGeoIP(); err != nil {
			logger.Warn("GeoIP initialization failed, continuing without geo lookup", "error", err)
		}
	}

	return d, nil
}

// BuildNotifier constructs a notification manager with every channel that is
// fully configured. It is the single place that wires config to channels, so
// both the daemon and the send-test command behave identically. It returns an
// error if no channel is configured.
func BuildNotifier(cfg *config.Config, logger *slog.Logger) (*notifier.Manager, error) {
	mgr := notifier.NewManager(cfg.ServerName, cfg.Location(), logger)

	if cfg.TelegramActive() {
		tg, err := notifier.NewTelegram(cfg.TelegramBotToken, cfg.TelegramChatID)
		if err != nil {
			return nil, fmt.Errorf("failed to create telegram notifier: %w", err)
		}
		mgr.Add(tg)
	}

	if cfg.MatrixActive() {
		mx, err := notifier.NewMatrix(cfg.MatrixHomeserver, cfg.MatrixRoomID, cfg.MatrixAccessToken)
		if err != nil {
			return nil, fmt.Errorf("failed to create matrix notifier: %w", err)
		}
		mgr.Add(mx)
	}

	if cfg.EmailActive() {
		em, err := notifier.NewEmail(cfg.EmailSMTPURL, cfg.EmailFrom, cfg.EmailTo, cfg.EmailUsername, cfg.EmailPassword)
		if err != nil {
			return nil, fmt.Errorf("failed to create email notifier: %w", err)
		}
		mgr.Add(em)
	}

	if mgr.Count() == 0 {
		return nil, fmt.Errorf("no notification channels configured")
	}

	return mgr, nil
}

// WatchConfig makes the daemon reload the quiet list from path when the file
// changes or on SIGHUP. Other settings still need a restart.
func (d *Daemon) WatchConfig(path string) {
	d.configPath = path
	d.cfgStamp = statFile(path)
}

func statFile(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{mod: info.ModTime(), size: info.Size()}
}

// reloadQuiet re-reads the quiet list. A broken file keeps the current list
// in force: a typo must never silently turn alerts back on or off.
func (d *Daemon) reloadQuiet(reason string) {
	d.reloadMu.Lock()
	defer d.reloadMu.Unlock()
	if d.configPath == "" {
		return
	}
	d.cfgStamp = statFile(d.configPath)
	cfg, err := config.Load(d.configPath)
	if err != nil {
		d.logger.Error("quiet list reload failed, keeping the current list", "reason", reason, "error", err)
		return
	}
	ql, err := quiet.Compile(cfg.QuietIPs, cfg.Location())
	if err != nil {
		d.logger.Error("quiet list reload failed, keeping the current list", "reason", reason, "error", err)
		return
	}
	d.quiet.Store(ql)
	d.logger.Info("quiet list reloaded", "reason", reason, "entries", ql.Len(), "active", ql.Active(time.Now()))
}

// watchConfig polls the config file and reloads the quiet list when its
// modification time or size changes (hand edits, `oxiwatch quiet`).
func (d *Daemon) watchConfig(ctx context.Context) {
	t := time.NewTicker(QuietPollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.reloadMu.Lock()
			changed := statFile(d.configPath) != d.cfgStamp
			d.reloadMu.Unlock()
			if changed {
				d.reloadQuiet("config file changed")
			}
		}
	}
}

func (d *Daemon) initGeoIP() error {
	if !d.geoUpdate.DatabaseExists() {
		d.logger.Info("GeoIP database not found, downloading...")
		if err := d.geoUpdate.Update(); err != nil {
			d.logger.Warn("failed to download GeoIP database", "error", err)
			return nil
		}
	}

	if d.geoUpdate.DatabaseExists() {
		resolver, err := geoip.NewResolver(d.cfg.GeoIPDatabasePath)
		if err != nil {
			return err
		}
		d.geoip = resolver
		d.logger.Info("GeoIP database loaded", "path", d.cfg.GeoIPDatabasePath)
	}

	return nil
}

func (d *Daemon) Run() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	if d.configPath != "" {
		go d.watchConfig(ctx)
	}
	if ql := d.quiet.Load(); ql.Len() > 0 {
		d.logger.Info("quiet list loaded", "entries", ql.Len(), "active", ql.Active(time.Now()))
	}

	if err := d.journal.Start(ctx); err != nil {
		return err
	}
	d.logger.Info("started monitoring SSH journal")

	if d.cfg.DailyReportEnabled {
		if err := d.scheduler.AddDailyTask("daily-report", d.cfg.DailyReportTime, d.cfg.DailyReportTimezone, d.sendDailyReport); err != nil {
			return err
		}
		d.logger.Info("scheduled daily report", "time", d.cfg.DailyReportTime, "timezone", d.cfg.DailyReportTimezone)
	}

	if err := d.scheduler.AddDailyTask("retention-cleanup", "03:00", "UTC", d.runCleanup); err != nil {
		return err
	}

	if d.cfg.GeoIPEnabled {
		if err := d.scheduler.AddMonthlyTask("geoip-update", "04:00", "UTC", d.checkGeoIPUpdate); err != nil {
			return err
		}
	}

	go d.scheduler.Start(ctx)

	if d.metrics != nil {
		if err := d.metrics.Start(ctx, d.cfg.MetricsListen); err != nil {
			d.logger.Warn("failed to start metrics endpoint", "addr", d.cfg.MetricsListen, "error", err)
		} else {
			d.metrics.MarkStart(time.Now())
			d.logger.Info("metrics endpoint listening", "addr", d.cfg.MetricsListen)
		}
	}

	d.logger.Info("daemon started", "notification_channels", d.notifier.Names())

	if err := d.notifier.SendStartupMessage(d.version); err != nil {
		d.logger.Warn("failed to send startup notification", "error", err)
	}

	for {
		select {
		case sig := <-sigCh:
			if sig == syscall.SIGHUP {
				d.reloadQuiet("SIGHUP")
				continue
			}
			d.logger.Info("received signal, shutting down", "signal", sig)
			cancel()
			return d.shutdown()

		case event := <-d.journal.Events():
			if event == nil {
				d.logger.Info("journal reader closed")
				return d.shutdown()
			}
			d.processEvent(event)
		}
	}
}

func (d *Daemon) processEvent(event *parser.SSHEvent) {
	var country, city string
	if d.geoip != nil {
		loc, err := d.geoip.Lookup(event.IP)
		if err != nil {
			d.logger.Warn("GeoIP lookup failed", "ip", event.IP, "error", err)
		} else if loc != nil {
			country = loc.Country
			city = loc.City
		}
	}

	var warning string
	if event.EventType == parser.EventSuccess {
		warning = d.checkLocationChange(event, country, city)
	}

	if d.metrics != nil {
		d.metrics.RecordAttempt(event.EventType == parser.EventSuccess, event.Method, country, event.InvalidUser)
	}

	var quietLabel string
	if event.EventType == parser.EventSuccess {
		if e, ok := d.quiet.Load().Match(event.IP, event.Username, time.Now()); ok {
			quietLabel = e.DisplayLabel()
		}
	}

	if err := d.storage.InsertEventQuiet(event, country, city, quietLabel); err != nil {
		d.logger.Error("failed to store event", "error", err)
		return
	}

	if event.EventType == parser.EventSuccess {
		d.logger.Info("successful SSH login",
			"user", event.Username,
			"ip", event.IP,
			"method", event.Method,
			"country", country,
			"city", city,
		)

		if quietLabel != "" {
			d.logger.Info("login alert suppressed by quiet list", "label", quietLabel, "user", event.Username, "ip", event.IP)
			if d.metrics != nil {
				d.metrics.RecordSuppressed()
			}
			return
		}

		if err := d.notifier.SendLoginAlert(event, country, city, warning); err != nil {
			d.logger.Error("failed to send login alert", "error", err)
		}
	} else {
		d.logger.Debug("failed SSH attempt",
			"user", event.Username,
			"ip", event.IP,
			"invalid_user", event.InvalidUser,
		)
	}
}

func (d *Daemon) checkLocationChange(event *parser.SSHEvent, country, city string) string {
	lastLogin, err := d.storage.GetLastLoginForUser(event.Username)
	if err != nil {
		return ""
	}

	if lastLogin.IP == event.IP {
		return ""
	}

	lastLocation := formatLocation(lastLogin.Country, lastLogin.City)
	currentLocation := formatLocation(country, city)

	if lastLocation == currentLocation {
		return ""
	}

	if lastLocation == "" {
		lastLocation = lastLogin.IP
	}

	return fmt.Sprintf("New location! Previous: %s (%s)", lastLocation, lastLogin.IP)
}

func formatLocation(country, city string) string {
	if city != "" && country != "" {
		return fmt.Sprintf("%s, %s", city, country)
	}
	if country != "" {
		return country
	}
	return city
}

func (d *Daemon) sendDailyReport(ctx context.Context) error {
	yesterday := time.Now().AddDate(0, 0, -1)
	reportText, err := d.report.GenerateDailyReport(yesterday)
	if err != nil {
		return err
	}
	return d.notifier.SendDailyReport(reportText)
}

func (d *Daemon) runCleanup(ctx context.Context) error {
	deleted, err := d.storage.Cleanup(d.cfg.RetentionDays)
	if err != nil {
		return err
	}
	if deleted > 0 {
		d.logger.Info("retention cleanup completed", "deleted", deleted)
	}
	return nil
}

func (d *Daemon) checkGeoIPUpdate(ctx context.Context) error {
	needsUpdate, err := d.geoUpdate.NeedsUpdate()
	if err != nil {
		d.logger.Warn("failed to check for GeoIP update", "error", err)
		return nil
	}

	if needsUpdate {
		if err := d.geoUpdate.Update(); err != nil {
			return err
		}

		if d.geoip != nil {
			d.geoip.Close()
		}
		resolver, err := geoip.NewResolver(d.cfg.GeoIPDatabasePath)
		if err != nil {
			return err
		}
		d.geoip = resolver
	}
	return nil
}

func (d *Daemon) shutdown() error {
	d.logger.Info("shutting down")

	if err := d.notifier.SendShutdownMessage(); err != nil {
		d.logger.Warn("failed to send shutdown notification", "error", err)
	}

	if d.journal != nil {
		d.journal.Stop()
	}

	if d.geoip != nil {
		d.geoip.Close()
	}

	if d.storage != nil {
		d.storage.Close()
	}

	return nil
}
