package profile

import (
	"bytes"
	"errors"
	"iter"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/imbytecat/mio/internal/rule"
)

// The Geo databases are V2Ray's: geosite.dat has domains and geoip.dat has
// address blocks, both by category. They are protobuf messages:
//
//	List      { repeated Category entry = 1; }
//	Category  { string code = 1; repeated Domain or Block entry = 2; }
//	Domain    { Kind kind = 1; string value = 2; repeated Attribute attribute = 3; }
//	Attribute { string name = 1; }
//	Block     { bytes ip = 1; uint32 prefix = 2; }
//
// There are hundreds of thousands of entries, and a profile uses a few
// categories. So the entries stay as they are in the file until someone asks
// for them.

// GeoSite is a geosite.dat file, the same Mihomo downloads from geox-url.
type GeoSite struct{ categories }

// GeoIP is a geoip.dat file.
type GeoIP struct{ categories }

// categories are the messages of the categories, by code in lower case.
type categories map[string][]byte

var errGeo = errors.New("broken Geo database")

func LoadGeoSite(file []byte) (*GeoSite, error) {
	list, err := readCategories("GeoSite", file, func(entry []byte) error { _, err := readDomain(entry); return err })
	return &GeoSite{list}, err
}

func LoadGeoIP(file []byte) (*GeoIP, error) {
	list, err := readCategories("GeoIP", file, func(entry []byte) error { _, err := readBlock(entry); return err })
	return &GeoIP{list}, err
}

// maxMind is in the last part of a MaxMind database, the other kind of Geo
// database, which only Mihomo reads.
var maxMind = []byte("\xab\xcd\xefMaxMind.com")

// CheckGeo fails for a file that is no Geo database of any kind.
func CheckGeo(file []byte) error {
	if bytes.Contains(file[max(0, len(file)-128<<10):], maxMind) {
		return nil
	}
	if _, err := LoadGeoSite(file); err == nil {
		return nil
	}
	if _, err := LoadGeoIP(file); err != nil {
		return errors.New("内容不是 GEO 数据库")
	}
	return nil
}

// readCategories finds the categories of a file. It looks at every entry, so
// that nothing can go wrong once one is needed.
func readCategories(name string, file []byte, check func(entry []byte) error) (categories, error) {
	broken := errors.New(name + " 数据损坏或格式不符")
	list := categories{}
	for f, err := range fields(file) {
		if err != nil {
			return nil, broken
		}
		if f.key != categoryField {
			continue
		}
		code := ""
		for f, err := range fields(f.data) {
			switch {
			case err != nil:
			case f.key == codeField:
				if code = strings.ToLower(string(f.data)); !utf8.Valid(f.data) {
					err = errGeo
				}
			case f.key == entryField:
				err = check(f.data)
			}
			if err != nil {
				return nil, broken
			}
		}
		list[code] = f.data
	}
	if len(list) == 0 {
		return nil, errors.New(name + " 数据为空")
	}
	return list, nil
}

// Codes are the names of the categories.
func (c categories) Codes() []string { return slices.Sorted(maps.Keys(c)) }

// entries are the messages of a category.
func (c categories) entries(kind, code string) (iter.Seq[[]byte], error) {
	category, ok := c[code]
	if !ok {
		return nil, errors.New("未找到 " + kind + " 分类 " + code)
	}
	return func(yield func([]byte) bool) {
		for f := range fields(category) {
			if f.key == entryField && !yield(f.data) {
				return
			}
		}
	}, nil
}

// Rules are the entries of a category in their order. "code@attribute" are
// those with an attribute.
func (g *GeoSite) Rules(code string) ([]rule.Rule, error) {
	parts := strings.Split(strings.ToLower(code), "@")
	entries, err := g.entries("GEOSITE", strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, err
	}
	var out []rule.Rule
	for entry := range entries {
		d, _ := readDomain(entry)
		lacks := func(attribute string) bool { return !slices.Contains(d.attributes, attribute) }
		if d.Type == "" || slices.ContainsFunc(parts[1:], lacks) {
			continue
		}
		if d.Type != rule.DomainRegex {
			d.Value = rule.ASCII(strings.ToLower(d.Value))
		}
		out = append(out, d.Rule)
	}
	return out, nil
}

