package target

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

// DNS for dae, which asks one server for a name, by rules, and may turn to
// another one when it has seen the answer.

// What dae does with a query without a server of the config.
const (
	asIs    = "asis"   // ask the server the device wanted to ask
	refuse  = "reject" // answer that there is nothing
	believe = "accept" // pass the answer on
)

// upstream gives the name of a server, which goes into the file the first
// time.
func (d *dae) upstream(srv profile.DNSServer) string {
	switch srv.Type {
	case "rcode":
		return refuse
	case "system", "dhcp":
		return asIs
	}
	if tag := tagOf(d.servers, srv); tag != "" {
		return tag
	}
	if srv.SkipVerify {
		d.lost(fmt.Sprintf("dae 不能为 DNS 服务器跳过证书验证：%s", srv.Host), "dns")
	}
	if srv.Login != "" {
		d.lost(fmt.Sprintf("dae 不能登录 DNS 服务器：%s", srv.Host), "dns")
	}
	d.noExtra(srv)
	tag := slug(srv.Host, "dns", d.serverIDs)
	d.servers = append(d.servers, dnsServer{tag, srv})
	return tag
}

// pick is the server to ask out of a list.
func (d *dae) pick(servers []profile.DNSServer) string {
	d.onlyOne(servers)
	return d.upstream(servers[0])
}

func (d *dae) onlyOne(servers []profile.DNSServer) {
	if len(servers) > 1 {
		d.changed("dae 每次只向一个 DNS 服务器查询：填写了多个时，只使用第一个", "dns")
	}
}

// finders say who is asked where nodes are. dae asks its bootstrap server for
// those they leave out.
func (d *dae) finders(request *daeLines, from profile.DNSServers) {
	d.onlyOne(from.Nodes)
	find := func(servers []profile.DNSServer) string {
		for _, srv := range servers {
			if !d.straightTo(srv) {
				// It takes a node to get there.
				continue
			}
			if up := d.upstream(srv); up != asIs && up != refuse {
				return up
			}
		}
		return ""
	}
	rest := cmp.Or(find(from.Nodes), find(from.Main))
	byHost, labels := map[string]string{}, map[string][]string{}
	var ups []string
	for _, name := range d.order {
		host := d.hosts[name]
		if host == "" {
			continue
		}
		up, known := byHost[host]
		if !known {
			servers, _ := d.plan.NodeServers(from, host)
			up = find(servers)
			byHost[host] = up
		}
		if up == "" {
			server := cmp.Or(d.bootstrap, "dae 默认的服务器")
			if i := slices.IndexFunc(d.servers, func(s dnsServer) bool { return s.tag == rest }); i >= 0 {
				server = called(d.servers[i].DNSServer)
			}
			reason := behindNodes
			servers, _ := d.plan.NodeServers(from, host)
			if slices.ContainsFunc(servers, func(srv profile.DNSServer) bool { return srv.Type == "system" || srv.Type == "dhcp" }) {
				reason = ofTheDevice
			}
			d.finds(server, reason)
			continue
		}
		if up == rest {
			continue
		}
		if labels[up] == nil {
			ups = append(ups, up)
		}
		labels[up] = append(labels[up], d.labels[name])
	}
	for _, up := range ups {
		request.add(among("node", labels[up]...), up)
	}
	if rest != "" {
		// dae's own form for all of them, without values, is for later versions.
		request.add(on("node", param{"name_regex", ".*"}), rest)
	}
}

// queries is a condition on the names of a DNS setting.
func (d *dae) queries(list []rule.Rule, path ...any) (condition, error) {
	lost := d.refused()
	c, _, err := d.anyOf(list, func(r rule.Rule, err error) { lost.add(r.String(), err, path...) })
	if err != nil {
		return nil, err
	}
	lost.report("DNS 设置：", "项")
	return c.seen("domain", "qname"), nil
}

