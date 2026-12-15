package engine

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/rules"
	"github.com/metacubex/mihomo/rules/common"
	"go.yaml.in/yaml/v3"
)

// A predicate never carries a target. Only the section that routes its set may
// supply one. Retain nested predicates for offline replay without re-parsing.
type predicate struct {
	kind, value string
	children    []predicate
	test        constant.Rule
}

func destinationIP(kind string) bool {
	switch kind {
	case "IP-CIDR", "IP-CIDR6", "IP-SUFFIX", "IP-ASN", "GEOIP":
		return true
	}
	return false
}

func (p predicate) line(target string) string {
	line := p.kind + "," + p.value
	if target != "" {
		line += "," + target
	}
	if destinationIP(p.kind) {
		line += ",no-resolve"
	}
	return line
}

const (
	domainLabel   = `[\p{L}\p{N}_-]+`
	providerLabel = `(?:` + domainLabel + `|\*)`
)

var (
	bareDomain     = regexp.MustCompile(`^` + domainLabel + `(\.` + domainLabel + `)*$`)
	providerDomain = regexp.MustCompile(`^(?:\+?\.)?` + providerLabel + `(?:\.` + providerLabel + `)*$`)
	aside          = regexp.MustCompile(`\s+(#|//)`)
)

func ruleFormat(format string) bool {
	switch format {
	case "surge", "clash-classical", "clash-domain", "domain", "mrs-domain", "clash-ipcidr", "ipcidr", "mrs-ipcidr":
		return true
	}
	return false
}

func payloadEntries(format, body string) ([]string, error) {
	if !strings.HasPrefix(format, "clash-") {
		return strings.Split(body, "\n"), nil
	}
	var doc struct{ Payload yaml.Node }
	bad := errors.New("需要 Clash 的 payload 字符串列表")
	if yaml.Unmarshal([]byte(body), &doc) != nil || doc.Payload.Kind != yaml.SequenceNode {
		return nil, bad
	}
	lines := make([]string, 0, len(doc.Payload.Content))
	for _, node := range doc.Payload.Content {
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
			return nil, bad
		}
		lines = append(lines, node.Value)
	}
	return lines, nil
}

// RuleCount validates a set without rendering a second copy of its rules.
func RuleCount(set RuleSet, body string) (int, error) {
	items, err := readPredicates(set, body)
	return len(items), err
}

func readPredicates(set RuleSet, body string) ([]predicate, error) {
	if set.Format == "" && set.URL == "" {
		body = set.Rules
	} else if !ruleFormat(set.Format) {
		return nil, errors.New("不认识的规则列表格式")
	}
	lines, err := payloadEntries(set.Format, strings.TrimPrefix(body, "\ufeff"))
	if err != nil {
		return nil, err
	}
	items := make([]predicate, 0, len(lines))
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.ContainsAny(line, "\x00\r\n") || strings.HasPrefix(line, "<") || strings.Contains(line, ": ") {
			return nil, fmt.Errorf("第 %d 行不像规则", i+1)
		}
		if pos := aside.FindStringIndex(line); pos != nil {
			line = strings.TrimSpace(line[:pos[0]])
		}
		switch set.Format {
		case "domain", "clash-domain", "mrs-domain":
			line, err = domainRule(line)
			if err != nil {
				return nil, fmt.Errorf("第 %d 行：%w", i+1, err)
			}
		case "ipcidr", "clash-ipcidr", "mrs-ipcidr":
			line = cidrKind(line) + "," + line
		case "surge", "clash-classical":
			kind, _, ok := strings.Cut(line, ",")
			if ok && (strings.EqualFold(kind, "USER-AGENT") || strings.EqualFold(kind, "URL-REGEX")) {
				continue
			}
		}
		p, err := parsePredicate(line, 0)
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", i+1, err)
		}
		items = append(items, p)
	}
	if len(items) == 0 {
		return nil, errors.New("没有可用的规则")
	}
	return items, nil
}

// A provider's '*' consumes exactly one label. Mihomo's classical
// DOMAIN-WILDCARD can cross dots, so use anchored regexes for these cases.
func domainRule(pattern string) (string, error) {
	name, suffix := strings.CutPrefix(pattern, "+.")
	if !strings.Contains(name, "*") && !strings.HasPrefix(name, ".") {
		if suffix {
			return "DOMAIN-SUFFIX," + name, nil
		}
		return "DOMAIN," + name, nil
	}
	if len(pattern) > 1024 || !providerDomain.MatchString(pattern) {
		return "", errors.New("域名通配符写得不对")
	}
	prefix := ""
	if suffix {
		prefix = `(?:[^.]+\.)*`
	} else if strings.HasPrefix(name, ".") {
		prefix = `(?:[^.]+\.)+`
		name = name[1:]
	}
	// Only dots and whole-label wildcards are regex metacharacters here.
	name = strings.ReplaceAll(strings.ReplaceAll(name, ".", `\.`), "*", `[^.]+`)
	return "DOMAIN-REGEX,^" + prefix + name + "$", nil
}

