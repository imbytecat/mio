package profile

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

var groupTypes = []string{"select", "url-test", "fallback", "load-balance"}

// Check returns what is wrong with a config. What Mihomo refuses the file for
// is an error, and so is what surely is a mistake: these keep a profile from
// being published. Warnings point at what does nothing, or something else than
// it looks like.
//
// The nodes of providers can be named like any outbound: as group members,
// rule targets and dialers. While those of a source are not known, a name
// nothing else has may be one of them, which is only a warning. So it is with
// what src does not have, and with what is switched off: the rest goes on
// without it.
func (p *Placed) Check(src Sources) []Diagnostic {
	d := &checker{c: p, src: src, out: slices.Clone(p.Problems), named: map[string]bool{}, undrawn: map[int]bool{}}
	d.settings()
	d.names()
	d.nodes()
	d.proxies()
	d.groups()
	d.rules(p.Rules)
	for _, l := range p.SubRules {
		d.rules(l.Rules)
	}
	d.mentions()
	d.servers()
	d.proxyProviders()
	d.renamed()
	d.ruleProviders()
	d.categories()
	d.out = append(append(d.out, p.loops(false)...), p.ruleLoops()...)
	if Errors(d.out) == 0 && len(d.pending) == 0 {
		d.device()
	}
	return d.out
}

// kindNames are the kinds of outbounds there are.
var kindNames = map[string]string{"builtin": "内置策略", "proxy": "节点", "node": "节点", "group": "策略组"}

type checker struct {
	c   *Placed
	src Sources
	out []Diagnostic
	// outbounds are the names a rule target or group member can be, by
	// kind.
	outbounds map[string]string
	// undrawn are the groups that do not say right where their members come
	// from, by their number.
	undrawn map[int]bool
	// pending names the providers whose nodes are not known yet, and unseen
	// those that are switched off and whose nodes nobody knows.
	pending, unseen []string
	// named holds the outbounds the config names somewhere.
	named map[string]bool
}

func (d *checker) add(level string, line int, msg string, path ...any) {
	d.out = append(d.out, Diagnostic{Level: level, Path: path, Line: line, Message: msg})
}

// adoptable reports what Adopt moves to where profiles keep it.
func (d *checker) adoptable(line int, msg string, path ...any) {
	d.out = append(d.out, Diagnostic{Level: "error", Path: path, Line: line, Message: msg, Fix: FixAdopt})
}

// outbound checks a name the config uses as an outbound, for what it says. That
// it is missing is certain only once the nodes of every source are known. When
// it is switched off, or left out, effect is what comes of that; nothing is said
// of it for "".
func (d *checker) outbound(name string, line int, what, effect string, path ...any) {
	d.named[name] = true
	if _, ok := d.outbounds[name]; ok {
		return
	}
	level, msg := "error", fmt.Sprintf("%s“%s”%s", what, name, d.c.lacks(name))
	switch unsure := slices.Concat(d.pending, d.unseen); {
	case d.c.off[name] && effect == "":
		return
	case d.c.off[name]:
		level, msg = "warning", msg+"，"+effect
	case len(unsure) > 0:
		level, msg = "warning", fmt.Sprintf("%s，但来源“%s”的节点尚未获取，暂时无法确认", msg, strings.Join(unsure, "”“"))
	}
	d.add(level, line, msg, path...)
}

// gone reports whether devices do for now without an outbound there is.
func (d *checker) gone(name string) bool {
	if d.outbounds[name] != "" {
		return !d.c.exists(name)
	}
	return d.c.off[name]
}

func (d *checker) names() {
	d.outbounds = map[string]string{}
	for _, b := range builtins {
		d.outbounds[b] = "builtin"
	}
	for _, p := range d.c.Proxies {
		if d.outbounds[p.Name] == "" && p.Name != "" && !p.off() {
			d.outbounds[p.Name] = "proxy"
		}
	}
	for _, g := range d.c.Groups {
		if g.Name == "" {
			d.add("error", g.Line, "策略组缺少 name", "proxy-groups", g.Index, "name")
			continue
		}
		if strings.TrimSpace(g.Name) != g.Name {
			d.add("error", g.Line, fmt.Sprintf("策略组名称“%s”首尾包含空格，规则无法引用", g.Name), "proxy-groups", g.Index, "name")
		}
		if kind, taken := d.outbounds[g.Name]; taken {
			d.add("error", g.Line, fmt.Sprintf("策略组“%s”与%s重名", g.Name, kindNames[kind]), "proxy-groups", g.Index, "name")
			continue
		}
		d.outbounds[g.Name] = "group"
	}
	if d.outbounds[global] == "" {
		d.outbounds[global] = "builtin"
	}
	// Place gives nodes names nothing else has.
	for _, p := range d.c.ProxyProviders {
		nodes, known := d.c.Nodes[p.Key]
		if !known {
			d.pending = append(d.pending, p.Name)
		}
		for _, n := range nodes {
			d.outbounds[n.As] = "node"
		}
	}
	for _, p := range d.c.whole.ProxyProviders {
		if _, known := d.c.Off[p.Key]; !known && d.c.stops(p) && !p.Slot() {
			d.unseen = append(d.unseen, p.Name)
		}
	}
}

