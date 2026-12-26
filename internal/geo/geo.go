// Package geo knows the Geo databases, which list names and addresses by
// category for rules such as GEOSITE,cn and GEOIP,CN. Every profile uses the
// same ones. Mio keeps a copy of each, and devices download it from Mio.
package geo

import (
	"cmp"
	"net/netip"
	"path"
	"strings"
)

// Names are the databases there are, by the keys Clash has for them.
var Names = []string{"geoip", "geosite", "mmdb", "asn"}

// The databases Mihomo downloads by itself, through the jsDelivr CDN, which
// is easier to reach than GitHub releases.
var defaults = map[string]string{
	"geoip":   "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat",
	"geosite": "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat",
	"mmdb":    "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.metadb",
	"asn":     "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/GeoLite2-ASN.mmdb",
}

// Addresses are the places the databases come from, by name. The others come
// from where they do by default.
type Addresses map[string]string

func (a Addresses) URL(name string) string { return cmp.Or(a[name], defaults[name]) }

// SameCountries reports whether the mmdb file, which Mio cannot read, has the
// categories of geoip.dat. Files that come together do, and whoever picks a
// geoip.dat picks one that goes with the other file.
func (a Addresses) SameCountries() bool {
	ip := a.URL("geoip")
	return ip != defaults["geoip"] || path.Dir(a.URL("mmdb")) == path.Dir(ip)
}

// local are the addresses networks use for themselves, by the code GEOIP
// rules have for them. Mihomo knows lan without a database. private is what
// is set aside for special purposes, as the databases have it, and so rarely
// changes that nobody has to wait for one.
var local = map[string][]netip.Prefix{
	"lan": prefixes("0.0.0.0/32 10.0.0.0/8 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/4 " +
		"::/128 ::1/128 fc00::/7 fe80::/10 ff00::/8"),
	"private": prefixes("0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.0.0.0/24 " +
		"192.0.2.0/24 192.31.196.0/24 192.52.193.0/24 192.88.99.0/24 192.168.0.0/16 198.18.0.0/15 198.51.100.0/24 " +
		"203.0.113.0/24 224.0.0.0/3 ::/127 64:ff9b::/96 64:ff9b:1::/48 100::/64 2001::/23 2001:db8::/32 " +
		"2620:4f:8000::/48 3fff::/20 5f00::/16 fc00::/7 fe80::/10 ff00::/8"),
}

func prefixes(list string) []netip.Prefix {
	var out []netip.Prefix
	for s := range strings.FieldsSeq(list) {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// Local is a category of addresses that takes no database, nil for any other.
func Local(code string) []netip.Prefix { return local[strings.ToLower(code)] }

// Code reads what a rule has for a category: the category, and whether the
// rule is about everything else, as GEOIP,!cn is.
func Code(value string) (code string, outside bool) {
	code, outside = strings.CutPrefix(strings.ToLower(strings.TrimSpace(value)), "!")
	return strings.TrimSpace(code), outside
}

// Nearest is the category a name was probably meant to be, or "" when none
// is much like it.
func (c Categories) Nearest(code string) string {
	if rest := strings.TrimPrefix(code, "geosite:"); c[rest] != nil {
		return rest
	}
	best, least := "", len(code)/3+1
	for _, other := range c.Codes() {
		if d := distance(code, other); d < least {
			best, least = other, d
		}
	}
	return best
}

// distance counts the letters to add, drop or change to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := diagonal
			if a[i] != b[j] {
				change++
			}
			diagonal = row[j+1]
			row[j+1] = min(change, row[j]+1, diagonal+1)
		}
	}
	return row[len(b)]
}
