package target

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// DNS for sing-box, which picks the server for a name by rules. Its rules
// can also ask first and judge the answer, which is all it takes to resolve
// names as Mihomo does: ask several servers and take the first answer, turn
// to others when an answer cannot be trusted, and tell by the address of a
// name where its connections will go.

// dnsServer is a server with the tag rules use for it.
type dnsServer struct {
	tag string
	profile.DNSServer
}

// noServers notes the servers a client cannot ask, or not the way the profile
// wants.
func (n *notes) noServers(set profile.DNS, from profile.DNSServers) {
	for _, raw := range from.Skipped {
		n.lost(n.target.ID+" 不支持 DNS 服务器「"+raw+"」，已跳过", "dns")
	}
	if set.PreferH3 && from.Any("https") {
		n.changed(n.target.ID+" 不会在 HTTP/3 不可用时改用 HTTP/2，因此 DoH 服务器都使用 HTTP/2。确定支持 HTTP/3 的，可以在地址后面写 #h3=true", "dns", "prefer-h3")
	}
}

// noExtra notes what a client cannot do with a server.
func (n *notes) noExtra(srv profile.DNSServer) {
	if srv.Extra != "" {
		n.lost(fmt.Sprintf("DNS 服务器「%s」的参数 %s 只有 Mihomo 支持，%s 会忽略它", cmp.Or(srv.Host, srv.Type), srv.Extra, n.target.ID), "dns")
	}
}

// Why nodes are not found by the servers that should do it.
const (
	behindNodes         = "原本负责解析的 DNS 服务器要经过代理，连接节点之前无法使用"
	fallbackBehindNodes = "备用的 DNS 服务器（fallback）要经过代理，连接节点之前无法使用"
	ofTheDevice         = "dae 自己查询时不能使用系统或 DHCP 提供的 DNS"
)

// finds notes who is asked where nodes are instead.
func (n *notes) finds(server, reason string) {
	n.changed("节点的域名由 "+server+" 解析："+reason+"。可以在「代理节点 DNS」中填写能直连的服务器", "dns", "proxy-server-nameserver")
}

// called is a server the way it is written, less what it is reached through
// and the password: names of servers are in notes and logs.
func called(srv profile.DNSServer) string {
	if srv.OfNode() {
		return srv.Type + "://" + srv.Host
	}
	name, _, _ := strings.Cut(srv.Raw, "#")
	if _, rest, ok := strings.Cut(name, "@"); ok {
		return "https://" + rest
	}
	return name
}

// tagOf finds a server, however it was written; "" when it is not there
// yet.
func tagOf(servers []dnsServer, srv profile.DNSServer) string {
	for _, known := range servers {
		if known.Raw = srv.Raw; known.DNSServer == srv {
			return known.tag
		}
	}
	return ""
}

// server gives the tag of a server, which goes into the file the first
// time.
func (s *singbox) server(srv profile.DNSServer) string {
	if tag := tagOf(s.servers, srv); tag != "" {
		return tag
	}
	tag := s.serverTags.Own(called(srv))
	s.servers = append(s.servers, dnsServer{tag, srv})
	s.noExtra(srv)
	return tag
}

// detour is the outbound a server is reached through; "" for none.
func (s *singbox) detour(srv profile.DNSServer) string {
	out := srv.Outbound
	if out == profile.ByRules {
		out, _ = s.plan.Route(srv)
	}
	if s.straight(out) {
		return ""
	}
	return out
}

// near reports whether a server is reached without a proxy, so that it can be
// asked for the servers of proxies.
func (s *singbox) near(srv profile.DNSServer) bool {
	return srv.Type != "rcode" && !srv.OfNode() && s.detour(srv) == ""
}

// direct finds the first server near.
func (s *singbox) direct(lists ...[]profile.DNSServer) profile.DNSServer {
	for _, list := range lists {
		if i := slices.IndexFunc(list, s.near); i >= 0 {
			return list[i]
		}
	}
	return profile.DNSServer{Type: "system", Raw: "system"}
}