// nodes says when there are none for groups that are to have some. What other
// members such groups have is mostly DIRECT.
func (d *checker) nodes() {
	for _, kind := range d.outbounds {
		if kind == "node" || kind == "proxy" {
			return
		}
	}
	draws := func(g Group) bool { return g.All || g.AllProxies || g.AllProviders || len(g.Use) > 0 }
	if len(d.pending) == 0 && slices.ContainsFunc(d.c.Groups, draws) {
		d.out = append(d.out, Diagnostic{Code: GoesDirect, Level: "warning", Path: []any{"proxy-providers"},
			Message: "配置中没有可用的节点，需要代理的连接将直连"})
	}
}

// proxies checks the nodes written into the config, which have to move into
// the node library.
func (d *checker) proxies() {
	if len(d.c.Proxies) == 0 {
		return
	}
	for i, p := range d.c.Proxies {
		if dialer := node.Str(p.Spec["dialer-proxy"]); dialer != "" && !p.off() {
			d.outbound(dialer, p.Line, "节点“"+p.Name+"”的前置代理", "设备暂时无法获取该节点", "proxies", i)
		}
	}
	fit := 0
	for i, why := range unadoptableProxies(d.c.Proxies) {
		if why == "" {
			fit++
		} else {
			d.add("error", d.c.Proxies[i].Line, why+"，无法移至节点库，请修改或删除", "proxies", i)
		}
	}
	if fit > 0 {
		d.adoptable(tree.Lookup(d.c.root, "proxies").Line, fmt.Sprintf("%d 个节点直接定义在配置中，请先移至节点库", fit), "proxies")
	}
}

// libraryKeys are what an entry using a source of the library may say: the
// rest is the source's, in the library.
var libraryKeys = []string{"type", "url", disabled, "dialer-proxy", "filter", "exclude-filter", "exclude-type", "override"}

// beyond are the keys of a mapping that are none of the known ones.
func beyond(m *yaml.Node, known ...string) []string {
	var out []string
	for key := range tree.Pairs(m) {
		if !slices.Contains(known, key.Value) {
			out = append(out, key.Value)
		}
	}
	return out
}

// expressions reports those that cannot be read. It returns whether there are
// any.
func (d *checker) expressions(line int, whose string, p node.Processing, path ...any) (wrong bool) {
	for _, bad := range p.Unreadable() {
		at := slices.Clip(path)
		for key := range strings.SplitSeq(bad.Key, ".") {
			at = append(at, key)
		}
		d.add("error", line, whose+"的 "+bad.Error(), at...)
		wrong = true
	}
	return wrong
}