func (d *dae) dns() (*yaml.Node, error) {
	set := d.plan.Settings.DNS
	if !set.Enable {
		return nil, nil
	}
	from := set.Servers(profile.DNSServer.OnlyMihomo)
	d.noServers(set, from)
	if set.FakeIP() {
		d.changed("dae 按真实 IP 分流，不使用 fake-ip", "dns", "enhanced-mode")
	}
	for _, srv := range from.Bootstrap {
		if srv.Type == "udp" && srv.IsAddress() {
			d.bootstrap = net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
			break
		}
	}
	var request daeLines
	d.finders(&request, from)
	if !d.plan.Settings.ResolvesIPv6() {
		request.add(among("qtype", "aaaa"), refuse)
	}
	main := d.pick(from.Main)
	// settled are the names the main server is asked for because the profile
	// says so, whatever the answer.
	var settled condition
	for _, p := range from.Policy {
		c, err := d.queries(p.Names, "dns", "nameserver-policy")
		if err != nil {
			return nil, err
		}
		if len(c) > 0 {
			server := d.pick(p.Servers)
			request.add(c, server)
			if server == main {
				settled = append(settled, c...)
			}
		}
	}
	// doubted are the names the main server cannot be trusted with.
	var doubted condition
	other := main
	if len(from.Fallback) > 0 {
		other = d.pick(from.Fallback)
	}
	if other != main {
		var err error
		if doubted, err = d.queries(set.Filter.Names(), "dns", "fallback-filter"); err != nil {
			return nil, err
		}
	}
	rest, direct := main, main
	if len(from.Direct) > 0 {
		direct = d.pick(from.Direct)
	}
	if len(from.Direct) > 0 && (direct != main || other != main) {
		lists, others, err := d.directNames()
		if err != nil {
			return nil, err
		}
		if direct != main || len(doubted) > 0 {
			for _, names := range lists {
				if names.direct {
					request.add(names.condition, direct)
					continue
				}
				if c, err := names.and(doubted); err == nil {
					request.add(c, other)
				}
				request.add(names.condition, main)
			}
		}
		if direct == main {
			settled = append(settled, believed(lists, others)...)
		}
		if others {
			rest, doubted = direct, nil
		}
	}
	request.add(doubted, other)
	response, err := d.judge(main, other, settled)
	if err != nil {
		return nil, err
	}
	servers := obj()
	for _, srv := range d.servers {
		put(servers, srv.tag, srv.Type+"://"+net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))+srv.Path)
	}
	routing := obj("request", obj(daeRules, request.list, daeFallback, rest))
	if len(response.list) > 0 {
		put(routing, "response", obj(daeRules, response.list, daeFallback, response.fallback))
	}
	bind := ""
	if set.Listen != "" {
		bind = "tcp+udp://" + set.Listen
	}
	return obj("bind", bind, "upstream", servers, "routing", routing), nil
}

// judge turns to another server when an answer of the main one cannot be
// trusted, but for the settled names. The servers must all be known by now.
func (d *dae) judge(main, other string, settled condition) (response daeLines, err error) {
	switch {
	case other == main, main == refuse, slices.ContainsFunc(settled, func(terms []term) bool { return len(terms) == 0 }):
		return response, nil
	case other == asIs:
		// Only names can go there.
		d.lost("dae 看过结果之后不能再改用系统 DNS 查询，已忽略 fallback 对解析结果的判断", "dns", "fallback")
		return response, nil
	}
	filter := d.plan.Settings.DNS.Filter
	var home condition
	if profile.On(filter.GeoIP, true) {
		home, err = d.geo("GEOIP", filter.GeoIPCode)
		if e, ok := errors.AsType[errUnable](err); ok {
			d.lost("fallback-filter："+e.in(d.target.ID)+"，已忽略按 IP 所在地的判断", "dns", "fallback-filter")
		} else if err != nil {
			return response, err
		}
	}
	// Only addresses the main server gave are judged.
	response.add(condition{{{fn: "qtype", not: true, params: []param{{value: "a"}, {value: "aaaa"}}}}}, believe)
	if main != asIs {
		response.add(condition{{{fn: "upstream", not: true, params: []param{{value: main}}}}}, believe)
	} else if len(d.servers) > 0 {
		// That one has no name here.
		var others []string
		for _, srv := range d.servers {
			others = append(others, srv.tag)
		}
		response.add(among("upstream", others...), believe)
	}
	response.add(settled, believe)
	if len(filter.IPCIDR) > 0 {
		response.add(among("ip", filter.IPCIDR...), other)
	}
	response.fallback = believe
	if len(home) > 0 {
		lan, err := d.geo("GEOIP", "lan")
		if err != nil && !errors.As(err, new(errUnable)) {
			return response, err
		}
		response.add(either(home, lan).seen("dip", "ip"), believe)
		response.fallback = other
	}
	return response, nil
}

