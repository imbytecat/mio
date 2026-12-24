package profile

import (
	"cmp"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/rule"
)

// What a config says about names and servers in terms every target can
// render from.

// domainRule reads an entry of a Clash domain list.
func domainRule(entry string) rule.Rule {
	entry = rule.ASCII(strings.ToLower(entry))
	if rest, ok := strings.CutPrefix(entry, "+."); ok && !strings.Contains(rest, "*") {
		return rule.Rule{Type: rule.DomainSuffix, Value: rest}
	}
	if strings.Contains(entry, "*") || strings.HasPrefix(entry, ".") {
		return rule.Rule{Type: rule.DomainPattern, Value: entry}
	}
	return rule.Rule{Type: rule.Domain, Value: entry}
}

// DomainRules reads a list of names as DNS settings write them: domains
// with Clash's wildcards, "geosite:cn" and "rule-set:name", several of one
// kind separated by commas.
func DomainRules(entries ...string) []rule.Rule {
	var out []rule.Rule
	for _, e := range entries {
		kind, names := cutKind(e)
		for v := range strings.SplitSeq(names, ",") {
			switch v = strings.TrimSpace(v); {
			case v == "":
			case kind != "":
				out = append(out, rule.Rule{Type: kind, Value: v})
			default:
				out = append(out, domainRule(v))
			}
		}
	}
	return out
}

// cutKind takes the kind off names such as "geosite:cn", as the type of the
// rule for them; "" for names of their own.
func cutKind(entry string) (kind, names string) {
	if at := strings.Index(entry, ":"); at >= 0 {
		if kind := strings.ToUpper(entry[:at]); kind == "GEOSITE" || kind == "RULE-SET" {
			return kind, entry[at+1:]
		}
	}
	return "", entry
}

// FakeIP reports whether names get fake addresses.
func (d DNS) FakeIP() bool { return d.Enable && d.EnhancedMode == "fake-ip" }

// ResolvesIPv6 reports whether names get IPv6 addresses.
func (s Settings) ResolvesIPv6() bool { return On(s.IPv6, true) && (s.DNS.IPv6 || !s.DNS.Enable) }

// Names are those the main servers cannot be trusted with.
func (f FallbackFilter) Names() []rule.Rule {
	out := DomainRules(f.Domain...)
	for _, code := range f.GeoSite {
		out = append(out, rule.Rule{Type: "GEOSITE", Value: code})
	}
	return out
}

// FakeRule says whether names get a fake address.
type FakeRule struct {
	rule.Rule
	Fake bool
}

// FakeRules reads which names get a fake address, first match first. The
// last rule matches everything.
func (d DNS) FakeRules() []FakeRule {
	var out []FakeRule
	if d.FakeIPFilterMode == "rule" {
		for _, line := range d.FakeIPFilter {
			r := ParseRule(line)
			if r.Err == "" {
				out = append(out, FakeRule{r.Condition, strings.EqualFold(r.Target, "fake-ip")})
			}
			if r.Type == "MATCH" {
				return out
			}
		}
		return append(out, FakeRule{rule.Rule{Type: rule.Match}, true})
	}
	filter := d.FakeIPFilter
	if filter == nil {
		filter = defaultFakeIPFilter
	}
	listed := d.FakeIPFilterMode == "whitelist"
	for _, r := range DomainRules(filter...) {
		out = append(out, FakeRule{r, listed})
	}
	return append(out, FakeRule{rule.Rule{Type: rule.Match}, !listed})
}

// Mihomo's, for configs that do not say: Windows checks its connection
// with these.
var defaultFakeIPFilter = []string{"dns.msftncsi.com", "www.msftncsi.com", "www.msftconnecttest.com"}

// DNSServer is an upstream DNS server.
type DNSServer struct {
	// Type is udp, tcp, tls, https, h3, quic, system, dhcp or rcode, or one
	// of mihomoServers.
	Type string
	// Host is an address or a name; the interface of dhcp, the code of
	// rcode.
	Host string
	Port int
	// Path and Login ("user:password") are for servers over HTTP.
	Path, Login string
	// Outbound is what the server is reached through: "" directly, ByRules
	// as the rules say, or an outbound.
	Outbound string
	// SkipVerify accepts any certificate.
	SkipVerify bool
	// Extra names the other parameters, which only Mihomo has, such as ecs.
	Extra string
	// Raw is the server as written.
	Raw string
}

// ByRules is the outbound of a server reached as the rules say.
const ByRules = "RULES"

// IsAddress reports whether the server is given by its address, which needs
// no other server to find it.
func (s DNSServer) IsAddress() bool {
	_, err := netip.ParseAddr(s.Host)
	return err == nil
}

