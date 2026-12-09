package notifier

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain keeps the whole package offline: NewManager would otherwise ask
// the real ipify endpoints for the server's public IPs.
func TestMain(m *testing.M) {
	PublicIPEndpoints = nil
	os.Exit(m.Run())
}

// fakeSMTP is a minimal SMTP server on 127.0.0.1 that speaks just enough of
// the protocol for net/smtp.SendMail and records the envelope and message.
type fakeSMTP struct {
	ln       net.Listener
	authResp string // reply to AUTH; "" = do not advertise AUTH
	rcptResp string // reply to RCPT TO; "" = 250

	mu   sync.Mutex
	from string
	rcpt []string
	data string
	auth string
	wg   sync.WaitGroup
}

func newFakeSMTP(t *testing.T, authResp, rcptResp string) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln, authResp: authResp, rcptResp: rcptResp}
	s.wg.Add(1)
	go s.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeSMTP) url() string { return "smtp://" + s.ln.Addr().String() }

func (s *fakeSMTP) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.handle(conn)
	}
}

func (s *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	reply := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }

	reply("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			if s.authResp != "" {
				reply("250-fake")
				reply("250 AUTH PLAIN")
			} else {
				reply("250 fake")
			}
		case strings.HasPrefix(cmd, "AUTH"):
			s.mu.Lock()
			s.auth = line
			s.mu.Unlock()
			reply(s.authResp)
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			s.mu.Lock()
			s.from = line[len("MAIL FROM:"):]
			s.mu.Unlock()
			reply("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			s.mu.Lock()
			s.rcpt = append(s.rcpt, line[len("RCPT TO:"):])
			s.mu.Unlock()
			if s.rcptResp != "" {
				reply(s.rcptResp)
			} else {
				reply("250 ok")
			}
		case cmd == "DATA":
			reply("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			reply("250 queued")
		case cmd == "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

func TestEmailSendSuccessWithAuth(t *testing.T) {
	srv := newFakeSMTP(t, "235 accepted", "")
	e, err := NewEmail(srv.url(), "alerts@example.org", []string{"a@example.org", "b@example.org"}, "alerts", "hunter2")
	if err != nil {
		t.Fatal(err)
	}

	msg := message("SSH Login Alert", "🔐 <b>SSH Login Alert</b>\n👤 User: bob")
	if err := e.Send(msg); err != nil {
		t.Fatalf("Send() error: %v", err)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !strings.HasPrefix(srv.auth, "AUTH PLAIN") {
		t.Errorf("auth = %q, want AUTH PLAIN", srv.auth)
	}
	if srv.from != "<alerts@example.org>" {
		t.Errorf("MAIL FROM = %q", srv.from)
	}
	if len(srv.rcpt) != 2 || srv.rcpt[0] != "<a@example.org>" || srv.rcpt[1] != "<b@example.org>" {
		t.Errorf("RCPT TO = %v", srv.rcpt)
	}
	for _, want := range []string{
		"From: alerts@example.org\r\n",
		"To: a@example.org, b@example.org\r\n",
		"Subject: SSH Login Alert\r\n",
		"Content-Type: text/html; charset=UTF-8\r\n",
		"<html><body>",
		"<b>SSH Login Alert</b><br>\r\n", // net/smtp's DATA writer turns \n into CRLF
		"User: bob",
		"</body></html>",
	} {
		if !strings.Contains(srv.data, want) {
			t.Errorf("message lacks %q:\n%s", want, srv.data)
		}
	}
}

func TestEmailSendDefaultSubjectWithoutAuth(t *testing.T) {
	srv := newFakeSMTP(t, "", "")
	e, err := NewEmail(srv.url(), "from@example.org", []string{"to@example.org"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Send(Message{HTML: "hello"}); err != nil {
		t.Fatalf("Send() error: %v", err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.auth != "" {
		t.Errorf("AUTH sent without credentials: %q", srv.auth)
	}
	if !strings.Contains(srv.data, "Subject: OxiWatch Notification\r\n") {
		t.Errorf("default subject missing:\n%s", srv.data)
	}
}

func TestEmailSendErrors(t *testing.T) {
	t.Run("auth rejected", func(t *testing.T) {
		srv := newFakeSMTP(t, "535 bad credentials", "")
		e, _ := NewEmail(srv.url(), "f@example.org", []string{"t@example.org"}, "u", "wrong")
		err := e.Send(Message{Subject: "s", HTML: "b"})
		if err == nil || !strings.Contains(err.Error(), "bad credentials") {
			t.Fatalf("Send() error = %v, want auth failure", err)
		}
	})

	t.Run("recipient rejected", func(t *testing.T) {
		srv := newFakeSMTP(t, "", "550 no such user")
		e, _ := NewEmail(srv.url(), "f@example.org", []string{"t@example.org"}, "", "")
		err := e.Send(Message{Subject: "s", HTML: "b"})
		if err == nil || !strings.Contains(err.Error(), "no such user") {
			t.Fatalf("Send() error = %v, want recipient failure", err)
		}
	})

	t.Run("dial error", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		_ = ln.Close() // nothing listens there any more
		e, _ := NewEmail("smtp://"+addr, "f@example.org", []string{"t@example.org"}, "u", "p")
		if err := e.Send(Message{Subject: "s", HTML: "b"}); err == nil {
			t.Fatal("Send() to a closed port returned nil error")
		}
	})
}

func TestGetPublicIP(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(" 203.0.113.7\n"))
	}))
	defer ok.Close()
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer fail.Close()
	short := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Promise more bytes than sent, so reading the body fails.
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("1.2"))
	}))
	defer short.Close()
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close()

	tests := []struct {
		name, url, want string
	}{
		{"trims body", ok.URL, "203.0.113.7"},
		{"non-200 yields empty", fail.URL, ""},
		{"truncated body yields empty", short.URL, ""},
		{"unreachable yields empty", downURL, ""},
		{"bad url yields empty", "http://\x7f", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := getPublicIP(tt.url); got != tt.want {
				t.Errorf("getPublicIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildServerInfoAndNewManager(t *testing.T) {
	v4 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("203.0.113.7"))
	}))
	defer v4.Close()
	v6 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("2001:db8::7"))
	}))
	defer v6.Close()
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer dead.Close()

	tests := []struct {
		name      string
		endpoints []string
		want      string
	}{
		{"both addresses", []string{v4.URL, v6.URL}, "srv (203.0.113.7, 2001:db8::7)"},
		{"ipv4 only", []string{v4.URL, dead.URL}, "srv (203.0.113.7)"},
		{"ipv6 only", []string{dead.URL, v6.URL}, "srv (2001:db8::7)"},
		{"none answers", []string{dead.URL, dead.URL}, "srv"},
		{"no endpoints", nil, "srv"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			saved := PublicIPEndpoints
			PublicIPEndpoints = tt.endpoints
			defer func() { PublicIPEndpoints = saved }()

			if got := buildServerInfo("srv"); got != tt.want {
				t.Errorf("buildServerInfo() = %q, want %q", got, tt.want)
			}
			m := NewManager("srv", nil, nil)
			if m.serverInfo != tt.want {
				t.Errorf("NewManager().serverInfo = %q, want %q", m.serverInfo, tt.want)
			}
			if m.loc != time.UTC {
				t.Errorf("NewManager(nil loc).loc = %v, want UTC", m.loc)
			}
		})
	}

	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Skip("no tzdata")
	}
	if m := NewManager("srv", warsaw, nil); m.loc != warsaw {
		t.Errorf("NewManager kept loc %v, want Europe/Warsaw", m.loc)
	}
}

func TestTelegramRedact(t *testing.T) {
	tg := &Telegram{token: "123:SECRET"}

	plain := errors.New("connection refused")
	if got := tg.redact(plain); got != plain {
		t.Errorf("redact() changed an error without the token: %v", got)
	}

	leaky := errors.New(`Post "https://api.telegram.org/bot123:SECRET/sendMessage": timeout`)
	got := tg.redact(leaky).Error()
	if strings.Contains(got, "SECRET") {
		t.Errorf("token leaked: %q", got)
	}
	if !strings.HasPrefix(got, "telegram: ") || !strings.Contains(got, "bot<redacted>/sendMessage") {
		t.Errorf("redact() = %q", got)
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		name string
		s    string
		n    int
		want string
	}{
		{"empty", "", 5, ""},
		{"shorter", "abc", 5, "abc"},
		{"exact length", "abcde", 5, "abcde"},
		{"longer", "abcdef", 5, "abcde..."},
		{"zero limit", "abc", 0, "..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clip(tt.s, tt.n); got != tt.want {
				t.Errorf("clip(%q, %d) = %q, want %q", tt.s, tt.n, got, tt.want)
			}
		})
	}
}
