package target

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Groups of dae only have nodes. So one of the profile for choosing between
// groups can only be what is chosen without a choice, and one that picks its
// member by itself has the nodes of the groups in it.

// daeGroup is a group of dae, for the one of the profile with the name. When
// that comes down to another one, it is of the kind and has the nodes of that,
// with the settings of both.
type daeGroup struct {
	*profile.PlannedGroup
	name     string
	sections []*yaml.Node
	nodes    []string
}

// groups works out what each group of the profile comes down to, and writes
// those that are left.
func (d *dae) groups() {
	d.tree = obj()
	offered, mixed := d.offer()
	made, instead := map[string]*daeGroup{}, map[string]string{}
	for i := range offered {
		g := &offered[i]
		if nodes, first := d.choose(g, mixed[g.Name]); first != "" {
			instead[g.Name] = first
		} else {
			made[g.Name] = &daeGroup{g, g.Name, []*yaml.Node{d.section(*g, d.more[g.Name]...)}, nodes}
		}
	}
	var own []*daeGroup
	for _, g := range offered {
		if found := d.settle(g.Name, made, instead); found != nil && found.name == g.Name {
			own = append(own, found)
		}
	}
	d.label(own)
	for name := range instead {
		if used := made[name]; used != nil {
			d.exits[name] = d.exits[used.name]
			continue
		}
		end := name
		for instead[end] != "" {
			end = instead[end]
		}
		d.exits[name] = cmp.Or(d.builtin(end), daeBlock)
	}
	d.pace(own)
	for _, g := range own {
		put(d.tree, d.exits[g.name], d.nodeGroup(g))
	}
}

// offer leaves the groups with what dae can use of their members. The second
// result has those with members that are neither nodes nor groups.
func (d *dae) offer() (offered []profile.PlannedGroup, mixed map[string]bool) {
	mixed = map[string]bool{}
	offered = d.plan.Narrow(func(g profile.PlannedGroup, member string) bool {
		if d.labels[member] != "" {
			return true
		}
		// Nodes dae cannot use have notes of their own.
		mixed[g.Name] = mixed[g.Name] || d.straights[member] || slices.Contains(profile.Builtins, member)
		return d.builtin(member) != ""
	})
	clear(d.byName)
	for i, g := range offered {
		d.byName[g.Name] = &offered[i]
	}
	return offered, mixed
}

// choose finds the nodes of a group, or what is always used instead of it.
func (d *dae) choose(g *profile.PlannedGroup, mixed bool) (nodes []string, instead string) {
	note := func(message string) { d.ofGroup(g.Name, Changed, message, "proxy-groups", g.Index) }
	section := d.section(*g, d.more[g.Name]...)
	filtered := mentions(section, daeFilter)
	byHand := g.Type == "select" && !filtered && tree.Lookup(section, daePolicy) == nil
	first, nested := "", false
	for _, m := range g.ByChoice() {
		first = cmp.Or(first, m)
		nested = nested || d.byName[m] != nil
		if d.labels[m] != "" {
			nodes = append(nodes, m)
		}
	}
	if nested && !byHand {
		nodes = d.nodesOf(g, map[string]bool{})
	}
	switch {
	case first == "" && !filtered:
		note("没有 dae 能用的节点，经过这些策略组的连接会被拒绝")
		return nil, reject
	case byHand && first != "" && d.labels[first] == "", len(nodes) == 0 && !filtered:
		note("dae 的策略组只能包含代理节点，不能切换到其他策略组或直连：默认成员不是代理节点时，会固定使用它")
		return nil, first
	}
	if nested && !byHand {
		note("dae 的策略组只能包含代理节点，嵌套的策略组已换成其中的节点")
	}
	if mixed || nested && byHand {
		note("dae 的策略组只能包含代理节点，已去掉其他策略组和 DIRECT 这样的成员")
	}
	return nodes, ""
}

// settle finds the group of dae that stands for one of the profile, nil when
// it comes down to no group. One that uses another can have settings of its
// own for that, and is a group then.
func (d *dae) settle(name string, made map[string]*daeGroup, instead map[string]string) *daeGroup {
	if made[name] != nil || instead[name] == "" {
		return made[name]
	}
	g, used := d.byName[name], d.settle(instead[name], made, instead)
	if section := d.section(*g, d.more[g.Name]...); section != nil && len(section.Content) > 0 {
		if used == nil {
			d.ofGroup(name, Lost, noGroup, "proxy-groups", g.Index, daeID)
		} else {
			used = &daeGroup{used.PlannedGroup, name, append(slices.Clip(used.sections), section), used.nodes}
		}
	}
	made[name] = used
	return used
}

// label finds names for the groups that dae takes.
func (d *dae) label(groups []*daeGroup) {
	var numbered []string
	for _, g := range groups {
		name := cmp.Or(textAt(g.sections[len(g.sections)-1], "name"), g.name)
		id := slug(name, "group", d.taken)
		if d.exits[g.name] = id; !strings.ContainsFunc(name, isLatin) {
			numbered = append(numbered, g.name+"（"+id+"）")
		}
	}
	if len(numbered) > 0 {
		// All of them, as nothing else tells which is which.
		d.changed("dae 的策略组只能用英文和数字命名，其他名称已改用编号："+strings.Join(numbered, "、")+"。可以在策略组的 dae 设置里指定名称", "proxy-groups")
	}
}

