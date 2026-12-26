package profile

import (
	"cmp"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
)

// What a config says about names and servers in terms every target can
// render from.

// domainRule reads an entry of a Clash domain list.
func domainRule(entry string) rule.Rule {
	entry = idn.ASCII(strings.ToLower(entry))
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
				out = append(out, FakeRule{r.Condition, strings.EqualFold(r.Outbound, "fake-ip")})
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
	// Type is udp, tcp, tls, https, h3, quic, system, dhcp or rcode, or http,
	// tailscale or easytier, see OnlyMihomo.
	Type string
	// Host is an address or a name; the interface of dhcp, the code of
	// rcode, the node of tailscale and easytier.
	Host string
	Port int
	// Path and Login ("user:password") are for servers over HTTP.
	Path, Login string
	// Outbound is what the server is reached through: "" directly, ByRules
	// as the rules say, or an outbound.
	Outbound string
	// SkipVerify accepts any certificate.
	SkipVerify bool
	// Extra names the other parameters, which only Mihomo has, such as ecs,
	// and Unknown those that nobody knows.
	Extra, Unknown string
	// Raw is the server as written.
	Raw string
}

// ByRules is the outbound of a server reached as the rules say.
const ByRules = "RULES"

// OnlyMihomo reports whether no other client asks such a server on its own:
// one over plain HTTP, or that of a network one of the nodes is in.
func (s DNSServer) OnlyMihomo() bool { return s.Type == "http" || s.OfNode() }

// OfNode reports whether the server is that of a network, which is asked
// through the node that is in it.
func (s DNSServer) OfNode() bool { return s.Type == "tailscale" || s.Type == "easytier" }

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
	// What Mihomo can be told about a server beside what every client can.
	mihomoParam = regexp.MustCompile(`^(ecs|ecs-override|name-cert-verify|disable-reuse|disable-ipv[46]|disable-qtype-\d+)$`)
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
	port, known := dnsPorts[u.Scheme]
	var extra, unknown []string
	for part := range strings.SplitSeq(u.Fragment, "&") {
		key, value, isParam := strings.Cut(part, "=")
		switch {
		case part == "":
		case !isParam && known:
			s.Outbound = part
		case !isParam:
			// What has no port is reached in one way only.
			unknown = append(unknown, part)
		case key == "h3":
			if value == "true" && s.Type == "https" {
				s.Type = "h3"
			}
		case key == "skip-cert-verify":
			s.SkipVerify = value == "true"
		case !mihomoParam.MatchString(key):
			unknown = append(unknown, key)
		case value != "" && value != "false":
			extra = append(extra, key)
		}
	}
	s.Extra, s.Unknown = strings.Join(extra, "、"), strings.Join(unknown, "、")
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
	if u.Scheme == "https" || u.Scheme == "http" {
		s.Path = cmp.Or(u.Path, "/dns-query")
		if password, _ := u.User.Password(); u.User != nil {
			s.Login = u.User.Username() + ":" + password
		}
	}
	if s.Port = port; u.Port() != "" {
		s.Port, _ = strconv.Atoi(u.Port())
	}
	return s, known && validPort(strconv.Itoa(s.Port), false) && (isAddress(s.Host) || rule.IsDomain(strings.ToLower(s.Host)))
}

// byRules is the text of a server with another outbound: whatever the rules
// say.
func byRules(raw string) string {
	address, fragment, _ := strings.Cut(raw, "#")
	parts := strings.Split(fragment, "&")
	for i, part := range parts {
		if !strings.Contains(part, "=") {
			parts[i] = ByRules
		}
	}
	return address + "#" + strings.Join(parts, "&")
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
	// servers of nodes, see NodeServers, and Bootstrap for the names of the
	// other servers. There are always some to bootstrap; without the others,
	// names are resolved like any other.
	Direct, Nodes, Bootstrap []DNSServer
	// Skipped are the servers left out, as written.
	Skipped []string
}

// DNSPolicy says who answers for some names.
type DNSPolicy struct {
	Names   []rule.Rule
	Servers []DNSServer
}

// Any reports whether one of the servers is of a type.
func (s DNSServers) Any(typ string) bool {
	lists := [][]DNSServer{s.Main, s.Fallback, s.Direct, s.Nodes, s.Bootstrap}
	for _, p := range s.Policy {
		lists = append(lists, p.Servers)
	}
	return slices.ContainsFunc(slices.Concat(lists...), func(srv DNSServer) bool { return srv.Type == typ })
}

