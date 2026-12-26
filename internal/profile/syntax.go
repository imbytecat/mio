package profile

import (
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/rule"
)

// A syntax is how the text of a setting has to be written, beyond being a
// text. A client that cannot read one value refuses the whole file, or
// quietly does something else, so a config has to have it right before it is
// published.
type syntax struct {
	// name says what such a text is, for messages.
	name string
	// read writes a text the one way all clients read it, or reports that
	// it is something else.
	read func(text string) (string, bool)
}

// syntaxes are those the settings name in their tags.
var syntaxes = map[string]*syntax{
	"url":       {"以 http:// 或 https:// 开头的网址", func(s string) (string, bool) { return s, validURL(s) }},
	"listen":    {"「IP:端口」或「:端口」", readListen},
	"bind":      {"IP 地址，或表示所有地址的 *", readBind},
	"user":      {"「用户名:密码」", readUser},
	"origin":    {"网页的来源，例如 https://example.com，或表示所有来源的 *", readOrigin},
	"hijack":    {"地址和端口，例如 any:53 或 tcp://any:53", readHijack},
	"prefix":    {"IP 网段，例如 10.0.0.0/8", rule.Prefix},
	"tun4":      {"IPv4 网段，至少包含 4 个地址，例如 172.19.0.1/30", network(true, 30)},
	"tun6":      {"IPv6 网段，至少包含 4 个地址，例如 fdfe:dcba:9876::1/126", network(false, 126)},
	"pool4":     {"IPv4 网段，至少包含 8 个地址，例如 198.18.0.1/16", network(true, 29)},
	"pool6":     {"IPv6 网段，至少包含 8 个地址，例如 fdfe:dcba:9876::1/64", network(false, 125)},
	"server":    {"DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query", readServer},
	"bootstrap": {"用 IP 填写的 DNS 服务器，例如 223.5.5.5", readBootstrap},
	"domain":    {"域名，例如 www.example.com 或 +.example.com", readName},
	"names":     {"域名、geosite:分类 或 rule-set:规则集，多个用逗号分隔", readNames},
	"filter":    {"域名、geosite:分类 或 rule-set:规则集", readFilter},
	"fake rule": {"按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip", readFakeRule},
	"host":      {"IP 地址或另一个域名", readHost},
	"country":   {"一个 GEOIP 分类，例如 CN", func(s string) (string, bool) { return s, s != "" && !strings.ContainsAny(s, "!, ") }},
	"sniffer":   oneOf(strings.ToUpper, "HTTP", "TLS", "QUIC"),
}

// oneOf is the syntax of a text that is one of a few, in any case. fold
// gives the case clients want it in.
func oneOf(fold func(string) string, values ...string) *syntax {
	last := len(values) - 1
	return &syntax{strings.Join(values[:last], "、") + " 或 " + values[last], func(s string) (string, bool) {
		s = fold(s)
		return s, slices.Contains(values, s)
	}}
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && validPort(u.Port(), true)
}

func validPort(port string, optional bool) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return n > 0 && err == nil || optional && port == ""
}

// readAddress reads an IP address without a zone, which only means something
// on one device.
func readAddress(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	return ip, err == nil && ip.Zone() == ""
}

func isAddress(s string) bool {
	_, ok := readAddress(s)
	return ok
}

func readListen(s string) (string, bool) {
	host, port, err := net.SplitHostPort(s)
	if err != nil || !validPort(port, false) {
		return "", false
	}
	switch strings.ToLower(host) {
	case "", "*":
		host = ""
	case "localhost":
		host = "127.0.0.1"
	default:
		if !isAddress(host) {
			return "", false
		}
	}
	return net.JoinHostPort(host, port), true
}

// readBind writes IPv6 addresses in brackets, as a port goes after them.
func readBind(s string) (string, bool) {
	if s == "*" {
		return s, true
	}
	ip, ok := readAddress(strings.Trim(s, "[]"))
	if ok && !ip.Is4() {
		return "[" + ip.String() + "]", true
	}
	return ip.String(), ok
}

func readUser(s string) (string, bool) {
	name, _, ok := strings.Cut(s, ":")
	return s, ok && name != ""
}

func readOrigin(s string) (string, bool) {
	u, err := url.Parse(s)
	if s == "*" || err != nil {
		return s, s == "*"
	}
	// Browsers send it without a slash.
	return strings.TrimSuffix(s, "/"), u.Scheme != "" && u.Hostname() != "" && validPort(u.Port(), true) && u.User == nil &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

func readHijack(s string) (string, bool) {
	network, address, ok := strings.Cut(s, "://")
	if !ok {
		network, address = "udp", s
	}
	to, err := netip.ParseAddrPort(strings.Replace(address, "any", "0.0.0.0", 1))
	return s, err == nil && to.Port() > 0 && (network == "udp" || network == "tcp")
}

// network is an IP prefix of at most some length.
func network(is4 bool, longest int) func(string) (string, bool) {
	return func(s string) (string, bool) {
		p, err := netip.ParsePrefix(s)
		return s, err == nil && p.Addr().Is4() == is4 && p.Bits() <= longest
	}
}

// readServer reads a DNS server. For Mihomo, nothing at the end of what is
// behind the address would take the outbound back.
func readServer(s string) (string, bool) {
	_, ok := ParseDNSServer(s)
	address, more, _ := strings.Cut(strings.TrimSpace(s), "#")
	if parts := strings.FieldsFunc(more, func(r rune) bool { return r == '&' }); len(parts) > 0 {
		address += "#" + strings.Join(parts, "&")
	}
	return address, ok
}

func readBootstrap(s string) (string, bool) {
	srv, _ := ParseDNSServer(s)
	s, ok := readServer(s)
	return s, ok && srv.bootstraps()
}

// readName reads a name as Clash's lists have them, in the letters
// connections use.
func readName(s string) (string, bool) {
	s = idn.ASCII(strings.ToLower(s))
	return s, rule.IsPattern(s)
}

func readNames(s string) (string, bool) {
	kind, list := cutKind(s)
	var out []string
	for name := range strings.SplitSeq(list, ",") {
		name, ok := strings.TrimSpace(name), true
		if name == "" {
			continue
		}
		if kind == "" {
			name, ok = readName(name)
		}
		if !ok {
			return "", false
		}
		out = append(out, name)
	}
	if kind != "" {
		kind = strings.ToLower(kind) + ":"
	}
	return kind + strings.Join(out, ","), len(out) > 0
}

// readFilter reads an entry of the fake-ip filter, which has one name at
// most.
func readFilter(s string) (string, bool) {
	out, ok := readNames(s)
	return out, ok && (!strings.Contains(out, ",") || strings.Contains(out, ":"))
}

// nameTypes are the conditions that only look at a name.
var nameTypes = []string{rule.Domain, rule.DomainSuffix, rule.DomainKeyword, rule.DomainWildcard, rule.DomainRegex, "GEOSITE", "RULE-SET", rule.Match}

// readFakeRule reads an entry of the fake-ip filter when that is a list of
// rules.
func readFakeRule(s string) (string, bool) {
	r := ParseRule(s)
	to := strings.ToLower(r.Outbound)
	if r.Err != "" || to != "fake-ip" && to != "real-ip" || !slices.Contains(nameTypes, r.Type) {
		return "", false
	}
	return rule.InASCII(s, true), true
}

func readHost(s string) (string, bool) {
	if isAddress(s) || s == "lan" {
		return s, true
	}
	s = strings.Trim(idn.ASCII(strings.ToLower(s)), ".")
	return s, strings.Contains(s, ".") && rule.IsDomain(s)
}