// bootstraps reports whether the server can be asked for the names of others.
func (s DNSServer) bootstraps() bool { return s.IsAddress() || s.Type == "system" }

var (
	dnsPorts = map[string]int{"udp": 53, "tcp": 53, "tls": 853, "quic": 853, "http": 80, "https": 443}
	// Servers only Mihomo can ask: DNS over plain HTTP, and the servers of
	// two kinds of its nodes.
	mihomoServers = []string{"http", "tailscale", "easytier"}
	// What an rcode server can answer.
	rcodes = []string{"success", "format_error", "server_failure", "name_error", "not_implemented", "refused"}
)

// ParseDNSServer reads a server as Clash writes it, such as "223.5.5.5",
// "tls://dns.example.com" or "https://1.1.1.1/dns-query#Proxy&h3=true". ok
// is false when the text is no server.
func ParseDNSServer(raw string) (s DNSServer, ok bool) {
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
		s.Type = "tailscale"
		return s, s.Host != ""
	case "et", "easytier":
		s.Type = "easytier"
		return s, s.Host != ""
	}
	var extra []string
	for part := range strings.SplitSeq(u.Fragment, "&") {
		key, value, isParam := strings.Cut(part, "=")
		switch {
		case !isParam:
			s.Outbound = cmp.Or(part, s.Outbound)
		case key == "h3":
			if value == "true" && s.Type == "https" {
				s.Type = "h3"
			}
		case key == "skip-cert-verify":
			s.SkipVerify = value == "true"
		case value != "" && value != "false":
			extra = append(extra, key)
		}
	}
	s.Extra = strings.Join(extra, "、")
	if u.Scheme == "https" || u.Scheme == "http" {
		s.Path = cmp.Or(u.Path, "/dns-query")
		if password, _ := u.User.Password(); u.User != nil {
			s.Login = u.User.Username() + ":" + password
		}
	}
	port, known := dnsPorts[u.Scheme]
	if s.Port = port; u.Port() != "" {
		s.Port, _ = strconv.Atoi(u.Port())
	}
	return s, known && validPort(strconv.Itoa(s.Port), false) && (isAddress(s.Host) || rule.IsDomain(strings.ToLower(s.Host)))
}

// DNSServers are the servers of a config by what they are asked for.
type DNSServers struct {
	// Main answers what no other servers are for.
	Main []DNSServer
	// Policy servers answer for some names. The first policy with a name
	// has it.
	Policy []DNSPolicy
	// Fallback servers answer what Main cannot be trusted with, see
	// FallbackFilter.
	Fallback []DNSServer
	// Direct servers answer for connections without a proxy, Nodes for the
	// servers of nodes, and Bootstrap for the names of the other servers.
	// There are always some to bootstrap; without the others, names are
	// resolved like any other.
	Direct, Nodes, Bootstrap []DNSServer
	// Skipped are servers only Mihomo can ask.
	Skipped []string
}

// DNSPolicy says who answers for some names.
type DNSPolicy struct {
	Names   []rule.Rule
	Servers []DNSServer
}

// Mihomo's, for configs that do not say.
var (
	defaultNameserver = []string{"https://doh.pub/dns-query", "tls://223.5.5.5:853"}
	defaultBootstrap  = []string{"114.114.114.114", "223.5.5.5", "8.8.8.8", "1.0.0.1"}
)

// Servers reads the servers with the general DNS settings applied. Without
// DNS settings, the device's own server answers everything.
func (d DNS) Servers() DNSServers {
	var out DNSServers
	if !d.Enable {
		out.Main = []DNSServer{{Type: "system", Raw: "system"}}
		out.Bootstrap = out.Main
		return out
	}
	read := func(list []string, byRules bool) []DNSServer {
		var servers []DNSServer
		for _, raw := range list {
			s, ok := ParseDNSServer(raw)
			if !ok || slices.Contains(mihomoServers, s.Type) {
				out.Skipped = append(out.Skipped, raw)
				continue
			}
			if s.Outbound == "" && byRules && d.RespectRules {
				s.Outbound = ByRules
			}
			if s.Type == "https" && d.PreferH3 {
				s.Type = "h3"
			}
			servers = append(servers, s)
		}
		return servers
	}
	orElse := func(list, def []string) []string {
		if len(list) == 0 {
			return def
		}
		return list
	}
	out.Main = read(orElse(d.Nameserver, defaultNameserver), true)
	for _, e := range d.Policy {
		if servers := read(e.Values, true); len(servers) > 0 {
			out.Policy = append(out.Policy, DNSPolicy{DomainRules(e.Key), servers})
		}
	}
	out.Policy = closestFirst(out.Policy)
	out.Fallback = read(d.Fallback, true)
	out.Direct = read(d.Direct, false)
	out.Nodes = read(d.ProxyServer, false)
	for _, s := range read(orElse(d.Default, defaultBootstrap), false) {
		if s.bootstraps() {
			out.Bootstrap = append(out.Bootstrap, s)
		}
	}
	system := []DNSServer{{Type: "system", Raw: "system"}}
	if len(out.Main) == 0 {
		out.Main = system
	}
	if len(out.Bootstrap) == 0 {
		out.Bootstrap = system
	}
	return out
}

