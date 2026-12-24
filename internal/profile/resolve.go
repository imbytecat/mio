package profile

import (
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"github.com/imbytecat/mio/internal/rule"
)

// RuleMatch points at one rule of a profile.
type RuleMatch struct {
	// Index is the rule's number, counted from 0.
	Index  int
	Line   int
	Group  string
	Rule   string
	Target string
	// Detail names the rule-set entry or geosite code that matched.
	Detail string
	// Reason explains why the rule could not be decided offline.
	Reason string
}

// Resolution is the rule a connection hits, nil when that is not known, and
// the ones before it that only a device can decide.
type Resolution struct {
	Match   *RuleMatch
	Unknown []RuleMatch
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

// Resolve explains which rule a connection hits, as far as that can be
// known without the device.
func (c *Config) Resolve(q rule.Query, src Sources) Resolution {
	var res Resolution
	e := &evaluator{q: q, config: c, src: src}
	for i, r := range c.Rules {
		if r.Err != "" || r.Disabled {
			continue
		}
		o := e.eval(r.Condition)
		m := RuleMatch{Index: i, Line: r.Line, Group: r.Group, Rule: r.Raw, Target: r.Target, Detail: o.detail, Reason: o.reason}
		switch o.v {
		case hit:
			res.Match = &m
			return res
		case unknown:
			res.Unknown = append(res.Unknown, m)
		}
	}
	return res
}

type verdict int8

const (
	miss verdict = iota
	hit
	unknown
)

// outcome explains one evaluation. Detail names the entry that matched,
// Reason why the result is unknown.
type outcome struct {
	v      verdict
	detail string
	reason string
}

func matched(ok bool) outcome {
	if ok {
		return outcome{v: hit}
	}
	return outcome{v: miss}
}

// evaluator compares conditions with a connection. A device knows more about
// it, such as the program that makes it; conditions on that stay unknown.
type evaluator struct {
	q      rule.Query
	config *Config
	src    Sources
	// noResolve is set inside a rule set whose rule says so.
	noResolve bool
}

var deviceOnly = map[string]string{
	"SRC-IP-CIDR": "来源地址", "SRC-IP-SUFFIX": "来源地址", "SRC-GEOIP": "来源地址", "SRC-IP-ASN": "来源地址", "SRC-RULE-SET": "来源地址",
	"SRC-PORT": "来源端口", "IN-PORT": "入站端口", "IN-TYPE": "入站类型", "IN-USER": "入站用户", "IN-NAME": "入站名称",
	"PROCESS-NAME": "发起连接的进程", "PROCESS-PATH": "发起连接的进程", "PROCESS-NAME-REGEX": "发起连接的进程",
	"PROCESS-PATH-REGEX": "发起连接的进程", "PROCESS-NAME-WILDCARD": "发起连接的进程", "PROCESS-PATH-WILDCARD": "发起连接的进程",
	"PACKAGE-NAME": "发起连接的应用", "UID": "发起连接的用户", "DSCP": "DSCP 标记", "REMATCH-NAME": "重新匹配",
}

func (e *evaluator) eval(r rule.Rule) outcome {
	if what, ok := deviceOnly[r.Type]; ok {
		return outcome{v: unknown, reason: "取决于" + what}
	}
	if addressTypes[r.Type] && !e.q.IP.IsValid() {
		if r.NoResolve || e.noResolve {
			return outcome{v: miss}
		}
		return outcome{v: unknown, reason: "需要先解析域名的 IP"}
	}
	switch r.Type {
	case rule.Match:
		return outcome{v: hit}
	case rule.And:
		return e.all(r.Rules, miss)
	case rule.Or:
		return e.all(r.Rules, hit)
	case rule.Not:
		o := e.eval(r.Rules[0])
		if o.v == unknown {
			return o
		}
		return matched(o.v == miss)
	case "GEOSITE":
		if e.q.Host == "" {
			return outcome{v: miss}
		}
		return e.geo(r)
	case "GEOIP":
		if inside, known := localIP(r.Value, e.q.IP); known {
			return matched(inside)
		}
		return e.geo(r)
	case "IP-ASN":
		return outcome{v: unknown, reason: "需要 IP 地理数据库"}
	case "RULE-SET":
		return e.ruleSet(r)
	}
	return matched(r.Matches(e.q))
}

// geo looks into a category of a Geo database.
func (e *evaluator) geo(r rule.Rule) outcome {
	var inside bool
	var err error
	if r.Type == "GEOIP" {
		var db *GeoIP
		if db, err = e.src.GeoIP(); err == nil {
			inside, err = db.Match(r.Value, e.q.IP)
		}
	} else {
		var db *GeoSite
		if db, err = e.src.GeoSite(); err == nil {
			inside, err = db.Match(r.Value, e.q.Host)
		}
	}
	switch {
	case err != nil:
		return outcome{v: unknown, reason: err.Error()}
	case inside:
		return outcome{v: hit, detail: strings.ToLower(r.Type + ":" + r.Value)}
	}
	return outcome{v: miss}
}

// all combines conditions, one of which decides alone when it comes out as
// decisive.
func (e *evaluator) all(rules []rule.Rule, decisive verdict) outcome {
	result := matched(decisive == miss)
	for _, child := range rules {
		o := e.eval(child)
		switch {
		case o.v == decisive:
			return o
		case o.v == unknown:
			result.v, result.reason = unknown, o.reason
		case o.detail != "":
			result.detail = o.detail
		}
	}
	return result
}

func (e *evaluator) ruleSet(r rule.Rule) outcome {
	p := e.config.RuleProvider(r.Value)
	if p == nil {
		return outcome{v: unknown, reason: "规则集「" + r.Value + "」不存在"}
	}
	set, err := e.src.RuleSet(*p)
	if err != nil {
		return outcome{v: unknown, reason: "规则集「" + r.Value + "」" + err.Error()}
	}
	if r.NoResolve && !e.noResolve {
		e.noResolve = true
		defer func() { e.noResolve = false }()
	}
	// The order inside a set does not matter: every entry has the same
	// outbound.
	result := outcome{v: miss}
	for i, entry := range set.Entries {
		switch o := e.eval(set.rule(i)); {
		case o.v == hit:
			return outcome{v: hit, detail: entry}
		case o.v == unknown && result.v == miss:
			result = outcome{v: unknown, reason: o.reason}
		}
	}
	return result
}

// privateRanges is the "private" category of the geoip databases.
var privateRanges = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3", "::/127", "fc00::/7", "fe80::/10", "ff00::/8"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// localIP answers GEOIP,lan like Mihomo and GEOIP,private from the
// well-known ranges. Other countries need the device's database.
func localIP(code string, ip netip.Addr) (inside, known bool) {
	ip = ip.Unmap()
	switch strings.ToLower(code) {
	case "lan":
		return ip.IsPrivate() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip.IsLinkLocalUnicast(), true
	case "private":
		return slices.ContainsFunc(privateRanges, func(p netip.Prefix) bool { return p.Contains(ip) }), true
	}
	return false, false
}