// nameList are the names a rule is about, and whether their connections go
// without a proxy.
type nameList struct {
	condition
	direct bool
}

// directNames finds the names whose connections go without a proxy, by the
// rules in their order. There is a server of their own for these, and what it
// answers is where they go. others says so for names no rule is about.
func (d *dae) directNames() (lists []nameList, others bool, err error) {
	others = true
	for _, r := range d.plan.Rules {
		if r.Outbound == pass {
			continue
		}
		direct := d.outbound(r.Outbound) == daeDirect
		if r.Type == rule.Match {
			others = direct
			break
		}
		c, err := d.condition(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if c = c.seen("domain", "qname"); len(c) > 0 {
			lists = append(lists, nameList{c, direct})
		}
	}
	// What the last ones say goes without them.
	for len(lists) > 0 && lists[len(lists)-1].direct == others {
		lists = lists[:len(lists)-1]
	}
	return lists, others, nil
}

// believed puts the names of direct connections into one condition.
func believed(lists []nameList, others bool) condition {
	var out, proxied condition
	for _, names := range slices.Concat(lists, []nameList{{condition{nil}, others}}) {
		if !names.direct {
			proxied = either(proxied, names.condition)
			continue
		}
		c, err := proxied.not()
		if err == nil {
			c, err = names.and(c)
		}
		if err == nil {
			out = append(out, c...)
		}
	}
	return out
}

// exit is what a server is reached through; "" to let the rules say.
func (d *dae) exit(srv profile.DNSServer) string {
	switch srv.Outbound {
	case profile.ByRules:
		return ""
	case "":
		return daeDirect
	}
	if d.exits[srv.Outbound] == "" && d.builtin(srv.Outbound) == "" && d.labels[srv.Outbound] == "" {
		d.changed(fmt.Sprintf("DNS 服务器「%s」的出口「%s」在 dae 里不可用，已改为直连", srv.Host, srv.Outbound), "dns")
		return daeDirect
	}
	return d.outbound(srv.Outbound)
}

// straightTo reports whether a server is reached without a proxy.
func (d *dae) straightTo(srv profile.DNSServer) bool {
	exit := d.exit(srv)
	if exit == "" {
		out, _ := d.plan.Route(srv)
		exit = d.outbound(out)
	}
	return exit == daeDirect
}

// pins send dae's own queries where the profile wants them, whatever its
// rules say about the addresses of the servers.
func (d *dae) pins(lines *daeLines) {
	type way struct {
		fn, port, exit string
	}
	var ways []way
	var apart []string
	hosts := map[way][]param{}
	for _, srv := range d.servers {
		w := way{"domain", strconv.Itoa(srv.Port), d.exit(srv.DNSServer)}
		host := param{"full", idn.ASCII(strings.ToLower(srv.Host))}
		if srv.IsAddress() {
			w.fn, host = "dip", param{value: srv.Host}
		}
		if w.exit == "" {
			continue
		}
		if out, _ := d.plan.Route(srv.DNSServer); d.outbound(out) != w.exit {
			apart = append(apart, net.JoinHostPort(srv.Host, w.port))
		}
		if hosts[w] == nil {
			ways = append(ways, w)
		}
		hosts[w] = append(hosts[w], host)
	}
	for _, w := range ways {
		lines.add(condition{{{fn: w.fn, params: hosts[w]}, {fn: "dport", params: []param{{value: w.port}}}}}, w.exit)
	}
	if len(apart) > 0 {
		d.changed("dae 分不清连接是自己的 DNS 查询还是来自其他程序，因此到这些 DNS 服务器的连接都使用 DNS 设置里的出口，不看分流规则："+strings.Join(apart, "、"), "dns")
	}
}
