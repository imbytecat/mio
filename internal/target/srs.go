package target

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"net/netip"
	"regexp"
	"strings"

	"go4.org/netipx"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/succinct"
)

// The categories of the Geo databases as rule sets in sing-box's binary
// form, which a device loads without taking apart hundreds of thousands of
// lines first.

// binarySet is the extension of such a file.
const binarySet = ".srs"

// GeoSet tells which category a file next to the Geo databases is about,
// see profile.Plan.GeoFile. Kind is GEOSITE or GEOIP.
func GeoSet(name string) (kind, code string, ok bool) {
	name, ok = strings.CutSuffix(name, binarySet)
	if !ok {
		return "", "", false
	}
	if code, ok := strings.CutPrefix(name, "geosite-"); ok {
		return "GEOSITE", code, code != ""
	}
	code, ok = strings.CutPrefix(name, "geoip-")
	return "GEOIP", code, ok && code != ""
}

// Parts of a binary rule set.
const (
	setHeader     = "SRS\x02" // the format and its version, for sing-box 1.10 and later
	plainRule     = 0
	itemDomain    = 2
	itemKeyword   = 3
	itemRegex     = 4
	itemIPCIDR    = 6
	itemEnd       = 0xFF
	nameTrie      = 0 // the version of a set of names
	addressRanges = 1 // the version of a list of addresses
	// suffixMark goes in front of a name that stands for its subdomains too.
	suffixMark = "\n"
)

// EncodeGeoSet writes the rules of a category as a rule set, which matches
// when one of them does.
func EncodeGeoSet(rules []rule.Rule) ([]byte, error) {
	var names, keywords, patterns []string
	var addresses netipx.IPSetBuilder
	suffixes := map[string]bool{}
	for _, r := range rules {
		if r.Type == rule.DomainSuffix && r.Value != "" {
			suffixes[r.Value] = true
			names = append(names, suffixMark+r.Value)
		}
	}
	for _, r := range rules {
		if r.Value == "" {
			continue
		}
		switch r.Type {
		case rule.Domain:
			if !suffixes[r.Value] {
				names = append(names, r.Value)
			}
		case rule.DomainKeyword:
			keywords = append(keywords, r.Value)
		case rule.DomainRegex:
			// One sing-box cannot read costs it the whole file.
			if _, err := regexp.Compile(r.Value); err == nil {
				patterns = append(patterns, r.Value)
			}
		case rule.IPCIDR:
			if p, err := netip.ParsePrefix(r.Value); err == nil {
				addresses.AddPrefix(p)
			}
		}
	}
	set, err := addresses.IPSet()
	if err != nil {
		return nil, err
	}

	var out bytes.Buffer
	out.WriteString(setHeader)
	z, err := zlib.NewWriterLevel(&out, zlib.BestCompression)
	if err != nil {
		return nil, err
	}
	// Errors stay with the writer until it is flushed.
	w := setWriter{bufio.NewWriter(z)}
	if ranges := set.Ranges(); len(names)+len(keywords)+len(patterns)+len(ranges) == 0 {
		w.count(0) // sing-box does not take a rule without conditions
	} else {
		w.count(1)
		w.rule(names, keywords, patterns, ranges)
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// setWriter writes the parts of a binary rule set.
type setWriter struct{ *bufio.Writer }

// rule writes a rule that matches when one of the names, keywords, patterns
// or addresses does.
func (w setWriter) rule(names, keywords, patterns []string, ranges []netipx.IPRange) {
	w.WriteByte(plainRule)
	if len(names) > 0 {
		w.WriteByte(itemDomain)
		w.WriteByte(nameTrie)
		set := succinct.New(names)
		w.words(set.Ends)
		w.words(set.Branches)
		w.count(len(set.Labels))
		w.Write(set.Labels)
	}
	w.texts(itemKeyword, keywords)
	w.texts(itemRegex, patterns)
	if len(ranges) > 0 {
		w.WriteByte(itemIPCIDR)
		w.WriteByte(addressRanges)
		w.Write(binary.BigEndian.AppendUint64(nil, uint64(len(ranges))))
		for _, r := range ranges {
			for _, ip := range []netip.Addr{r.From(), r.To()} {
				w.count(ip.BitLen() / 8)
				w.Write(ip.AsSlice())
			}
		}
	}
	w.WriteByte(itemEnd)
	w.WriteByte(0) // not inverted
}

func (w setWriter) count(n int) { w.Write(binary.AppendUvarint(nil, uint64(n))) }

func (w setWriter) texts(item byte, list []string) {
	if len(list) == 0 {
		return
	}
	w.WriteByte(item)
	w.count(len(list))
	for _, s := range list {
		w.count(len(s))
		w.WriteString(s)
	}
}

func (w setWriter) words(list []uint64) {
	w.count(len(list))
	for _, word := range list {
		w.Write(binary.BigEndian.AppendUint64(nil, word))
	}
}
