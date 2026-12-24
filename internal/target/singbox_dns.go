package target

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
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

// noServers notes the servers a client cannot ask.
func (n *notes) noServers(from profile.DNSServers) {
	for _, raw := range from.Skipped {
		n.lost(n.client+" 不支持 DNS 服务器 "+raw+"，已跳过", "dns")
	}
}

// noExtra notes what a client cannot do with a server.
func (n *notes) noExtra(srv profile.DNSServer) {
	if srv.Extra != "" {
		n.lost(fmt.Sprintf("DNS 服务器 %s 的参数 %s 只有 Mihomo 支持，%s 会忽略它", srv.Host, srv.Extra, n.client), "dns")
	}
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
	name, _, _ := strings.Cut(srv.Raw, "#")
	if _, rest, ok := strings.Cut(name, "@"); ok {
		// Tags are in the logs, where a password must not be.
		name = "https://" + rest
	}
	tag := unique(name, s.serverTags)
	s.servers = append(s.servers, dnsServer{tag, srv})
	s.noExtra(srv)
	return tag
}

// detour is the outbound a server is reached through; "" for none.
func (s *singbox) detour(srv profile.DNSServer) string {
	out := srv.Outbound
	if out == profile.ByRules {
		out = s.plan.Route(srv.Host, srv.Port)
	}
	if straight(out) {
		return ""
	}
	return out
}

// direct finds the first server that is reached without a proxy, so that
// it can be asked for the servers of proxies.
func (s *singbox) direct(lists ...[]profile.DNSServer) profile.DNSServer {
	for _, list := range lists {
		for _, srv := range list {
			if srv.Type != "rcode" && s.detour(srv) == "" {
				return srv
			}
		}
	}
	return profile.DNSServer{Type: "system", Raw: "system"}
}

