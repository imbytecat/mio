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

// Check returns structural and semantic problems. Errors keep a profile from
// being published; warnings point at things that are probably mistakes.
//
// The nodes of providers can be named like any outbound: as group members,
// rule targets and dialers. While those of a source are not known, a name
// nothing else has may be one of them, which is only a warning.
func (p *Placed) Check() []Diagnostic {
	d := &checker{c: p, out: slices.Clone(p.Problems), named: map[string]bool{}}
	d.settings()
	d.sections()
	d.names()
	d.nodes()
	d.proxies()
	d.groups()
	d.rules()
	d.servers()
	d.clients()
	d.proxyProviders()
	d.renamed()
	d.ruleProviders()
	return append(d.out, p.loops(false)...)
}

// kindNames are the kinds of outbounds there are.
var kindNames = map[string]string{"builtin": "内置出口", "proxy": "节点", "node": "节点", "group": "策略组"}

type checker struct {
	c   *Placed
	out []Diagnostic
	// outbounds are the names a rule target or group member can be, by
	// kind.
	outbounds map[string]string
	// pending names the providers whose nodes are not known.
	pending []string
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

// outbound checks a name the config uses as an outbound. msg says it is
// missing.
func (d *checker) outbound(name string, line int, msg string, path ...any) {
	d.expect("error", name, line, msg, path...)
}

// expect reports an outbound that is missing, which is certain only once the
// nodes of every source are known.
func (d *checker) expect(level, name string, line int, msg string, path ...any) {
	d.named[name] = true
	if _, ok := d.outbounds[name]; ok {
		return
	}
	if len(d.pending) > 0 {
		level, msg = "warning", fmt.Sprintf("%s，但来源「%s」的节点尚未取得，暂无法确认", msg, strings.Join(d.pending, "」「"))
	}
	d.add(level, line, msg, path...)
}

func (d *checker) names() {
	d.outbounds = map[string]string{}
	for _, b := range Builtins {
		d.outbounds[b] = "builtin"
	}
	for _, p := range d.c.Proxies {
		if d.outbounds[p.Name] == "" && p.Name != "" {
			d.outbounds[p.Name] = "proxy"
		}
	}
	for _, g := range d.c.Groups {
		if g.Name == "" {
			d.add("error", g.Line, "策略组缺少 name", "proxy-groups", g.Index, "name")
			continue
		}
		if strings.TrimSpace(g.Name) != g.Name {
			d.add("error", g.Line, fmt.Sprintf("策略组名称「%s」的前后有空格，规则无法使用它", g.Name), "proxy-groups", g.Index, "name")
		}
		kind, taken := d.outbounds[g.Name]
		if g.Name == passRule {
			kind, taken = "builtin", true
		}
		if taken {
			d.add("error", g.Line, fmt.Sprintf("策略组「%s」与%s重名", g.Name, kindNames[kind]), "proxy-groups", g.Index, "name")
			continue
		}
		d.outbounds[g.Name] = "group"
	}
	// Place gives nodes names nothing else has.
	for _, p := range d.c.ProxyProviders {
		nodes, known := d.c.Nodes[p.Name]
		if !known {
			d.pending = append(d.pending, p.Name)
		}
		for _, n := range nodes {
			d.outbounds[n.As] = "node"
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
			Message: "配置中没有可用的节点，需要代理的连接会直连"})
	}
}

// proxies checks the nodes written into the config, which have to move into
// the node library.
func (d *checker) proxies() {
	if len(d.c.Proxies) == 0 {
		return
	}
	for i, p := range d.c.Proxies {
		if dialer := node.Str(p.Spec["dialer-proxy"]); dialer != "" {
			d.outbound(dialer, p.Line, fmt.Sprintf("节点「%s」的前置代理「%s」不存在", p.Name, dialer), "proxies", i)
		}
	}
	fit := 0
	for i, why := range unadoptableProxies(d.c.Proxies) {
		if why == "" {
			fit++
		} else {
			d.add("error", d.c.Proxies[i].Line, why+"，无法导入节点库，请修改或删除", "proxies", i)
		}
	}
	if fit > 0 {
		d.adoptable(tree.Lookup(d.c.root, "proxies").Line, fmt.Sprintf("%d 个节点直接写在配置里，请先导入节点库", fit), "proxies")
	}
}

