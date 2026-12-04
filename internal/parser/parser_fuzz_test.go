package parser

import (
	"net/netip"
	"testing"
	"time"
)

// Seed lines taken from the unit tests: real sshd syslog and journal shapes.
var fuzzLineSeeds = []string{
	"Jan 20 14:32:15 host sshd[12345]: Accepted password for alice from 192.168.1.100 port 54321 ssh2",
	"Jan 20 14:32:15 host sshd[12345]: Accepted publickey for bob from 10.0.0.50 port 22222 ssh2",
	"Jan 20 14:33:00 host sshd[12346]: Failed password for root from 116.31.116.24 port 29160 ssh2",
	"Jan 20 14:33:05 host sshd[12347]: Failed password for invalid user admin from 142.0.45.14 port 52772 ssh2",
	"Jan  3 00:00:01 host sshd[7]: Failed publickey for invalid user admin from 142.0.45.14 port 52772 ssh2",
	"Mar 15 22:01:09 srv sshd[999]: Accepted publickey for carol from 2001:db8::1 port 49296 ssh2",
	"Apr 9 18:45:30 host sshd[55]: Failed password for invalid user test-user from fe80::abcd port 60123 ssh2",
	"Jan 20 14:30:00 host sshd[12345]: pam_unix(sshd:session): session opened",
	"Foo 20 14:32:15 host sshd[1]: Accepted password for alice from 192.168.0.1 port 22 ssh2",
	"Jan 20 14:32:15 host sshd[1]: Accepted password for alice from 192.168.0.1",
}

var fuzzMessageSeeds = []string{
	"Accepted password for alice from 192.168.1.100 port 54321 ssh2",
	"Accepted publickey for oxi from 10.6.0.2 port 49296 ssh2: ED25519 SHA256:xxx",
	"Accepted publickey for carol from 2001:db8::dead:beef port 22 ssh2",
	"Failed password for root from 116.31.116.24 port 29160 ssh2",
	"Failed password for invalid user admin from 142.0.45.14 port 52772 ssh2",
	"Failed publickey for invalid user a.b-c from fe80::1 port 12345 ssh2",
	"Invalid user mallory from 203.0.113.7 port 40000",
	"Invalid user oracle from 2001:db8::99 port 7",
	"Disconnected from authenticating user root 1.2.3.4 port 22 [preauth]",
	"Connection closed by authenticating user git 2001:db8::5 port 4242 [preauth]",
	"Invalid user x from 6.6.6.6 port 1 from 1.2.3.4 port 22",
}

// checkEvent holds the invariants every parsed event must satisfy, whatever
// the input: a real IP address, a non-empty user, a known type and method.
func checkEvent(t *testing.T, in string, e *SSHEvent) {
	t.Helper()
	if e == nil {
		return
	}
	if _, err := netip.ParseAddr(e.IP); err != nil {
		t.Fatalf("input %q: event IP %q is not an address: %v", in, e.IP, err)
	}
	if e.Username == "" {
		t.Fatalf("input %q: event has an empty username", in)
	}
	switch e.EventType {
	case EventSuccess, EventFailure:
	default:
		t.Fatalf("input %q: unknown event type %q", in, e.EventType)
	}
	switch e.Method {
	case "password", "publickey":
	case "":
		// Invalid-user and preauth-disconnect lines carry no method.
		if e.EventType != EventFailure {
			t.Fatalf("input %q: success event without a method", in)
		}
	default:
		t.Fatalf("input %q: unknown method %q", in, e.Method)
	}
	if e.Port < 0 || e.Port > 65535 {
		t.Fatalf("input %q: port %d out of range", in, e.Port)
	}
}

func FuzzParseLine(f *testing.F) {
	for _, s := range fuzzLineSeeds {
		f.Add(s, 2026)
	}
	f.Fuzz(func(t *testing.T, line string, year int) {
		checkEvent(t, line, ParseLine(line, year))
	})
}

func FuzzParseMessage(f *testing.F) {
	for _, s := range fuzzMessageSeeds {
		f.Add(s)
	}
	ts := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, msg string) {
		e := ParseMessage(msg, ts)
		checkEvent(t, msg, e)
		if e != nil && !e.Timestamp.Equal(ts) {
			t.Fatalf("input %q: timestamp changed to %v", msg, e.Timestamp)
		}
	})
}