// Mihomo's, for configs that do not say.
var (
	defaultNameserver = []string{"https://doh.pub/dns-query", "tls://223.5.5.5:853"}
	defaultBootstrap  = []string{"114.114.114.114", "223.5.5.5", "8.8.8.8", "1.0.0.1"}
)

// Servers reads the servers with the general DNS settings applied, but for
// those a client cannot ask, if it says so. Without DNS settings, the device's
// own server answers everything.
func (d DNS) Servers(cannot func(DNSServer) bool) DNSServers {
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
			if !ok || cannot != nil && cannot(s) {
				out.Skipped = append(out.Skipped, raw)
				continue
			}
			// The device's own server and the like are not reached over a port.
			if s.Outbound == "" && byRules && d.RespectRules && s.Port > 0 {
				s.Outbound = ByRules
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

// closestFirst puts policies for plain names in the order Clash looks them
// up: whatever the order they are written in, the closest name wins, such as
// a.example.com over +.example.com. Categories and rule sets stay in place.
func closestFirst(list []DNSPolicy) []DNSPolicy {
	var out []DNSPolicy
	for len(list) > 0 {
		end := slices.IndexFunc(list, func(p DNSPolicy) bool {
			return slices.ContainsFunc(p.Names, func(r rule.Rule) bool { return closeness(r) == "" })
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
		closeness string
	}
	var parts []part
	for _, p := range list {
		at := map[string]int{}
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
	slices.SortStableFunc(parts, func(a, b part) int { return strings.Compare(a.closeness, b.closeness) })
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
	if len(r.Rules) > 0 {
		return slices.ContainsFunc(r.Rules, p.Resolves)
	}
	return r.Resolves()
}

// connection compares rules with a connection of the client itself.
func (p *Plan) connection(network, host string, port int) *evaluator {
	e := &evaluator{host: idn.ASCII(strings.ToLower(host)), port: uint16(port), network: network, config: p.config, src: p.src, own: true}
	if ip, err := netip.ParseAddr(host); err == nil {
		e.host, e.addresses = "", []netip.Addr{ip.Unmap()}
	}
	e.src.RuleSet = func(rp RuleProvider) (*ruleset.Set, error) { return p.Set(rp.Name).Set, nil }
	return e
}

// Turn is a rule that depends on an address nobody knows here, and where the
// connections go when it does not come out as it was taken to.
type Turn struct {
	Rule     PlannedRule
	Outbound string
}

// Route tells the outbound the rules have for the connections to a DNS server.
// The device looks up the name of one before, so the rules on addresses count.
// While its address is not known, it is taken for one that none of them names;
// turns are where it would go with another one.
func (p *Plan) Route(srv DNSServer) (outbound string, turns []Turn) {
	network := "tcp"
	if slices.Contains([]string{"udp", "quic", "h3"}, srv.Type) {
		network = "udp"
	}
	e := p.connection(network, srv.Host, srv.Port)
	if e.host != "" {
		for _, text := range p.HostAddresses()(srv.Host) {
			ip, _ := netip.ParseAddr(text)
			e.addresses = append(e.addresses, ip.Unmap())
		}
		e.resolved, e.unlisted = true, true
	}
	var taken PlannedRule
	for _, r := range p.Rules {
		if skips, _ := p.ways.skips(r.Outbound, network); skips.v == hit {
			continue
		}
		o := e.eval(r.Rule)
		open := o.reason == needsAddress
		switch {
		case o.v != hit && !open:
			continue
		case outbound != "":
			turns = append(turns, Turn{taken, r.Outbound})
		case o.v != hit:
			turns = append(turns, Turn{r, r.Outbound})
		default:
			outbound, taken = r.Outbound, r
		}
		if o.v == hit && !open {
			return outbound, turns
		}
	}
	if outbound == "" {
		return "DIRECT", turns
	}
	return outbound, append(turns, Turn{taken, "DIRECT"})
}

// NodeServers are the servers to ask where a node is: those there are for
// nodes, or else whoever answers for its host like for any other. after are
// asked next when that answer is not to be trusted.
func (p *Plan) NodeServers(from DNSServers, host string) (servers, after []DNSServer) {
	if len(from.Nodes) > 0 {
		return from.Nodes, nil
	}
	e := p.connection("", host, 0)
	for _, policy := range from.Policy {
		if slices.ContainsFunc(policy.Names, func(r rule.Rule) bool { return e.eval(r).v == hit }) {
			return policy.Servers, nil
		}
	}
	return from.Main, from.Fallback
}
