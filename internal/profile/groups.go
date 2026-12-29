package profile

import (
	"cmp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
)

// Placed is a config with the nodes of its providers in place, as far as Mio
// knows them, and with the members its groups get from that.
//
// What is switched off is not there, but it keeps its name: whatever goes by that
// does without for now, and all the rest is the same as before.
type Placed struct {
	// Config is without the providers and groups that are switched off, and
	// whole has them.
	*Config
	whole *Config
	// Nodes are those of every provider. One that is missing is not known yet.
	Nodes map[string][]ProviderNode
	// Off are the nodes of all providers that devices do not get: switched off,
	// or left out by a filter. One that is missing is not known.
	Off map[string][]ProviderNode
	// Members are what the groups offer.
	Members map[string]GroupMembers

	// stopped names the providers whose source is switched off in the library.
	stopped []string
	// off tells the names of the outbounds that are not there because they are
	// switched off, or left out.
	off map[string]bool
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
	// At is its place among what is known of the nodes of the provider.
	At int
	// As is the node's name on devices. Devices get every node in
	// `proxies`, where names are unique, so a node named like a group, a node
	// of `proxies` or a node of an earlier provider gets a number.
	As string
	// Via is the outbound it connects through, as devices call it; "" when
	// it connects directly.
	Via string
}

// reserved are the names Mihomo gives outbounds of its own.
var reserved = append(slices.Clone(builtins), global)

// Place puts the nodes of the providers where devices find them. nodes are
// what is known of them, after all processing, those that are node.Off included.
// stopped names the providers whose source is switched off in the library.
func (c *Config) Place(nodes map[string][]node.Node, stopped ...string) *Placed {
	p := &Placed{Config: c.on(), whole: c, stopped: stopped, off: map[string]bool{}}
	p.name(nodes)
	p.via = p.dialers()
	p.exists, p.through = p.names(), p.detours()
	p.Members = p.members()
	return p
}

// on is the config without the providers and groups that are switched off.
func (c *Config) on() *Config {
	out := *c
	out.ProxyProviders = slices.DeleteFunc(slices.Clone(c.ProxyProviders), func(p ProxyProvider) bool { return p.Disabled })
	out.Groups = slices.DeleteFunc(slices.Clone(c.Groups), func(g Group) bool { return g.Disabled })
	return &out
}

// stops reports whether devices get no node of a provider, whatever it has.
func (p *Placed) stops(of ProxyProvider) bool {
	return of.Disabled || slices.Contains(p.stopped, of.Name)
}

// name gives every node of the providers the name devices know it by,
// providers in the config's order. One that is switched off has the name it would
// have: another in its place would get what is meant for it, and those behind it
// would go by other names. What filters leave out has what is left.
func (c *Placed) name(nodes map[string][]node.Node) {
	// These mean the same whatever the providers hold.
	fixed, used := map[string]bool{}, node.Names{}
	fix := func(name string, off bool) {
		fixed[name], c.off[name] = true, c.off[name] || off
		used.Take(name)
	}
	for _, name := range reserved {
		fix(name, false)
	}
	for _, own := range c.Proxies {
		fix(own.Name, own.off())
	}
	for _, g := range c.whole.Groups {
		fix(g.Name, g.Disabled)
	}
	c.Nodes, c.Off = map[string][]ProviderNode{}, map[string][]ProviderNode{}
	for _, p := range c.whole.ProxyProviders {
		_, known := nodes[p.Name]
		if !p.Disabled && (known || c.stops(p)) {
			c.Nodes[p.Name] = []ProviderNode{}
		}
		if known {
			c.Off[p.Name] = []ProviderNode{}
		}
	}
	for _, left := range []bool{false, true} {
		for _, p := range c.whole.ProxyProviders {
			for i, n := range nodes[p.Name] {
				if node.LeftOut(n) != left {
					continue
				}
				d := ProviderNode{Summary: node.Describe(n), node: n, At: i}
				d.As = used.Own(d.Name)
				to := c.Nodes
				if c.stops(p) || node.Off(n) {
					to, c.off[d.As] = c.Off, true
				}
				to[p.Name] = append(to[p.Name], d)
			}
		}
	}
	// To a node, any other name is first that of one of the same provider,
	// whatever devices call it. The config says what a whole provider connects
	// through, and names it as devices do.
	for _, p := range c.ProxyProviders {
		own, nodes := map[string]string{}, c.Nodes[p.Name]
		for _, n := range nodes {
			if _, ok := own[n.Name]; !ok && !fixed[n.Name] {
				own[n.Name] = n.As
			}
		}
		for i, n := range nodes {
			nodes[i].Via = cmp.Or(p.Dialer, own[n.Dialer], n.Dialer)
		}
	}
}

// lacks says why there is no outbound with a name.
func (p *Placed) lacks(name string) string {
	switch {
	case p.off[name]:
		return "已停用或被排除"
	case p.via[name] != "":
		return "的前置代理不可用"
	}
	return "不存在"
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
	if other := g.EmptyFallback; other != g.Name && p.offers(other) && p.through(g.Name, other) == "" {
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
		names[own.Name] = names[own.Name] || own.Err == "" && !own.off()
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

// offers reports whether there is an outbound that groups can have as a member.
func (p *Placed) offers(name string) bool {
	return p.exists(name) && (name != global || slices.ContainsFunc(p.Groups, func(g Group) bool { return g.Name == global }))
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

// uses tells which groups something other than a group sends connections to: a
// rule, a setting, a node that connects through it.
func (p *Placed) uses() func(group string) bool {
	used := map[string]bool{}
	p.eachRule(func(r Rule) {
		if r.Err == "" && !r.Disabled {
			used[r.Outbound] = true
		}
	})
	for name, via := range p.via {
		if p.exists(name) {
			used[via] = true
		}
	}
	p.eachText(func(_ []any, text *yaml.Node, is *syntax) {
		if is.outbound != nil {
			used[is.outbound(text.Value)] = true
		}
	})
	return func(group string) bool { return used[group] }
}

// answers reports whether the network a DNS server is of has a node here.
func (p *Placed) answers(srv dnsServer) bool {
	for _, own := range p.Proxies {
		if own.Name == srv.Host && !own.off() {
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
		if d := node.Str(own.Spec["dialer-proxy"]); d != "" && !own.off() {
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
			at.Message = "来源“" + provider.Name + "”的节点不能将同一来源的节点设为前置代理"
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
		if taken[name] || !p.offers(name) {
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
