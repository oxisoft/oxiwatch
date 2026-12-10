package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

// manPagePath is the hand-written manual page shipped in the .deb and by
// install.sh (relative to this package directory, where go test runs).
const manPagePath = "../../packaging/oxiwatch.1"

// roffEscape matches the font escapes (\fB, \fI, \fR, \fP) and the
// continuation escape \c; plainManText strips them and turns \- into -.
var roffEscape = regexp.MustCompile(`\\f[BIRP]|\\c`)

// usageFlag matches a flag at the start of a word in the usage text
// ([-f|--foreground], [--user U]); hyphens inside words (send-test) are not flags.
var usageFlag = regexp.MustCompile(`(?:^|[\s\[|])(-{1,2}[a-z][a-z-]*)`)

func plainManText(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(manPagePath)
	if err != nil {
		t.Fatalf("read man page: %v", err)
	}
	s := roffEscape.ReplaceAllString(string(raw), "")
	s = strings.ReplaceAll(s, `\-`, "-")
	// Macro arguments are often quoted (.BR "stats report" ...).
	s = strings.ReplaceAll(s, `"`, "")
	return s
}

// usageEntries returns every command line of the usage text ("stats report",
// "quiet add", "help", ...) and every flag it names ("-d", "--user", ...).
func usageEntries(t *testing.T) (commands, flags []string) {
	t.Helper()
	var buf bytes.Buffer
	printUsage(&buf)
	text := buf.String()
	start := strings.Index(text, "Commands:\n")
	end := strings.Index(text, "\nEnvironment:")
	if start < 0 || end < 0 {
		t.Fatalf("usage text has no Commands/Environment sections:\n%s", text)
	}
	seenFlag := map[string]bool{}
	for _, line := range strings.Split(text[start+len("Commands:\n"):end], "\n") {
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue // continuation line of the previous command
		}
		fields := strings.Fields(line)
		cmd := []string{}
		for _, f := range fields {
			if f == "" || strings.ContainsAny(f[:1], "[<-") || f[0] < 'a' || f[0] > 'z' {
				break
			}
			cmd = append(cmd, f)
		}
		// The description starts after the syntax: two words of a command
		// at most (subcommand), the rest is prose.
		if len(cmd) > 2 {
			cmd = cmd[:2]
		}
		if len(cmd) == 2 && !isSubcommand(cmd[0]) {
			cmd = cmd[:1]
		}
		commands = append(commands, strings.Join(cmd, " "))
		for _, m := range usageFlag.FindAllStringSubmatch(line, -1) {
			f := m[1]
			if !seenFlag[f] {
				seenFlag[f] = true
				flags = append(flags, f)
			}
		}
	}
	return commands, flags
}

// isSubcommand reports whether name takes a subcommand word (stats today).
func isSubcommand(name string) bool {
	switch name {
	case "stats", "journal", "geoip", "quiet", "config":
		return true
	}
	return false
}

// TestManPageCoversUsage keeps packaging/oxiwatch.1 in sync with the usage
// text: every command and flag of `oxiwatch help` must appear in the page.
func TestManPageCoversUsage(t *testing.T) {
	page := plainManText(t)
	commands, flags := usageEntries(t)
	if len(commands) < 20 {
		t.Fatalf("parsed only %d commands from the usage text: %q", len(commands), commands)
	}
	for _, c := range commands {
		if !strings.Contains(page, c) {
			t.Errorf("man page is missing command %q (add it to %s)", c, manPagePath)
		}
	}
	for _, f := range flags {
		if !regexp.MustCompile(regexp.QuoteMeta(f) + `\b`).MatchString(page) {
			t.Errorf("man page is missing flag %q (add it to %s)", f, manPagePath)
		}
	}
	if !strings.Contains(page, "OXIWATCH_CONFIG") {
		t.Errorf("man page is missing the OXIWATCH_CONFIG environment variable")
	}
}

// TestUsageEntriesParse pins the parser on a known command set, so a broken
// parser cannot make TestManPageCoversUsage pass vacuously.
func TestUsageEntriesParse(t *testing.T) {
	commands, flags := usageEntries(t)
	want := []string{"daemon", "stats today", "stats report", "geoip lookup", "quiet add", "quiet check", "send-test", "upgrade", "version", "help"}
	for _, w := range want {
		found := false
		for _, c := range commands {
			if c == w {
				found = true
			}
		}
		if !found {
			t.Errorf("parsed commands %q lack %q", commands, w)
		}
	}
	for _, w := range []string{"-f", "--foreground", "-d", "-n", "--user", "--label", "--expires"} {
		found := false
		for _, f := range flags {
			if f == w {
				found = true
			}
		}
		if !found {
			t.Errorf("parsed flags %q lack %q", flags, w)
		}
	}
}
