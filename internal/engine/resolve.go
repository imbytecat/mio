package engine

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/metacubex/mihomo/constant"
	"golang.org/x/net/idna"
)

// NormalizeHost discards the path, query, port and credentials of pasted URLs.
// An IP needs a different replay model and must not become a domain rule.
func NormalizeHost(raw string) (string, error) {
	bad := errors.New("请输入域名或包含域名的网址")
	text := strings.TrimSpace(raw)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil {
		return "", bad
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !bareDomain.MatchString(host) {
		return "", bad
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return "", bad
	}
	// Keep underscore labels that occur in local service names.
	if strings.IndexFunc(host, func(r rune) bool { return r > 127 }) >= 0 {
		host, err = idna.Lookup.ToASCII(host)
		if err != nil {
			return "", bad
		}
	}
	if len(host) > 253 {
		return "", bad
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", bad
		}
	}
	return host, nil
}

type Resolution struct {
	Host      string    `json:"host"`
	Target    string    `json:"target"`
	Rule      string    `json:"rule"`
	Section   string    `json:"section"`
	Set       string    `json:"set"`
	Missing   []string  `json:"missing"`
	Uncertain bool      `json:"uncertain"`
	Override  *Override `json:"override"`
	Fallback  Fallback  `json:"fallback"`
}

type placement struct {
	section, set, target string
	override             *Override
}

type scanRule struct {
	index     int
	predicate predicate
}

// Rules produces both the device's ordered rules and the explanation shown
// in the panel. Positions in each index refer to this same list.
type Rules struct {
	lines         []string
	origins       []placement
	exact, suffix map[string]int
	scan          []scanRule
	missing       []string
	fallback      Fallback
}

func (r *Rules) Lines() []string { return r.lines }

func (r *Rules) add(p predicate, origin placement) {
	pos := len(r.lines)
	r.lines = append(r.lines, p.line(origin.target))
	r.origins = append(r.origins, origin)
	// PASS is emitted, but Mihomo resumes matching at the following rule.
	if origin.target == "PASS" {
		return
	}
	switch p.kind {
	case "DOMAIN", "DOMAIN-SUFFIX":
		index := r.exact
		if p.kind == "DOMAIN-SUFFIX" {
			index = r.suffix
		}
		name := strings.ToLower(p.value)
		if _, ok := index[name]; !ok {
			index[name] = pos
		}
	default:
		if !destinationIP(p.kind) {
			r.scan = append(r.scan, scanRule{pos, p})
		}
	}
}

// More specific personal exceptions precede broader ones, while all exceptions
// remain behind the protected sections. Never reorder the document itself.
func (r *Rules) addOverrides(overrides []Override, now int64) {
	active := slices.Clone(overrides)
	slices.SortStableFunc(active, func(a, b Override) int { return cmp.Compare(len(b.Host), len(a.Host)) })
	for i, o := range active {
		if o.ExpiresAt != 0 && o.ExpiresAt <= now {
			continue
		}
		kind := "DOMAIN"
		if o.IncludeSubdomains {
			kind = "DOMAIN-SUFFIX"
		}
		r.add(predicate{kind: kind, value: o.Host}, placement{"优先规则", "个人规则", o.Target, &active[i]})
	}
}

// BuildRules accepts previously fetched bodies keyed by rule set name. Missing
// downloads are visible to the caller and do not hide the remaining sources.
func BuildRules(d *Document, bodies map[string]string, now int64) (*Rules, error) {
	r := &Rules{exact: make(map[string]int), suffix: make(map[string]int), fallback: d.Fallback, missing: []string{}}
	sets := make(map[string]RuleSet, len(d.RuleSets))
	for _, s := range d.RuleSets {
		sets[s.Name] = s
	}
	overrides := d.Overrides
	for _, section := range d.Sections {
		if !section.BeforeOverrides && len(overrides) != 0 {
			r.addOverrides(overrides, now)
			overrides = nil
		}
		for _, route := range section.Routes {
			if route.Rule != "" {
				p, err := parsePredicate(route.Rule, 0)
				if err != nil {
					return nil, err
				}
				r.add(p, placement{section: cmp.Or(section.Title, section.Name), set: "单条规则", target: route.Target})
				continue
			}
			set, ok := sets[route.Set]
			if !ok {
				return nil, fmt.Errorf("找不到规则集 %s", route.Set)
			}
			body := bodies[set.Name]
			if set.URL != "" && d.Refresh.LocalRulesOnly {
				continue
			}
			if set.URL != "" && body == "" {
				r.missing = append(r.missing, cmp.Or(set.Title, set.Name))
				continue
			}
			predicates, err := readPredicates(set, body)
			if err != nil {
				return nil, fmt.Errorf("规则集 %s：%w", set.Name, err)
			}
			origin := placement{section: cmp.Or(section.Title, section.Name), set: cmp.Or(set.Title, set.Name), target: route.Target}
			for _, p := range predicates {
				r.add(p, origin)
			}
		}
	}
	if len(overrides) != 0 {
		r.addOverrides(overrides, now)
	}
	r.lines = append(r.lines, "GEOIP,CN,"+d.Fallback.China, "MATCH,"+d.Fallback.Other)
	return r, nil
}

type verdict uint8

const (
	miss verdict = iota
	hit
	unknown
)

// The only metadata we know is a TCP connection and its host. In particular,
// missing ports, Geo databases and process information are not zero values.
// A false condition dominates AND, and a true one dominates OR.
func (p predicate) matches(m *constant.Metadata) verdict {
	switch p.kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD", "DOMAIN-REGEX", "NETWORK":
		if ok, _ := p.test.Match(m, constant.RuleMatchHelper{}); ok {
			return hit
		}
		return miss
	case "NOT":
		switch p.children[0].matches(m) {
		case hit:
			return miss
		case miss:
			return hit
		}
	case "AND", "OR":
		result, decisive := hit, miss
		if p.kind == "OR" {
			result, decisive = miss, hit
		}
		for _, child := range p.children {
			v := child.matches(m)
			if v == decisive {
				return v
			}
			if v == unknown {
				result = unknown
			}
		}
		return result
	default:
		// All destination IP predicates have no-resolve. No address is available.
		if destinationIP(p.kind) {
			return miss
		}
	}
	return unknown
}

// Resolve chooses the first matching rule, not the longest matching suffix.
// Only walk non-indexed predicates that precede the earliest domain hit.
func (r *Rules) Resolve(host string) Resolution {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	result := Resolution{Host: host, Missing: r.missing, Fallback: r.fallback}
	first := len(r.origins)
	if i, ok := r.exact[host]; ok {
		first = i
	}
	for name := host; name != ""; {
		if i, ok := r.suffix[name]; ok && i < first {
			first = i
		}
		_, name, _ = strings.Cut(name, ".")
	}
	m := constant.Metadata{Host: host, NetWork: constant.TCP}
	for _, entry := range r.scan {
		if entry.index >= first {
			break
		}
		switch entry.predicate.matches(&m) {
		case hit:
			first = entry.index
		case unknown:
			result.Uncertain = true
		}
	}
	if first < len(r.origins) {
		source := r.origins[first]
		result.Target = source.target
		result.Rule = r.lines[first]
		result.Set = source.set
		result.Section = source.section
		result.Override = source.override
	}
	return result
}
