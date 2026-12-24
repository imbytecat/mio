package profile

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
)

// Rendering rule lists for Mihomo's rule-providers. Package rule reads a list
// in whatever format it was written; this file decides what each rule
// becomes for a provider's behavior.

// RuleSet is a rule list rendered for one rule-provider.
type RuleSet struct {
	Behavior string
	// Format names what the list was written for.
	Format string
	// Entries are the payload devices get, written for Mihomo.
	Entries []string
	// Sources are the lines the entries were converted from, "" where a
	// line was already its entry.
	Sources []string
	// Skipped are the lines left out.
	Skipped []rule.Skip
	// Keeps counts the lines each behavior can use.
	Keeps map[string]int

	// classical holds the rules a classical set was made from, one for each
	// entry. They say more than the entries: Mihomo has one type for the
	// names of programs and of Android apps.
	classical []rule.Rule
}

// Misfit is the kind of a skipped line the provider's behavior cannot hold but
// another can. The other kinds are package rule's.
const Misfit = "misfit"

var errBehavior = errors.New("behavior 需要是 domain、ipcidr 或 classical")

func validBehavior(b string) bool { return slices.Contains(ruleset.Behaviors, b) }

// ParseRuleSet reads a downloaded rule list for a provider's behavior.
func ParseRuleSet(behavior string, body []byte) (*RuleSet, error) {
	if !validBehavior(behavior) {
		return nil, errBehavior
	}
	list, err := rule.Parse(body)
	if err != nil {
		return nil, err
	}
	return renderRuleSet(behavior, list), nil
}

// InlineRuleSet reads the payload of a `type: inline` rule-provider.
func InlineRuleSet(behavior string, payload []string) (*RuleSet, error) {
	if !validBehavior(behavior) {
		return nil, errBehavior
	}
	return renderRuleSet(behavior, rule.ParsePayload(payload)), nil
}

func (s *RuleSet) Count() int { return len(s.Entries) }

// Resolves reports whether the set matches on IP addresses, which a domain
// only has once it is resolved. Rules on the set say whether to.
func (s *RuleSet) Resolves() bool {
	return s.Behavior == "ipcidr" && len(s.Entries) > 0 || slices.ContainsFunc(s.classical, resolves)
}

// Rules are the entries of a set.
func (s *RuleSet) Rules() []rule.Rule {
	out := make([]rule.Rule, len(s.Entries))
	for i := range out {
		out[i] = s.rule(i)
	}
	return out
}

func (s *RuleSet) rule(i int) rule.Rule {
	switch s.Behavior {
	case "domain":
		return domainRule(s.Entries[i])
	case "ipcidr":
		return rule.Rule{Type: rule.IPCIDR, Value: s.Entries[i]}
	}
	return s.classical[i]
}

// Fit is the behavior that uses the most lines, preferring domain and
// ipcidr on a tie. Empty when none uses any.
func (s *RuleSet) Fit() string {
	best := ""
	for _, b := range ruleset.Behaviors {
		if s.Keeps[b] > s.Keeps[best] {
			best = b
		}
	}
	return best
}

func renderRuleSet(behavior string, list *rule.List) *RuleSet {
	s := &RuleSet{Behavior: behavior, Format: list.Format, Skipped: list.Skipped, Keeps: map[string]int{}}
	seen := make(map[string]bool, len(list.Rules))
	for _, r := range list.Rules {
		text, no := classicalText(r)
		if no != nil {
			s.Skipped = append(s.Skipped, rule.Skip{Line: r.Line, Kind: no.kind, Reason: no.reason})
			continue
		}
		s.Keeps["classical"]++
		domain, domainWhy := domainEntry(r)
		if domainWhy == "" {
			s.Keeps["domain"]++
		}
		prefix, prefixWhy := ipcidrEntry(r)
		if prefixWhy == "" {
			s.Keeps["ipcidr"]++
		}
		entry, why := text, ""
		switch behavior {
		case "domain":
			entry, why = domain, domainWhy
		case "ipcidr":
			entry, why = prefix, prefixWhy
		}
		switch {
		case why != "":
			s.Skipped = append(s.Skipped, rule.Skip{Line: r.Line, Kind: Misfit, Reason: why})
			continue
		case seen[entry]:
			s.Skipped = append(s.Skipped, rule.Skip{Line: r.Line, Kind: rule.Ignored, Reason: "和前面的条目重复"})
			continue
		}
		seen[entry] = true
		source := r.Line
		if source == entry {
			source = ""
		}
		s.Entries = append(s.Entries, entry)
		s.Sources = append(s.Sources, source)
		if behavior == "classical" {
			s.classical = append(s.classical, r)
		}
	}
	return s
}