func (d *checker) proxyProviders() {
	// Without any node at all there is nothing for devices.
	none, said := "warning", len(d.out)
	if len(d.pending) == 0 && len(d.c.nodes()) == 0 {
		none = "error"
	}
	for _, p := range d.c.ProxyProviders {
		if _, ok := p.Library(); ok && p.Dialer != "" {
			d.outbound(p.Dialer, p.Line, "来源“"+p.Name+"”的前置代理", "设备暂时无法获取其节点", "proxy-providers", p.Key)
			continue
		}
		seen := map[string]bool{}
		for _, n := range d.c.Nodes[p.Key] {
			if n.Via != "" && !seen[n.Via] {
				seen[n.Via] = true
				d.outbound(n.Via, p.Line, "来源“"+p.Name+"”的节点“"+n.As+"”的前置代理", "设备暂时无法获取该节点", "proxy-providers", p.Key)
			}
		}
	}
	for i := said; none == "error" && i < len(d.out); i++ {
		d.out[i].Level = none
	}
	all := slices.ContainsFunc(d.c.Groups, func(g Group) bool { return g.All || g.AllProviders })
	for _, p := range d.c.ProxyProviders {
		path := []any{"proxy-providers", p.Key}
		if p.Slot() {
			d.out = append(d.out, Diagnostic{Code: MissingSource, Level: "error", Path: path, Line: p.Line,
				Message: fmt.Sprintf("来源“%s”未选择订阅或节点，请在“节点”页选择", p.Name)})
			continue
		}
		if _, ok := p.Library(); !ok {
			if why := unadoptableProvider(p); why != "" {
				d.add("error", p.Line, fmt.Sprintf("节点来源“%s”%s，无法移至节点库，请修改或删除", p.Name, why), path...)
				continue
			}
			d.adoptable(p.Line, fmt.Sprintf("节点来源“%s”直接定义在配置中，请先移至节点库", p.Name), path...)
			continue
		}
		if extra := beyond(p.node, libraryKeys...); len(extra) > 0 {
			d.add("error", p.Line, fmt.Sprintf("来源“%s”由节点库管理，不能在配置中设置 %s，请在节点库中修改", p.Name, strings.Join(extra, "、")), path...)
		}
		for _, f := range p.faults {
			at := behind(path, f.path...)
			d.add(f.level, f.line, about(d.c.called(at...), f.text), behind(at, f.at...)...)
		}
		if n := tree.Lookup(tree.Lookup(p.node, "override"), "dialer-proxy"); n != nil {
			d.add("error", n.Line, "来源“"+p.Name+"”的 override.dialer-proxy 应改为 dialer-proxy，与 override 同级", behind(path, "override", "dialer-proxy")...)
		}
		wrong := d.expressions(p.Line, "来源“"+p.Name+"”", p.Processing, path...)
		if nodes, known := d.c.Nodes[p.Key]; !wrong && known && len(nodes) == 0 {
			d.empty(p, none)
		}
		used := all || slices.ContainsFunc(d.c.Groups, func(g Group) bool { return slices.Contains(g.Use, p.Key) }) ||
			slices.ContainsFunc(d.c.Nodes[p.Key], func(n ProviderNode) bool { return d.named[n.As] })
		if _, known := d.c.Nodes[p.Key]; !used && known {
			d.out = append(d.out, Diagnostic{Code: UnusedSource, Level: "warning", Path: path, Line: p.Line,
				Message: fmt.Sprintf("来源“%s”的节点未被策略组使用", p.Name)})
		}
	}
}

// empty says why there is no node of a provider. When someone has switched them
// off, that only matters if there are no others.
func (d *checker) empty(p ProxyProvider, level string) {
	source := "来源“" + p.Name + "”"
	out := Diagnostic{Level: level, Path: []any{"proxy-providers", p.Key}, Line: p.Line}
	switch {
	case d.c.stops(p):
		out.Code, out.Message = SwitchedOff, "没有可用的节点："+source+"已在节点库停用"
	case p.Filter != "" || p.ExcludeFilter != "" || p.ExcludeType != "":
		out.Message = source + "没有匹配筛选条件的节点"
	case len(d.c.Off[p.Key]) > 0:
		out.Code, out.Message = SwitchedOff, "没有可用的节点："+source+"的节点均已在节点库停用"
	default:
		out.Message = source + "没有可用节点"
	}
	if out.Code != SwitchedOff || level == "error" {
		d.out = append(d.out, out)
	}
}

// renamed says that devices get nodes under other names, because other
// outbounds took theirs.
func (d *checker) renamed() {
	for _, p := range d.c.ProxyProviders {
		var names []string
		for _, n := range d.c.Nodes[p.Key] {
			if n.As != n.Name {
				names = append(names, n.As)
			}
		}
		if len(names) == 0 {
			continue
		}
		examples := "“" + strings.Join(names[:min(len(names), 2)], "”“") + "”"
		if len(names) > 2 {
			examples += "等"
		}
		d.add("warning", p.Line, fmt.Sprintf("来源“%s”有 %d 个节点与其他节点或策略组重名，在设备上将重命名为%s。可为该来源的节点添加名称前缀", p.Name, len(names), examples),
			"proxy-providers", p.Key)
	}
}

func (d *checker) member(g Group, name string, path ...any) {
	kind, ok := d.outbounds[name]
	if !ok && d.c.whole.ProxyProvider(name) != nil {
		d.add("error", g.Line, fmt.Sprintf("策略组“%s”的成员“%s”是节点来源，请通过 use 引入", g.Name, name), path...)
		return
	}
	if name == global && kind == "builtin" {
		d.add("error", g.Line, fmt.Sprintf("策略组“%s”不能包含内置的 GLOBAL", g.Name), path...)
		return
	}
	d.outbound(name, g.Line, "策略组“"+g.Name+"”的成员", "", path...)
}

