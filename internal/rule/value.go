package rule

import (
	"math"
	"net/netip"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/pattern"
)

// What the values of rules may be, and what they mean.

// check validates a rule read from a list and writes its value one way.
func (r *Rule) check() *problem {
	switch r.Type {
	case Match:
		r.Value = ""
		return nil
	case Domain, DomainSuffix:
		r.Value = strings.TrimSuffix(idn.ASCII(strings.ToLower(r.Value)), ".")
		if r.Type == DomainSuffix {
			_, r.Value = cutSigns(r.Value)
		}
	case DomainWildcard:
		r.Value = idn.ASCII(strings.ToLower(r.Value))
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
	if p := r.valid(); p != nil {
		return p
	}
	if why := r.idle(); why != "" {
		return invalid("%s", why)
	}
	return nil
}

// cutSigns takes off what lists have in front of a domain for its subdomains.
func cutSigns(name string) (signs, domain string) {
	for _, signs := range []string{"+.", "*.", "."} {
		if domain, ok := strings.CutPrefix(name, signs); ok {
			return signs, domain
		}
	}
	return "", name
}

// Idle finds a condition no connection can match, although clients take it, and
// says why. It is "" when there is none.
func (r Rule) Idle() (value, why string) {
	for c := range r.All() {
		if why := c.idle(); why != "" {
			return c.Value, why
		}
	}
	return "", ""
}

func (r Rule) idle() string {
	switch r.Type {
	case Domain, DomainSuffix:
		signs, domain := cutSigns(r.Value)
		_, isAddress := Prefix(r.Value)
		switch {
		case IsDomain(r.Value):
		case isAddress:
			return "这是 IP 地址，请使用 IP-CIDR"
		case signs != "" && IsDomain(domain) && r.Type == DomainSuffix:
			return "开头的 " + signs + " 是多余的，只写域名即可"
		case signs != "" && IsDomain(domain):
			return "不是有效的域名，匹配子域名请使用 DOMAIN-SUFFIX"
		default:
			return "不是有效的域名"
		}
	case DomainWildcard:
		if !isWildcard(r.Value) {
			return "不是有效的域名通配符"
		}
	case DomainKeyword, DomainRegex:
		switch {
		case !idn.IsASCII(r.Value) && (r.Type == DomainKeyword || !strings.ContainsAny(r.Value, "|?*{[")):
			return "包含中文等文字，而连接中的域名是 xn-- 开头的形式，请使用 DOMAIN 或 DOMAIN-SUFFIX"
		case r.Type == DomainRegex || !strings.ContainsFunc(strings.ReplaceAll(r.Value, ".", ""), notInNames):
		case strings.ContainsAny(r.Value, "*?"):
			return "包含通配符，请使用 DOMAIN-WILDCARD"
		default:
			return "包含域名中不会出现的字符"
		}
	case ProcessName:
		if strings.ContainsAny(r.Value, `/\`) {
			return "这是路径，请使用 PROCESS-PATH"
		}
	}
	return ""
}

// The kinds of inbound Mihomo has.
var inboundTypes = setOf("HTTP", "HTTPS", "SOCKS", "SOCKS4", "SOCKS5", "SHADOWSOCKS", "SNELL", "VMESS", "VLESS", "REDIR",
	"TPROXY", "TROJAN", "TUNNEL", "TUN", "TUIC", "HYSTERIA2", "ANYTLS", "MIERU", "SUDOKU", "TRUSTTUNNEL", "NAIVE", "SHADOWQUIC", "INNER")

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
			return invalid("%s", err)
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

// compile reads the expression of a rule, for which upper and lower case are
// the same.
func compile(expr string) (*regexp2.Regexp, error) {
	return pattern.Compile(expr, regexp2.IgnoreCase)
}