// serverNode writes a server.
func (s *singbox) serverNode(srv dnsServer) *yaml.Node {
	switch srv.Type {
	case "system":
		return obj("type", "local", "tag", srv.tag)
	case "dhcp":
		return obj("type", "dhcp", "tag", srv.tag, "interface", srv.Host)
	}
	ports := map[string]int{"udp": 53, "tcp": 53, "tls": 853, "quic": 853, "https": 443, "h3": 443}
	out := obj("type", srv.Type, "tag", srv.tag, "server", srv.Host, "server_port", when(srv.Port != ports[srv.Type], srv.Port),
		"path", when(srv.Path != "/dns-query", srv.Path), "tls", when(srv.SkipVerify, obj("insecure", true)))
	if srv.Login != "" {
		put(out, "headers", obj("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(srv.Login))))
	}
	if !srv.IsAddress() {
		put(out, "domain_resolver", s.server(s.direct(s.dnsFrom.Bootstrap)))
	}
	switch detour := s.detour(srv.DNSServer); {
	case detour == "":
	case s.tags[detour]:
		put(out, "detour", detour)
	default:
		s.changed(fmt.Sprintf("DNS 服务器 %s 的出口「%s」在 sing-box 里不可用，已改为直连", srv.Host, detour), "dns")
	}
	return out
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
	s.noServers(from)
	if err := s.hosts(); err != nil {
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
	var fake *yaml.Node
	ipv6 := s.plan.Settings.ResolvesIPv6()
	if d.FakeIP() {
		fake = obj("type", "fakeip", "tag", unique("fakeip", s.serverTags), "inet4_range", d.FakeIPRange,
			"inet6_range", when(ipv6, d.FakeIPRange6))
		if err := s.fakeAddresses(at(fake, "tag").Value, from.Main, policies); err != nil {
			return nil, err
		}
	}
	for _, p := range policies {
		s.ask(p.clause, p.servers)
	}
	if len(from.Fallback) > 0 {
		if len(from.Main) > 1 {
			s.changed("填写了备用 DNS 服务器（fallback）时，sing-box 只向第一个 nameserver 查询地址并判断结果，不使用其他 nameserver", "dns", "fallback")
		}
		if err := s.fallback(main, from.Fallback); err != nil {
			return nil, err
		}
	}
	if len(from.Main) > 1 {
		s.ask(clause{}, from.Main)
		// The last resort is the default server, not a failure.
		s.dnsRules = s.dnsRules[:len(s.dnsRules)-1]
	}
	var servers []*yaml.Node
	for i := 0; i < len(s.servers); i++ {
		// One with a name brings the server that finds it.
		servers = append(servers, s.serverNode(s.servers[i]))
	}
	for _, special := range []*yaml.Node{fake, s.hostsServer} {
		if special != nil {
			servers = append(servers, special)
		}
	}
	return obj("servers", servers, "rules", s.dnsRules, "final", main, "strategy", when(!ipv6, "ipv4_only"),
		// The names of addresses that are not fake, for rules on names.
		"reverse_mapping", true), nil
}

// first is the server to ask when only one can be.
func (s *singbox) first(servers []profile.DNSServer) string { return s.asked(servers)[0] }

// hosts answers for the names the profile gives addresses to.
func (s *singbox) hosts() error {
	d := s.plan.Settings.DNS
	system := profile.On(d.UseSystemHosts, true)
	exact := obj()
	if profile.On(d.UseHosts, true) {
		for _, h := range s.plan.Settings.Hosts {
			var v4, v6 []string
			for _, v := range h.Values {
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
			s.hostNames = append(s.hostNames, c)
			if domain := c.fields[0]; c.mode == "" && len(c.fields) == 1 && domain.key == "domain" {
				for _, name := range domain.texts {
					put(exact, name, append(slices.Clone(v4), v6...))
				}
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
	if len(exact.Content) == 0 && (!system || d.UseSystemHosts == nil) {
		return nil
	}
	tag := unique("hosts", s.serverTags)
	s.hostsServer = obj("type", "hosts", "tag", tag,
		// A file without names stands in for that of the system.
		"path", when(!system, "/dev/null"), "predefined", exact)
	s.dnsRules = append([]*yaml.Node{obj("preferred_by", []string{tag}, "server", tag)}, s.dnsRules...)
	return nil
}

// fakeAddresses gives names fake addresses, but for those the profile wants
// real ones for, and those a rule on addresses is about: a connection to a
// fake address only has a name, which such a rule cannot match. So the
// rules of the profile are gone through for each name, in their order.
func (s *singbox) fakeAddresses(fakeip string, main []profile.DNSServer, policies []policy) error {
	fakes, err := s.fakeNames()
	if err != nil {
		return err
	}
	if fakes == nil {
		return nil
	}
	types, ipv6 := queries("A", "AAAA", "HTTPS", "SVCB"), s.plan.Settings.ResolvesIPv6()
	fake := func(c clause) { s.dnsRule(allOf(types, *fakes, c), "server", fakeip) }

	// The first rules decide by the name alone. From the first one that
	// needs the address on, the answer of a server is looked at as well.
	type verdict struct {
		clause
		real bool
	}
	var names, early []clause
	var verdicts []verdict
	all := false // the names that are left get real addresses
	for _, r := range s.plan.Rules {
		if r.Type == rule.Match {
			break
		}
		list, err := s.clauses(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			continue
		}
		if err != nil {
			return err
		}
		var addresses []clause
		for _, c := range list {
			switch {
			case c.sees == seesName:
				names = append(names, c)
			case c.sees&seesOther == 0:
				addresses = append(addresses, c.wide())
			}
		}
		if len(addresses) == 0 || len(verdicts) == 0 && !s.plan.Resolves(r.Rule) {
			continue
		}
		if all = slices.ContainsFunc(addresses, clause.empty); all {
			addresses = []clause{{}}
		}
		last := len(verdicts) - 1
		switch {
		case last < 0:
			early = names
		case len(names) > 0:
			verdicts = append(verdicts, verdict{anyOf(names...), false})
		case !all:
			// Nothing in between: one rule will do.
			verdicts[last].clause = anyOf(verdicts[last].clause, anyOf(addresses...))
			continue
		}
		names = nil
		verdicts = append(verdicts, verdict{anyOf(addresses...), true})
		if all {
			break
		}
	}
	if len(verdicts) > 0 {
		if len(early) > 0 {
			fake(anyOf(early...))
		}
		judge := func(c clause, servers []profile.DNSServer) {
			if fixed(servers) {
				fake(c)
				return
			}
			tags := s.asked(servers)
			race := when(len(tags) > 1, true)
			for i, answer := range s.evaluate(allOf(queries("A", "AAAA"), *fakes, c), tags) {
				for _, v := range verdicts {
					if v.real {
						s.respond(v.clause, answer, tags[i], race)
					} else {
						s.dnsRule(allOf(found(answer), v.clause), "server", fakeip, "race", race)
					}
				}
				if ipv6 {
					// A name without an IPv6 address must not get a fake
					// one: its IPv4 address may be real.
					if !all {
						s.dnsRule(found(answer), "server", fakeip, "race", race)
					}
					s.dnsRule(allOf(queries("AAAA"), says("NOERROR", answer)), "action", "respond", "race", race)
				}
				// Nodes may know a name the server does not. The other
				// servers need not be waited for.
				if race != nil {
					s.dnsRule(says("NOERROR", answer), "server", fakeip, "race", race)
				}
				if race != nil || ipv6 {
					s.dnsRule(says("NXDOMAIN", answer), "server", fakeip, "race", race)
				}
			}
			s.raced = s.raced || len(tags) > 1
		}
		var others []clause
		for _, p := range policies {
			if covers(early, p.clause) {
				continue
			}
			c := p.clause
			if len(others) > 0 {
				c = allOf(c, not(anyOf(others...)))
			}
			judge(c, p.servers)
			others = append(others, p.clause)
		}
		rest := clause{}
		if len(others) > 0 {
			rest = not(anyOf(others...))
		}
		judge(rest, main)
		if ipv6 {
			// Where a server failed for IPv6 only, the IPv4 address may be
			// real as well.
			types = queries("A", "HTTPS", "SVCB")
		}
	}
	fake(clause{})
	return nil
}

// respond answers with what a server said, if that is what a condition is
// about.
func (s *singbox) respond(c clause, answer, server string, race any) {
	for _, c := range opened([]clause{c}, "or") {
		simple := c.mode == "" && c.sees == seesAddress
		if c = c.response(answer); !simple {
			// It may match without an address as well.
			c = allOf(found(answer), c)
		}
		if c.mode == "" {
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

// fallback turns to other servers for names, and for answers, that the main
// ones cannot be trusted with.
func (s *singbox) fallback(main string, servers []profile.DNSServer) error {
	types := queries("A", "AAAA")
	filter := s.plan.Settings.DNS.Filter
	names, err := s.names(filter.Names(), "dns", "fallback-filter")
	if err != nil {
		return err
	}
	if !names.empty() {
		s.ask(allOf(types, names), servers)
	}
	trusted := has(seesAddress, "ip_accept_any")
	if profile.On(filter.GeoIP, true) {
		home, err := s.geo("GEOIP", filter.GeoIPCode)
		if e, ok := errors.AsType[errUnable](err); ok {
			s.lost("fallback-filter："+e.in(s.client)+"，已忽略按 IP 所在地的判断", "dns", "fallback-filter")
		} else if err != nil {
			return err
		} else {
			trusted = anyOf(home, has(seesAddress, "ip_is_private"))
		}
	}
	if len(filter.IPCIDR) > 0 {
		trusted = allOf(trusted, not(has(seesAddress, "ip_cidr", filter.IPCIDR...)))
	}
	s.dnsRule(types, "action", "evaluate", "server", main, "speculative", when(s.raced, true))
	s.dnsRule(trusted.response(""), "action", "respond")
	s.ask(types, servers)
	return nil
}
