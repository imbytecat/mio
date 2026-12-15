package rule

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// sing-box rule-set sources: {"version": 2, "rules": [{"domain_suffix": [...]}]}.
// A headless rule matches when every group of its fields matches, and a
// group matches when any of its values does.
var singBoxFields = map[string]struct{ group, typ string }{
	"domain":             {"destination", Domain},
	"domain_suffix":      {"destination", DomainSuffix},
	"domain_keyword":     {"destination", DomainKeyword},
	"domain_regex":       {"destination", DomainRegex},
	"ip_cidr":            {"destination", IPCIDR},
	"source_ip_cidr":     {"source", SrcIPCIDR},
	"port":               {"port", DstPort},
	"port_range":         {"port", DstPort},
	"source_port":        {"source_port", SrcPort},
	"source_port_range":  {"source_port", SrcPort},
	"process_name":       {"process_name", ProcessName},
	"process_path":       {"process_path", "PROCESS-PATH"},
	"process_path_regex": {"process_path_regex", "PROCESS-PATH-REGEX"},
	"package_name":       {"package_name", PackageName},
	"network":            {"network", Network},
}

// Fields that shape a rule rather than match.
var singBoxShape = setOf("type", "mode", "rules", "invert")

func readSingBox(rules []any) *List {
	list := &List{Format: "sing-box 规则集"}
	for _, raw := range rules {
		m, ok := raw.(map[string]any)
		if !ok {
			list.skip(compactJSON(raw), invalid("无法识别"))
			continue
		}
		readSingBoxRule(list, m)
	}
	return list
}

// readSingBoxRule reads a headless rule. One that only lists values of one
// group, the common case, becomes a rule per value; any other becomes one
// combined rule.
func readSingBoxRule(list *List, m map[string]any) {
	line := compactJSON(m)
	groups := map[string]bool{}
	for key := range m {
		if singBoxShape[key] {
			continue
		}
		f, ok := singBoxFields[key]
		if !ok {
			list.skip(line, unsupported("sing-box 的 %s 条件没有对应的规则", key))
			return
		}
		groups[f.group] = true
	}
	if m["type"] == "logical" || m["invert"] == true || len(groups) != 1 {
		rule, p := singBoxCond(m)
		if p != nil {
			list.skip(line, p)
			return
		}
		rule.Line = line
		list.Rules = append(list.Rules, rule)
		return
	}
	for _, key := range sortedKeys(m) {
		if singBoxShape[key] {
			continue
		}
		for _, value := range jsonStrings(m[key]) {
			rule, p := singBoxValue(key, value)
			if p != nil {
				list.skip(key+": "+value, p)
				continue
			}
			list.Rules = append(list.Rules, rule)
		}
	}
}

// singBoxValue reads one value of a field.
func singBoxValue(key, value string) (Rule, *problem) {
	f := singBoxFields[key]
	r := Rule{Type: f.typ, Value: value, Line: key + ": " + value}
	switch key {
	case "domain_suffix":
		// ".example.com" is below example.com only.
		if rest, ok := strings.CutPrefix(value, "."); ok {
			r.Type, r.Value = DomainWildcard, "*."+rest
		}
	case "port_range", "source_port_range":
		from, to, ok := strings.Cut(value, ":")
		if !ok {
			return Rule{}, invalid("端口范围需要写成 起:止")
		}
		if from == "" {
			from = "0"
		}
		if to == "" {
			to = "65535"
		}
		r.Value = from + "-" + to
	}
	return r, r.check()
}

// singBoxCond reads a rule as one condition.
func singBoxCond(m map[string]any) (Rule, *problem) {
	var r Rule
	if m["type"] == "logical" {
		mode := strings.ToUpper(fmt.Sprint(m["mode"]))
		if mode != And && mode != Or {
			return Rule{}, invalid("组合规则的 mode 需要是 and 或 or")
		}
		r.Type = mode
		list, _ := m["rules"].([]any)
		for _, raw := range list {
			sub, ok := raw.(map[string]any)
			if !ok {
				return Rule{}, invalid("组合规则里有无法识别的条件")
			}
			child, p := singBoxCond(sub)
			if p != nil {
				return Rule{}, p
			}
			r.Rules = append(r.Rules, child)
		}
		if len(r.Rules) == 0 {
			return Rule{}, invalid("组合规则是空的")
		}
		r = combine(mode, r.Rules)
	} else {
		groups := map[string][]Rule{}
		var order []string
		for _, key := range sortedKeys(m) {
			if singBoxShape[key] {
				continue
			}
			f, ok := singBoxFields[key]
			if !ok {
				return Rule{}, unsupported("sing-box 的 %s 条件没有对应的规则", key)
			}
			for _, value := range jsonStrings(m[key]) {
				child, p := singBoxValue(key, value)
				if p != nil {
					return Rule{}, p
				}
				if _, seen := groups[f.group]; !seen {
					order = append(order, f.group)
				}
				groups[f.group] = append(groups[f.group], child)
			}
		}
		if len(order) == 0 {
			return Rule{}, invalid("规则是空的")
		}
		parts := make([]Rule, len(order))
		for i, g := range order {
			parts[i] = combine(Or, groups[g])
		}
		r = combine(And, parts)
	}
	if m["invert"] == true {
		r = Rule{Type: Not, Rules: []Rule{r}}
	}
	return r, nil
}

func combine(typ string, rules []Rule) Rule {
	if len(rules) == 1 {
		return rules[0]
	}
	return Rule{Type: typ, Rules: rules}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func jsonStrings(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	case nil:
		return nil
	}
	return []string{fmt.Sprint(v)}
}

func compactJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
