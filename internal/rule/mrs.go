package rule

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
	"go4.org/netipx"

	"github.com/imbytecat/mio/internal/succinct"
)

// Bound the decompressed MRS and the decoded text. A small trie can expand
// into many long rules sharing the same suffix.
const (
	maxMRSBytes = 32 << 20
	maxMRSRules = 2_000_000
)

// The parts of an MRS file.
const (
	mrsIPCIDR  = 1 // the kind of an IP set; 0 is a domain set
	mrsVersion = 1 // of the lists of names and addresses
)

var (
	mrsHeader = []byte("MRS\x01") // the format and its version
	errMRS    = errors.New("MRS 规则集损坏或超过大小限制")
	mrsDomain = regexp.MustCompile(`^(?:\+\.)?(?:[\p{L}\p{N}_-]+|\*)(?:\.(?:[\p{L}\p{N}_-]+|\*))*$`)
	zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}
)

// readMRS reads Mihomo's binary rule sets.
func readMRS(raw []byte) (*List, error) {
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMRSBytes))
	if err != nil {
		return nil, errMRS
	}
	defer decoder.Close()
	data, err := decoder.DecodeAll(raw, nil)
	if err != nil || len(data) < 21 || !bytes.HasPrefix(data, mrsHeader) {
		return nil, errMRS
	}
	// Between them is how many rules the file was made of, which nobody needs.
	kind := data[4]
	_, payload := mrsVector(data[13:], 1) // reserved header extension
	switch {
	case kind > mrsIPCIDR:
		return nil, errors.New("MRS 规则集只能是域名或 IP 段")
	case len(payload) == 0 || payload[0] != mrsVersion:
		return nil, errMRS
	case kind == mrsIPCIDR:
		return readMRSRanges(payload[1:])
	}
	return readMRSDomains(payload[1:])
}

// mrsVector cuts the list off that data begins with: how many elements there
// are, then these.
func mrsVector(data []byte, width int) (items, rest []byte) {
	if len(data) < 8 {
		return nil, nil
	}
	n := binary.BigEndian.Uint64(data)
	// Compare before narrowing or multiplying.
	if n > uint64((len(data)-8)/width) {
		return nil, nil
	}
	end := 8 + int(n)*width
	return data[8:end], data[end:]
}

func readMRSRanges(data []byte) (*List, error) {
	ranges, rest := mrsVector(data, 32)
	if len(ranges) == 0 || len(rest) != 0 {
		return nil, errMRS
	}
	// Not every program that makes such files puts the ranges in order.
	var all netipx.IPSetBuilder
	for ; len(ranges) > 0; ranges = ranges[32:] {
		r := netipx.IPRangeFrom(netip.AddrFrom16([16]byte(ranges)).Unmap(), netip.AddrFrom16([16]byte(ranges[16:])).Unmap())
		if !r.IsValid() {
			return nil, errMRS
		}
		all.AddRange(r)
	}
	set, err := all.IPSet()
	if err != nil {
		return nil, errMRS
	}
	list := &List{Format: "MRS"}
	for _, r := range set.Ranges() {
		prefixes := r.Prefixes()
		if len(list.Rules)+len(prefixes) > maxMRSRules {
			return nil, errMRS
		}
		for _, prefix := range prefixes {
			list.Rules = append(list.Rules, Rule{Type: IPCIDR, Value: prefix.String(), Line: prefix.String()})
		}
	}
	return list, nil
}

// readMRSDomains reads the names of a domain set, which come out in Clash's
// domain list syntax and are read as such. One for a domain and its
// subdomains is there twice: as the domain, and with a "+." for what is below
// it. Whoever makes a set may put anything into it.
func readMRSDomains(data []byte) (*List, error) {
	ends, data := mrsVector(data, 8)
	branches, data := mrsVector(data, 8)
	labels, rest := mrsVector(data, 1)
	if len(rest) != 0 {
		return nil, errMRS
	}
	names, err := succinct.Set{Ends: mrsWords(ends), Branches: mrsWords(branches), Labels: labels}.Names()
	if err != nil {
		return nil, errMRS
	}
	var out, odd []string
	domains := map[string]bool{}
	size, count := 0, 0
	for name := range names {
		size, count = size+len(name)+1, count+1
		switch {
		case count > 2*maxMRSRules || size > 2*maxMRSBytes:
			return nil, errMRS
		case !mrsDomain.MatchString(name):
			odd = append(odd, name)
		case strings.HasPrefix(name, "+."):
			out = append(out, name)
		default:
			domains[name] = true
		}
	}
	for i, name := range out {
		if domain := name[2:]; domains[domain] {
			delete(domains, domain)
		} else {
			out[i] = name[1:]
		}
	}
	out = slices.AppendSeq(out, maps.Keys(domains))
	slices.Sort(out)
	list := readLines(out, true)
	list.Format = "MRS"
	for _, name := range odd {
		list.skip(strings.ToValidUTF8(name, "\ufffd"), invalid("不是有效的域名"))
	}
	return list, nil
}

func mrsWords(data []byte) []uint64 {
	out := make([]uint64, len(data)/8)
	for i := range out {
		out[i] = binary.BigEndian.Uint64(data[8*i:])
	}
	return out
}
