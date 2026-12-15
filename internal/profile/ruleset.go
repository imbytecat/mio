package profile

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	RC "github.com/metacubex/mihomo/rules/common"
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
	Skipped []RuleSkip
	// Keeps counts the lines each behavior can use.
	Keeps map[string]int

	classical []*cond
	exact     map[string]string
	suffix    map[string]string
	wildcard  []string
	prefixes  []netip.Prefix
}

// RuleSkip is a line a rule set leaves out. Kind is one of package rule's
// kinds, or Misfit.
type RuleSkip struct {
	Line   string
	Kind   string
	Reason string
}

// Misfit marks a line the provider's behavior cannot hold but another can.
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
	switch s.Behavior {
	case "ipcidr":
		return len(s.Entries) > 0
	case "classical":
		return slices.ContainsFunc(s.classical, (*cond).resolves)
	}
	return false
}

func (c *cond) resolves() bool {
	if resolvingTypes[c.kind] && !noResolve(c.params) {
		return true
	}
	return slices.ContainsFunc(c.children, (*cond).resolves)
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
	s := &RuleSet{Behavior: behavior, Format: list.Format, Keeps: map[string]int{}}
	for _, sk := range list.Skipped {
		s.Skipped = append(s.Skipped, RuleSkip(sk))
	}
	if behavior == "domain" {
		s.exact, s.suffix = map[string]string{}, map[string]string{}
	}
	seen := make(map[string]bool, len(list.Rules))
	for _, r := range list.Rules {
		text, c, skip := classicalRule(r, behavior == "classical")
		if skip != nil {
			s.Skipped = append(s.Skipped, *skip)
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
			s.Skipped = append(s.Skipped, RuleSkip{r.Line, Misfit, why})
			continue
		case seen[entry]:
			s.Skipped = append(s.Skipped, RuleSkip{r.Line, rule.Ignored, "和前面的条目重复"})
			continue
		}
		seen[entry] = true
		source := r.Line
		if source == entry {
			source = ""
		}
		s.Entries = append(s.Entries, entry)
		s.Sources = append(s.Sources, source)
		switch behavior {
		case "domain":
			s.addDomain(entry)
		case "ipcidr":
			p, _ := netip.ParsePrefix(entry)
			s.prefixes = append(s.prefixes, p.Masked())
		default:
			s.classical = append(s.classical, c)
		}
	}
	return s
}

// Types whose values package rule has already checked as Mihomo needs them.
var checkedTypes = map[string]bool{
	rule.Domain: true, rule.DomainSuffix: true, rule.DomainKeyword: true,
	rule.DomainPattern: true, rule.IPCIDR: true, rule.SrcIPCIDR: true,
}

// classicalRule writes a rule as a classical rule set holds it, or says why
// Mihomo cannot use it. The condition comes along when wanted, or when it
// is needed to tell whether Mihomo accepts the rule.
func classicalRule(r rule.Rule, wantCond bool) (string, *cond, *RuleSkip) {
	text, why := classicalText(r)
	if why != nil {
		return "", nil, &RuleSkip{r.Line, why.kind, why.reason}
	}
	if !wantCond && checkedTypes[r.Type] {
		return text, nil, nil
	}
	kind, payload, _, params := RC.ParseRulePayload(text, false)
	c, err := parseCond(kind, payload, params)
	if err != nil {
		return "", nil, &RuleSkip{r.Line, rule.Invalid, err.Error()}
	}
	return text, c, nil
}

// refusal is why Mihomo cannot use a rule.
type refusal struct{ kind, reason string }

// What other apps match on that Mihomo cannot.
var foreignRules = map[string]string{
	"USER-AGENT":       "Mihomo 不能按 User-Agent 匹配",
	"URL-REGEX":        "Mihomo 不能按网址匹配",
	"SUBNET":           "Mihomo 不能按所在网络匹配",
	"SCRIPT":           "Mihomo 不能用脚本匹配",
	"DEVICE-NAME":      "Mihomo 不能按设备名匹配",
	"HOSTNAME-TYPE":    "Mihomo 不能按主机名类型匹配",
	"CELLULAR-RADIO":   "Mihomo 不能按蜂窝网络制式匹配",
	"CELLULAR-CARRIER": "Mihomo 不能按运营商匹配",
}

// Rule types Mihomo reads the rest of the line for, commas included.
var wholePayload = map[string]bool{"DOMAIN-REGEX": true, "PROCESS-NAME-REGEX": true, "PROCESS-PATH-REGEX": true}

// Rule types whose no-resolve Mihomo reads.
var resolvingTypes = map[string]bool{"IP-CIDR": true, "IP-CIDR6": true, "IP-ASN": true, "GEOIP": true, "IP-SUFFIX": true}