// Match reports whether a name belongs to a category, or with "!code"
// whether it does not.
func (g *GeoSite) Match(code, host string) (bool, error) {
	code, not := strings.CutPrefix(strings.TrimSpace(code), "!")
	if code == "" {
		return false, errors.New("GEOSITE 分类为空")
	}
	rules, err := g.Rules(code)
	if err != nil {
		return false, err
	}
	q := rule.Query{Host: host}
	return slices.ContainsFunc(rules, func(r rule.Rule) bool { return r.Matches(q) }) != not, nil
}

// Rules are the address blocks of a category.
func (g *GeoIP) Rules(code string) ([]rule.Rule, error) {
	entries, err := g.entries("GEOIP", strings.ToLower(strings.TrimSpace(code)))
	if err != nil {
		return nil, err
	}
	var out []rule.Rule
	for entry := range entries {
		if p, _ := readBlock(entry); p.IsValid() {
			out = append(out, rule.Rule{Type: rule.IPCIDR, Value: p.String()})
		}
	}
	return out, nil
}

// Match reports whether an address belongs to a category, or with "!code"
// whether it does not.
func (g *GeoIP) Match(code string, ip netip.Addr) (bool, error) {
	code, not := strings.CutPrefix(strings.ToLower(strings.TrimSpace(code)), "!")
	entries, err := g.entries("GEOIP", code)
	if err != nil {
		return false, err
	}
	for entry := range entries {
		if p, _ := readBlock(entry); p.Contains(ip.Unmap()) {
			return !not, nil
		}
	}
	return not, nil
}

// domain is an entry of a geosite.dat category.
type domain struct {
	// Rule has no type when the entry is of a kind Mio does not know.
	rule.Rule
	attributes []string
}

// domainKinds are the types of rules for the kinds of entries.
var domainKinds = []string{rule.DomainKeyword, rule.DomainRegex, rule.DomainSuffix, rule.Domain}

func readDomain(entry []byte) (domain, error) {
	d := domain{Type: domainKinds[0]}
	for f, err := range fields(entry) {
		if err != nil {
			return d, err
		}
		switch f.key {
		case kindField:
			d.Type = ""
			if f.number < uint64(len(domainKinds)) {
				d.Type = domainKinds[f.number]
			}
		case valueField:
			if !utf8.Valid(f.data) {
				return d, errGeo
			}
			d.Value = string(f.data)
		case attributeField:
			for f, err := range fields(f.data) {
				if err != nil {
					return d, err
				}
				if f.key == nameField {
					d.attributes = append(d.attributes, strings.ToLower(string(f.data)))
				}
			}
		}
	}
	return d, nil
}

// readBlock reads an entry of a geoip.dat category. Something that is no
// block of addresses is not valid.
func readBlock(entry []byte) (netip.Prefix, error) {
	var ip netip.Addr
	var bits uint64
	for f, err := range fields(entry) {
		if err != nil {
			return netip.Prefix{}, err
		}
		switch f.key {
		case ipField:
			ip, _ = netip.AddrFromSlice(f.data)
		case prefixField:
			bits = f.number
		}
	}
	if bits > 128 {
		return netip.Prefix{}, nil
	}
	return netip.PrefixFrom(ip, int(bits)), nil
}

// field is a field of a protobuf message and what it holds, which is data or
// a number.
type field struct {
	key
	data   []byte
	number uint64
}

type key struct {
	protowire.Number
	protowire.Type
}

var (
	categoryField  = key{1, protowire.BytesType}
	codeField      = key{1, protowire.BytesType}
	entryField     = key{2, protowire.BytesType}
	kindField      = key{1, protowire.VarintType}
	valueField     = key{2, protowire.BytesType}
	attributeField = key{3, protowire.BytesType}
	nameField      = key{1, protowire.BytesType}
	ipField        = key{1, protowire.BytesType}
	prefixField    = key{2, protowire.VarintType}
)

// fields goes through the fields of a message, up to an error where it is
// not one.
func fields(message []byte) iter.Seq2[field, error] {
	return func(yield func(field, error) bool) {
		for rest := message; len(rest) > 0; {
			var f field
			var n int
			f.Number, f.Type, n = protowire.ConsumeTag(rest)
			if n >= 0 {
				rest = rest[n:]
				switch f.Type {
				case protowire.BytesType:
					f.data, n = protowire.ConsumeBytes(rest)
				case protowire.VarintType:
					f.number, n = protowire.ConsumeVarint(rest)
				default:
					n = protowire.ConsumeFieldValue(f.Number, f.Type, rest)
				}
			}
			if n < 0 {
				yield(field{}, errGeo)
				return
			}
			rest = rest[n:]
			if !yield(f, nil) {
				return
			}
		}
	}
}