// refusal is why Mihomo cannot use a rule.
type refusal struct{ kind, reason string }

// What other apps match on that Mihomo cannot.
var foreignRules = map[string]string{
	"USER-AGENT":       "不支持按 User-Agent 匹配",
	"URL-REGEX":        "不支持按网址匹配",
	"SUBNET":           "不支持按所在网络匹配",
	"SCRIPT":           "不支持用脚本匹配",
	"DEVICE-NAME":      "不支持按设备名匹配",
	"HOSTNAME-TYPE":    "不支持按主机名类型匹配",
	"CELLULAR-RADIO":   "不支持按蜂窝网络制式匹配",
	"CELLULAR-CARRIER": "不支持按运营商匹配",
}

// classicalText writes a rule as a classical rule set holds it, or says why
// there is no such rule.
func classicalText(r rule.Rule) (string, *refusal) {
	typ, value := r.Type, r.Value
	switch typ {
	case rule.Match:
		return "", &refusal{rule.Unsupported, "规则集不支持默认规则（MATCH / FINAL）"}
	case "RULE-SET", "SRC-RULE-SET", "DOMAIN-SET", "SUB-RULE":
		return "", &refusal{rule.Unsupported, "规则集不支持嵌套引用"}
	case "PROTOCOL":
		return "", &refusal{rule.Unsupported, fmt.Sprintf("规则只能区分 TCP 和 UDP，不能按 %s 匹配", value)}
	case rule.And, rule.Or, rule.Not:
		parts := make([]string, len(r.Rules))
		for i, child := range r.Rules {
			text, why := classicalText(child)
			if why != nil {
				return "", &refusal{why.kind, "组合规则中的条件：" + why.reason}
			}
			parts[i] = text
		}
		return typ + ",((" + strings.Join(parts, "),(") + "))", nil
	case rule.DomainPattern:
		typ, value = "DOMAIN-REGEX", r.Regex()
	case rule.IPCIDR:
		if strings.Contains(value, ":") {
			typ = "IP-CIDR6"
		}
	case rule.PackageName:
		typ = "PROCESS-NAME"
	}
	if why, ok := foreignRules[typ]; ok {
		return "", &refusal{rule.Unsupported, why}
	}
	if strings.Contains(value, ",") && !rule.RestOfLine[typ] {
		return "", &refusal{rule.Invalid, "匹配内容不允许包含英文逗号"}
	}
	text := typ + "," + value
	if r.NoResolve && addressTypes[r.Type] {
		text += ",no-resolve"
	}
	return text, nil
}

const toClassical = "，改成「完整规则」类型才能用"

// domainEntry writes a rule as a domain set holds it, or says why it cannot.
func domainEntry(r rule.Rule) (string, string) {
	switch r.Type {
	case rule.Domain, rule.DomainPattern:
		return r.Value, ""
	case rule.DomainSuffix:
		return "+." + r.Value, ""
	case rule.DomainWildcard:
		// "*.example.com" is a domain set's ".example.com".
		if domain := r.Below(); domain != "" {
			return "." + domain, ""
		}
		return "", "域名集合只支持 *.example.com 这种通配符" + toClassical
	case rule.DomainKeyword:
		return "", "域名集合不能按关键词匹配" + toClassical
	case rule.DomainRegex:
		return "", "域名集合不支持正则" + toClassical
	case rule.IPCIDR:
		return "", "IP 网段仅适用于「IP 段」类型的规则集"
	}
	return "", fmt.Sprintf("域名集合放不下 %s 规则%s", r.Type, toClassical)
}

// ipcidrEntry writes a rule as an IP set holds it, or says why it cannot.
func ipcidrEntry(r rule.Rule) (string, string) {
	switch r.Type {
	case rule.IPCIDR:
		return r.Value, ""
	case rule.Domain, rule.DomainSuffix, rule.DomainWildcard, rule.DomainPattern:
		return "", "域名仅适用于「域名」类型的规则集"
	}
	return "", fmt.Sprintf("IP 段集合放不下 %s 规则%s", r.Type, toClassical)
}