// finder is the server to ask where nodes are: the first in a list that does
// not take one of them to reach, or else one that is there for any name.
func (s *singbox) finder(servers []profile.DNSServer) string {
	return s.server(s.direct(servers, s.dnsFrom.Main, s.dnsFrom.Bootstrap))
}

// serverNode writes a server.
func (s *singbox) serverNode(srv dnsServer) *yaml.Node {
	switch srv.Type {
	case "system":
		return obj("type", "local", "tag", srv.tag)
	case "dhcp":
		return obj("type", "dhcp", "tag", srv.tag, "interface", srv.Host)
	case "tailscale":
		// Mihomo has it answer for other names, too.
		return obj("type", "tailscale", "tag", srv.tag, "endpoint", srv.Host, "accept_default_resolvers", true)
	}
	ports := map[string]int{"udp": 53, "tcp": 53, "tls": 853, "quic": 853, "https": 443, "h3": 443}
	out := obj("type", srv.Type, "tag", srv.tag, "server", srv.Host, "server_port", when(srv.Port != ports[srv.Type], srv.Port),
		"path", when(srv.Path != "/dns-query", srv.Path), "tls", when(srv.SkipVerify, obj("insecure", true)))
	if srv.Login != "" {
		put(out, "headers", obj("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(srv.Login))))
	}
	if !srv.IsAddress() {
		finder := s.hosts.server(srv.Host)
		if finder == "" {
			finder = s.server(s.direct(s.dnsFrom.Bootstrap))
		}
		put(out, "domain_resolver", finder)
	}
	detour := s.detour(srv.DNSServer)
	switch {
	case detour == "":
	case s.tags.Has(detour):
		put(out, "detour", detour)
	default:
		s.changed(fmt.Sprintf("DNS 服务器「%s」的出口「%s」在 sing-box 里不可用，已改为直连", srv.Host, detour), "dns")
		return out
	}
	if srv.Outbound == profile.ByRules {
		s.settled(srv.DNSServer, detour)
	}
	return out
}

// settled notes that the way to a server is always the same here, when the
// rules have both, one through a proxy and one without, depending on its
// address.
func (s *singbox) settled(srv profile.DNSServer, detour string) {
	direct := detour == "" || s.unproxied(s.lands(detour))
	_, turns := s.plan.Route(srv)
	i := slices.IndexFunc(turns, func(t profile.Turn) bool {
		end := s.lands(t.Outbound)
		return s.unproxied(end) != direct && canonical(end) != reject && (!direct || s.tags.Has(t.Outbound))
	})
	if i < 0 {
		return
	}
	way, other := "经过「"+detour+"」。需要直连", "DIRECT"
	if direct {
		way, other = "直连。需要代理", turns[i].Outbound
	}
	s.changed(fmt.Sprintf("DNS 服务器「%s」是否直连取决于它的 IP（%s）。sing-box 不会先解析再选择，固定%s时，在地址后面加上 #%s",
		srv.Host, turns[i].Rule.Line, way, other), "dns", "respect-rules")
}

// dnsRule adds a rule for the queries a condition matches.
func (s *singbox) dnsRule(c clause, action ...any) {
	s.dnsRules = append(s.dnsRules, put(c.node(), action...))
}

// queries matches some types of queries.
func queries(types ...string) clause { return has(seesName, "query_type", types...) }

var rcodes = map[string]string{"success": "NOERROR", "format_error": "FORMERR", "server_failure": "SERVFAIL",
	"name_error": "NXDOMAIN", "not_implemented": "NOTIMP", "refused": "REFUSED"}

// fixed reports whether a list says what to answer instead of whom to ask.
func fixed(servers []profile.DNSServer) bool { return len(servers) == 1 && servers[0].Type == "rcode" }

// ask answers the queries a condition matches from a list of servers. All
// of them are asked, and the first answer wins that is not a failure.
func (s *singbox) ask(c clause, servers []profile.DNSServer) {
	if fixed(servers) {
		s.dnsRule(c, "action", "predefined", "rcode", rcodes[servers[0].Host])
		return
	}
	tags := s.asked(servers)
	if len(tags) == 1 {
		s.dnsRule(c, "server", tags[0])
		return
	}
	for _, answer := range s.evaluate(c, tags) {
		s.dnsRule(says("NOERROR", answer), "action", "respond", "race", true)
		s.dnsRule(says("NXDOMAIN", answer), "action", "respond", "race", true)
	}
	s.raced = true
	// None of them answered. Names of another list must not end up here.
	s.dnsRule(c, "action", "predefined", "rcode", "SERVFAIL")
}

// asked are the tags of the servers in a list that can be asked; the
// others only say what to answer.
func (s *singbox) asked(servers []profile.DNSServer) []string {
	var tags []string
	for _, srv := range servers {
		if srv.Type != "rcode" {
			tags = append(tags, s.server(srv))
		}
	}
	if len(tags) == 0 {
		tags = []string{s.server(s.direct())}
	}
	return tags
}

// evaluate asks servers for rules to look at their answers, and gives the
// tags of these.
func (s *singbox) evaluate(c clause, servers []string) []string {
	s.lists++
	out := make([]string, len(servers))
	for i, srv := range servers {
		out[i] = fmt.Sprintf("%d-%d", s.lists, i+1)
		s.dnsRule(c, "action", "evaluate", "server", srv, "tag", out[i],
			// Without waiting for what others were asked before.
			"speculative", when(s.raced, true))
	}
	return out
}

// weigh asks one server for rules to look at its answer, which has no tag.
func (s *singbox) weigh(c clause, server string) {
	s.dnsRule(c, "action", "evaluate", "server", server, "speculative", when(s.raced, true))
}

// names puts a list of names into one condition. It is empty when sing-box
// knows none of them.
func (s *singbox) names(list []rule.Rule, path ...any) (clause, error) {
	var out []clause
	lost := s.refused()
	for _, r := range list {
		clauses, err := s.clauses(r, false)
		if errors.As(err, new(errUnable)) {
			lost.add(r.String(), err, path...)
			continue
		}
		if err != nil {
			return clause{}, err
		}
		for _, c := range clauses {
			if c.sees == seesName {
				out = append(out, c)
			}
		}
	}
	lost.report("DNS 设置：", "项")
	if len(out) == 0 {
		return clause{}, nil
	}
	return anyOf(out...), nil
}

// policy is a list of names with the servers that answer for them.
type policy struct {
	clause
	servers []profile.DNSServer
}

func (s *singbox) dns() (*yaml.Node, error) {
	d := s.plan.Settings.DNS
	from := s.dnsFrom
	s.noServers(d, from)
	if len(from.Nodes) > 1 {
		s.changed("sing-box 只向一个 DNS 服务器查询节点的地址：填写了多个时，只使用第一个直连的", "dns", "proxy-server-nameserver")
	}
	if len(from.Direct) > 1 {
		s.changed("sing-box 只向一个 DNS 服务器查询直连域名的地址：填写了多个时，只使用第一个", "dns", "direct-nameserver")
	}
	if err := s.ownHosts(); err != nil {
		return nil, err
	}
	var policies []policy
	for _, p := range from.Policy {
		c, err := s.names(p.Names, "dns", "nameserver-policy")
		if err != nil {
			return nil, err
		}
		if !c.empty() {
			policies = append(policies, policy{c, p.Servers})
		}
	}
	main := s.first(from.Main)
	other, err := s.fallback()
	if err != nil {
		return nil, err
	}
	var fake *yaml.Node
	ipv6, allFake := s.plan.Settings.ResolvesIPv6(), false
	if d.FakeIP() {
		fake = obj("type", "fakeip", "tag", s.serverTags.Own("fakeip"), "inet4_range", d.FakeIPRange,
			"inet6_range", when(ipv6, d.FakeIPRange6))
		fakes, err := s.fakeNames()
		if err != nil {
			return nil, err
		}
		if fakes != nil {
			if err := s.fakeAddresses(*fakes, tree.Lookup(fake, "tag").Value, policies, other); err != nil {
				return nil, err
			}
			allFake = fakes.empty()
		}
	}
	for _, p := range policies {
		s.ask(p.clause, p.servers)
	}
	if !allFake {
		if err := s.directNames(other != nil); err != nil {
			return nil, err
		}
	}
	if other != nil {
		addresses := queries("A", "AAAA")
		if !other.names.empty() {
			s.ask(allOf(addresses, other.names), other.servers)
		}
		s.weigh(addresses, main)
		s.dnsRule(other.trusted.response(""), "action", "respond")
		s.ask(addresses, other.servers)
	}
	if len(from.Main) > 1 {
		s.ask(clause{}, from.Main)
		// The last resort is the default server, not a failure.
		s.dnsRules = s.dnsRules[:len(s.dnsRules)-1]
	}
	for _, r := range s.plan.Rules {
		// The way there asks them as well.
		s.finderBehind(canonical(r.Outbound))
	}
	var servers []*yaml.Node
	for i := 0; i < len(s.servers); i++ {
		// One with a name brings the server that finds it.
		servers = append(servers, s.serverNode(s.servers[i]))
	}
	for _, special := range []*yaml.Node{fake, s.hosts.node()} {
		if special != nil {
			servers = append(servers, special)
		}
	}
	return obj("servers", servers, "rules", s.dnsRules, "final", main, "strategy", when(!ipv6, "ipv4_only"),
		// The names of addresses that are not fake, for rules on names.
		"reverse_mapping", true), nil
}

// directNames asks a server of their own for names whose connections go
// without a proxy, as far as rules tell by the name: what it answers is where
// these go. fallback says that others would judge the answers of the main one.
func (s *singbox) directNames(fallback bool) error {
	from := s.dnsFrom
	if len(from.Direct) == 0 || len(from.Main) == 1 && !fallback && s.finderOfDirect() == s.first(from.Main) {
		return nil
	}
	// The names of the rules for other outbounds stay as they are.
	var direct, others []clause
	ask := func(c clause) {
		s.dnsRule(allOf(c, except(others)), "server", s.finderOfDirect())
		direct = nil
	}
	for _, r := range s.plan.Rules {
		if r.Outbound == pass {
			continue
		}
		unproxied := s.unproxied(s.lands(r.Outbound))
		if r.Type == rule.Match {
			if unproxied {
				ask(clause{})
			}
			break
		}
		list, err := s.clauses(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			continue
		}
		if err != nil {
			return err
		}
		names := slices.DeleteFunc(list, func(c clause) bool { return c.sees != seesName })
		switch {
		case len(names) == 0:
		case unproxied:
			direct = append(direct, names...)
		default:
			if len(direct) > 0 {
				ask(anyOf(direct...))
			}
			others = append(others, names...)
		}
	}
	if len(direct) > 0 {
		ask(anyOf(direct...))
	}
	return nil
}

// first is the server to ask when only one can be.
func (s *singbox) first(servers []profile.DNSServer) string { return s.asked(servers)[0] }

// hosts is the server for names that need no other: those the profile gives
// addresses to, and those of the device's own file.
type hosts struct {
	tag string
	// addresses finds a name in the profile.
	addresses func(name string) []string
	// has are the names it answers for.
	has   map[string]bool
	names *yaml.Node
	// file is what to read in place of the device's own.
	file string
	// first tells whether it is asked before all others, and asked are the
	// names to look up although connections could do without.
	first bool
	asked []clause
}

func (h *hosts) add(name string, addresses []string) {
	if name = idn.ASCII(strings.ToLower(name)); !h.has[name] {
		h.has[name] = true
		put(h.names, name, addresses)
	}
}

// server is the tag of the server, if the profile has addresses for all the
// names. Nodes and DNS servers are looked up without the rules for DNS, so
// they have to name it.
func (h *hosts) server(names ...string) string {
	for _, name := range names {
		if len(h.addresses(name)) == 0 {
			return ""
		}
	}
	for _, name := range names {
		h.add(name, h.addresses(name))
	}
	return h.tag
}

// node writes the server; nil when nothing asks it.
func (h *hosts) node() *yaml.Node {
	if !h.first && len(h.has) == 0 {
		return nil
	}
	return obj("type", "hosts", "tag", h.tag, "path", h.file, "predefined", h.names)
}

// ownHosts answers for the names the profile gives addresses to.
func (s *singbox) ownHosts() error {
	d := s.plan.Settings.DNS
	system := profile.On(d.UseSystemHosts, true)
	if !system {
		// A file without names stands in for that of the system.
		s.hosts.file = "/dev/null"
	}
	exact := false
	if !profile.On(d.UseHosts, true) {
		if len(s.plan.Settings.Hosts) > 0 {
			s.changed("关闭 use-hosts 后，sing-box 的连接也不使用 hosts。Mihomo 只是不用它回应 DNS 查询", "dns", "use-hosts")
		}
	} else {
		for _, h := range s.plan.Settings.Hosts {
			addresses := h.Values
			if len(addresses) == 1 && !isAddress(addresses[0]) {
				// Another name, which may be in there as well.
				addresses = s.hosts.addresses(addresses[0])
			}
			var v4, v6 []string
			for _, v := range addresses {
				if ip, err := netip.ParseAddr(v); err == nil && ip.Is4() {
					v4 = append(v4, v)
				} else if err == nil {
					v6 = append(v6, v)
				}
			}
			if len(v4)+len(v6) == 0 {
				s.lost(fmt.Sprintf("hosts 里的 %s 指向的不是 IP 地址，sing-box 不支持", h.Key), "hosts")
				continue
			}
			c, err := s.names(profile.DomainRules(h.Key), "hosts")
			if err != nil {
				return err
			}
			if c.empty() {
				continue
			}
			s.hosts.asked = append(s.hosts.asked, c)
			if domain := c.fields[0]; c.mode == "" && len(c.fields) == 1 && domain.key == "domain" {
				for _, name := range domain.texts {
					s.hosts.add(name, append(slices.Clone(v4), v6...))
				}
				exact = true
				continue
			}
			for _, family := range []struct {
				typ string
				ips []string
			}{{"A", v4}, {"AAAA", v6}} {
				var answer []string
				for _, ip := range family.ips {
					// sing-box puts the name asked for in place of the
					// wildcard.
					answer = append(answer, fmt.Sprintf("*. IN %s %s", family.typ, ip))
				}
				s.dnsRule(allOf(queries(family.typ), c), "action", "predefined", "answer", answer)
			}
		}
	}
	if exact || system && d.UseSystemHosts != nil {
		s.hosts.first = true
		s.dnsRules = append([]*yaml.Node{obj("preferred_by", []string{s.hosts.tag}, "server", s.hosts.tag)}, s.dnsRules...)
	}
	return nil
}

// decision is what the rules of the profile say about names, as far as it
// matters for the addresses they get: a connection to a fake address only has
// a name, which a rule on addresses cannot match.
type decision struct {
	// early are the names the first rules decide about by the name alone.
	early []clause
	// verdicts are for the other names, by an answer with their address.
	// There are none when no rule needs it.
	verdicts []verdict
	// real tells that names none of them is about get real addresses.
	real bool
}

// verdict is a condition on the name or its address that decides between a
// real address and a fake one.
type verdict struct {
	clause
	real bool
	// server has the real address, if it is not the one that was asked.
	server string
}

// decide goes through the rules of the profile in their order.
func (s *singbox) decide() (d decision, err error) {
	var names []clause
	// The names of a rule that has the address looked up have one for those
	// after it as well.
	resolved := false
	for _, r := range s.plan.Rules {
		passes := r.Outbound == pass
		if r.Type == rule.Match && !passes {
			break
		}
		list, err := s.clauses(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			resolved = resolved || r.OfAddress() && !r.NoResolve
			continue
		}
		if err != nil {
			return d, err
		}
		var addresses []clause
		for _, c := range list {
			switch {
			case c.sees == seesName && !passes:
				names = append(names, c)
			case c.sees&seesAddress != 0 && c.sees&seesOther == 0:
				addresses = append(addresses, c.wide())
			}
		}
		if len(addresses) == 0 || !resolved && !s.plan.Resolves(r.Rule) {
			continue
		}
		resolved = true
		if passes {
			continue
		}
		d.real = slices.ContainsFunc(addresses, clause.empty)
		if d.real {
			addresses = []clause{{}}
		}
		server := ""
		if len(s.dnsFrom.Direct) > 0 && s.unproxied(s.lands(r.Outbound)) {
			server = s.finderOfDirect()
		}
		last := len(d.verdicts) - 1
		switch {
		case last < 0:
			d.early = names
		case len(names) > 0:
			d.verdicts = append(d.verdicts, verdict{anyOf(names...), false, ""})
		case !d.real && d.verdicts[last].server == server:
			// Nothing in between: one rule will do.
			d.verdicts[last].clause = anyOf(d.verdicts[last].clause, anyOf(addresses...))
			continue
		}
		names = nil
		d.verdicts = append(d.verdicts, verdict{anyOf(addresses...), true, server})
		if d.real {
			break
		}
	}
	return d, nil
}

// fakeAddresses gives some names fake addresses, but for those a rule on
// addresses is about.
func (s *singbox) fakeAddresses(fakes clause, fakeip string, policies []policy, other *fallback) error {
	decided, err := s.decide()
	if err != nil {
		return err
	}
	fake := func(types, c clause) { s.dnsRule(allOf(types, fakes, c), "server", fakeip) }
	all := queries("A", "AAAA", "HTTPS", "SVCB")
	if len(decided.verdicts) == 0 {
		fake(all, clause{})
		return nil
	}
	if len(decided.early) > 0 {
		fake(all, anyOf(decided.early...))
	}

	// The others get what the answer to them says.
	ipv6, addresses := s.plan.Settings.ResolvesIPv6(), queries("A", "AAAA")
	judge := func(answer, server string, race any) {
		for _, v := range decided.verdicts {
			if v.real {
				s.respond(v, answer, server, race)
			} else {
				s.dnsRule(allOf(found(answer), v.clause), "server", fakeip, "race", race)
			}
		}
		if ipv6 {
			// A name without an IPv6 address must not get a fake one: its
			// IPv4 address may be real.
			if !decided.real {
				s.dnsRule(found(answer), "server", fakeip, "race", race)
			}
			s.dnsRule(allOf(queries("AAAA"), says("NOERROR", answer)), "action", "respond", "race", race)
		}
		// Nodes may know a name the server does not. The other servers need
		// not be waited for.
		if race != nil {
			s.dnsRule(says("NOERROR", answer), "server", fakeip, "race", race)
		}
		if race != nil || ipv6 {
			s.dnsRule(says("NXDOMAIN", answer), "server", fakeip, "race", race)
		}
	}
	ask := func(c clause, servers []profile.DNSServer) {
		if fixed(servers) {
			fake(all, c)
			return
		}
		tags := s.asked(servers)
		race := when(len(tags) > 1, true)
		for i, answer := range s.evaluate(allOf(addresses, fakes, c), tags) {
			judge(answer, tags[i], race)
		}
		s.raced = s.raced || race != nil
	}
	var taken []clause
	for _, p := range policies {
		if !covers(decided.early, p.clause) {
			ask(allOf(p.clause, except(taken)), p.servers)
			taken = append(taken, p.clause)
		}
	}
	if other == nil {
		ask(except(taken), s.dnsFrom.Main)
	} else {
		if !other.names.empty() {
			ask(allOf(other.names, except(taken)), other.servers)
			taken = append(taken, other.names)
		}
		main := s.first(s.dnsFrom.Main)
		s.weigh(allOf(addresses, fakes, except(taken)), main)
		doubted := allOf(except(taken), not(other.trusted.response("")))
		ask(doubted, other.servers)
		// When they fail, what the main server said is still not to be used.
		if ipv6 {
			s.dnsRule(allOf(queries("AAAA"), fakes, doubted), "action", "predefined", "rcode", "SERVFAIL")
		}
		fake(addresses, doubted)
		judge("", main, nil)
	}
	if ipv6 {
		// Where a server failed for IPv6 only, the IPv4 address may be real
		// as well.
		all = queries("A", "HTTPS", "SVCB")
	}
	fake(all, clause{})
	return nil
}

// except matches what none of some conditions does.
func except(list []clause) clause {
	if len(list) == 0 {
		return clause{}
	}
	return not(anyOf(list...))
}

// respond answers with what a server said, if that is what a verdict is about,
// or else asks the one that has the address.
func (s *singbox) respond(v verdict, answer, server string, race any) {
	other := v.server != "" && v.server != server
	if other {
		server = v.server
	}
	for _, c := range opened([]clause{v.clause}, "or") {
		simple := c.mode == "" && c.sees == seesAddress
		if c = c.response(answer); !simple {
			// It may match without an address as well.
			c = allOf(found(answer), c)
		}
		if !other && (c.mode == "" || answer == "") {
			s.dnsRule(c, "action", "respond", "race", race)
		} else {
			// Only simple rules can respond with an answer that has a tag.
			// The server's cache has it as well.
			s.dnsRule(c, "server", server, "race", race)
		}
	}
}

// fakeNames is the condition on names that get fake addresses; nil when
// none do.
func (s *singbox) fakeNames() (*clause, error) {
	rules := s.plan.Settings.DNS.FakeRules()
	// From the last rule, which decides about everything, to the first.
	last := len(rules) - 1
	all, some := rules[last].Fake, (*clause)(nil)
	for end := last; end > 0; {
		start := end - 1
		for start > 0 && rules[start-1].Fake == rules[end-1].Fake {
			start--
		}
		var list []rule.Rule
		for _, r := range rules[start:end] {
			list = append(list, r.Rule)
		}
		c, err := s.names(list, "dns", "fake-ip-filter")
		if err != nil {
			return nil, err
		}
		fake := rules[start].Fake
		end = start
		if c.empty() || some == nil && fake == all {
			continue
		}
		c = s.packed("fake-ip-filter", c)
		switch {
		case some == nil && !fake:
			c = not(c)
		case some != nil && fake:
			c = anyOf(c, *some)
		case some != nil:
			c = allOf(not(c), *some)
		}
		some = &c
	}
	if some == nil && all {
		some = &clause{}
	}
	return some, nil
}

// fallback says when to turn to other servers.
type fallback struct {
	servers []profile.DNSServer
	// names are those the main servers are not asked for.
	names clause
	// trusted are the answers of the main servers that will do.
	trusted clause
}

// fallback reads what the profile says about its fallback servers; nil when
// it has none.
func (s *singbox) fallback() (*fallback, error) {
	from, filter := s.dnsFrom, s.plan.Settings.DNS.Filter
	if len(from.Fallback) == 0 {
		return nil, nil
	}
	if len(from.Main) > 1 {
		s.changed("填写了备用 DNS 服务器（fallback）时，sing-box 只向第一个 nameserver 查询地址并判断结果，不使用其他 nameserver", "dns", "fallback")
	}
	names, err := s.names(filter.Names(), "dns", "fallback-filter")
	if err != nil {
		return nil, err
	}
	trusted := has(seesAddress, "ip_accept_any")
	if profile.On(filter.GeoIP, true) {
		home, err := s.geo("GEOIP", filter.GeoIPCode)
		if e, ok := errors.AsType[errUnable](err); ok {
			s.lost("fallback-filter："+e.in(s.target.ID)+"，已忽略按 IP 所在地的判断", "dns", "fallback-filter")
		} else if err != nil {
			return nil, err
		} else {
			trusted = anyOf(home, has(seesAddress, "ip_is_private"))
		}
	}
	if len(filter.IPCIDR) > 0 {
		trusted = allOf(trusted, not(has(seesAddress, "ip_cidr", filter.IPCIDR...)))
	}
	return &fallback{from.Fallback, names, trusted}, nil
}
