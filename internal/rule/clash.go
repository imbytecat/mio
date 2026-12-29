package rule

import (
	"errors"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
)

// The rules of a config, in Clash's dialect as Mihomo reads it. They are not
// as forgiving as rule lists, which come from anywhere: Mihomo refuses a
// config with a rule it does not know.

// clashTypes are the types of Mihomo.
var clashTypes = setOf(
	Domain, DomainSuffix, DomainKeyword, DomainWildcard, DomainRegex,
	"GEOSITE", "GEOIP", "SRC-GEOIP", "IP-ASN", "SRC-IP-ASN",
	IPCIDR, "IP-CIDR6", SrcIPCIDR, "IP-SUFFIX", "SRC-IP-SUFFIX",
	DstPort, SrcPort, "IN-PORT", "DSCP",
	ProcessName, "PROCESS-PATH", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX",
	"PROCESS-NAME-WILDCARD", "PROCESS-PATH-WILDCARD",
	Network, "UID", "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME",
	And, Or, Not, Match, SubRule, "RULE-SET",
)

// Split takes a line of a config apart: "TYPE,value,outbound,options". A
// condition inside another one, or in a rule set, has no outbound.
func Split(line string, outbound bool) (typ, value, to string, options []string) {
	fields := strings.Split(line, ",")
	for i, f := range fields {
		fields[i] = strings.Trim(f, " ")
	}
	typ, fields = strings.ToUpper(fields[0]), fields[1:]
	if len(fields) == 0 {
		return typ, "", "", nil
	}
	switch {
	case typ == Match:
		return typ, "", fields[0], nil
	case typ == And || typ == Or || typ == Not || typ == SubRule || restOfLine[typ]:
		// There may be commas in the value, and no options behind.
		if last := len(fields) - 1; outbound {
			to, fields = fields[last], fields[:last]
		}
		return typ, strings.Join(fields, ","), to, nil
	}
	value, fields = fields[0], fields[1:]
	if outbound && len(fields) > 0 {
		to, fields = fields[0], fields[1:]
	}
	return typ, value, to, fields
}

// Rewrite changes the conditions of a line of a config, those that AND, OR
// and NOT put together and the one of SUB-RULE included. change gets the parts
// of one and gives those to write in their place. The rest of the line stays as
// it is.
func Rewrite(line string, outbound bool, change func(typ, value string, options []string) (string, string, []string)) string {
	typ, value, to, options := Split(line, outbound)
	newTyp, newValue, newOptions := typ, value, options
	if typ == And || typ == Or || typ == Not || typ == SubRule {
		if typ == SubRule {
			value = "(" + value + ")"
		}
		parts, p := splitConditions(value)
		if p != nil {
			return line
		}
		same := true
		for i, part := range parts {
			parts[i] = Rewrite(part, false, change)
			same = same && parts[i] == part
		}
		if same {
			return line
		}
		newValue = "(" + strings.Join(parts, "),(") + ")"
		if typ != SubRule {
			newValue = "(" + newValue + ")"
		}
	} else if newTyp, newValue, newOptions = change(typ, value, options); newTyp == typ && newValue == value && slices.Equal(newOptions, options) {
		return line
	}
	fields := []string{newTyp, newValue}
	if outbound && (to != "" || len(newOptions) > 0) {
		fields = append(fields, to)
	}
	return strings.Join(append(fields, newOptions...), ",")
}

// InASCII writes a line of a config with its names as DNS has them: Mihomo
// compares names as they are written.
func InASCII(line string, outbound bool) string {
	if idn.IsASCII(line) {
		return line
	}
	return Rewrite(line, outbound, func(typ, value string, options []string) (string, string, []string) {
		if typ == Domain || typ == DomainSuffix || typ == DomainWildcard {
			if !idn.IsASCII(value) {
				value = idn.ASCII(strings.ToLower(value))
			}
		}
		return typ, value, options
	})
}

// Condition reads a condition from the parts of a line of a config. That of
// SUB-RULE is the one in its parentheses.
func Condition(typ, value string, options []string) (Rule, error) {
	r, p := condition(typ, value, options, 0)
	if p != nil {
		return Rule{}, errors.New(p.reason)
	}
	return r, nil
}

