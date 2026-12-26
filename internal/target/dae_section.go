package target

import (
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What a profile's section for dae does to the rest of its config.

// share takes what the section says about groups of the profile out of it. They
// have it like what they say for dae themselves.
func (d *dae) share() {
	var idle []string
	for groups := range signed(d.own, "group") {
		var left []*yaml.Node
		for key, group := range tree.Pairs(groups) {
			name, how := operator(key.Value)
			switch {
			case !d.plan.HasGroup(name) || how != merge || group.Kind != yaml.MappingNode:
				left = append(left, key, group)
			case d.byName[name] == nil:
				idle = append(idle, name)
			default:
				d.more[name] = append(d.more[name], group.Content...)
			}
		}
		groups.Content = left
	}
	if len(idle) > 0 {
		d.lost("dae 部分修改的策略组没有成员，不会写进配置，已忽略。涉及 "+counted(idle, "个策略组"), daeID, "group")
	}
}

// translate puts dae's names for the outbounds of the profile in the place of
// those the section has. It can name them like all others do: dae takes few of
// their names, and numbers change with the groups there are.
func (d *dae) translate() {
	own := map[string]bool{daeDirect: true, daeBlock: true}
	for groups := range signed(d.own, "group") {
		var left []*yaml.Node
		for key, group := range tree.Pairs(groups) {
			name, _ := operator(key.Value)
			switch to := d.exits[name]; {
			case !d.plan.HasGroup(name):
				own[name] = true
			case tree.Lookup(d.tree, to) != nil:
				key = tree.Text(strings.Replace(key.Value, name, to, 1))
			default:
				if !tree.IsNull(group) {
					d.ofGroup(name, Lost, noGroup, daeID, "group")
				}
				continue
			}
			left = append(left, key, group)
		}
		groups.Content = left
	}
	ours := func(name string) bool { return d.exits[name] != "" || d.builtin(name) != "" || d.labels[name] != "" }
	line := func(n *yaml.Node) {
		front, name, rest := profile.Aim(n.Value, func(name string) bool { return own[name] || ours(name) })
		if n.Kind != yaml.ScalarNode || own[name] || !ours(name) {
			return
		}
		if out := d.outbound(name); out != "" {
			n.Value = front + out + rest
		}
	}
	for routing := range signed(d.own, "routing") {
		for rules := range signed(routing, daeRules) {
			for _, rule := range tree.Items(rules) {
				line(rule)
			}
		}
		for out := range signed(routing, daeFallback) {
			line(out)
		}
	}
}

// noGroup is why dae's settings for a group come to nothing.
const noGroup = "默认成员是直连或拒绝的策略组不会写进 dae 的配置，它们的 dae 设置不起作用"

// judged are the servers whose answers a line is about.
var judged = regexp.MustCompile(`\bupstream\(([^()]*)\)`)

// whole finds what the finished config names and does not have.
func (d *dae) whole(root *yaml.Node) error {
	if tree.Lookup(root, "include") != nil {
		return nil // Other files may have it.
	}
	var l lacks
	keys := func(m *yaml.Node, more ...string) map[string]bool {
		out := map[string]bool{}
		for key := range tree.Pairs(m) {
			out[key.Value] = true
		}
		for _, name := range more {
			out[name] = true
		}
		return out
	}
	for _, part := range []string{"global", "routing"} {
		if tree.Lookup(root, part) == nil {
			l.flaw("配置缺少 " + part + " 部分")
		}
	}
	groups := keys(tree.Lookup(root, "group"))
	for name, group := range tree.Pairs(tree.Lookup(root, "group")) {
		switch {
		case !daeName.MatchString(name.Value):
			// dae's names for those of the profile are fine.
			l.flaw("策略组「" + name.Value + "」不是配置里的策略组。自己添加的策略组只能用英文、数字和 - _ . 命名")
		case tree.Lookup(group, daePolicy) == nil:
			l.flaw("策略组「" + name.Value + "」缺少 policy")
		}
	}
	// aimless notes a line that does not say where to go.
	aimless := func(line, name string) bool {
		if name == "" {
			l.flaw("规则「" + line + "」没有写出口")
		}
		return name == ""
	}
	for i, block := range []*yaml.Node{tree.Lookup(tree.Lookup(root, "routing"), daeRules), tree.Lookup(tree.Lookup(root, "routing"), daeFallback)} {
		for _, rule := range tree.Items(block) {
			if _, name, _ := profile.Aim(rule.Value, nil); i > 0 || !strings.HasPrefix(strings.TrimSpace(rule.Value), "#") {
				aimless(rule.Value, name)
			}
		}
	}
	profile.NeedsOutbounds(daeID, root, func(name string, path []any) {
		if !groups[name] {
			l.add("出口", name, place(root, path))
		}
	})
	dns := tree.Lookup(root, "dns")
	for _, stage := range []struct {
		name string
		own  []string
	}{{"request", []string{asIs, refuse}}, {"response", []string{believe, refuse}}} {
		servers, block := keys(tree.Lookup(dns, "upstream")), tree.Lookup(tree.Lookup(dns, "routing"), stage.name)
		has := keys(tree.Lookup(dns, "upstream"), stage.own...)
		check := func(n *yaml.Node, path ...any) {
			where := place(root, append([]any{"dns", "routing", stage.name}, path...))
			if _, name, _ := profile.Aim(n.Value, nil); !aimless(n.Value, name) && !has[name] {
				l.add("DNS 服务器", name, where)
			}
			if !strings.Contains(n.Value, "upstream(") {
				return // It can be as long as a whole list of names.
			}
			for _, call := range judged.FindAllStringSubmatch(n.Value, -1) {
				for name := range strings.SplitSeq(call[1], ",") {
					if name = strings.Trim(name, ` '"`); !servers[name] {
						l.add("DNS 服务器", name, where)
					}
				}
			}
		}
		for i, rule := range tree.Items(tree.Lookup(block, daeRules)) {
			check(rule, daeRules, i)
		}
		if out := tree.Lookup(block, daeFallback); out != nil {
			check(out, daeFallback)
		} else if block != nil {
			l.flaw("dns.routing." + stage.name + " 缺少 " + daeFallback)
		}
	}
	return l.err(d.target)
}