// pace finds what groups test their nodes with that do not say otherwise.
func (d *dae) pace(groups []*daeGroup) {
	var tolerances []int
	for _, g := range groups {
		if g.Type != "select" {
			d.interval = cmp.Or(d.interval, g.Interval)
		}
		if g.Type == "url-test" {
			tolerances = append(tolerances, g.Tolerance)
		}
	}
	if len(tolerances) > 0 {
		// None, for a group, would mean to do like the others.
		d.tolerance = slices.Min(tolerances)
	}
}

// nodesOf lists the usable nodes of a group and of the groups in it.
func (d *dae) nodesOf(g *profile.PlannedGroup, seen map[string]bool) []string {
	seen[g.Name] = true
	var out []string
	for _, m := range g.Members {
		if inner := d.byName[m]; inner != nil && !seen[m] {
			out = append(out, d.nodesOf(inner, seen)...)
		} else if d.labels[m] != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// nodeGroup writes a group, with the sections it has.
func (d *dae) nodeGroup(g *daeGroup) *yaml.Node {
	out := d.written(g)
	for _, section := range g.sections {
		d.target.groupShape.lay(out, section)
	}
	if i := tree.Index(out, "name"); i >= 0 {
		out.Content = slices.Delete(out.Content, i, i+2)
	}
	return out
}

// written is what the profile says about a group.
func (d *dae) written(g *daeGroup) *yaml.Node {
	out, nodes := obj(), g.nodes
	// Without a filter a group has every node there is, so beside others all
	// of them have to be named.
	filtered := slices.ContainsFunc(g.sections, func(s *yaml.Node) bool { return mentions(s, daeFilter) })
	switch {
	case len(nodes) == 0:
	case g.Type == "fallback":
		// Far enough apart that the first one that works always wins.
		var filters []string
		for i, name := range nodes {
			filter := d.named(name)
			if i > 0 {
				filter += fmt.Sprintf(" [add_latency: %ds]", i*10)
			}
			filters = append(filters, filter)
		}
		put(out, daeFilter, filters)
	case filtered || len(nodes) < len(d.order) || d.guests():
		put(out, daeFilter, d.named(nodes...))
	}
	switch g.Type {
	case "select":
		// Members are in the order of the nodes, not of the group.
		in := map[string]bool{}
		for _, name := range nodes {
			in[name] = true
		}
		n := 0
		for _, name := range d.order {
			if len(nodes) > 0 && name == nodes[0] {
				break
			}
			if in[name] {
				n++
			}
		}
		policy := "select"
		if n > 0 {
			policy = fmt.Sprintf("select(%d)", n)
		}
		return put(out, daePolicy, policy)
	case "load-balance":
		put(out, daePolicy, "random")
		d.ofGroup(g.Name, Changed, "dae 的负载均衡组只能随机选择节点", "proxy-groups", g.Index)
	default:
		put(out, daePolicy, "min_moving_avg")
	}
	if u, err := url.Parse(g.URL); err == nil && g.URL != "" && u.Hostname() != "cp.cloudflare.com" && d.says("tcp_check_url") == "" {
		d.ofGroup(g.Name, Changed, "dae 用自带的 cp.cloudflare.com 测速，没有使用策略组的测速地址：它由设备自己解析这个地址，DNS 被污染时所有节点都会显示不可用。需要时可以在 dae 的设置里修改",
			"proxy-groups", g.Index, "url")
	}
	return put(out, "check_interval", when(g.Interval != d.interval, seconds(g.Interval)),
		"check_tolerance", when(g.Type == "url-test" && g.Tolerance != d.tolerance, milliseconds(g.Tolerance)))
}

// guests reports whether the profile's section brings nodes of its own. A
// group without a filter would take them in.
func (d *dae) guests() bool {
	for key, value := range tree.Pairs(d.own) {
		if name, _ := operator(key.Value); slices.Contains(daeLists, name) && !tree.IsNull(value) {
			return true
		}
	}
	return false
}

// named is a filter for nodes by their names.
func (d *dae) named(nodes ...string) string {
	t := term{fn: "name"}
	for _, name := range nodes {
		t.params = append(t.params, param{value: d.labels[name]})
	}
	return t.call()
}

// outbound is what the connections for a name of the profile go to; "" for
// one that says nothing about them. Nodes get a group of their own, as rules
// can only name groups.
func (d *dae) outbound(name string) string {
	if out := cmp.Or(d.exits[name], d.builtin(name)); out != "" {
		return out
	}
	if canonical(name) == pass {
		return ""
	}
	if d.labels[name] == "" {
		return daeBlock
	}
	id := slug(name, "node", d.taken)
	d.exits[name] = id
	put(d.tree, id, obj(daeFilter, d.named(name), daePolicy, "fixed(0)"))
	return id
}
