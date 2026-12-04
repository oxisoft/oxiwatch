package parser

import (
	"testing"
	"time"
)

func TestParseSuccessPassword(t *testing.T) {
	line := "Jan 20 14:32:15 host sshd[12345]: Accepted password for alice from 192.168.1.100 port 54321 ssh2"
	event := ParseLine(line, 2026)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventSuccess {
		t.Errorf("expected EventSuccess, got %s", event.EventType)
	}
	if event.Username != "alice" {
		t.Errorf("expected username alice, got %s", event.Username)
	}
	if event.IP != "192.168.1.100" {
		t.Errorf("expected IP 192.168.1.100, got %s", event.IP)
	}
	if event.Port != 54321 {
		t.Errorf("expected port 54321, got %d", event.Port)
	}
	if event.Method != "password" {
		t.Errorf("expected method password, got %s", event.Method)
	}
	if event.InvalidUser {
		t.Error("expected InvalidUser false")
	}

	expected := time.Date(2026, time.January, 20, 14, 32, 15, 0, time.Local)
	if !event.Timestamp.Equal(expected) {
		t.Errorf("expected timestamp %v, got %v", expected, event.Timestamp)
	}
}

func TestParseSuccessPublickey(t *testing.T) {
	line := "Jan 20 14:32:15 host sshd[12345]: Accepted publickey for bob from 10.0.0.50 port 22222 ssh2"
	event := ParseLine(line, 2026)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventSuccess {
		t.Errorf("expected EventSuccess, got %s", event.EventType)
	}
	if event.Username != "bob" {
		t.Errorf("expected username bob, got %s", event.Username)
	}
	if event.IP != "10.0.0.50" {
		t.Errorf("expected IP 10.0.0.50, got %s", event.IP)
	}
	if event.Method != "publickey" {
		t.Errorf("expected method publickey, got %s", event.Method)
	}
}

func TestParseFailedPassword(t *testing.T) {
	line := "Jan 20 14:33:00 host sshd[12346]: Failed password for root from 116.31.116.24 port 29160 ssh2"
	event := ParseLine(line, 2026)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventFailure {
		t.Errorf("expected EventFailure, got %s", event.EventType)
	}
	if event.Username != "root" {
		t.Errorf("expected username root, got %s", event.Username)
	}
	if event.IP != "116.31.116.24" {
		t.Errorf("expected IP 116.31.116.24, got %s", event.IP)
	}
	if event.Port != 29160 {
		t.Errorf("expected port 29160, got %d", event.Port)
	}
	if event.InvalidUser {
		t.Error("expected InvalidUser false")
	}
}

func TestParseFailedInvalidUser(t *testing.T) {
	line := "Jan 20 14:33:05 host sshd[12347]: Failed password for invalid user admin from 142.0.45.14 port 52772 ssh2"
	event := ParseLine(line, 2026)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventFailure {
		t.Errorf("expected EventFailure, got %s", event.EventType)
	}
	if event.Username != "admin" {
		t.Errorf("expected username admin, got %s", event.Username)
	}
	if event.IP != "142.0.45.14" {
		t.Errorf("expected IP 142.0.45.14, got %s", event.IP)
	}
	if !event.InvalidUser {
		t.Error("expected InvalidUser true")
	}
}

func TestParseNonSSHLine(t *testing.T) {
	lines := []string{
		"Jan 20 14:30:00 host systemd[1]: Started Session 1 of user root.",
		"Jan 20 14:30:00 host sshd[12345]: pam_unix(sshd:session): session opened",
		"random garbage",
		"",
	}

	for _, line := range lines {
		event := ParseLine(line, 2026)
		if event != nil {
			t.Errorf("expected nil for line %q, got %+v", line, event)
		}
	}
}

func TestParseSingleDigitDay(t *testing.T) {
	line := "Jan  5 09:12:00 host sshd[12345]: Accepted password for alice from 192.168.1.100 port 54321 ssh2"
	event := ParseLine(line, 2026)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	expected := time.Date(2026, time.January, 5, 9, 12, 0, 0, time.Local)
	if !event.Timestamp.Equal(expected) {
		t.Errorf("expected timestamp %v, got %v", expected, event.Timestamp)
	}
}

func TestParseMessageSuccess(t *testing.T) {
	ts := time.Date(2026, time.January, 20, 14, 32, 15, 0, time.UTC)
	message := "Accepted publickey for oxi from 10.6.0.2 port 49296 ssh2: ED25519 SHA256:xxx"
	event := ParseMessage(message, ts)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventSuccess {
		t.Errorf("expected EventSuccess, got %s", event.EventType)
	}
	if event.Username != "oxi" {
		t.Errorf("expected username oxi, got %s", event.Username)
	}
	if event.IP != "10.6.0.2" {
		t.Errorf("expected IP 10.6.0.2, got %s", event.IP)
	}
	if event.Port != 49296 {
		t.Errorf("expected port 49296, got %d", event.Port)
	}
	if event.Method != "publickey" {
		t.Errorf("expected method publickey, got %s", event.Method)
	}
	if !event.Timestamp.Equal(ts) {
		t.Errorf("expected timestamp %v, got %v", ts, event.Timestamp)
	}
}