// closestFirst puts policies for plain names in the order Clash looks them
// up: whatever the order they are written in, the closest name wins, such as
// a.example.com over +.example.com. Categories and rule sets stay in place.
func closestFirst(list []DNSPolicy) []DNSPolicy {
	var out []DNSPolicy
	for len(list) > 0 {
		end := slices.IndexFunc(list, func(p DNSPolicy) bool {
			return slices.ContainsFunc(p.Names, func(r rule.Rule) bool { return closeness(r) == 0 })
		})
		if end < 0 {
			end = len(list)
		}
		if run := list[:end]; overlap(run) {
			out = append(out, byCloseness(run)...)
		} else {
			out = append(out, run...)
		}
		if end < len(list) {
			out = append(out, list[end])
			end++
		}
		list = list[end:]
	}
	return out
}

// closeness tells how much of a name a rule says; 0 for a rule that is not
// on a plain name.
func closeness(r rule.Rule) int {
	switch r.Type {
	case rule.Domain, rule.DomainSuffix, rule.DomainPattern:
	default:
		return 0
	}
	name := strings.TrimPrefix(strings.TrimPrefix(r.Value, "+"), ".")
	n := 2 * (strings.Count(name, ".") + 1)
	if r.Type == rule.Domain {
		n++
	}
	return n
}

// overlap reports whether a policy is for names an earlier one, of which
// more names are, has as well.
func overlap(list []DNSPolicy) bool {
	earlier := map[string]bool{}
	for i, p := range list {
		for _, r := range p.Names {
			if strings.Contains(r.Value, "*") {
				if len(list) > 1 {
					return true
				}
				continue
			}
			for name := strings.TrimPrefix(r.Value, "."); name != ""; _, name, _ = strings.Cut(name, ".") {
				if earlier[name] {
					return true
				}
			}
		}
		if i+1 == len(list) {
			break
		}
		for _, r := range p.Names {
			if r.Type != rule.Domain {
				earlier[strings.TrimPrefix(r.Value, ".")] = true
			}
		}
	}
	return false
}

// byCloseness takes policies apart by how close their names are.
func byCloseness(list []DNSPolicy) []DNSPolicy {
	type part struct {
		DNSPolicy
		closeness int
	}
	var parts []part
	for _, p := range list {
		at := map[int]int{}
		for _, r := range p.Names {
			n := closeness(r)
			i, ok := at[n]
			if !ok {
				i = len(parts)
				at[n] = i
				parts = append(parts, part{DNSPolicy{Servers: p.Servers}, n})
			}
			parts[i].Names = append(parts[i].Names, r)
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return b.closeness - a.closeness })
	out := make([]DNSPolicy, len(parts))
	for i, p := range parts {
		out[i] = p.DNSPolicy
	}
	return out
}

// Resolves reports whether clients look up the address of a name for a rule.
func (p *Plan) Resolves(r rule.Rule) bool {
	if set := p.Set(r.Value); r.Type == "RULE-SET" && set != nil {
		return set.Resolves() && !r.NoResolve
	}
	return resolves(r) || slices.ContainsFunc(r.Rules, p.Resolves)
}

// Route tells the outbound a connection of the device itself takes, as far
// as the rules say without the device. The answer is a name the rules use.
func (p *Plan) Route(host string, port int) string {
	q := rule.Query{Host: rule.ASCII(strings.ToLower(host)), Port: uint16(port), Network: "tcp"}
	if ip, err := netip.ParseAddr(host); err == nil {
		q.Host, q.IP = "", ip
	}
	src := p.src
	src.RuleSet = func(rp RuleProvider) (*RuleSet, error) { return p.Set(rp.Name).RuleSet, nil }
	e := &evaluator{q: q, config: p.config, src: src}
	for _, r := range p.Rules {
		if e.eval(r.Rule).v == hit {
			return r.Outbound
		}
	}
	return "DIRECT"
}
