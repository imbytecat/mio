package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"

	"github.com/klauspost/compress/zstd"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/rules/provider"
	"go4.org/netipx"
)

// Bound both the decompressed MRS and the text snapshot. A small trie can
// expand into many long rules sharing the same suffix.
const (
	maxMRSBytes = 16 << 20
	maxMRSRules = 1_000_000
)

var errMRS = errors.New("MRS 规则集损坏、格式不符或超过大小限制")

// DecodeRuleBody converts a fresh download to the text stored in a snapshot.
// Snapshot readers (including RuleCount) always receive the decoded text.
func DecodeRuleBody(format string, raw []byte) (string, error) {
	var behavior P.RuleBehavior
	switch format {
	case "mrs-domain":
		behavior = P.Domain
	case "mrs-ipcidr":
		behavior = P.IPCIDR
	default:
		return string(raw), nil
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMRSBytes))
	if err != nil {
		return "", errMRS
	}
	defer decoder.Close()
	data, err := decoder.DecodeAll(raw, nil)
	if err != nil || len(data) < 21 || !bytes.Equal(data[:4], provider.MrsMagicBytes[:]) || data[4] != behavior.Byte() {
		return "", errMRS
	}
	count := binary.BigEndian.Uint64(data[5:13])
	_, payload := mrsVector(data[13:], 1) // reserved header extension
	if count == 0 || count > maxMRSRules || len(payload) == 0 || payload[0] != 1 {
		return "", errMRS
	}
	if behavior == P.IPCIDR {
		return decodeMRSRanges(payload[1:], int(count))
	}

	// Mihomo allocates from int64 lengths and walks the trie recursively
	// before calling DumpMrs's callback. Validate both before handing it off.
	if !validMRSTrie(payload[1:], int(count)) {
		return "", errMRS
	}
	strategy := provider.NewDomainStrategy()
	if strategy.FromMrs(bytes.NewReader(payload), int(count)) != nil {
		return "", errMRS
	}
	var out strings.Builder
	strategy.DumpMrs(func(key string) bool {
		if count == 0 || out.Len()+len(key)+1 > maxMRSBytes || !providerDomain.MatchString(key) {
			err = errMRS
			return false
		}
		count--
		out.WriteString(key)
		out.WriteByte('\n')
		return true
	})
	if err != nil || out.Len() == 0 {
		return "", errMRS
	}
	return out.String(), nil
}

// MRS vectors are prefixed with a big-endian int64 element count. Check
// against available bytes before narrowing or multiplying the count.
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

func decodeMRSRanges(data []byte, count int) (string, error) {
	ranges, rest := mrsVector(data, 32)
	if len(ranges) == 0 || len(rest) != 0 {
		return "", errMRS
	}
	var out strings.Builder
	var prev netip.Addr
	var prefixes []netip.Prefix
	for len(ranges) > 0 {
		from := netip.AddrFrom16([16]byte(ranges)).Unmap()
		to := netip.AddrFrom16([16]byte(ranges[16:])).Unmap()
		ranges = ranges[32:]
		r := netipx.IPRangeFrom(from, to)
		if !r.IsValid() || !prev.Less(from) {
			return "", errMRS
		}
		prev = to
		prefixes = r.AppendPrefixes(prefixes[:0])
		count -= len(prefixes)
		if count < 0 {
			return "", errMRS
		}
		for _, prefix := range prefixes {
			out.WriteString(prefix.String())
			out.WriteByte('\n')
			if out.Len() > maxMRSBytes {
				return "", errMRS
			}
		}
	}
	return out.String(), nil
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

	// Breadth-first, each node has one zero per sorted child followed by
	// a one. Edge i creates node i+1. The root has no incoming label.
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
