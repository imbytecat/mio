package mihomo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"regexp"
	"strings"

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
	errMRS         = errors.New("MRS 规则集损坏、格式不符或超过大小限制")
	providerDomain = regexp.MustCompile(`^(?:\+?\.)?(?:[\p{L}\p{N}_-]+|\*)(?:\.(?:[\p{L}\p{N}_-]+|\*))*$`)
)

// decodeMRS converts a binary rule set into one entry per line: domain
// patterns for the domain behavior, CIDR prefixes for ipcidr.
func decodeMRS(behavior string, raw []byte) ([]string, error) {
	var b P.RuleBehavior
	switch behavior {
	case "domain":
		b = P.Domain
	case "ipcidr":
		b = P.IPCIDR
	default:
		return nil, errors.New("MRS 只支持 domain 和 ipcidr 两种 behavior")
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMRSBytes))
	if err != nil {
		return nil, errMRS
	}
	defer decoder.Close()
	data, err := decoder.DecodeAll(raw, nil)
	if err != nil || len(data) < 21 || !bytes.Equal(data[:4], provider.MrsMagicBytes[:]) {
		return nil, errMRS
	}
	if data[4] != b.Byte() {
		return nil, errors.New("MRS 文件的 behavior 与配置不一致")
	}
	count := binary.BigEndian.Uint64(data[5:13])
	_, payload := mrsVector(data[13:], 1) // reserved header extension
	if count == 0 || count > maxMRSRules || len(payload) == 0 || payload[0] != 1 {
		return nil, errMRS
	}
	if b == P.IPCIDR {
		return decodeMRSRanges(payload[1:], int(count))
	}
	// Mihomo walks the trie recursively before DumpMrs calls back; validate
	// the structure first so a hostile file cannot exhaust the stack.
	if !validMRSTrie(payload[1:], int(count)) {
		return nil, errMRS
	}
	strategy := provider.NewDomainStrategy()
	if strategy.FromMrs(bytes.NewReader(payload), int(count)) != nil {
		return nil, errMRS
	}
	out := make([]string, 0, count)
	size := 0
	strategy.DumpMrs(func(key string) bool {
		size += len(key) + 1
		if len(out) >= int(count) || size > maxMRSBytes || !providerDomain.MatchString(key) {
			err = errMRS
			return false
		}
		out = append(out, key)
		return true
	})
	if err != nil || len(out) == 0 {
		return nil, errMRS
	}
	return out, nil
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

// trimEntry drops trailing comments that some published lists append.
func trimEntry(line string) string {
	line = strings.TrimSpace(line)
	if i := strings.Index(line, " #"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if i := strings.Index(line, " //"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	return line
}
