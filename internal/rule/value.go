package rule

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// What the values of rules may be, and what they mean.

// check validates a rule read from a list and writes its value one way.
func (r *Rule) check() *problem {
	switch r.Type {
	case Match:
		r.Value = ""
		return nil
	case Domain, DomainSuffix:
		v := strings.ToLower(strings.TrimSuffix(r.Value, "."))
		if r.Type == DomainSuffix {
			v = strings.TrimPrefix(strings.TrimPrefix(v, "+"), ".")
		}
		if !IsDomain(v) {
			return invalid("不是有效的域名")
		}
		r.Value = ASCII(v)
	case DomainWildcard:
		v := strings.ToLower(r.Value)
		if !isWildcard(v) {
			return invalid("不是有效的域名通配符")
		}
		r.Value = ASCII(v)
	case DomainKeyword:
		r.Value = strings.ToLower(r.Value)
	case IPCIDR, SrcIPCIDR:
		// Many clients take a single address as well.
		if p, ok := Prefix(r.Value); ok {
			r.Value = p
		}
	case Network:
		r.Value = strings.ToLower(r.Value)
	}
	return r.valid()
}

// The kinds of inbound Mihomo has.
var inboundTypes = setOf("HTTP", "HTTPS", "SOCKS", "SOCKS4", "SOCKS5", "SHADOWSOCKS", "SNELL", "VMESS", "VLESS", "REDIR",
	"TPROXY", "TROJAN", "TUNNEL", "TUN", "TUIC", "HYSTERIA2", "ANYTLS", "MIERU", "SUDOKU", "TRUSTTUNNEL", "SHADOWQUIC", "INNER")

// valid checks that a value is one a client can use. Mihomo refuses a whole
// config for a rule it cannot read.
func (r Rule) valid() *problem {
	if r.Value == "" {
		return invalid("缺少匹配内容")
	}
	switch r.Type {
	case IPCIDR, SrcIPCIDR:
		if _, err := netip.ParsePrefix(r.Value); err != nil {
			return invalid("不是有效的 IP 段")
		}
	case "IP-SUFFIX", "SRC-IP-SUFFIX":
		if _, err := netip.ParsePrefix(r.Value); err != nil {
			return invalid("不是有效的 IP 后缀")
		}
	case "IP-ASN", "SRC-IP-ASN":
		if _, err := strconv.ParseUint(r.Value, 10, 32); err != nil {
			return invalid("ASN 需要是数字")
		}
	case DstPort, SrcPort, "IN-PORT":
		return ranged(r.Value, "端口", math.MaxUint16)
	case "UID":
		return ranged(r.Value, "用户 ID", math.MaxUint32)
	case "DSCP":
		return ranged(r.Value, "DSCP ", 63)
	case Network:
		if v := strings.ToLower(r.Value); v != "tcp" && v != "udp" {
			return invalid("网络只能是 TCP 或 UDP")
		}
	case DomainRegex, "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		if _, err := compile(r.Value); err != nil {
			return invalid("正则表达式有误：%s", err)
		}
	case "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME":
		for v := range strings.SplitSeq(r.Value, "/") {
			switch v = strings.TrimSpace(v); {
			case v == "":
				return invalid("斜杠之间缺少内容")
			case r.Type == "IN-TYPE" && !inboundTypes[strings.ToUpper(v)]:
				return invalid("未知入站类型 %s", v)
			}
		}
	}
	return nil
}

// Range is a range of numbers, both ends included.
type Range struct{ From, To uint32 }

// mostRanges is how many Mihomo takes in one rule.
const mostRanges = 28

// Ranges reads numbers and ranges of them, such as "80/443/8000-9000" or
// "80,443". ok is false when there are none, or something else.
func Ranges(value string) (list []Range, ok bool) {
	number := func(s string) (uint32, bool) {
		n, err := strconv.ParseUint(strings.Trim(s, "[ ]"), 10, 32)
		return uint32(n), err == nil
	}
	for part := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == '/' || r == ',' }) {
		a, b, ranged := strings.Cut(part, "-")
		from, ok := number(a)
		if !ok {
			return nil, false
		}
		to := from
		if ranged {
			if to, ok = number(b); !ok {
				return nil, false
			}
		}
		list = append(list, Range{min(from, to), max(from, to)})
	}
	return list, len(list) > 0
}

func ranged(value, what string, most uint32) *problem {
	list, ok := Ranges(value)
	switch {
	case !ok:
		return invalid("%s需要是数字或范围，多个用 / 分隔", what)
	case len(list) > mostRanges:
		return invalid("%s最多填写 %d 个", what, mostRanges)
	}
	for _, r := range list {
		if r.To > most {
			return invalid("%s不能大于 %d", what, most)
		}
	}
	return nil
}

// compile reads a regular expression of a config: .NET's, with lookarounds
// and the like, for which upper and lower case are the same. Some take
// forever to fail, so there is a limit.
func compile(pattern string) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.IgnoreCase)
	if err == nil {
		re.MatchTimeout = 100 * time.Millisecond
	}
	return re, err
}
