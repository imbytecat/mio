package profile

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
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
	Raw    string
	Type   string
	Target string
	Note   string
	// Group names the group the rule is in; "" outside of any.
	Group string
	// Disabled rules stay in the profile and do nothing. A group turns off
	// all of its rules.
	Disabled bool
	// Path is the rule's place in the config.
	Path []any
	Line int
	// Err says why the rule cannot be used.
	Err string
	// Condition is what the rule matches, if there is no Err.
	Condition rule.Rule
}

// ParseRule reads a rule as Mihomo does. It does not look whether the rule
// set, the category or the outbound it names is there.
func ParseRule(line string) Rule {
	typ, payload, target, params := rule.Split(line, true)
	r := Rule{Raw: line, Type: typ, Target: target}
	switch {
	case strings.TrimSpace(line) == "":
		r.Err = "规则是空的"
	case target == "":
		r.Err = "缺少规则出口，请指定策略组、节点或内置出口"
	default:
		var err error
		if r.Condition, err = rule.Condition(typ, payload, params); err != nil {
			r.Err = err.Error()
		}
	}
	return r
}

// Providers names the rule-providers the rule refers to.
func (r Rule) Providers() []string {
	var out []string
	for c := range r.Condition.All() {
		if c.Type == "RULE-SET" || c.Type == "SRC-RULE-SET" {
			out = append(out, c.Value)
		}
	}
	return out
}

// addressTypes are the conditions on the address a connection goes to. For
// a name, it has to be looked up first, unless a rule says no-resolve.
var addressTypes = map[string]bool{rule.IPCIDR: true, "IP-SUFFIX": true, "IP-ASN": true, "GEOIP": true}

// resolves reports whether a condition has names looked up.
func resolves(r rule.Rule) bool {
	return addressTypes[r.Type] && !r.NoResolve || slices.ContainsFunc(r.Rules, resolves)
}

// readRules reads every rule in the order they apply, those of groups
// included. Whatever is no group counts as a rule, so rules can be told by
// their number.
func (c *Config) readRules() {
	if n := lookup(c.root, "sub-rules"); !isNull(n) {
		c.problem(n.Line, "当前不支持子规则（sub-rules），请删除", "sub-rules")
	}
	list := c.section("rules", yaml.SequenceNode)
	if list == nil {
		return
	}
	for i, item := range list.Content {
		path := []any{"rules", i}
		if isRuleGroup(item) {
			c.readRuleGroup(item, path)
		} else {
			c.Rules = append(c.Rules, readRule(item, path))
		}
	}
}

// isRuleGroup tells a group from a rule with more to say.
func isRuleGroup(item *yaml.Node) bool {
	return lookup(item, "rule") == nil && (lookup(item, "name") != nil || lookup(item, "rules") != nil)
}

func (c *Config) readRuleGroup(item *yaml.Node, path []any) {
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
		return
	}
	for i, item := range group["rules"].Content {
		r := readRule(item, append(slices.Clone(path), "rules", i))
		if isRuleGroup(item) {
			r.Err = "规则分组不能再包含分组"
		}
		r.Group = name
		r.Disabled = r.Disabled || isOn(group["disabled"])
		c.Rules = append(c.Rules, r)
	}
}

func readRule(item *yaml.Node, path []any) Rule {
	r := Rule{Err: "每条规则需要是一行文本，或带 rule 的一组键值"}
	switch item.Kind {
	case yaml.ScalarNode:
		r = ParseRule(item.Value)
	case yaml.MappingNode:
		fields, wrong := ruleFields(item, "rule", "note", "disabled")
		if fields["rule"] != nil {
			r = ParseRule(fields["rule"].Value)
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
	for key, value := range pairs(m) {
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
