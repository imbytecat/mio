package profile

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Rule is one entry of `rules`: a line as in Clash, or a mapping when there
// is more to say about it. Rules can be put into groups, which have a name
// and change nothing about the order rules apply in:
//
//	rules:
//	  - DOMAIN-SUFFIX,example.com,Proxy
//	  - name: 国内
//	    note: 直连
//	    rules:
//	      - GEOSITE,cn,DIRECT
//	      - rule: GEOIP,CN,DIRECT
//	        note: 暂时不用
//	        disabled: true
//	  - MATCH,Proxy
type Rule struct {
	Raw      string
	Type     string
	Outbound string
	// List names the sub-rules that say where the connections go, if the rule
	// is a SUB-RULE. It has no Outbound then.
	List string
	Note string
	// Group names the group the rule is in; "" outside of any.
	Group string
	// Disabled rules stay in the profile and do nothing. A group turns off
	// all of its rules.
	Disabled bool
	// Index is its number in its list, counted from 0, and Path its place in
	// the config.
	Index int
	Path  []any
	Line  int
	// Err says why the rule cannot be used.
	Err string
	// Condition is what the rule matches, if there is no Err.
	Condition rule.Rule
	// Idle is an option behind the rule that Mihomo does not know.
	Idle string
}

// RuleList is a list of rules with a name, one of `sub-rules`. It is written
// like `rules`, and rules of the type SUB-RULE send connections through it.
type RuleList struct {
	Name  string
	Rules []Rule
	Line  int
}

// parseRule reads a rule as Mihomo does. It does not look whether the rule
// set, the category or the outbound it names is there.
func parseRule(line string) Rule {
	// A text over several lines ends in a line break.
	line = strings.TrimSpace(line)
	typ, payload, outbound, params := rule.Split(line, true)
	r := Rule{Raw: line, Type: typ, Outbound: outbound}
	if line == "" {
		r.Err = "规则是空的"
		return r
	}
	if typ == rule.SubRule {
		r.List, r.Outbound = outbound, ""
	}
	condition, err := rule.Condition(typ, payload, params)
	switch {
	case err != nil:
		r.Err = err.Error()
	case typ == rule.SubRule && outbound == "":
		r.Err = "缺少子规则的名称"
	case outbound == "":
		r.Err = "缺少规则出口，请指定策略组、节点或内置出口"
	default:
		r.Condition, r.Idle = condition, rule.IdleOption(params)
	}
	return r
}

// list names the sub-rules the rule is one of; "" for one of `rules`.
func (r Rule) list() string {
	if len(r.Path) > 1 && r.Path[0] == "sub-rules" {
		return r.Path[1].(string)
	}
	return ""
}

// providers names the rule-providers the rule refers to.
func (r Rule) providers() []string {
	var out []string
	for c := range r.Condition.All() {
		if c.Type == "RULE-SET" || c.Type == rule.SrcRuleSet {
			out = append(out, c.Value)
		}
	}
	return out
}

// readRules reads the rules of a config and its sub-rules.
func (c *Config) readRules() {
	c.Rules = c.rulesIn(c.section("rules", yaml.SequenceNode), "rules")
	for key, value := range tree.Pairs(c.section("sub-rules", yaml.MappingNode)) {
		switch {
		case tree.IsNull(value):
		case value.Kind != yaml.SequenceNode:
			c.problem(value.Line, "子规则「"+key.Value+"」需要是列表", "sub-rules", key.Value)
			continue
		case key.Value == "":
			c.problem(key.Line, "子规则缺少名称", "sub-rules", "")
		}
		c.SubRules = append(c.SubRules, RuleList{key.Value, c.rulesIn(value, "sub-rules", key.Value), key.Line})
	}
}

// rulesIn reads every rule of a list in the order they apply, those of groups
// included. Whatever is no group counts as a rule, so rules can be told by
// their number.
func (c *Config) rulesIn(list *yaml.Node, path ...any) []Rule {
	var out []Rule
	if list != nil {
		for i, item := range list.Content {
			if at := behind(path, i); isRuleGroup(item) {
				out = append(out, c.ruleGroup(item, at)...)
			} else {
				out = append(out, readRule(item, at))
			}
		}
	}
	for i := range out {
		out[i].Index = i
	}
	return out
}

// subRule finds a list of `sub-rules` by its name.
func (c *Config) subRule(name string) *RuleList {
	return find(c.SubRules, func(l RuleList) bool { return l.Name == name })
}

// eachRule goes through all rules, those of `sub-rules` included.
func (c *Config) eachRule(fn func(r Rule)) {
	for _, r := range c.Rules {
		fn(r)
	}
	for _, list := range c.SubRules {
		for _, r := range list.Rules {
			fn(r)
		}
	}
}

// isRuleGroup tells a group from a rule with more to say.
func isRuleGroup(item *yaml.Node) bool {
	return tree.Lookup(item, "rule") == nil && (tree.Lookup(item, "name") != nil || tree.Lookup(item, "rules") != nil)
}

func (c *Config) ruleGroup(item *yaml.Node, path []any) (out []Rule) {
	group, wrong := ruleFields(item, "name", "note", "disabled", "rules")
	name := textOf(group["name"])
	switch {
	case wrong != "":
	case name == "":
		wrong = "缺少 name"
	case group["rules"] == nil:
		wrong = "缺少 rules"
	}
	if wrong != "" {
		c.problem(item.Line, "规则分组"+strings.TrimRight(" "+name, " ")+" 有误："+wrong, path...)
	}
	if group["rules"] == nil {
		return nil
	}
	for i, item := range group["rules"].Content {
		r := readRule(item, behind(path, "rules", i))
		if isRuleGroup(item) {
			r.Err = "规则分组不能再包含分组"
		}
		r.Group = name
		r.Disabled = r.Disabled || isOn(group["disabled"])
		out = append(out, r)
	}
	return out
}

func readRule(item *yaml.Node, path []any) Rule {
	r := Rule{Err: "每条规则需要是一行文本，或带 rule 的一组键值"}
	switch item.Kind {
	case yaml.ScalarNode:
		r = parseRule(item.Value)
	case yaml.MappingNode:
		fields, wrong := ruleFields(item, "rule", "note", "disabled")
		if fields["rule"] != nil {
			r = parseRule(fields["rule"].Value)
		} else if wrong == "" {
			wrong = "缺少 rule"
		}
		if wrong != "" {
			r.Err = wrong
		}
		r.Note, r.Disabled = textOf(fields["note"]), isOn(fields["disabled"])
	}
	r.Path, r.Line = path, item.Line
	return r
}

// ruleFields reads a mapping in `rules`, which has these fields and no
// others, and says what is wrong with it.
func ruleFields(m *yaml.Node, known ...string) (fields map[string]*yaml.Node, wrong string) {
	fields = map[string]*yaml.Node{}
	for key, value := range tree.Pairs(m) {
		var on bool
		switch {
		case !slices.Contains(known, key.Value):
			wrong = fmt.Sprintf("不支持 %s，可用的有 %s", key.Value, strings.Join(known, "、"))
			continue
		case key.Value == "rules" && value.Kind != yaml.SequenceNode:
			wrong = "rules 需要是列表"
			continue
		case key.Value == "disabled" && value.Decode(&on) != nil:
			wrong = "disabled 需要是 true 或 false"
			continue
		case key.Value != "rules" && value.Kind != yaml.ScalarNode:
			wrong = key.Value + " 需要是文本"
			continue
		}
		fields[key.Value] = value
	}
	return fields, wrong
}