func classicalText(r rule.Rule) (string, *refusal) {
	typ, value := r.Type, r.Value
	switch typ {
	case rule.Match:
		return "", &refusal{rule.Unsupported, "规则集合里不能有兜底规则（MATCH / FINAL）"}
	case "RULE-SET", "DOMAIN-SET", "SUB-RULE":
		return "", &refusal{rule.Unsupported, "规则集合里不能再引用别的规则集合"}
	case "PROTOCOL":
		return "", &refusal{rule.Unsupported, fmt.Sprintf("Mihomo 只能区分 TCP 和 UDP，不能按 %s 匹配", value)}
	case rule.And, rule.Or, rule.Not:
		parts := make([]string, len(r.Rules))
		for i, child := range r.Rules {
			text, why := classicalText(child)
			if why != nil {
				return "", &refusal{why.kind, "组合规则里的条件：" + why.reason}
			}
			parts[i] = text
		}
		return typ + ",((" + strings.Join(parts, "),(") + "))", nil
	case rule.DomainPattern:
		typ, value = "DOMAIN-REGEX", patternRegex(value)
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
	if strings.Contains(value, ",") && !wholePayload[typ] {
		return "", &refusal{rule.Invalid, "内容里有逗号，Mihomo 会读错"}
	}
	text := typ + "," + value
	if r.NoResolve && resolvingTypes[typ] {
		text += ",no-resolve"
	}
	return text, nil
}

// patternRegex spells a domain pattern with "*" labels, which only domain
// sets understand, as a regular expression.
func patternRegex(p string) string {
	prefix := ""
	if rest, ok := strings.CutPrefix(p, "+."); ok {
		prefix, p = `(?:.+\.)?`, rest
	} else if rest, ok := strings.CutPrefix(p, "."); ok {
		prefix, p = `.+\.`, rest
	}
	labels := strings.Split(p, ".")
	for i, l := range labels {
		if l == "*" {
			labels[i] = `[^.]+`
		} else {
			labels[i] = regexp.QuoteMeta(l)
		}
	}
	return "^" + prefix + strings.Join(labels, `\.`) + "$"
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
		if rest, ok := strings.CutPrefix(r.Value, "*."); ok && rule.IsDomain(rest) {
			return "." + rest, ""
		}
		return "", "域名集合只支持 *.example.com 这种通配符" + toClassical
	case rule.DomainKeyword:
		return "", "域名集合不能按关键词匹配" + toClassical
	case rule.DomainRegex:
		return "", "域名集合不支持正则" + toClassical
	case rule.IPCIDR:
		return "", "IP 段要放在「IP 段」类型的集合里"
	}
	return "", fmt.Sprintf("域名集合放不下 %s 规则%s", r.Type, toClassical)
}

// ipcidrEntry writes a rule as an IP set holds it, or says why it cannot.
func ipcidrEntry(r rule.Rule) (string, string) {
	switch r.Type {
	case rule.IPCIDR:
		return r.Value, ""
	case rule.Domain, rule.DomainSuffix, rule.DomainWildcard, rule.DomainPattern:
		return "", "域名要放在「域名」类型的集合里"
	}
	return "", fmt.Sprintf("IP 段集合放不下 %s 规则%s", r.Type, toClassical)
}

func (s *RuleSet) addDomain(entry string) {
	switch {
	case strings.Contains(entry, "*"):
		s.wildcard = append(s.wildcard, entry)
	case strings.HasPrefix(entry, "+."):
		setOnce(s.exact, entry[2:], entry)
		setOnce(s.suffix, entry[2:], entry)
	case strings.HasPrefix(entry, "."):
		setOnce(s.suffix, entry[1:], entry)
	default:
		setOnce(s.exact, entry, entry)
	}
}

func setOnce(m map[string]string, key, value string) {
	if _, ok := m[key]; !ok {
		m[key] = value
	}
}

// matchDomain follows Mihomo's domain trie: "+.x" matches x and every
// subdomain, ".x" only subdomains, "*" exactly one label.
func (s *RuleSet) matchDomain(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if e, ok := s.exact[host]; ok {
		return e, true
	}
	for rest := host; ; {
		_, parent, found := strings.Cut(rest, ".")
		if !found {
			break
		}
		if e, ok := s.suffix[parent]; ok {
			return e, true
		}
		rest = parent
	}
	labels := strings.Split(host, ".")
	for _, e := range s.wildcard {
		if wildcardMatch(e, labels) {
			return e, true
		}
	}
	return "", false
}

func wildcardMatch(entry string, host []string) bool {
	self, sub := true, true
	switch {
	case strings.HasPrefix(entry, "+."):
		entry = entry[2:]
	case strings.HasPrefix(entry, "."):
		entry, self = entry[1:], false
	default:
		sub = false
	}
	pattern := strings.Split(entry, ".")
	if len(host) < len(pattern) {
		return false
	}
	extra := len(host) - len(pattern)
	if extra == 0 && !self || extra > 0 && !sub {
		return false
	}
	for i, p := range pattern {
		if p != "*" && p != host[extra+i] {
			return false
		}
	}
	return true
}

func (s *RuleSet) matchIP(ip netip.Addr) (string, bool) {
	ip = ip.Unmap()
	for i, p := range s.prefixes {
		if p.Contains(ip) {
			return s.Entries[i], true
		}
	}
	return "", false
}
