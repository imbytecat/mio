package profile

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
)

// dnsServer is an upstream DNS server.
type dnsServer struct {
	// Type is udp, tcp, tls, http, https, h3, quic, system, dhcp, rcode,
	// tailscale or easytier.
	Type string
	// Host is an address or a name; the interface of dhcp, the code of
	// rcode, the node of tailscale and easytier.
	Host string
	Port int
	// Outbound is what the server is reached through: "" directly, byRules
	// as the rules say, or an outbound.
	Outbound string
	// Interface is the network interface it is reached through, if it says
	// one. Mihomo has them in the place of the outbound, and takes any name
	// that is none for one: in a profile, that is "#interface-name=eth0".
	Interface string
	// Unknown are the parameters that do nothing.
	Unknown string
	// Raw is the server as written.
	Raw string
}

// byRules is the outbound of a server reached as the rules say.
const byRules = "RULES"

// interfaceParam is the parameter for an interface.
const interfaceParam = "interface-name"

// ofNode reports whether the server is that of a network, which is asked
// through the node that is in it.
func (s dnsServer) ofNode() bool { return s.Type == "tailscale" || s.Type == "easytier" }

// bootstraps reports whether the server can be asked for the names of others:
// it needs no other server to be found.
func (s dnsServer) bootstraps() bool { return isAddress(s.Host) || s.Type == "system" }

var (
	dnsPorts = map[string]int{"udp": 53, "tcp": 53, "tls": 853, "quic": 853, "http": 80, "https": 443}
	// What Mihomo can be told about a server.
	dnsParam = regexp.MustCompile(`^(h3|skip-cert-verify|name-cert-verify|ecs|ecs-override|disable-reuse|disable-ipv[46]|disable-qtype-\d+)$`)
	// What an rcode server can answer.
	rcodes = []string{"success", "format_error", "server_failure", "name_error", "not_implemented", "refused"}
)

// parseDNSServer reads a server as Clash writes it, such as "223.5.5.5",
// "tls://dns.example.com" or "https://1.1.1.1/dns-query#Proxy&h3=true". ok
// is false when the text is no server.
func parseDNSServer(raw string) (s dnsServer, ok bool) {
	s.Raw = raw
	text := strings.TrimSpace(raw)
	if ip, ok := readAddress(text); ok {
		s.Type, s.Host, s.Port = "udp", ip.String(), 53
		return s, true
	}
	switch {
	case text == "system":
		text = "system://"
	case !strings.Contains(text, "://"):
		text = "udp://" + text
	}
	u, err := url.Parse(text)
	if err != nil {
		return s, false
	}
	s.Type, s.Host = u.Scheme, u.Hostname()
	port, known := dnsPorts[u.Scheme]
	var unknown []string
	for part := range strings.SplitSeq(u.Fragment, "&") {
		key, value, isParam := strings.Cut(part, "=")
		switch {
		case part == "":
		case !isParam && known:
			s.Outbound = part
		case !isParam:
			// What has no port is reached in one way only.
			unknown = append(unknown, part)
		case key == interfaceParam && known && value != "":
			s.Interface = value
		case !dnsParam.MatchString(key):
			unknown = append(unknown, key)
		case key == "h3" && value == "true" && s.Type == "https":
			s.Type = "h3"
		}
	}
	if s.Outbound != "" && s.Interface != "" {
		// Either is all there is room for.
		s.Interface, unknown = "", append(unknown, interfaceParam)
	}
	s.Unknown = strings.Join(unknown, "、")
	switch s.Type {
	case "system":
		s.Host = ""
		return s, true
	case "dhcp":
		if s.Host == "system" {
			s.Type, s.Host = "system", ""
		}
		return s, s.Type == "system" || s.Host != ""
	case "rcode":
		return s, slices.Contains(rcodes, s.Host)
	case "ts", "tailscale":
		s.Type, s.Host = "tailscale", u.Host
		return s, s.Host != ""
	case "et", "easytier":
		s.Type, s.Host = "easytier", u.Host
		return s, s.Host != ""
	}
	if s.Port = port; u.Port() != "" {
		s.Port, _ = strconv.Atoi(u.Port())
	}
	return s, known && validPort(strconv.Itoa(s.Port), false) && (isAddress(s.Host) || rule.IsDomain(strings.ToLower(s.Host)))
}

