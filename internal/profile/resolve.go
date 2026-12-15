package profile

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// RuleMatch points at one rule in `rules`.
type RuleMatch struct {
	Index  int    `json:"index"`
	Rule   string `json:"rule"`
	Target string `json:"target"`
	// Detail names the rule-set entry, geosite code or sub-rule that matched.
	Detail string `json:"detail,omitempty"`
	// Reason explains why the rule could not be decided offline.
	Reason string `json:"reason,omitempty"`
}

type Resolution struct {
	Host    string      `json:"host"`
	IP      string      `json:"ip,omitempty"`
	Port    uint16      `json:"port"`
	Network string      `json:"network"`
	Match   *RuleMatch  `json:"match"`
	Unknown []RuleMatch `json:"unknown"`
}

// ParseTarget accepts a domain, a URL or an IP address.
func ParseTarget(raw string) (host string, ip netip.Addr, port uint16, err error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", ip, 0, errors.New("请输入域名、网址或 IP")
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, perr := url.Parse(text)
	if perr != nil || u.Hostname() == "" {
		return "", ip, 0, errors.New("请输入域名、网址或 IP")
	}
	port = 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			port = uint16(n)
		}
	}
	name := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if addr, aerr := netip.ParseAddr(name); aerr == nil {
		return "", addr.Unmap(), port, nil
	}
	ascii, ierr := idna.Lookup.ToASCII(name)
	if ierr != nil {
		// Keep names with underscores and similar local spellings.
		ascii = name
	}
	return ascii, ip, port, nil
}

// SetLookup returns the parsed content of a rule-provider, or nil and the
// reason it is not available.
type SetLookup func(name string) (*RuleSet, string)

// GeoSiteLookup reports whether host belongs to a geosite category.
type GeoSiteLookup func(code, host string) (bool, error)

// Resolve explains which rule a connection hits, as far as that can be
// known without the device. Rules that cannot be decided are listed in
// Unknown when they come before the match.
func (c *Config) Resolve(q Query, sets SetLookup, geosite GeoSiteLookup) Resolution {
	res := Resolution{Host: q.Host, Port: q.Port, Network: q.Network, Unknown: []RuleMatch{}}
	if q.IP.IsValid() {
		res.IP = q.IP.String()
	}
	e := &evaluator{q: q, meta: q.metadata(), sets: sets, geosite: geosite, subRules: c.SubRules}
	match, undecided := e.walk(c.Rules, 0)
	res.Match, res.Unknown = match, append(res.Unknown, undecided...)
	return res
}

func (e *evaluator) walk(rules []Rule, depth int) (*RuleMatch, []RuleMatch) {
	var undecided []RuleMatch
	for i, r := range rules {
		if r.cond == nil {
			continue
		}
		o := e.eval(r.cond)
		switch o.v {
		case hit:
			m := &RuleMatch{Index: i, Rule: r.Raw, Target: r.Target, Detail: o.detail}
			if r.Type != "SUB-RULE" {
				return m, undecided
			}
			if depth > 8 {
				return m, undecided
			}
			sub, subUnknown := e.walk(e.subRules[r.Target], depth+1)
			if len(subUnknown) > 0 {
				undecided = append(undecided, RuleMatch{Index: i, Rule: r.Raw, Target: r.Target,
					Reason: "子规则 " + r.Target + " 中有无法判断的规则"})
			}
			if sub != nil {
				m.Target = sub.Target
				m.Detail = "子规则 " + r.Target + "：" + sub.Rule
				return m, undecided
			}
		case unknown:
			undecided = append(undecided, RuleMatch{Index: i, Rule: r.Raw, Target: r.Target, Reason: o.reason})
		}
	}
	return nil, undecided
}
