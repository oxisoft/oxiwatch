package report

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/oxisoft/oxiwatch/internal/parser"
)

// githubRedirect points the version checker's hard-coded GitHub API URL at a
// fake server (the checker uses the default transport).
type githubRedirect struct {
	target *url.URL
	next   http.RoundTripper
}

func (g githubRedirect) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = g.target.Scheme
	r2.URL.Host = g.target.Host
	r2.Host = g.target.Host
	return g.next.RoundTrip(r2)
}

func fakeLatest(t *testing.T, tag string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag})
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	old := http.DefaultTransport
	http.DefaultTransport = githubRedirect{target: u, next: old}
	t.Cleanup(func() { http.DefaultTransport = old })
}

func TestDailyReportVersionNotice(t *testing.T) {
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		current string
		tag     string
		status  int
		want    bool
	}{
		{"update available", "0.4.0", "v0.5.0", 0, true},
		{"up to date", "0.5.0", "v0.5.0", 0, false},
		{"check fails", "0.4.0", "", http.StatusInternalServerError, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeLatest(t, tt.tag, tt.status)
			gen := NewGenerator(newTestStore(t, nil), "srv", tt.current)
			out, err := gen.GenerateDailyReport(day)
			if err != nil {
				t.Fatal(err)
			}
			has := strings.Contains(out, "Update Available")
			if has != tt.want {
				t.Fatalf("update notice = %v, want %v:\n%s", has, tt.want, out)
			}
			if tt.want && !strings.Contains(out, "Current: 0.4.0 | Latest: 0.5.0") {
				t.Errorf("notice text:\n%s", out)
			}
		})
	}
}

// A closed database makes every query fail; each report must return the
// error rather than a half-filled report.
func TestReportsPropagateStorageErrors(t *testing.T) {
	store := newTestStore(t, []seedEvent{{
		ts: time.Now().Add(-time.Hour), eventType: parser.EventSuccess,
		username: "oxi", ip: "192.0.2.1", port: 22, method: "publickey",
	}})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	gen := NewGenerator(store, "srv", "")

	if out, err := gen.GenerateDailyReport(time.Now()); err == nil {
		t.Errorf("GenerateDailyReport on closed db: no error, output %q", out)
	}
	if out, err := gen.GenerateStats(1); err == nil {
		t.Errorf("GenerateStats on closed db: no error, output %q", out)
	}
	if out, err := gen.GenerateLoginsReport(1); err == nil {
		t.Errorf("GenerateLoginsReport on closed db: no error, output %q", out)
	}
}

func TestDailyReportEscapesHTML(t *testing.T) {
	day := time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
	store := newTestStore(t, []seedEvent{{
		ts: day.Add(3 * time.Hour), eventType: parser.EventFailure,
		username: "<script>", ip: "198.51.100.9", port: 22, method: "password",
		country: "A&B",
	}})
	out, err := NewGenerator(store, "box<1>", "").GenerateDailyReport(day)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Server: box&lt;1&gt;", "1. &lt;script&gt; - 1", "198.51.100.9 (A&amp;B) - 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<script>") {
		t.Errorf("raw HTML leaked:\n%s", out)
	}
}