func condition(typ, value string, options []string, depth int) (Rule, *problem) {
	r := Rule{Type: typ, Value: value, NoResolve: slices.Contains(options, "no-resolve")}
	switch {
	case typ == Match:
		return r, nil
	case typ == "":
		return Rule{}, invalid("缺少规则类型")
	case !clashTypes[typ]:
		return Rule{}, notOfClash(typ)
	case value == "":
		return Rule{}, invalid("缺少匹配内容")
	case typ == SubRule:
		all, p := Rule{Type: And}.combining("("+value+")", depth)
		if p == nil && len(all.Rules) != 1 || !strings.HasPrefix(value, "(") {
			p = invalid("SUB-RULE 需要写一个条件，放在括号里，例如 (NETWORK,udp)")
		}
		if p != nil {
			return Rule{}, p
		}
		return all.Rules[0], nil
	case typ == And || typ == Or || typ == Not:
		r.Value = ""
		return r.combining(value, depth)
	}
	if to, ok := aliases[typ]; ok {
		r.Type = to
	}
	if to, ok := sourceTypes[r.Type]; ok && slices.Contains(options, "src") {
		r.Type = to
	}
	switch r.Type {
	case Domain, DomainSuffix, DomainWildcard:
		r.Value = idn.ASCII(strings.ToLower(value))
	case DomainKeyword, Network:
		r.Value = strings.ToLower(value)
	}
	return r, r.valid()
}

// notOfClash says what is wrong with a type Mihomo does not know, and how
// another app's name for one is written here.
func notOfClash(typ string) *problem {
	if reason := Foreign[typ]; reason != "" {
		return invalid("%s", reason)
	}
	if to := aliases[typ]; to != "" {
		return invalid("未知规则类型 %s，应写成 %s", typ, to)
	}
	return invalid("未知规则类型 %s", typ)
}

// combining reads the conditions AND, OR and NOT put together.
func (r Rule) combining(value string, depth int) (Rule, *problem) {
	if depth == maxDepth {
		return Rule{}, invalid("逻辑规则嵌套超过 %d 层", maxDepth)
	}
	parts, p := splitConditions(value)
	switch {
	case p != nil:
		return Rule{}, p
	case r.Type == Not && len(parts) != 1:
		return Rule{}, invalid("NOT 只能包含一个条件")
	case len(parts) == 0:
		return Rule{}, invalid("逻辑规则至少需要一个条件")
	}
	for _, part := range parts {
		typ, value, _, options := Split(part, false)
		if typ == "" {
			return Rule{}, invalid("条件“%s”的格式有误", part)
		}
		if typ == Match || typ == SubRule {
			return Rule{}, invalid("逻辑规则不支持 %s", typ)
		}
		child, p := condition(typ, value, options, depth+1)
		if p != nil {
			return Rule{}, p
		}
		r.Rules = append(r.Rules, child)
	}
	return r, nil
}

// splitConditions gives what is in the parentheses of "((A),(B))", or of
// "(A),(B)": like Mihomo, which takes a pair around everything for no
// condition of its own.
func splitConditions(value string) ([]string, *problem) {
	if !strings.HasPrefix(value, "(") || !strings.HasSuffix(value, ")") {
		return nil, invalid("逻辑规则的条件格式应为 ((条件1),(条件2))")
	}
	type span struct{ start, end int }
	var spans [2][]span // of the outermost pairs, and of those right inside
	var open []int
	for i := range len(value) {
		switch value[i] {
		case '(':
			open = append(open, i)
		case ')':
			if len(open) == 0 {
				return nil, invalid("括号不匹配，多了 )")
			}
			start := open[len(open)-1]
			open = open[:len(open)-1]
			if depth := len(open); depth < len(spans) {
				spans[depth] = append(spans[depth], span{start, i})
			}
		}
	}
	if len(open) != 0 {
		return nil, invalid("括号不匹配，缺少 )")
	}
	top := spans[0]
	if len(top) == 1 && top[0].end == len(value)-1 {
		top = spans[1]
	}
	parts := make([]string, len(top))
	for i, s := range top {
		parts[i] = value[s.start+1 : s.end]
	}
	return parts, nil
}
