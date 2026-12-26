// Package geotest builds small Geo databases for tests, in the form of
// geosite.dat and geoip.dat.
package geotest

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

// MaxMind is what Mio looks for in a database in the format of MaxMind, which
// only devices read.
var MaxMind = []byte("\xab\xcd\xefMaxMind.com")

// message is a protobuf message being written.
type message []byte

func (m message) number(field protowire.Number, v uint64) message {
	return protowire.AppendVarint(protowire.AppendTag(m, field, protowire.VarintType), v)
}

func (m message) bytes(field protowire.Number, v []byte) message {
	return protowire.AppendBytes(protowire.AppendTag(m, field, protowire.BytesType), v)
}

// kinds are the numbers of the kinds of domains.
var kinds = map[string]uint64{"keyword": 0, "regexp": 1, "domain": 2, "full": 3}

// GeoSite builds a database of domains by category. Entries are written as
// in the lists the real one is made from: "domain:a.com" for the domain and
// its subdomains, "full:a.com", "keyword:a" and "regexp:^a", each with any
// attributes behind it, such as "@ads".
func GeoSite(categories map[string][]string) []byte {
	return database(categories, func(entry string) message {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			panic("geotest: empty entry")
		}
		kind, value, _ := strings.Cut(fields[0], ":")
		number, ok := kinds[kind]
		if !ok || value == "" {
			panic(fmt.Sprintf("geotest: no domain in %q", entry))
		}
		out := message(nil).number(1, number).bytes(2, []byte(value))
		for _, f := range fields[1:] {
			out = out.bytes(3, message(nil).bytes(1, []byte(strings.TrimPrefix(f, "@"))).number(2, 1))
		}
		return out
	})
}

// GeoIP builds a database of prefixes by category.
func GeoIP(categories map[string][]string) []byte {
	return database(categories, func(entry string) message {
		p := netip.MustParsePrefix(entry)
		return message(nil).bytes(1, p.Addr().AsSlice()).number(2, uint64(p.Bits()))
	})
}

// database lists categories, whose codes are in upper case in the real
// files.
func database(categories map[string][]string, write func(entry string) message) []byte {
	var out message
	for _, code := range slices.Sorted(maps.Keys(categories)) {
		category := message(nil).bytes(1, []byte(strings.ToUpper(code)))
		for _, entry := range categories[code] {
			category = category.bytes(2, write(entry))
		}
		out = out.bytes(1, category)
	}
	return out
}
