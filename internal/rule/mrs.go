package rule

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"regexp"

	"github.com/klauspost/compress/zstd"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/rules/provider"
	"go4.org/netipx"
)

// Bound the decompressed MRS and the decoded text. A small trie can expand
// into many long rules sharing the same suffix.
const (
	maxMRSBytes = 32 << 20
	maxMRSRules = 2_000_000
)

var (
	errMRS    = errors.New("MRS 规则集损坏或超过大小限制")
	mrsDomain = regexp.MustCompile(`^(?:\+?\.)?(?:[\p{L}\p{N}_-]+|\*)(?:\.(?:[\p{L}\p{N}_-]+|\*))*$`)
	zstdMagic = []byte{0x28, 0xb5, 0x2f, 0xfd}
)

// readMRS reads Mihomo's binary rule sets. Domain sets come out in Clash's
// domain list syntax and are read as such.
func readMRS(raw []byte) (*List, error) {
	ipcidr, entries, err := decodeMRS(raw)
	if err != nil {
		return nil, err
	}
	if !ipcidr {
		list := readLines(entries, true)
		list.Format = "MRS"
		return list, nil
	}
	list := &List{Format: "MRS"}
	for _, e := range entries {
		list.Rules = append(list.Rules, Rule{Type: IPCIDR, Value: e, Line: e})
	}
	return list, nil
}

// decodeMRS converts a binary rule set into one entry per line: domain
// patterns for a domain set, CIDR prefixes for an IP set.
func decodeMRS(raw []byte) (ipcidr bool, entries []string, err error) {
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMRSBytes))
	if err != nil {
		return false, nil, errMRS
	}
	defer decoder.Close()
	data, err := decoder.DecodeAll(raw, nil)
	if err != nil || len(data) < 21 || !bytes.Equal(data[:4], provider.MrsMagicBytes[:]) {
		return false, nil, errMRS
	}
	switch data[4] {
	case P.Domain.Byte():
	case P.IPCIDR.Byte():
		ipcidr = true
	default:
		return false, nil, errors.New("MRS 规则集只能是域名或 IP 段")
	}
	count := binary.BigEndian.Uint64(data[5:13])
	_, payload := mrsVector(data[13:], 1) // reserved header extension
	if count == 0 || count > maxMRSRules || len(payload) == 0 || payload[0] != 1 {
		return false, nil, errMRS
	}
	if ipcidr {
		entries, err = decodeMRSRanges(payload[1:], int(count))
		return true, entries, err
	}
	// Mihomo walks the trie recursively before DumpMrs calls back; validate
	// the structure first so a hostile file cannot exhaust the stack.
	if !validMRSTrie(payload[1:], int(count)) {
		return false, nil, errMRS
	}
	strategy := provider.NewDomainStrategy()
	if strategy.FromMrs(bytes.NewReader(payload), int(count)) != nil {
		return false, nil, errMRS
	}
	entries = make([]string, 0, count)
	size := 0
	strategy.DumpMrs(func(key string) bool {
		size += len(key) + 1
		if len(entries) >= int(count) || size > maxMRSBytes || !mrsDomain.MatchString(key) {
			err = errMRS
			return false
		}
		entries = append(entries, key)
		return true
	})
	if err != nil || len(entries) == 0 {
		return false, nil, errMRS
	}
	return false, entries, nil
}

// MRS vectors start with a big-endian int64 element count. Check it against
// the available bytes before narrowing or multiplying.
func mrsVector(data []byte, width int) (items, rest []byte) {
	if len(data) < 8 {
		return nil, nil
	}
	n := binary.BigEndian.Uint64(data)
	if n > uint64((len(data)-8)/width) {
		return nil, nil
	}
	end := 8 + int(n)*width
	return data[8:end], data[end:]
}

func decodeMRSRanges(data []byte, count int) ([]string, error) {
	ranges, rest := mrsVector(data, 32)
	if len(ranges) == 0 || len(rest) != 0 {
		return nil, errMRS
	}
	var out []string
	var prev netip.Addr
	var prefixes []netip.Prefix
	for len(ranges) > 0 {
		from := netip.AddrFrom16([16]byte(ranges)).Unmap()
		to := netip.AddrFrom16([16]byte(ranges[16:])).Unmap()
		ranges = ranges[32:]
		r := netipx.IPRangeFrom(from, to)
		if !r.IsValid() || !prev.Less(from) {
			return nil, errMRS
		}
		prev = to
		prefixes = r.AppendPrefixes(prefixes[:0])
		count -= len(prefixes)
		if count < 0 {
			return nil, errMRS
		}
		for _, prefix := range prefixes {
			out = append(out, prefix.String())
		}
	}
	return out, nil
}

func mrsBit(words []byte, i int) bool {
	return binary.BigEndian.Uint64(words[i/64*8:])&(1<<(i%64)) != 0
}

func validMRSBitmap(words []byte, bits int) bool {
	return len(words) == (bits+63)/64*8 && (bits%64 == 0 || binary.BigEndian.Uint64(words[len(words)-8:])>>(bits%64) == 0)
}

func validMRSTrie(data []byte, count int) bool {
	leaves, data := mrsVector(data, 8)
	branches, data := mrsVector(data, 8)
	labels, rest := mrsVector(data, 1)
	nodes := len(labels) + 1
	if nodes == 1 || len(rest) != 0 || !validMRSBitmap(leaves, nodes) || !validMRSBitmap(branches, nodes+len(labels)) || mrsBit(leaves, 0) {
		return false
	}
	// Breadth-first: each node has one zero per sorted child followed by a
	// one. Edge i creates node i+1. The root has no incoming label.
	edge, levelEnd, depth := 0, 0, 0
	terminals, size := 0, 0
	for node := range nodes {
		if node > edge || depth > 1024 {
			return false
		}
		first := edge
		for !mrsBit(branches, node+edge) {
			if edge == len(labels) || edge > first && labels[edge] <= labels[edge-1] {
				return false
			}
			if labels[edge] == '+' && (node == 0 || labels[node-1] != '.') {
				return false
			}
			edge++
		}
		if node > 0 && labels[node-1] == '+' && first != edge {
			return false
		}
		if mrsBit(leaves, node) {
			// A +.domain rule is stored as two terminals, exact and suffix.
			terminals++
			size += depth + 1
			if labels[node-1] == '.' || terminals > 2*count || size > 2*maxMRSBytes {
				return false
			}
		} else if first == edge {
			return false
		}
		if node == levelEnd {
			depth++
			levelEnd = edge
		}
	}
	return edge == len(labels)
}
