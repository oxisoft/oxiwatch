package quiet

import "testing"

var fuzzPrefixSeeds = []string{
	"203.0.113.7",
	" 203.0.113.7 ",
	"203.0.113.7/32",
	"198.51.100.77/24",
	"::ffff:10.1.2.3",
	"::ffff:10.1.2.3/120",
	"::ffff:10.1.2.3/90",
	"2001:DB8::1",
	"2001:db8::1/48",
	"300.1.1.1",
	"10.0.0.0/40",
	"fe80::1%eth0",
	"not-an-ip",
	"",
}

func FuzzParsePrefix(f *testing.F) {
	for _, s := range fuzzPrefixSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParsePrefix(s)
		if err != nil {
			return
		}
		if !p.IsValid() {
			t.Fatalf("ParsePrefix(%q) = invalid prefix %v without an error", s, p)
		}
		if p.Addr().Is4In6() {
			t.Fatalf("ParsePrefix(%q) = %v: IPv4-mapped address not unmapped", s, p)
		}
		if p.Addr().Zone() != "" {
			t.Fatalf("ParsePrefix(%q) = %v: zone accepted", s, p)
		}
		// The prefix must contain its own address, so Match can use it.
		if !p.Contains(p.Addr()) {
			t.Fatalf("ParsePrefix(%q) = %v does not contain its address", s, p)
		}
	})
}

func FuzzCanonical(f *testing.F) {
	for _, s := range fuzzPrefixSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := Canonical(s)
		if err != nil {
			return
		}
		c2, err := Canonical(c)
		if err != nil {
			t.Fatalf("Canonical(%q) = %q, which does not parse again: %v", s, c, err)
		}
		if c2 != c {
			t.Fatalf("Canonical is not idempotent: %q -> %q -> %q", s, c, c2)
		}
		// The canonical form names the same network as the input.
		p1, _ := ParsePrefix(s)
		p2, _ := ParsePrefix(c)
		if p1.Masked() != p2.Masked() {
			t.Fatalf("Canonical(%q) = %q changes the network: %v vs %v", s, c, p1.Masked(), p2.Masked())
		}
	})
}