// named is what people call a server: its address without what is about how
// to reach it.
func (s dnsServer) named() string {
	if s.Type == "system" {
		return "系统 DNS"
	}
	address, _, _ := strings.Cut(strings.TrimSpace(s.Raw), "#")
	if u, err := url.Parse(address); err == nil && u.User != nil {
		// Nobody has to see the password.
		u.User = nil
		return u.String()
	}
	return address
}

// throughRules is the text of a server with another outbound: whatever the
// rules say.
func throughRules(raw string) string {
	return withParts(raw, func(part string) string {
		if strings.Contains(part, "=") {
			return part
		}
		return byRules
	})
}

// onInterface is the text of a server the way Mihomo has it.
func onInterface(raw string) string {
	return withParts(raw, func(part string) string { return strings.TrimPrefix(part, interfaceParam+"=") })
}

// withParts changes what is behind the address of a server.
func withParts(raw string, change func(part string) string) string {
	address, fragment, ok := strings.Cut(raw, "#")
	if !ok {
		return raw
	}
	parts := strings.Split(fragment, "&")
	for i, part := range parts {
		parts[i] = change(part)
	}
	return address + "#" + strings.Join(parts, "&")
}

// disjoint leaves each name to one of the entries of a mapping, as Mihomo
// would have the later one win, or in hosts either of them. "+.a.test" stands
// for a.test and for .a.test, which is all below it: an entry for one of these
// alone is closer. Of two that are alike the later one counts. But a name in
// front of a category is found before all that is behind that.
func disjoint(entries []*yaml.Node) (out []*yaml.Node) {
	category := func(i int) bool {
		kind, _ := cutKind(entries[i].Value)
		return kind != ""
	}
	// owner has the entry each name belongs to.
	owner := map[string]int{}
	for start := 0; start < len(entries); start += 2 {
		end := start
		for end < len(entries) && !category(end) {
			end += 2
		}
		for _, alone := range []bool{false, true} {
			for i := start; i < end; i += 2 {
				for name := range strings.SplitSeq(entries[i].Value, ",") {
					names := []string{name}
					below, both := strings.CutPrefix(name, "+.")
					if both {
						names = []string{below, "." + below}
					}
					for _, name := range names {
						if was, ok := owner[name]; both != alone && (!ok || was >= start) {
							owner[name] = i
						}
					}
				}
			}
		}
		start = end
	}
	for i := 0; i < len(entries); i += 2 {
		if !category(i) {
			var left []string
			for name := range strings.SplitSeq(entries[i].Value, ",") {
				below, both := strings.CutPrefix(name, "+.")
				switch {
				case both && owner[below] == i && owner["."+below] == i:
					left = append(left, name)
				case both && owner[below] == i:
					left = append(left, below)
				case both && owner["."+below] == i:
					left = append(left, "."+below)
				case !both && owner[name] == i:
					left = append(left, name)
				}
			}
			if len(left) == 0 {
				continue
			}
			entries[i].Value = strings.Join(left, ",")
		}
		out = append(out, entries[i:i+2]...)
	}
	return out
}

// closeness orders rules on plain names the way Mihomo looks names up; "" for
// any other rule. From the last label to the first, one that is written comes
// before a wildcard, and that before the end of a name that stands for its
// subdomains.
func closeness(r rule.Rule) string {
	switch r.Type {
	case rule.Domain, rule.DomainSuffix, rule.DomainPattern:
	default:
		return ""
	}
	name := strings.TrimPrefix(strings.TrimPrefix(r.Value, "+"), ".")
	var out strings.Builder
	for _, label := range slices.Backward(strings.Split(name, ".")) {
		if label == "*" {
			out.WriteByte('b')
		} else {
			out.WriteByte('a')
		}
	}
	switch {
	case r.Type == rule.DomainSuffix || strings.HasPrefix(r.Value, "+"):
		out.WriteByte('e')
	case name != r.Value:
		out.WriteByte('d')
	default:
		out.WriteByte('c')
	}
	return out.String()
}
