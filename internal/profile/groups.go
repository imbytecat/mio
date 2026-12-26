package profile

import (
	"cmp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Placed is a config with the nodes of its providers in place, as far as Mio
// knows them, and with the members its groups get from that.
type Placed struct {
	*Config
	// Nodes are those of every provider. One that is missing is not known yet.
	Nodes map[string][]ProviderNode
	// Members are what the groups offer.
	Members map[string]GroupMembers

	// via is what nodes connect through, as devices call both.
	via map[string]string
	// exists tells the names of the outbounds devices get from others. While
	// the nodes of a provider are not known, any name may be that of one of
	// them.
	exists func(name string) bool
	// through tells which group a node connects through when that leads back
	// to the given one by what groups list: its dialer, or the dialer of the
	// node it connects through, and so on. There is none, "", for a node the
	// group can have as a member.
	through func(group, node string) string
}

// ProviderNode is a node of a proxy-provider, after the provider's own
// processing.
type ProviderNode struct {
	node.Summary
	node node.Node
	// As is the node's name on devices. Devices get every node in
	// `proxies`, where names are unique, so a node named like a group, an
	// outbound of a client's section, a node of `proxies` or a node of an
	// earlier provider gets a number.
	As string
	// Via is the outbound it connects through, as devices call it; "" when
	// it connects directly.
	Via string
}

// passRule is an outbound of Mihomo's own that means nothing elsewhere, so
// that a config cannot name it. Nothing else can have the name.
const passRule = "PASS-RULE"

// reserved are the names Mihomo gives outbounds of its own.
var reserved = append(slices.Clone(Builtins), passRule, "GLOBAL")

// Place puts the nodes of the providers where devices find them. nodes are
// what is known of them, after all processing.
func (c *Config) Place(nodes map[string][]node.Node) *Placed {
	p := &Placed{Config: c, Nodes: c.named(nodes)}
	p.via = p.dialers()
	p.exists, p.through = p.names(), p.detours()
	p.Members = p.members()
	return p
}

// named gives every node of the providers the name devices know it by,
// providers in the config's order.
func (c *Config) named(nodes map[string][]node.Node) map[string][]ProviderNode {
	// These mean the same whatever the providers hold.
	fixed, used := map[string]bool{}, node.Names{}
	fix := func(name string) {
		fixed[name] = true
		used.Take(name)
	}
	for _, name := range reserved {
		fix(name)
	}
	for _, own := range c.Proxies {
		fix(own.Name)
	}
	for _, g := range c.Groups {
		fix(g.Name)
	}
	// Only one client knows these, but it refuses two with the same name.
	for _, cl := range clients {
		cl.eachAdded(c.Section(cl.id), func(name string, _ *yaml.Node, _ []any, gone string) {
			if !strings.Contains(gone, "node") {
				used.Take(name)
			}
		})
	}
	out := map[string][]ProviderNode{}
	for _, p := range c.ProxyProviders {
		list, ok := nodes[p.Name]
		if !ok {
			continue
		}
		placed := make([]ProviderNode, len(list))
		for i, n := range list {
			placed[i] = ProviderNode{Summary: node.Describe(n), node: n}
			placed[i].As = used.Own(placed[i].Name)
		}
		out[p.Name] = placed
	}
	// To a node, any other name is first that of one of the same provider,
	// whatever devices call it. The config says what a whole provider connects
	// through, and names it as devices do.
	for _, p := range c.ProxyProviders {
		own := map[string]string{}
		for _, n := range out[p.Name] {
			if _, ok := own[n.Name]; !ok && !fixed[n.Name] {
				own[n.Name] = n.As
			}
		}
		for i, n := range out[p.Name] {
			out[p.Name][i].Via = cmp.Or(p.Dialer, own[n.Dialer], n.Dialer)
		}
	}
	return out
}

// GroupMembers is what a group offers on the device, in order.
type GroupMembers struct {
	// Members are the names to choose from. There can be none.
	Members []string
	// Fallback tells that the only member is the group's empty-fallback,
	// which stands in for none.
	Fallback bool
	// Pending lists providers whose nodes are not known yet.
	Pending []string
	// Through lists the nodes the group leaves out because they connect
	// through it: picked, they would connect through themselves.
	Through []string
}

// members resolves every group to the names devices see: those it lists, and
// behind them the nodes it draws from providers, which its filter is for.
// Nodes that are gone are no members, nor are groups without any. Filters
// match the names nodes have in their provider, whatever devices call them.
func (p *Placed) members() map[string]GroupMembers {
	out := make(map[string]GroupMembers, len(p.Groups))
	fallbacks := map[string]string{}
	for _, g := range p.Groups {
		out[g.Name], fallbacks[g.Name] = p.membersOf(g), p.fallback(g)
	}
	settle(out, func(group string) string { return fallbacks[group] })
	return out
}

// fallback is what stands in for the members of a group that has none; ""
// when nothing does.
func (p *Placed) fallback(g Group) string {
	if other := g.EmptyFallback; other != g.Name && p.exists(other) && p.through(g.Name, other) == "" {
		return other
	}
	return ""
}

// names finds out which outbounds there are. Devices refuse the whole file
// for a node that connects through nothing, and never get out of a chain that
// goes round in a circle, so they get neither.
func (p *Placed) names() func(name string) bool {
	names, open := map[string]bool{}, false
	for _, name := range reserved {
		names[name] = true
	}
	for _, g := range p.Groups {
		names[g.Name] = true
	}
	for _, own := range p.Proxies {
		names[own.Name] = names[own.Name] || own.Err == ""
	}
	for _, provider := range p.ProxyProviders {
		nodes, known := p.Nodes[provider.Name]
		open = open || !known
		for _, n := range nodes {
			names[n.As] = true
		}
	}
	leads := map[string]bool{}
	var exists func(name string) bool
	exists = func(name string) bool {
		via, there := p.via[name], names[name] || open && name != ""
		if via == "" || !there {
			return there
		}
		if ok, known := leads[name]; known {
			return ok
		}
		leads[name] = false // when it goes round in a circle
		leads[name] = exists(via)
		return leads[name]
	}
	return exists
}

// settle finds the groups that have no members, or none but such groups. They
// get their fallback instead. Where there is none, no other group offers them:
// what is sent there would go out without a proxy.
func settle(groups map[string]GroupMembers, fallback func(group string) string) {
	bare := map[string]bool{}
	for more := true; more; {
		more = false
		for name, g := range groups {
			if bare[name] || len(g.Pending) > 0 || slices.ContainsFunc(g.Members, func(m string) bool { return !bare[m] }) {
				continue
			}
			more = true
			if !g.Fallback {
				if other := fallback(name); other != "" && !bare[other] {
					g.Members, g.Fallback = []string{other}, true
					groups[name] = g
					continue
				}
			}
			bare[name] = true
		}
	}
	for name, g := range groups {
		g.Members = slices.DeleteFunc(g.Members, func(m string) bool { return bare[m] })
		g.Fallback = g.Fallback && !bare[name]
		groups[name] = g
	}
}

// uses tells which groups something other than a group sends connections to:
// a rule, a DNS server, a node that connects through it. What the sections of
// the targets name is theirs to know, so any mention there counts.
func (p *Placed) uses() func(group string) bool {
	named := map[string]bool{}
	for _, r := range p.Rules {
		if r.Err == "" && !r.Disabled {
			named[r.Outbound] = true
		}
	}
	for name, via := range p.via {
		if p.exists(name) {
			named[via] = true
		}
	}
	p.eachServer(func(_ []any, _ *yaml.Node, s DNSServer) {
		if s.Outbound != ByRules {
			named[s.Outbound] = true
		}
	})
	var said []string
	var read func(n *yaml.Node)
	read = func(n *yaml.Node) {
		if n == nil {
			return
		}
		said = append(said, n.Value)
		for _, child := range n.Content {
			read(child)
		}
	}
	for _, id := range Sections {
		read(tree.Lookup(p.root, id))
		for _, g := range p.Groups {
			read(tree.Lookup(g.node, id))
		}
	}
	return func(group string) bool {
		return named[group] || slices.ContainsFunc(said, func(text string) bool { return strings.Contains(text, group) })
	}
}

// answers reports whether the network a DNS server is of has a node here.
func (p *Placed) answers(srv DNSServer) bool {
	for _, own := range p.Proxies {
		if own.Name == srv.Host {
			return strings.EqualFold(own.Type, srv.Type)
		}
	}
	for _, nodes := range p.Nodes {
		for _, n := range nodes {
			if n.As == srv.Host {
				return n.Type == srv.Type
			}
		}
	}
	return false
}

// dialers are what nodes connect through.
func (p *Placed) dialers() map[string]string {
	via := map[string]string{}
	for _, own := range p.Proxies {
		if d := node.Str(own.Spec["dialer-proxy"]); d != "" {
			via[own.Name] = d
		}
	}
	for _, nodes := range p.Nodes {
		for _, n := range nodes {
			if n.Via != "" {
				via[n.As] = n.Via
			}
		}
	}
	return via
}

func (p *Placed) detours() func(group, node string) string {
	// What a group draws from sources is no link: it leaves out what would
	// lead back to it.
	next, isGroup := links{}, map[string]bool{}
	for from, to := range p.via {
		next[from] = []string{to}
	}
	for _, g := range p.Groups {
		isGroup[g.Name] = true
		next[g.Name] = append(slices.Clone(g.Proxies), g.EmptyFallback)
	}
	// The first group on the way of a node, by way of other nodes or not.
	first := map[string]string{}
	var firstOf func(node string) string
	firstOf = func(node string) string {
		if g, ok := first[node]; ok {
			return g
		}
		first[node] = "" // when it goes round in a circle
		d := p.via[node]
		if d != "" && !isGroup[d] {
			d = firstOf(d)
		}
		first[node] = d
		return d
	}
	reach := map[string]map[string]bool{}
	return func(group, node string) string {
		g := firstOf(node)
		if g == "" {
			return ""
		}
		if reach[g] == nil {
			reach[g] = next.reach(g)
		}
		if reach[g][group] {
			return g
		}
		return ""
	}
}

// loops reports outbounds that hand connections round in a circle, for ever:
// groups that offer each other, nodes that connect through each other, and
// both together. What groups leave out for that reason is in none. With given,
// neither are the nodes devices do not get.
func (p *Placed) loops(given bool) []Diagnostic {
	next, groups := links{}, map[string]*Group{}
	var names []string
	for i := range p.Groups {
		g := &p.Groups[i]
		groups[g.Name], names = g, append(names, g.Name)
	}
	for _, g := range p.Groups {
		add := func(name string) {
			if name != "" && (groups[name] != nil || p.via[name] != "") {
				next[g.Name] = append(next[g.Name], name)
			}
		}
		for _, name := range p.Members[g.Name].Members {
			add(name)
		}
		add(p.fallback(g))
	}
	// Where the nodes come from, to say where something is wrong with them.
	from := map[string]Diagnostic{}
	place := func(node string, at Diagnostic) {
		if via := p.via[node]; via != "" && next[node] == nil && (!given || p.exists(node)) {
			next[node], from[node], names = []string{via}, at, append(names, node)
		}
	}
	for i, own := range p.Proxies {
		place(own.Name, Diagnostic{Line: own.Line, Path: []any{"proxies", i}})
	}
	for _, provider := range p.ProxyProviders {
		at := Diagnostic{Line: provider.Line, Path: []any{"proxy-providers", provider.Name}}
		if provider.Dialer != "" {
			at.Message = "来源「" + provider.Name + "」的节点不能将同一来源的节点设为前置代理"
		}
		for _, n := range p.Nodes[provider.Name] {
			place(n.As, at)
		}
	}
	var out []Diagnostic
	for _, way := range next.loops(names) {
		text := strings.Join(way, " → ")
		i := slices.IndexFunc(way, func(name string) bool { return groups[name] == nil })
		if i < 0 {
			g, by := groups[way[0]], "proxies"
			if !slices.Contains(g.Proxies, way[1]) {
				by = "empty-fallback"
			}
			out = append(out, Diagnostic{Level: "error", Line: g.Line, Path: []any{"proxy-groups", g.Index, by}, Message: "策略组循环引用：" + text})
			continue
		}
		d := from[way[i]]
		if d.Level = "error"; d.Message == "" || len(way) > 2 {
			d.Message = "前置代理循环：" + text
		}
		out = append(out, d)
	}
	return out
}

// membersOf are the members of one group, whatever is in those that are groups.
// It is none itself, or going from member to member would never end.
func (p *Placed) membersOf(g Group) GroupMembers {
	var result GroupMembers
	taken := map[string]bool{g.Name: true}
	take := func(name string) {
		if taken[name] || !p.exists(name) {
			return // check.go reports the group itself, and what does not exist.
		}
		taken[name] = true
		list := &result.Members
		if p.through(g.Name, name) != "" {
			list = &result.Through
		}
		*list = append(*list, name)
	}
	for _, name := range g.Proxies {
		take(name)
	}
	var drawn []ProviderNode
	if g.All || g.AllProxies {
		for _, own := range p.Proxies {
			drawn = append(drawn, ProviderNode{Summary: node.Summary{Name: own.Name, Type: own.Type}, As: own.Name})
		}
	}
	use := g.Use
	if g.All || g.AllProviders {
		use = nil
		for _, provider := range p.ProxyProviders {
			use = append(use, provider.Name)
		}
	}
	for _, name := range use {
		if p.ProxyProvider(name) == nil {
			continue // check.go reports the missing provider
		}
		nodes, known := p.Nodes[name]
		if !known {
			result.Pending = append(result.Pending, name)
		}
		drawn = append(drawn, nodes...)
	}
	// check.go reports a filter that cannot be read.
	if filter, err := node.NewFilter(g.Filter, g.ExcludeFilter, g.ExcludeType); err == nil {
		for _, i := range filter.Pick(len(drawn), func(i int) (name, kind string) { return drawn[i].Name, drawn[i].Type }) {
			take(drawn[i].As)
		}
	}
	return result
}