func (d *checker) groups() {
	uses := d.c.uses()
	stuck := len(d.c.Proxies) > 0 && !slices.Contains(unadoptableProxies(d.c.Proxies), "")
	// Picked, such a node connects through itself, for ever.
	detour := func(g Group, name, what string, path ...any) {
		if via := d.c.through(g.Name, name); via == g.Name {
			d.add("error", g.Line, fmt.Sprintf("节点“%s”通过策略组“%s”连接，不能作为其%s", name, via, what), path...)
		} else if via != "" {
			d.add("error", g.Line, fmt.Sprintf("节点“%s”通过策略组“%s”连接，“%s”又经过“%s”，因此不能作为“%s”的%s", name, via, via, g.Name, g.Name, what), path...)
		}
	}
	for _, g := range d.c.Groups {
		if g.Name == "" {
			// It has to get one first, which outbounds has said.
			continue
		}
		path := []any{"proxy-groups", g.Index}
		switch {
		case g.Type == "":
			d.add("error", g.Line, fmt.Sprintf("策略组“%s”缺少 type", g.Name), append(path, "type")...)
		case !slices.Contains(groupTypes, g.Type):
			d.add("error", g.Line, fmt.Sprintf("策略组“%s”的类型“%s”无效", g.Name, g.Type), append(path, "type")...)
		}
		for j, m := range g.Proxies {
			if m == g.Name {
				d.add("error", g.Line, fmt.Sprintf("策略组“%s”不能引用自身", g.Name), append(path, "proxies", j)...)
				continue
			}
			d.member(g, m, append(path, "proxies", j)...)
			detour(g, m, "成员", append(path, "proxies", j)...)
		}
		for j, name := range g.Use {
			if d.c.whole.ProxyProvider(name) == nil {
				d.add("error", g.Line, fmt.Sprintf("策略组“%s”使用的节点来源“%s”不存在", g.Name, name), append(path, "use", j)...)
			}
		}
		if len(g.Proxies) == 0 && len(g.Use) == 0 && !g.All && !g.AllProxies && !g.AllProviders && !d.undrawn[g.Index] {
			d.add("error", g.Line, fmt.Sprintf("策略组“%s”没有成员，请添加固定成员或引入节点", g.Name), append(path, "proxies")...)
		} else if m := d.c.Members[g.Name]; len(m.Members) == 0 && len(m.Pending) == 0 && uses(g.Name) {
			d.out = append(d.out, Diagnostic{Code: GoesDirect, Level: "warning", Path: append(path, "proxies"), Line: g.Line,
				Message: fmt.Sprintf("策略组“%s”没有成员，经过该策略组的连接将直连", g.Name)})
		}
		for _, half := range []string{allProxies, allProviders} {
			n, msg := tree.Lookup(g.node, half), fmt.Sprintf("策略组“%s”的 %s 请改用 include-all", g.Name, half)
			switch {
			case n == nil:
			case stuck && g.AllProxies && !g.AllProviders && !g.All:
				// It stays until one of the nodes can move.
				d.add("error", n.Line, msg, append(path, half)...)
			default:
				d.adoptable(n.Line, msg, append(path, half)...)
			}
		}
		d.expressions(g.Line, "策略组“"+g.Name+"”", node.Processing{Filter: g.Filter, ExcludeFilter: g.ExcludeFilter}, path...)
		if other := g.EmptyFallback; other == g.Name {
			d.add("error", g.Line, fmt.Sprintf("策略组“%s”不能引用自身", g.Name), append(path, "empty-fallback")...)
		} else if other != "" {
			d.outbound(other, g.Line, "策略组“"+g.Name+"”的备用策略", "暂不生效", append(path, "empty-fallback")...)
			detour(g, other, "备用策略", append(path, "empty-fallback")...)
		}
		members := d.c.Members[g.Name].Members
		if name := g.Selected; name != "" && len(d.pending) == 0 && len(members) > 0 && !slices.Contains(members, name) {
			why := "不在成员中"
			if d.outbounds[name] == "" {
				why = d.c.lacks(name)
			}
			d.add("warning", g.Line, fmt.Sprintf("策略组“%s”的默认成员“%s”%s，将使用首个成员", g.Name, name, why), append(path, "default-selected")...)
		}
	}
}