func TestParseMessagePasswordSuccess(t *testing.T) {
	ts := time.Date(2026, time.January, 20, 14, 32, 15, 0, time.UTC)
	message := "Accepted password for alice from 192.168.1.100 port 54321 ssh2"
	event := ParseMessage(message, ts)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventSuccess {
		t.Errorf("expected EventSuccess, got %s", event.EventType)
	}
	if event.Username != "alice" {
		t.Errorf("expected username alice, got %s", event.Username)
	}
	if event.Method != "password" {
		t.Errorf("expected method password, got %s", event.Method)
	}
}

func TestParseMessageFailure(t *testing.T) {
	ts := time.Date(2026, time.January, 20, 14, 33, 0, 0, time.UTC)
	message := "Failed password for root from 116.31.116.24 port 29160 ssh2"
	event := ParseMessage(message, ts)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventFailure {
		t.Errorf("expected EventFailure, got %s", event.EventType)
	}
	if event.Username != "root" {
		t.Errorf("expected username root, got %s", event.Username)
	}
	if event.IP != "116.31.116.24" {
		t.Errorf("expected IP 116.31.116.24, got %s", event.IP)
	}
	if event.InvalidUser {
		t.Error("expected InvalidUser false")
	}
}

func TestParseMessageFailureInvalidUser(t *testing.T) {
	ts := time.Date(2026, time.January, 20, 14, 33, 5, 0, time.UTC)
	message := "Failed password for invalid user admin from 142.0.45.14 port 52772 ssh2"
	event := ParseMessage(message, ts)

	if event == nil {
		t.Fatal("expected event, got nil")
	}
	if event.EventType != EventFailure {
		t.Errorf("expected EventFailure, got %s", event.EventType)
	}
	if event.Username != "admin" {
		t.Errorf("expected username admin, got %s", event.Username)
	}
	if !event.InvalidUser {
		t.Error("expected InvalidUser true")
	}
}

func TestParseMessageNonSSH(t *testing.T) {
	ts := time.Now()
	messages := []string{
		"pam_unix(sshd:session): session opened",
		"Connection closed by 10.0.0.1 port 22",
		"random garbage",
		"",
	}

	for _, msg := range messages {
		event := ParseMessage(msg, ts)
		if event != nil {
			t.Errorf("expected nil for message %q, got %+v", msg, event)
		}
	}
}

// A client chooses the user name in "Invalid user" and "Failed ... invalid
// user" lines and sshd logs it verbatim, spaces included. A name that embeds
// "from <ip> port <n>" must not move the event to that forged address.
func TestUsernameInjectionKeepsRealAddress(t *testing.T) {
	ts := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name, in, user string
		line           bool
	}{
		{"invalid user msg", "Invalid user x from 6.6.6.6 port 1 from 1.2.3.4 port 22", "x from 6.6.6.6 port 1", false},
		{"failed msg", "Failed password for invalid user x from 6.6.6.6 port 1 from 1.2.3.4 port 22 ssh2", "x from 6.6.6.6 port 1", false},
		{"failed line", "Jan 20 14:33:05 host sshd[1]: Failed password for invalid user x from 6.6.6.6 port 1 from 1.2.3.4 port 22 ssh2", "x from 6.6.6.6 port 1", true},
		{"spaced name", "Invalid user john smith from 1.2.3.4 port 22", "john smith", false},
	}
	for _, c := range cases {
		var e *SSHEvent
		if c.line {
			e = ParseLine(c.in, 2026)
		} else {
			e = ParseMessage(c.in, ts)
		}
		if e == nil {
			t.Fatalf("%s: no event", c.name)
		}
		if e.IP != "1.2.3.4" || e.Port != 22 || e.Username != c.user || !e.InvalidUser {
			t.Errorf("%s: got ip=%q port=%d user=%q invalid=%v", c.name, e.IP, e.Port, e.Username, e.InvalidUser)
		}
	}
}

func TestNonAddressAndBadPort(t *testing.T) {
	ts := time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC)
	if e := ParseMessage("Invalid user 0 from 0 port 0", ts); e != nil {
		t.Errorf("non-IP address accepted: %+v", e)
	}
	if e := ParseLine("Jan 1 00:00:00 h sshd[0]: Failed password for root from host.example port 22", 2026); e != nil {
		t.Errorf("hostname accepted as IP: %+v", e)
	}
	e := ParseMessage("Failed password for root from 1.2.3.4 port 99999999999999999999 ssh2", ts)
	if e == nil || e.Port != 0 {
		t.Errorf("out-of-range port: want event with port 0, got %+v", e)
	}
}
