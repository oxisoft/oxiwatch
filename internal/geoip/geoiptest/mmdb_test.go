package geoiptest

import (
	"net/netip"
	"testing"

	"github.com/oschwald/maxminddb-golang/v2"
)

func TestBuildMMDBIsReadable(t *testing.T) {
	db, err := maxminddb.OpenBytes(BuildMMDB("Poland", "Bialystok"))
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	defer db.Close()

	var rec struct {
		Country struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"country"`
		City struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"city"`
	}
	if err := db.Lookup(netip.MustParseAddr("83.6.42.41")).Decode(&rec); err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if rec.Country.Names["en"] != "Poland" || rec.City.Names["en"] != "Bialystok" {
		t.Errorf("record = %+v", rec)
	}
	if db.Metadata.DatabaseType != "OxiWatch-Test" {
		t.Errorf("DatabaseType = %q", db.Metadata.DatabaseType)
	}
}

// TestBuildMMDBPassesVerify keeps the hand-built test database valid under
// maxminddb-golang's full metadata and search tree checks (v2.10.0 made
// Open/OpenBytes reject bad or missing metadata).
func TestBuildMMDBPassesVerify(t *testing.T) {
	db, err := maxminddb.OpenBytes(BuildMMDB("Poland", "Bialystok"))
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	defer db.Close()
	if err := db.Verify(); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}
