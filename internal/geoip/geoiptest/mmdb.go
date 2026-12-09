// Package geoiptest builds tiny but valid MaxMind DB files for tests, so the
// resolver, the updater and the daemon's GeoIP paths are tested without
// shipping a 60 MB database or touching the network.
package geoiptest

import (
	"bytes"
	"sort"
)

func mmdbUint(typ byte, v uint64) []byte {
	var b []byte
	for v > 0 {
		b = append([]byte{byte(v)}, b...)
		v >>= 8
	}
	return append(mmdbCtrl(typ, len(b)), b...)
}

func mmdbCtrl(typ byte, size int) []byte {
	if size >= 29 {
		panic("mmdb test helper: size too large")
	}
	if typ <= 7 {
		return []byte{typ<<5 | byte(size)}
	}
	return []byte{byte(size), typ - 7}
}

func mmdbString(s string) []byte {
	return append(mmdbCtrl(2, len(s)), s...)
}

func mmdbMap(m map[string][]byte) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := mmdbCtrl(7, len(m))
	for _, k := range keys {
		out = append(out, mmdbString(k)...)
		out = append(out, m[k]...)
	}
	return out
}

func mmdbNames(en string) []byte {
	return mmdbMap(map[string][]byte{"names": mmdbMap(map[string][]byte{"en": mmdbString(en)})})
}

// BuildMMDB returns a valid mmdb (IPv4, one tree node) where every IPv4
// address resolves to the given country and city.
func BuildMMDB(country, city string) []byte {
	const nodeCount = 1
	var buf bytes.Buffer
	// One node, 24-bit records, both pointing to data offset 0.
	rec := uint32(nodeCount + 16)
	for range 2 {
		buf.Write([]byte{byte(rec >> 16), byte(rec >> 8), byte(rec)})
	}
	buf.Write(make([]byte, 16)) // data section separator
	buf.Write(mmdbMap(map[string][]byte{
		"country": mmdbNames(country),
		"city":    mmdbNames(city),
	}))
	buf.WriteString("\xab\xcd\xefMaxMind.com")
	buf.Write(mmdbMap(map[string][]byte{
		"binary_format_major_version": mmdbUint(5, 2),
		"binary_format_minor_version": mmdbUint(5, 0),
		"build_epoch":                 mmdbUint(9, 1700000000),
		"database_type":               mmdbString("OxiWatch-Test"),
		"description":                 mmdbMap(map[string][]byte{"en": mmdbString("test")}),
		"ip_version":                  mmdbUint(5, 4),
		"languages":                   append(mmdbCtrl(11, 1), mmdbString("en")...),
		"node_count":                  mmdbUint(6, nodeCount),
		"record_size":                 mmdbUint(5, 24),
	}))
	return buf.Bytes()
}