// libraryKeys are what an entry using a source of the library may say: the
// rest is the source's, in the library.
var libraryKeys = []string{"type", "url", "dialer-proxy", "filter", "exclude-filter", "exclude-type", "override"}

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
	for _, p := range d.c.ProxyProviders {
		if _, ok := p.Library(); ok && p.Dialer != "" {
			d.outbound(p.Dialer, p.Line, fmt.Sprintf("来源「%s」的前置代理「%s」不存在", p.Name, p.Dialer), "proxy-providers", p.Name)
			continue
		}
		seen := map[string]bool{}
		for _, n := range d.c.Nodes[p.Name] {
			if n.Via != "" && !seen[n.Via] {
				seen[n.Via] = true
				d.outbound(n.Via, p.Line, fmt.Sprintf("来源「%s」的节点「%s」的前置代理「%s」不存在", p.Name, n.As, n.Via), "proxy-providers", p.Name)
			}
		}
	}
	all := slices.ContainsFunc(d.c.Groups, func(g Group) bool { return g.All || g.AllProviders })
	// Without any node at all there is nothing for devices.
	none := "warning"
	if len(d.pending) == 0 && len(d.c.nodes()) == 0 {
		none = "error"
	}
	for _, p := range d.c.ProxyProviders {
		path := []any{"proxy-providers", p.Name}
		if p.Slot() {
			d.out = append(d.out, Diagnostic{Code: MissingSource, Level: "error", Path: path, Line: p.Line,
				Message: fmt.Sprintf("来源「%s」尚未关联节点库，请在「节点」页选择来源", p.Name)})
			continue
		}
		if _, ok := p.Library(); !ok {
			if why := unadoptableProvider(p); why != "" {
				d.add("error", p.Line, fmt.Sprintf("节点来源「%s」%s，无法导入节点库，请修改或删除", p.Name, why), path...)
				continue
			}
			d.adoptable(p.Line, fmt.Sprintf("节点来源「%s」直接写在配置里，请先导入节点库", p.Name), path...)
			continue
		}
		if extra := beyond(p.node, libraryKeys...); len(extra) > 0 {
			d.add("error", p.Line, fmt.Sprintf("来源「%s」引用节点库时不支持 %s，请在节点库管理来源", p.Name, strings.Join(extra, "、")), path...)
		}
		for _, f := range p.faults {
			d.add("error", f.line, "来源「"+p.Name+"」的 "+f.text, append(slices.Clip(path), f.at...)...)
		}
		if n := tree.Lookup(tree.Lookup(p.node, "override"), "dialer-proxy"); n != nil {
			d.add("error", n.Line, "来源「"+p.Name+"」的 override.dialer-proxy 请写成 dialer-proxy，与 override 同级", append(slices.Clip(path), "override", "dialer-proxy")...)
		}
		wrong := d.expressions(p.Line, "来源「"+p.Name+"」", p.Processing, path...)
		if nodes, known := d.c.Nodes[p.Name]; !wrong && known && len(nodes) == 0 {
			why := "没有可用节点"
			if p.Filter != "" || p.ExcludeFilter != "" || p.ExcludeType != "" {
				why = "在当前配置中无匹配节点，请调整筛选条件"
			}
			d.add(none, p.Line, "来源「"+p.Name+"」"+why, path...)
		}
		used := all || slices.ContainsFunc(d.c.Groups, func(g Group) bool { return slices.Contains(g.Use, p.Name) }) ||
			slices.ContainsFunc(d.c.Nodes[p.Name], func(n ProviderNode) bool { return d.named[n.As] })
		if _, known := d.c.Nodes[p.Name]; !used && known {
			d.out = append(d.out, Diagnostic{Code: UnusedSource, Level: "warning", Path: path, Line: p.Line,
				Message: fmt.Sprintf("来源「%s」的节点未被策略组引用", p.Name)})
		}
	}
}

// renamed says that devices get nodes under other names, because other
// outbounds took theirs.
func (d *checker) renamed() {
	for _, p := range d.c.ProxyProviders {
		var names []string
		for _, n := range d.c.Nodes[p.Name] {
			if n.As != n.Name {
				names = append(names, n.As)
			}
		}
		if len(names) == 0 {
			continue
		}
		examples := "「" + strings.Join(names[:min(len(names), 2)], "」「") + "」"
		if len(names) > 2 {
			examples += "等"
		}
		d.add("warning", p.Line, fmt.Sprintf("来源「%s」有 %d 个节点与别的出口重名，在设备上改名为%s。给这个来源的节点加上名称前缀可以区分", p.Name, len(names), examples),
			"proxy-providers", p.Name)
	}
}

func (d *checker) member(g Group, name string, path ...any) {
	if _, ok := d.outbounds[name]; !ok && d.c.ProxyProvider(name) != nil {
		d.add("error", g.Line, fmt.Sprintf("策略组「%s」的成员「%s」是节点来源，请通过 use 引用", g.Name, name), path...)
		return
	}
	d.outbound(name, g.Line, fmt.Sprintf("策略组「%s」的成员「%s」不存在", g.Name, name), path...)
}

