package geoip

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/oxisoft/oxiwatch/internal/geoip/geoiptest"
)

// buildTestMMDB returns a valid mmdb where every IPv4 address resolves to
// country/city given.
func buildTestMMDB(country, city string) []byte {
	return geoiptest.BuildMMDB(country, city)
}

func writeTestMMDB(t *testing.T, country, city string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.mmdb")
	if err := os.WriteFile(p, buildTestMMDB(country, city), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// redirectTransport sends every request to the test server, keeping the path,
// so the hard-coded download.db-ip.com URLs hit the fake.
type redirectTransport struct{ target *url.URL }

func (rt redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = rt.target.Scheme
	r2.URL.Host = rt.target.Host
	r2.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(r2)
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func fakeDBIP(t *testing.T, u *Updater, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	u.client = &http.Client{Transport: redirectTransport{target}}
}
