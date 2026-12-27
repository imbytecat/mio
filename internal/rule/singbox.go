package rule

import (
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
)

// singBox has the fields of rules of sing-box, each with what it compares. A
// rule matches when every group of its fields does, and a group matches when
// any of its values does.
type singBox map[string]struct{ group, typ string }

// singBoxSet are the fields in a rule set:
// {"version": 2, "rules": [{"domain_suffix": [...]}]}.
var singBoxSet = singBox{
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
	"package_name":       {"package_name", ProcessName},
	"network":            {"network", Network},
}

// singBoxRoute are those in a route, which refers to more than there is in a
// set.
var singBoxRoute = func() singBox {
	fields := singBox{
		"rule_set":             {"destination", "RULE-SET"},
		"geosite":              {"destination", "GEOSITE"},
		"geoip":                {"destination", "GEOIP"},
		"ip_is_private":        {"destination", "GEOIP"},
		"source_geoip":         {"source", "SRC-GEOIP"},
		"source_ip_is_private": {"source", "SRC-GEOIP"},
		"inbound":              {"inbound", "IN-NAME"},
		"auth_user":            {"auth_user", "IN-USER"},
		"user_id":              {"user_id", "UID"},
	}
	maps.Copy(fields, singBoxSet)
	return fields
}()

// Fields that shape a rule rather than match.
var singBoxShape = setOf("type", "mode", "rules", "invert")

// FromSingBox reads a rule of a route of sing-box, or of a rule set, which
// does not say what becomes of a connection.
func FromSingBox(m map[string]any) ([]Copied, []Skip) {
	line := compactJSON(m)
	m = maps.Clone(m)
	outbound, p := singBoxAction(m)
	if p != nil {
		return nil, []Skip{{Line: line, Kind: p.kind, Reason: p.reason}}
	}
	list := &List{}
	singBoxRoute.read(list, m)
	var out []Copied
	for _, r := range list.Rules {
		c, p := copied(r)
		if p != nil {
			list.skip(r.Line, p)
			continue
		}
		c.Outbound = outbound
		out = append(out, c)
	}
	return out, list.Skipped
}

// singBoxAction takes what becomes of a connection out of a rule.
func singBoxAction(m map[string]any) (outbound string, p *problem) {
	text := func(key string) string { s, _ := m[key].(string); return s }
	action := text("action")
	switch action {
	case "", "route":
		outbound = text("outbound")
	case "reject":
		outbound = "REJECT"
		if text("method") == "drop" {
			outbound = "REJECT-DROP"
		}
		delete(m, "method")
		delete(m, "no_drop")
	default:
		return "", unsupported("分流规则只能指定出口，不支持 sing-box 的动作 %s", action)
	}
	delete(m, "action")
	delete(m, "outbound")
	return outbound, nil
}

func readSingBox(rules []any) *List {
	list := &List{Format: "sing-box"}
	for _, raw := range rules {
		m, ok := raw.(map[string]any)
		if !ok {
			list.skip(compactJSON(raw), invalid("不是 sing-box 的规则"))
			continue
		}
		singBoxSet.read(list, m)
	}
	return list
}

// read reads a rule. One that only lists values of one group, the common case,
// becomes a rule per value; any other becomes one combined rule.
func (fields singBox) read(list *List, m map[string]any) {
	line := compactJSON(m)
	groups := map[string]bool{}
	for key := range singBoxValues(m) {
		groups[fields[key].group] = true
	}
	if m["type"] == "logical" || m["invert"] == true || len(groups) != 1 || groups[""] {
		rule, p := fields.condition(m, 0)
		if p != nil {
			list.skip(line, p)
			return
		}
		rule.Line = line
		list.Rules = append(list.Rules, rule)
		return
	}
	for key, value := range singBoxValues(m) {
		rule, p := fields.value(key, value)
		if p != nil {
			list.skip(key+": "+value, p)
			continue
		}
		list.Rules = append(list.Rules, rule)
	}
}

// singBoxValues goes through the fields of a rule in order, with each of
// their values.
func singBoxValues(m map[string]any) iter.Seq2[string, string] {
	return func(yield func(key, value string) bool) {
		for _, key := range slices.Sorted(maps.Keys(m)) {
			// A condition that is switched off is none.
			if singBoxShape[key] || m[key] == false {
				continue
			}
			for _, value := range jsonStrings(m[key]) {
				if !yield(key, value) {
					return
				}
			}
		}
	}
}

// value reads one value of a field.
func (fields singBox) value(key, value string) (Rule, *problem) {
	f, ok := fields[key]
	if !ok {
		return Rule{}, unsupported("不支持 sing-box 的 %s", key)
	}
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
			return Rule{}, invalid("端口范围格式应为 起始端口:结束端口")
		}
		if from == "" {
			from = "0"
		}
		if to == "" {
			to = "65535"
		}
		r.Value = from + "-" + to
	case "ip_is_private", "source_ip_is_private":
		r.Value = "LAN"
	}
	return r, r.check()
}

// condition reads a rule as one condition, inside depth logical rules.
func (fields singBox) condition(m map[string]any, depth int) (Rule, *problem) {
	mode := And
	var parts []Rule
	if m["type"] == "logical" {
		if depth == maxDepth {
			return Rule{}, invalid("逻辑规则嵌套超过 %d 层", maxDepth)
		}
		mode = strings.ToUpper(fmt.Sprint(m["mode"]))
		if mode != And && mode != Or {
			return Rule{}, invalid("逻辑规则的 mode 需要是 and 或 or")
		}
		list, _ := m["rules"].([]any)
		for _, raw := range list {
			sub, ok := raw.(map[string]any)
			if !ok {
				return Rule{}, invalid("逻辑规则包含未知条件")
			}
			part, p := fields.condition(sub, depth+1)
			if p != nil {
				return Rule{}, p
			}
			parts = append(parts, part)
		}
	} else {
		groups := map[string][]Rule{}
		var order []string
		for key, value := range singBoxValues(m) {
			r, p := fields.value(key, value)
			if p != nil {
				return Rule{}, p
			}
			group := fields[key].group
			if groups[group] == nil {
				order = append(order, group)
			}
			groups[group] = append(groups[group], r)
		}
		for _, group := range order {
			parts = append(parts, combine(Or, groups[group]))
		}
	}
	if len(parts) == 0 {
		return Rule{}, invalid("规则是空的")
	}
	r := combine(mode, parts)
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