func (d *checker) groups() {
	uses := d.c.uses()
	// Picked, such a node connects through itself, for ever.
	detour := func(g Group, name, what string, path ...any) {
		if via := d.c.through(g.Name, name); via == g.Name {
			d.add("error", g.Line, fmt.Sprintf("节点「%s」通过策略组「%s」连接，不能作为它的%s", name, via, what), path...)
		} else if via != "" {
			d.add("error", g.Line, fmt.Sprintf("节点「%s」通过策略组「%s」连接，「%s」又会经过「%s」，因此不能作为「%s」的%s", name, via, via, g.Name, g.Name, what), path...)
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
			d.add("error", g.Line, fmt.Sprintf("策略组「%s」缺少 type", g.Name), append(path, "type")...)
		case !slices.Contains(groupTypes, g.Type):
			d.add("error", g.Line, fmt.Sprintf("策略组「%s」的类型「%s」无效", g.Name, g.Type), append(path, "type")...)
		}
		for j, m := range g.Proxies {
			if m == g.Name {
				d.add("error", g.Line, fmt.Sprintf("策略组「%s」不能引用自身", g.Name), append(path, "proxies", j)...)
				continue
			}
			d.member(g, m, append(path, "proxies", j)...)
			detour(g, m, "成员", append(path, "proxies", j)...)
		}
		for j, name := range g.Use {
			if d.c.ProxyProvider(name) == nil {
				d.add("error", g.Line, fmt.Sprintf("策略组「%s」使用的节点来源「%s」不存在", g.Name, name), append(path, "use", j)...)
			}
		}
		if len(g.Proxies) == 0 && len(g.Use) == 0 && !g.All && !g.AllProxies && !g.AllProviders {
			d.add("error", g.Line, fmt.Sprintf("策略组「%s」未配置成员，请添加固定成员，或从来源加入节点", g.Name), append(path, "proxies")...)
		} else if m := d.c.Members[g.Name]; len(m.Members) == 0 && len(m.Pending) == 0 && uses(g.Name) {
			d.out = append(d.out, Diagnostic{Code: GoesDirect, Level: "warning", Path: append(path, "proxies"), Line: g.Line,
				Message: fmt.Sprintf("策略组「%s」没有成员，经过它的连接会直连", g.Name)})
		}
		for _, half := range []string{allProxies, allProviders} {
			if n := tree.Lookup(g.node, half); n != nil {
				d.adoptable(n.Line, fmt.Sprintf("策略组「%s」的 %s 是 Mihomo 的写法，请改用 include-all", g.Name, half), append(path, half)...)
			}
		}
		d.expressions(g.Line, "策略组「"+g.Name+"」", node.Processing{Filter: g.Filter, ExcludeFilter: g.ExcludeFilter}, path...)
		if other := g.EmptyFallback; other == g.Name {
			d.add("error", g.Line, fmt.Sprintf("策略组「%s」不能引用自身", g.Name), append(path, "empty-fallback")...)
		} else if other != "" {
			d.outbound(other, g.Line, fmt.Sprintf("策略组「%s」的备用出口「%s」不存在", g.Name, other), append(path, "empty-fallback")...)
			detour(g, other, "备用出口", append(path, "empty-fallback")...)
		}
		members := d.c.Members[g.Name].Members
		if name := g.Selected; name != "" && len(d.pending) == 0 && len(members) > 0 && !slices.Contains(members, name) {
			why := "不在成员中"
			if d.outbounds[name] == "" {
				why = "不存在"
			}
			d.add("warning", g.Line, fmt.Sprintf("策略组「%s」的默认成员「%s」%s，将使用第一个成员", g.Name, name, why), append(path, "default-selected")...)
		}
	}
}

func (d *checker) ruleProviders() {
	used := d.c.ruleSetRefs()
	for _, p := range d.c.RuleProviders {
		path := []any{"rule-providers", p.Name}
		if _, ok := p.Library(); ok {
			if extra := beyond(p.node, "type", "url"); len(extra) > 0 {
				d.add("error", p.Line, fmt.Sprintf("规则集「%s」引用规则库时不支持 %s，请在规则库管理规则集", p.Name, strings.Join(extra, "、")), path...)
			}
			if !used[p.Name] {
				d.add("warning", p.Line, fmt.Sprintf("规则集「%s」未被引用", p.Name), path...)
			}
			continue
		}
		if why := unadoptable(p); why != "" {
			d.add("error", p.Line, fmt.Sprintf("规则集「%s」%s，无法导入规则库，请修改或删除", p.Name, why), path...)
			continue
		}
		d.adoptable(p.Line, fmt.Sprintf("规则集「%s」直接写在配置里，请先导入规则库", p.Name), path...)
	}
}

func (d *checker) rules() {
	matched := false
	for _, r := range d.c.Rules {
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
		matched = matched || r.Type == rule.Match && r.Outbound != Pass
		if value, why := r.Condition.Idle(); why != "" {
			d.add("warning", r.Line, fmt.Sprintf("「%s」匹配不到任何连接：%s", value, why), r.Path...)
		}
		if r.Idle != "" {
			d.add("warning", r.Line, fmt.Sprintf("规则末尾的 %s 不起作用，可用的参数有 no-resolve 和 src", r.Idle), r.Path...)
		}
		for _, name := range r.Providers() {
			if d.c.RuleProvider(name) == nil {
				d.add("error", r.Line, fmt.Sprintf("规则集「%s」不存在", name), r.Path...)
			}
		}
		d.outbound(r.Outbound, r.Line, fmt.Sprintf("出口「%s」不存在", r.Outbound), r.Path...)
	}
	if len(d.c.Rules) > 0 && !matched {
		d.add("warning", 0, "未设置 MATCH 规则，未匹配的连接将直连", "rules")
	}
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
