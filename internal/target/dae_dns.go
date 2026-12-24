package target

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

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
	if len(servers) > 1 {
		d.changed("dae 每次只向一个 DNS 服务器查询：填写了多个时，只使用第一个", "dns")
	}
	return d.upstream(servers[0])
}

// queries is a condition on the names of a DNS setting.
func (d *dae) queries(list []rule.Rule, path ...any) (condition, error) {
	lost := d.refused()
	c, err := d.anyOf(list, func(r rule.Rule, err error) { lost.add(r.String(), err, path...) })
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
	from := set.Servers()
	d.noServers(from)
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
	for _, srv := range from.Nodes {
		// One that is reached through a node cannot find it.
		if d.exit(srv) != daeDirect {
			continue
		}
		if up := d.upstream(srv); up != asIs && up != refuse {
			request.add(on("node", param{"name_regex", ".*"}), up)
			break
		}
	}
	if !d.plan.Settings.ResolvesIPv6() {
		request.add(among("qtype", "aaaa"), refuse)
	}
	main := d.pick(from.Main)
	for _, p := range from.Policy {
		c, err := d.queries(p.Names, "dns", "nameserver-policy")
		if err != nil {
			return nil, err
		}
		if len(c) > 0 {
			request.add(c, d.pick(p.Servers))
		}
	}
	rest, other := main, main
	if len(from.Fallback) > 0 {
		other = d.pick(from.Fallback)
		if err := d.fallback(&request, main, other); err != nil {
			return nil, err
		}
	}
	if len(from.Direct) > 0 {
		direct, err := d.directNames(&request, main, d.pick(from.Direct))
		if err != nil {
			return nil, err
		}
		rest = direct
	}
	response, err := d.judge(main, other)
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

// fallback turns to another server for the names the main one cannot be
// trusted with.
func (d *dae) fallback(request *daeLines, main, other string) error {
	if other == main {
		return nil
	}
	names, err := d.queries(d.plan.Settings.DNS.Filter.Names(), "dns", "fallback-filter")
	if err != nil {
		return err
	}
	request.add(names, other)
	return nil
}

// judge turns to another server when an answer of the main one cannot be
// trusted. The servers must all be known by now.
func (d *dae) judge(main, other string) (response daeLines, err error) {
	switch {
	case other == main, main == refuse:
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
			d.lost("fallback-filter："+e.in(d.client)+"，已忽略按 IP 所在地的判断", "dns", "fallback-filter")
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
	if len(filter.IPCIDR) > 0 {
		response.add(among("ip", filter.IPCIDR...), other)
	}
	response.fallback = believe
	if len(home) > 0 {
		private, err := d.geo("GEOIP", "private")
		if err != nil && !errors.As(err, new(errUnable)) {
			return response, err
		}
		response.add(either(home, private).seen("dip", "ip"), believe)
		response.fallback = other
	}
	return response, nil
}

// directNames asks a server of their own for names whose connections go
// without a proxy: what it answers is where these go. It returns the server
// for the names no rule is about.
func (d *dae) directNames(request *daeLines, main, direct string) (string, error) {
	if direct == main {
		return main, nil
	}
	type part struct {
		condition
		server string
	}
	var parts []part
	rest := direct
	for _, r := range d.plan.Rules {
		server := main
		if d.outbound(r.Outbound) == daeDirect {
			server = direct
		}
		if r.Type == rule.Match {
			rest = server
			break
		}
		c, err := d.condition(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			continue
		}
		if err != nil {
			return "", err
		}
		if c = c.seen("domain", "qname"); len(c) > 0 {
			parts = append(parts, part{c, server})
		}
	}
	// What the last ones say goes without them.
	for len(parts) > 0 && parts[len(parts)-1].server == rest {
		parts = parts[:len(parts)-1]
	}
	for _, p := range parts {
		request.add(p.condition, p.server)
	}
	return rest, nil
}

// exit is what a server is reached through; "" to let the rules say.
func (d *dae) exit(srv profile.DNSServer) string {
	switch srv.Outbound {
	case profile.ByRules:
		return ""
	case "":
		return daeDirect
	}
	if d.exits[srv.Outbound] == "" && daeExits[canonical(srv.Outbound)] == "" && d.labels[srv.Outbound] == "" {
		d.changed(fmt.Sprintf("DNS 服务器 %s 的出口「%s」在 dae 里不可用，已改为直连", srv.Host, srv.Outbound), "dns")
		return daeDirect
	}
	return d.outbound(srv.Outbound)
}

// pins send dae's own queries where the profile wants them, whatever its
// rules say about the addresses of the servers.
func (d *dae) pins(lines *daeLines) {
	type way struct {
		fn, port, exit string
	}
	var ways []way
	hosts := map[way][]param{}
	for _, srv := range d.servers {
		w := way{"domain", strconv.Itoa(srv.Port), d.exit(srv.DNSServer)}
		host := param{"full", rule.ASCII(strings.ToLower(srv.Host))}
		if srv.IsAddress() {
			w.fn, host = "dip", param{value: srv.Host}
		}
		if w.exit == "" {
			continue
		}
		if hosts[w] == nil {
			ways = append(ways, w)
		}
		hosts[w] = append(hosts[w], host)
	}
	for _, w := range ways {
		lines.add(condition{{{fn: w.fn, params: hosts[w]}, {fn: "dport", params: []param{{value: w.port}}}}}, w.exit)
	}
}
