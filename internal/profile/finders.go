package profile

import (
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Mihomo asks DNS servers where a node is before it connects to it. Where such
// a server can only be reached through a node, that one would have to be found
// first, and Mihomo never connects.

// Why others are asked than the config says.
const (
	behindNodes         = "原本负责解析的 DNS 服务器要经过代理，连接节点之前无法使用"
	fallbackBehindNodes = "备用的 DNS 服务器（fallback）要经过代理，连接节点之前无法使用"
)

// Mihomo's servers, for configs that do not say.
var (
	usualServers    = []string{"https://doh.pub/dns-query", "tls://223.5.5.5:853"}
	usualBootstraps = []string{"114.114.114.114", "223.5.5.5", "8.8.8.8", "1.0.0.1"}
)

// finders are the servers that are asked where a node is.
type finders struct {
	// policy says who is asked for some names, servers are for all others, and
	// after are asked next when their answer is not to be trusted.
	policy         []dnsPolicy
	servers, after []dnsServer
}

// dnsPolicy is an entry of a policy.
type dnsPolicy struct {
	key, value *yaml.Node
	names      []rule.Rule
	servers    []dnsServer
}

// finders reads who is asked: the servers there are for nodes, or else those
// that answer for any other name.
func (d *device) finders(dns *yaml.Node) finders {
	if servers := d.servers(tree.Lookup(dns, "proxy-server-nameserver"), false); len(servers) > 0 {
		return finders{policy: d.policy(tree.Lookup(dns, "proxy-server-nameserver-policy"), false), servers: servers}
	}
	return finders{d.policy(tree.Lookup(dns, "nameserver-policy"), true), d.mainServers(dns), d.servers(tree.Lookup(dns, "fallback"), true)}
}

func (d *device) mainServers(dns *yaml.Node) []dnsServer {
	return d.servers(tree.Lookup(dns, "nameserver"), true, usualServers...)
}

// servers reads a list of servers. ruled says that respect-rules is for them.
func (d *device) servers(list *yaml.Node, ruled bool, usual ...string) []dnsServer {
	texts := usual
	if items := tree.Items(list); len(items) > 0 {
		texts = nil
		for _, item := range items {
			texts = append(texts, textOf(item))
		}
	}
	ruled = ruled && isOn(tree.Lookup(tree.Lookup(d.root, "dns"), "respect-rules"))
	var out []dnsServer
	for _, text := range texts {
		srv, ok := parseDNSServer(text)
		// The device's own server and the like are not reached over a port.
		if ruled && srv.Outbound == "" && srv.Interface == "" && srv.Port > 0 {
			srv.Outbound = byRules
		}
		if ok {
			out = append(out, srv)
		}
	}
	return out
}

func (d *device) policy(entries *yaml.Node, ruled bool) []dnsPolicy {
	var out []dnsPolicy
	for key, value := range tree.Pairs(entries) {
		out = append(out, dnsPolicy{key, value, nameRules(key.Value), d.servers(value, ruled)})
	}
	return out
}

// asked are the servers for a name, and those that are asked after them.
func (d *device) asked(f finders, host string) (servers, after []dnsServer) {
	if servers = d.byPolicy(f, host); servers != nil {
		return servers, nil
	}
	return f.servers, f.after
}

// byPolicy are the servers a policy has for a name; nil when it has none. The
// first entry with the name counts, but for plain names in a row the closest.
func (d *device) byPolicy(f finders, host string) []dnsServer {
	e := d.connection("", host, 0)
	var closest []dnsServer
	near := ""
	for _, entry := range f.policy {
		for _, r := range entry.names {
			how := closeness(r)
			if how == "" && closest != nil {
				return closest
			}
			if e.eval(r).v != hit {
				continue
			}
			if how == "" {
				return entry.servers
			}
			if closest == nil || how < near {
				closest, near = entry.servers, how
			}
		}
	}
	return closest
}

// connection compares rules with a connection of Mihomo itself.
func (d *device) connection(network, host string, port int) *evaluator {
	e := &evaluator{host: idn.ASCII(strings.ToLower(host)), port: uint16(port), network: network, config: d.Config, src: d.src, own: true}
	if ip, err := netip.ParseAddr(host); err == nil {
		e.host, e.addresses = "", []netip.Addr{ip.Unmap()}
	}
	return e
}

// route is the outbound the rules have for the connections to a DNS server.
// Mihomo looks up the name of one before, so the rules on addresses count.
// While its address is not known, it is taken for one that none of them names.
func (d *device) route(srv dnsServer) string {
	network := "tcp"
	if slices.Contains([]string{"udp", "quic", "h3"}, srv.Type) {
		network = "udp"
	}
	e := d.connection(network, srv.Host, srv.Port)
	if e.host != "" {
		e.addresses, e.resolved, e.unlisted = d.hosts.addresses(srv.Host), true, true
	}
	outbound := "DIRECT"
	e.walk(d.rules, func(name string) []Rule { return d.lists[name] }, func(r Rule, o outcome) step {
		next, _ := d.ways.after(r, network)
		if next == decided && o.v == hit {
			outbound = r.Outbound
		}
		return next
	})
	return outbound
}

// near reports whether a server can be asked without a node.
func (d *device) near(srv dnsServer) bool {
	near, known := d.reached[srv]
	if !known {
		out := srv.Outbound
		if out == byRules {
			out = d.route(srv)
		}
		near = srv.Type != "rcode" && !srv.ofNode() && d.straight(out)
		d.reached[srv] = near
	}
	return near
}

// straight reports whether what is reached through an outbound is reached
// without a proxy. Nodes of the type direct connect themselves, unless they do
// so through another one.
func (d *device) straight(outbound string) bool {
	// A way over all of them is the longest there is.
	for range d.specs {
		n := d.named[outbound]
		if node.Str(n["type"]) != "direct" {
			break
		}
		outbound = node.Str(n["dialer-proxy"])
	}
	return outbound == "" || outbound == "DIRECT" || outbound == "COMPATIBLE"
}

// lost tells why Mihomo cannot find a node; "" when it can.
func (d *device) lost(n node.Node, f finders) string {
	// The server of a network answers once the device is in it.
	network := node.IsNetwork(n)
	near := func(srv dnsServer) bool { return d.near(srv) || srv.ofNode() && !network }
	if host := node.KeyHost(n); host != "" {
		if servers, _ := d.asked(f, host); !slices.ContainsFunc(servers, near) {
			return behindNodes
		}
	}
	if !network && !d.straight(node.Str(n["dialer-proxy"])) {
		// The one before it looks up its name.
		return ""
	}
	for _, host := range node.Hosts(n) {
		if len(d.hosts.addresses(host)) > 0 {
			continue
		}
		switch servers, after := d.asked(f, host); {
		case !slices.ContainsFunc(servers, near):
			return behindNodes
		case len(after) > 0 && !slices.ContainsFunc(after, near):
			return fallbackBehindNodes
		}
	}
	return ""
}

// findNodes sees to it that Mihomo can find the nodes: where it could not, it
// asks servers that need none. It returns what these are called, and why they
// are asked; "" when the config does as it is.
func (d *device) findNodes() (by, why string) {
	dns := tree.Lookup(d.root, "dns")
	if !isOn(tree.Lookup(dns, "enable")) {
		return "", "" // The device's own server answers everything.
	}
	f := d.finders(dns)
	for _, n := range d.specs {
		if why = d.lost(n, f); why != "" {
			break
		}
	}
	if why == "" {
		return "", ""
	}
	var found []dnsServer
	for _, list := range [][]dnsServer{f.servers, d.mainServers(dns), d.servers(tree.Lookup(dns, "default-nameserver"), false, usualBootstraps...),
		{{Type: "system", Raw: "system"}}} {
		if found = slices.DeleteFunc(slices.Clone(list), func(srv dnsServer) bool { return !d.near(srv) }); len(found) > 0 {
			break
		}
	}
	var texts, names []string
	for _, srv := range found {
		texts, names = append(texts, srv.Raw), append(names, srv.named())
	}
	servers := tree.Bracketed(tree.Texts(texts))
	// Those that answer for some of the hosts still do, but for the hosts of
	// their own network.
	own, policy, first := tree.NewMapping(), tree.NewMapping(), 0
	for _, n := range d.specs {
		if !node.IsNetwork(n) {
			continue
		}
		for _, host := range node.Hosts(n) {
			if asked := d.byPolicy(f, host); asked != nil && !slices.ContainsFunc(asked, d.near) {
				tree.Set(own, host, servers)
			}
		}
	}
	for _, entry := range f.policy {
		if tree.Lookup(own, entry.key.Value) != nil ||
			!slices.ContainsFunc(entry.servers, func(srv dnsServer) bool { return d.near(srv) || srv.ofNode() }) {
			continue
		}
		policy.Content = append(policy.Content, entry.key, entry.value)
		if first == len(policy.Content)-2 && !strings.Contains(entry.key.Value, ":") {
			first += 2
		}
	}
	// A name belongs to the last entry it is in, but to one before the first
	// category at any rate.
	policy.Content = slices.Insert(policy.Content, first, own.Content...)
	const policyKey = "proxy-server-nameserver-policy"
	*dns = *tree.Without(dns, func(key string) bool { return key == policyKey })
	tree.Set(dns, "proxy-server-nameserver", servers)
	if len(policy.Content) > 0 {
		tree.Set(dns, policyKey, policy)
	}
	return strings.Join(names, "、"), why
}