func (d *checker) ruleProviders() {
	used := d.c.ruleSetRefs()
	for _, p := range d.c.RuleProviders {
		path := []any{"rule-providers", p.Key}
		if _, ok := p.Library(); ok {
			if extra := beyond(p.node, "type", "url"); len(extra) > 0 {
				d.add("error", p.Line, fmt.Sprintf("规则集“%s”由规则库管理，不能在配置中设置 %s，请在规则库中修改", p.Name, strings.Join(extra, "、")), path...)
			}
			if !used[p.Key] {
				d.add("warning", p.Line, fmt.Sprintf("规则集“%s”未被使用", p.Name), path...)
			}
			continue
		}
		if why := unadoptable(p); why != "" {
			d.add("error", p.Line, fmt.Sprintf("规则集“%s”%s，无法移至规则库，请修改或删除", p.Name, why), path...)
			continue
		}
		d.adoptable(p.Line, fmt.Sprintf("规则集“%s”直接定义在配置中，请先移至规则库", p.Name), path...)
	}
}

// rules checks `rules`, or a list of `sub-rules`.
func (d *checker) rules(list []Rule) {
	matched, top := false, true
	for _, r := range list {
		top = r.list() == ""
		if r.Disabled {
			continue
		}
		if r.Err != "" {
			d.add("error", r.Line, r.Err, r.Path...)
			continue
		}
		if matched {
			d.add("warning", r.Line, "MATCH 之后的规则不会生效", r.Path...)
		}
		matched = matched || r.Type == rule.Match && r.Outbound != Pass && r.Outbound != passRule
		if value, why := r.Condition.Idle(); why != "" {
			d.add("warning", r.Line, fmt.Sprintf("“%s”不会匹配任何连接：%s", value, why), r.Path...)
		}
		if r.Idle != "" {
			d.add("warning", r.Line, fmt.Sprintf("规则末尾的 %s 不生效，可用的参数为 no-resolve 和 src", r.Idle), r.Path...)
		}
		for _, name := range r.providers() {
			if d.c.RuleProvider(name) == nil {
				d.add("error", r.Line, fmt.Sprintf("规则集“%s”不存在", name), r.Path...)
			}
		}
		switch {
		case r.List == "" && top && r.Type == rule.Match && d.gone(r.Outbound):
			// Everything else would go out without a proxy.
			d.add("error", r.Line, fmt.Sprintf("MATCH 的策略“%s”%s，请更换为其他策略", r.Outbound, d.c.lacks(r.Outbound)), r.Path...)
		case r.List == "":
			d.outbound(r.Outbound, r.Line, "策略", "使用此策略的规则暂不生效", r.Path...)
		case d.c.subRule(r.List) == nil:
			d.add("error", r.Line, fmt.Sprintf("子规则“%s”不存在", r.List), r.Path...)
		}
		if top && r.Outbound == passRule {
			d.add("warning", r.Line, "PASS-RULE 仅在子规则（sub-rules）中有效，在此处将拒绝连接。如需继续匹配后续规则，请使用 PASS", r.Path...)
		}
	}
	if len(list) > 0 && top && !matched {
		d.add("warning", 0, "没有 MATCH 规则，其余连接将直连", "rules")
	}
}

// device looks at what a device gets of a config without mistakes: how it
// finds the nodes, and where its connections over UDP go.
func (d *checker) device() {
	dev, err := d.c.device(d.src)
	if err != nil {
		return // This is in one of the other messages.
	}
	if by, why := dev.findNodes(); why != "" {
		d.add("warning", tree.Lookup(d.c.root, "dns").Line, "节点的域名由 "+by+" 解析："+why+"。可在 proxy-server-nameserver 中设置可直连的服务器", "dns", "proxy-server-nameserver")
	}
	if r, why := dev.strayUDP(); why != "" {
		stray := Diagnostic{Level: "warning", Path: r.Path, Line: r.Line, Message: why + "，QUIC 等 UDP 连接将直连"}
		if dev.ways.off(r.Outbound, map[string]bool{}) {
			stray.Fix = FixUDP
		} else {
			stray.Message += fmt.Sprintf("。可在规则“%s”前添加 NETWORK,udp,REJECT", r.Raw)
		}
		d.out = append(d.out, stray)
	}
}

// strayUDP finds the last of the rules that all connections over UDP come to
// when Mihomo passes over them, and why it does. What none of the others
// matches goes out directly then.
func (d *device) strayUDP() (last Rule, why string) {
	e := &evaluator{network: "udp", any: true}
	e.walk(d.rules, func(name string) []Rule { return d.lists[name] }, func(r Rule, o outcome) step {
		next, skips := d.ways.after(r, "udp")
		switch {
		case o.v != hit || next == onward || r.Outbound == Pass:
		case next == leaving:
			last, why = r, skips.reason
		default:
			last, why = Rule{}, ""
		}
		return next
	})
	return last, why
}

// Errors reports whether any diagnostic blocks publishing.
func Errors(list []Diagnostic) int {
	n := 0
	for _, d := range list {
		if d.Level == "error" {
			n++
		}
	}
	return n
}
