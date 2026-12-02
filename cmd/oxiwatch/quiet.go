package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/oxisoft/oxiwatch/internal/config"
	"github.com/oxisoft/oxiwatch/internal/quiet"
	"github.com/oxisoft/oxiwatch/internal/storage"
)

const quietUsage = `Usage: oxiwatch quiet <list|add|remove|prune|check>

  quiet list
  quiet add <ip|cidr> [--user U] [--label L] [--expires 30d|2w|2026-12-31]
  quiet remove <n|ip|label>
  quiet prune
  quiet check <ip> [--user U]

Logins from a quiet address send no instant alert but are still stored and
counted in reports. The list is the "quiet_ips" key of the config file; the
running daemon picks up changes within seconds, no restart needed.`

// notifyDaemon asks a running systemd service to reload now. A variable so
// tests can replace it; the daemon also polls the file, so failure here only
// means a few seconds of delay.
var notifyDaemon = notifySystemd

func (c *cli) runQuiet(args []string) error {
	if len(args) < 1 {
		return failRaw("%s\n", quietUsage)
	}
	rest := args[1:]
	switch args[0] {
	case "list", "ls":
		return c.quietList()
	case "add":
		return c.quietAdd(rest)
	case "remove", "rm", "delete":
		return c.quietRemove(rest)
	case "prune":
		return c.quietPrune()
	case "check":
		return c.quietCheck(rest)
	case "help", "-h", "--help":
		fmt.Fprintln(c.stdout, quietUsage)
		return nil
	default:
		return failRaw("Unknown quiet command: %s\n\n%s\n", args[0], quietUsage)
	}
}

// parseInterspersed lets flags appear before or after positional arguments
// ("quiet add 1.2.3.4 --user alex" and "quiet add --user alex 1.2.3.4").
func parseInterspersed(fset *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := parseFlags(fset, args); err != nil {
			return nil, err
		}
		args = fset.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func (c *cli) loadQuietCfg() (*config.Config, []quiet.Entry, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return nil, nil, err
	}
	entries, err := config.LoadQuietIPs(c.configPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fail("config file %s not found; the quiet list lives in the config file", c.configPath)
		}
		return nil, nil, fail("%v", err)
	}
	return cfg, entries, nil
}

func (c *cli) saveQuiet(entries []quiet.Entry) error {
	if err := config.SaveQuietIPs(c.configPath, entries); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fail("cannot write %s: permission denied (run with sudo)", c.configPath)
		}
		return fail("%v", err)
	}
	notifyDaemon(c.stdout)
	return nil
}

func notifySystemd(w io.Writer) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return
	}
	if exec.Command("systemctl", "is-active", "--quiet", "oxiwatch").Run() != nil {
		return
	}
	if exec.Command("systemctl", "kill", "--kill-whom=main", "--signal=HUP", "oxiwatch").Run() == nil {
		fmt.Fprintln(w, "Running daemon reloaded the quiet list.")
		return
	}
	fmt.Fprintln(w, "The running daemon picks up the change within 5 seconds.")
}

func (c *cli) quietList() error {
	cfg, entries, err := c.loadQuietCfg()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(c.stdout, "The quiet list is empty. Add an entry with: oxiwatch quiet add <ip|cidr> --user <name> --label <text>")
		return nil
	}
	loc := cfg.Location()

	var lastMatch map[string]time.Time
	if store, err := storage.New(cfg.DatabasePath); err == nil {
		lastMatch, _ = store.GetQuietLastMatches()
		store.Close()
	}

	now := time.Now()
	w := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "#\tIP / RANGE\tUSER\tLABEL\tEXPIRES\tLAST MATCH")
	for i, e := range entries {
		user := e.User
		if user == "" {
			user = "(any)"
		}
		exp := e.Expires
		if exp == "" {
			exp = "never"
		} else if quiet.Expired(e, now, loc) {
			exp += " (expired)"
		}
		last := "-"
		if t, ok := lastMatch[e.DisplayLabel()]; ok {
			last = t.In(loc).Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", i+1, e.IP, user, e.Label, exp, last)
	}
	w.Flush()
	if _, err := quiet.Compile(entries, loc); err != nil {
		fmt.Fprintf(c.stderr, "\nWarning: the list is invalid, the daemon keeps its previous copy: %v\n", err)
	}
	return nil
}