func cidrKind(value string) string {
	if strings.Contains(value, ":") {
		return "IP-CIDR6"
	}
	return "IP-CIDR"
}

func parsePredicate(line string, depth int) (predicate, error) {
	kind, value, target, params := common.ParseRulePayload(line, false)
	p := predicate{kind: strings.TrimSpace(kind), value: strings.TrimSpace(value)}
	if target != "" || len(params) > 0 && (len(params) != 1 || !destinationIP(p.kind) || !strings.EqualFold(strings.TrimSpace(params[0]), common.NoResolve)) {
		return predicate{}, errors.New("规则里不写出口，出口在分流里定")
	}
	if p.value == "" {
		return predicate{}, errors.New("缺少匹配内容")
	}

	// Construct only matchers that do not initialize Geo databases or download
	// anything. The remaining types get a structural check here.
	switch p.kind {
	case "AND", "OR", "NOT":
		return parseLogical(p, depth)
	case "IP-CIDR", "IP-CIDR6", "IP-SUFFIX", "SRC-IP-CIDR", "SRC-IP-SUFFIX":
		if _, err := netip.ParsePrefix(p.value); err != nil {
			return predicate{}, errors.New("网段写得不对")
		}
		if (p.kind == "IP-CIDR" || p.kind == "IP-CIDR6") && p.kind != cidrKind(p.value) {
			return predicate{}, errors.New("IPv4 网段用 IP-CIDR，IPv6 网段用 IP-CIDR6")
		}
	case "IP-ASN", "SRC-IP-ASN":
		if _, err := strconv.ParseUint(p.value, 10, 32); err != nil {
			return predicate{}, errors.New("AS 号需要是数字")
		}
	case "GEOIP", "SRC-GEOIP", "GEOSITE":
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-WILDCARD", "DOMAIN-KEYWORD", "DOMAIN-REGEX", "NETWORK",
		"PROCESS-PATH", "PROCESS-PATH-REGEX", "PROCESS-PATH-WILDCARD", "PROCESS-NAME", "PROCESS-NAME-REGEX", "PROCESS-NAME-WILDCARD",
		"DST-PORT", "SRC-PORT", "IN-PORT", "IN-TYPE", "IN-USER", "IN-NAME", "REMATCH-NAME", "UID", "DSCP":
		if (p.kind == "DOMAIN" || p.kind == "DOMAIN-SUFFIX") && !bareDomain.MatchString(p.value) {
			return predicate{}, errors.New("域名写得不对")
		}
		test, err := rules.ParseRule(p.kind, p.value, "", nil, nil)
		if err != nil {
			return predicate{}, fmt.Errorf("%s 的匹配内容有误", p.kind)
		}
		p.test = test
	default:
		return predicate{}, errors.New("不认识的规则类型")
	}
	return p, nil
}

// Logical predicates use a parenthesized list whose commas at depth zero
// separate the children. Normalize no-resolve recursively.
func parseLogical(p predicate, depth int) (predicate, error) {
	bad := errors.New("逻辑规则写得不对，请检查括号和条件数量")
	if depth >= 16 || !strings.HasPrefix(p.value, "(") || !strings.HasSuffix(p.value, ")") {
		return predicate{}, bad
	}
	inner := strings.TrimSpace(p.value[1 : len(p.value)-1])
	start, level := 0, 0
	var children []string
	for i := 0; i <= len(inner); i++ {
		if i < len(inner) {
			switch inner[i] {
			case '(':
				level++
			case ')':
				level--
				if level < 0 {
					return predicate{}, bad
				}
			}
			if level != 0 || inner[i] != ',' {
				continue
			}
		}
		part := strings.TrimSpace(inner[start:i])
		if level != 0 || !strings.HasPrefix(part, "(") || !strings.HasSuffix(part, ")") {
			return predicate{}, bad
		}
		child, err := parsePredicate(part[1:len(part)-1], depth+1)
		if err != nil {
			return predicate{}, err
		}
		p.children = append(p.children, child)
		children = append(children, "("+child.line("")+")")
		start = i + 1
	}
	if (p.kind == "NOT" && len(children) != 1) || (p.kind != "NOT" && len(children) < 2) {
		return predicate{}, bad
	}
	p.value = "(" + strings.Join(children, ",") + ")"
	return p, nil
}
