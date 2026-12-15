package mihomo

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"

	RC "github.com/metacubex/mihomo/rules/common"
	"go.yaml.in/yaml/v3"
)

// RuleSet is the parsed content of one rule-provider.
type RuleSet struct {
	Behavior string
	// Entries are what Mihomo would load, one per line, without comments.
	Entries []string
	// Skipped counts lines Mihomo would ignore with a warning.
	Skipped int

	classical []*cond
	exact     map[string]string
	suffix    map[string]string
	wildcard  []string
	prefixes  []netip.Prefix
}

func validBehavior(b string) bool { return b == "domain" || b == "ipcidr" || b == "classical" }

// ParseRuleSet reads a downloaded rule-provider body. The format defaults
// to yaml like Mihomo.
func ParseRuleSet(behavior, format string, body []byte) (*RuleSet, error) {
	if !validBehavior(behavior) {
		return nil, errors.New("behavior 需要是 domain、ipcidr 或 classical")
	}
	var lines []string
	switch format {
	case "mrs":
		entries, err := decodeMRS(behavior, body)
		if err != nil {
			return nil, err
		}
		lines = entries
	case "text":
		body = bytes.TrimPrefix(body, []byte("\ufeff"))
		for _, line := range strings.Split(string(body), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' || strings.HasPrefix(line, "//") {
				continue
			}
			lines = append(lines, trimEntry(line))
		}
	case "yaml", "":
		var doc struct {
			Payload []string `yaml:"payload"`
			Rules   []string `yaml:"rules"`
		}
		if err := yaml.Unmarshal(body, &doc); err != nil {
			if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
				return nil, errors.New("下载到的是网页而不是规则列表，请检查地址")
			}
			return nil, errors.New("不是 YAML 格式的规则列表，可能需要把 format 改为 text 或 mrs")
		}
		lines = append(doc.Payload, doc.Rules...)
		if len(lines) == 0 {
			return nil, errors.New("YAML 规则列表里没有 payload")
		}
	default:
		return nil, errors.New("format 需要是 yaml、text 或 mrs")
	}
	return buildRuleSet(behavior, lines), nil
}

// InlineRuleSet reads the payload of a `type: inline` rule-provider.
func InlineRuleSet(behavior string, payload []string) (*RuleSet, error) {
	if !validBehavior(behavior) {
		return nil, errors.New("behavior 需要是 domain、ipcidr 或 classical")
	}
	var lines []string
	for _, line := range payload {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return buildRuleSet(behavior, lines), nil
}

func buildRuleSet(behavior string, lines []string) *RuleSet {
	s := &RuleSet{Behavior: behavior}
	switch behavior {
	case "domain":
		s.exact, s.suffix = map[string]string{}, map[string]string{}
		for _, line := range lines {
			entry := strings.ToLower(strings.TrimSuffix(line, "."))
			if !providerDomain.MatchString(entry) {
				s.Skipped++
				continue
			}
			s.Entries = append(s.Entries, entry)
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
	case "ipcidr":
		for _, line := range lines {
			prefix, err := netip.ParsePrefix(line)
			if err != nil {
				addr, aerr := netip.ParseAddr(line)
				if aerr != nil {
					s.Skipped++
					continue
				}
				prefix = netip.PrefixFrom(addr, addr.BitLen())
			}
			s.Entries = append(s.Entries, line)
			s.prefixes = append(s.prefixes, prefix.Masked())
		}
	case "classical":
		for _, line := range lines {
			kind, payload, _, params := RC.ParseRulePayload(line, false)
			c, err := parseCond(kind, payload, params)
			if err != nil || kind == "MATCH" || kind == "SUB-RULE" {
				// Mihomo warns and skips these, for example Surge-only types.
				s.Skipped++
				continue
			}
			s.Entries = append(s.Entries, line)
			s.classical = append(s.classical, c)
		}
	}
	return s
}

func setOnce(m map[string]string, key, value string) {
	if _, ok := m[key]; !ok {
		m[key] = value
	}
}

func (s *RuleSet) Count() int { return len(s.Entries) }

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