func (c *cli) quietAdd(args []string) error {
	fset := c.newFlagSet("quiet add")
	user := fset.String("user", "", "only this user is quiet from the address (recommended)")
	label := fset.String("label", "", "name shown in reports, e.g. \"Alex home\"")
	expires := fset.String("expires", "", "expiry: date 2026-12-31 or 30d / 2w from today")
	pos, err := parseInterspersed(fset, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fail("usage: oxiwatch quiet add <ip|cidr> [--user U] [--label L] [--expires 30d|2026-12-31]")
	}

	cfg, entries, err := c.loadQuietCfg()
	if err != nil {
		return err
	}
	ip, err := quiet.Canonical(pos[0])
	if err != nil {
		return fail("%v", err)
	}
	if ip != strings.TrimSpace(pos[0]) {
		fmt.Fprintf(c.stdout, "Normalised %s to %s\n", pos[0], ip)
	}
	exp, err := quiet.ParseExpiry(*expires, time.Now(), cfg.Location())
	if err != nil {
		return fail("%v", err)
	}
	e := quiet.Entry{IP: ip, User: strings.TrimSpace(*user), Label: strings.TrimSpace(*label), Expires: exp}

	for _, x := range entries {
		if xc, err := quiet.Canonical(x.IP); err == nil && xc == ip && x.User == e.User {
			return fail("%s (user %s) is already on the quiet list as %q; remove it first to change it", ip, orAny(e.User), x.DisplayLabel())
		}
	}
	entries = append(entries, e)
	if err := c.saveQuiet(entries); err != nil {
		return err
	}

	fmt.Fprintf(c.stdout, "Added: %s, user %s, label %q, expires %s\n", e.IP, orAny(e.User), e.DisplayLabel(), orNever(e.Expires))
	if e.User == "" {
		fmt.Fprintln(c.stdout, "Note: no --user given, so logins by ANY user (root included) from this address send no alert.")
	}
	return nil
}

func (c *cli) quietRemove(args []string) error {
	if len(args) != 1 {
		return fail("usage: oxiwatch quiet remove <n|ip|label>  (n is the number shown by 'oxiwatch quiet list')")
	}
	_, entries, err := c.loadQuietCfg()
	if err != nil {
		return err
	}
	target := strings.TrimSpace(args[0])

	var keep, removed []quiet.Entry
	if n, err := strconv.Atoi(target); err == nil {
		if n < 1 || n > len(entries) {
			return fail("no entry number %d (the list has %d)", n, len(entries))
		}
		removed = []quiet.Entry{entries[n-1]}
		keep = append(append(keep, entries[:n-1]...), entries[n:]...)
	} else {
		canon, _ := quiet.Canonical(target)
		for _, e := range entries {
			ec, _ := quiet.Canonical(e.IP)
			if (canon != "" && ec == canon) || e.Label == target || e.DisplayLabel() == target {
				removed = append(removed, e)
			} else {
				keep = append(keep, e)
			}
		}
	}
	if len(removed) == 0 {
		return fail("no quiet list entry matches %q", target)
	}
	if err := c.saveQuiet(keep); err != nil {
		return err
	}
	for _, e := range removed {
		fmt.Fprintf(c.stdout, "Removed: %s, user %s, label %q\n", e.IP, orAny(e.User), e.DisplayLabel())
	}
	return nil
}

func (c *cli) quietPrune() error {
	cfg, entries, err := c.loadQuietCfg()
	if err != nil {
		return err
	}
	now := time.Now()
	var keep, removed []quiet.Entry
	for _, e := range entries {
		if quiet.Expired(e, now, cfg.Location()) {
			removed = append(removed, e)
		} else {
			keep = append(keep, e)
		}
	}
	if len(removed) == 0 {
		fmt.Fprintln(c.stdout, "No expired entries.")
		return nil
	}
	if err := c.saveQuiet(keep); err != nil {
		return err
	}
	for _, e := range removed {
		fmt.Fprintf(c.stdout, "Removed expired: %s, user %s, label %q (expired %s)\n", e.IP, orAny(e.User), e.DisplayLabel(), e.Expires)
	}
	return nil
}

func (c *cli) quietCheck(args []string) error {
	fset := c.newFlagSet("quiet check")
	user := fset.String("user", "", "username of the login")
	pos, err := parseInterspersed(fset, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fail("usage: oxiwatch quiet check <ip> [--user U]")
	}
	cfg, entries, err := c.loadQuietCfg()
	if err != nil {
		return err
	}
	ql, err := quiet.Compile(entries, cfg.Location())
	if err != nil {
		return fail("quiet list is invalid: %v", err)
	}
	if e, ok := ql.Match(pos[0], *user, time.Now()); ok {
		fmt.Fprintf(c.stdout, "Quiet: matches %q (%s, user %s). No alert; still counted in reports.\n", e.DisplayLabel(), e.IP, orAny(e.User))
		return nil
	}
	fmt.Fprintln(c.stdout, "Not quiet: this login would send an alert.")
	return nil
}

func orAny(u string) string {
	if u == "" {
		return "(any)"
	}
	return u
}

func orNever(s string) string {
	if s == "" {
		return "never"
	}
	return s
}
