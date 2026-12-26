package profile

import (
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/rule"
)

// RuleMatch points at one rule of a profile.
type RuleMatch struct {
	// Index is the rule's number, counted from 0.
	Index int
	Line  int
	Group string
	Rule  string
	// Outbound is where the rule sends connections.
	Outbound string
	// Detail names the rule-set entry or geosite code that matched.
	Detail string
	// Reason explains why the rule could not be decided offline, or why Mihomo
	// passes over it. Elsewhere is what the other clients do then.
	Reason, Elsewhere string
}

// Resolution is what becomes of a connection, as far as that can be known
// without the device.
type Resolution struct {
	// Host and Addresses are what the rules see: the config's own hosts may
	// have addresses for a name, or another name it stands for.
	Host      string
	Addresses []netip.Addr
	// Match is the first rule that is known to match; nil when none is.
	Match *RuleMatch
	// Way is where that leads: its outbound, the member that uses unless
	// someone chooses another one, and so on.
	Way []string
	// Unknown are the rules before it that only a device can decide.
	Unknown []RuleMatch
	// Skipped are those before it that match as well, but lead where Mihomo
	// does not let the connection go.
	Skipped []RuleMatch
	// Mode is the config's when that has no use for rules: direct or global.
	Mode string
	// Clients have rules of their own in their sections, which are not
	// considered.
	Clients []string
}

// ParseDestination accepts a domain, a URL or an IP address.
func ParseDestination(raw string) (host string, ip netip.Addr, port uint16, err error) {
	text := strings.TrimSpace(idn.Narrow(raw))
	// In a URL, an IPv6 address needs brackets.
	if ip, err := netip.ParseAddr(text); err == nil {
		return "", ip.Unmap().WithZone(""), 443, nil
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err == nil {
		host = strings.TrimRight(idn.ASCII(strings.ToLower(u.Hostname())), ".")
	}
	if host == "" || !idn.IsASCII(host) {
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
	if ip, err := netip.ParseAddr(host); err == nil {
		return "", ip.Unmap().WithZone(""), port, nil
	}
	return host, ip, port, nil
}

// Resolve explains which rule a connection hits and where it goes.
func (p *Placed) Resolve(q rule.Query, src Sources) Resolution {
	settings, ways := readSettings(p.root), p.ways()
	res := Resolution{Host: q.Host}
	if q.IP.IsValid() {
		res.Addresses = []netip.Addr{q.IP}
	} else {
		res.Host, res.Addresses = hostsOf(settings.Hosts).seen(q.Host)
	}
	if mode := strings.ToLower(settings.Mode); mode == "direct" || mode == "global" {
		res.Mode = mode
	}
	for _, cl := range clients {
		if cl.routes(p.Section(cl.id)) {
			res.Clients = append(res.Clients, cl.id)
		}
	}
	e := &evaluator{host: res.Host, addresses: res.Addresses, port: q.Port, network: q.Network, config: p.Config, src: src}
	for i, r := range p.Rules {
		if r.Err != "" || r.Disabled {
			continue
		}
		o := e.eval(r.Condition)
		if o.v == miss || r.Outbound == Pass {
			continue
		}
		m := RuleMatch{Index: i, Line: r.Line, Group: r.Group, Rule: r.Raw, Outbound: r.Outbound, Detail: o.detail, Reason: o.reason}
		skips, elsewhere := ways.skips(r.Outbound, q.Network)
		if skips.reason != "" && o.v == hit {
			m.Reason = skips.reason
		}
		switch {
		case skips.v == hit && o.v == hit:
			m.Elsewhere = elsewhere
			res.Skipped = append(res.Skipped, m)
		case skips.v == hit:
			// Whether it matches makes no difference.
		case skips.v == unknown || o.v == unknown:
			res.Unknown = append(res.Unknown, m)
		default:
			res.Match, res.Way = &m, ways.from(r.Outbound)
			return res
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
// Reason why the result is unknown, or not certain.
type outcome struct {
	v      verdict
	detail string
	reason string
}

// settle adds what one of several conditions comes to, any of which decides
// alone when it comes out as decisive. It reports whether that is certain.
func (out *outcome) settle(o outcome, decisive verdict) (certain bool) {
	switch {
	case o.v == decisive:
		*out = o
		return o.reason == ""
	case out.v == decisive:
		return false
	case o.v == unknown && out.v != unknown:
		out.v, out.reason = unknown, o.reason
	case out.reason == "":
		out.reason = o.reason
	}
	if o.detail != "" {
		out.detail = o.detail
	}
	return false
}

func matched(ok bool) outcome {
	if ok {
		return outcome{v: hit}
	}
	return outcome{v: miss}
}

// needsAddress is why a condition on addresses stays open for a name.
const needsAddress = "需要先解析域名的 IP"

// evaluator compares conditions with a connection. A device knows more about
// it, such as the program that makes it; conditions on that stay unknown.
type evaluator struct {
	host string
	// addresses are those it may go to; there are none while they are not
	// known.
	addresses []netip.Addr
	port      uint16
	network   string

	config *Config
	src    Sources
	// noResolve is set inside a rule set whose rule says so.
	noResolve bool
	// resolved is set once a rule has had the address of a name looked up.
	// Those after it see the address whether they ask for it or not.
	resolved bool
	// unlisted takes an address that is not known for one that no condition
	// names. What comes of that still has needsAddress as its reason.
	unlisted bool
	// own is set for a connection of the client itself, which comes from
	// nowhere and from no program.
	own bool
}

var deviceOnly = map[string]string{
	"SRC-IP-CIDR": "来源地址", "SRC-IP-SUFFIX": "来源地址", "SRC-GEOIP": "来源地址", "SRC-IP-ASN": "来源地址",
	"SRC-PORT": "来源端口", "IN-PORT": "入站端口", "IN-TYPE": "入站类型", "IN-USER": "入站用户", "IN-NAME": "入站名称",
	"PROCESS-NAME": "发起连接的进程", "PROCESS-PATH": "发起连接的进程", "PROCESS-NAME-REGEX": "发起连接的进程",
	"PROCESS-PATH-REGEX": "发起连接的进程", "PROCESS-NAME-WILDCARD": "发起连接的进程", "PROCESS-PATH-WILDCARD": "发起连接的进程",
	"PACKAGE-NAME": "发起连接的应用", "UID": "发起连接的用户", "DSCP": "DSCP 标记", "REMATCH-NAME": "重新匹配",
}

func (e *evaluator) eval(r rule.Rule) outcome {
	if what, ok := deviceOnly[r.Type]; ok {
		if e.own {
			return outcome{v: miss}
		}
		return outcome{v: unknown, reason: "取决于" + what}
	}
	if r.OfAddress() {
		return e.ofAddress(r)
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
		return outcome{v: matched(o.v == miss).v, reason: o.reason}
	case "GEOSITE":
		if e.host == "" {
			return outcome{v: miss}
		}
		db, err := e.src.GeoSite()
		if err != nil {
			return outcome{v: unknown, reason: err.Error()}
		}
		return inCategory(r, func() (bool, error) { return db.Match(r.Value, e.host) })
	case "RULE-SET", rule.SrcRuleSet:
		return e.ruleSet(r)
	}
	return matched(r.Matches(rule.Query{Host: e.host, Port: e.port, Network: e.network}))
}

// ofAddress compares a condition with the address a connection goes to. A name
// with several goes to any of them.
func (e *evaluator) ofAddress(r rule.Rule) outcome {
	if len(e.addresses) == 0 {
		if (r.NoResolve || e.noResolve) && !e.resolved {
			return outcome{v: miss}
		}
		e.resolved = true
		if e.unlisted {
			return unlisted(r)
		}
		return outcome{v: unknown, reason: needsAddress}
	}
	out := e.address(r, e.addresses[0])
	for _, other := range e.addresses[1:] {
		if e.address(r, other).v != out.v {
			return outcome{v: unknown, reason: "hosts 中的几个地址结果不同"}
		}
	}
	return out
}

// unlisted compares a condition with an address somewhere on the internet that
// it does not name. It is certain that this is none of those networks use for
// themselves.
func unlisted(r rule.Rule) outcome {
	if r.Type == "GEOIP" {
		code, outside := geo.Code(r.Value)
		out := matched(outside)
		if geo.Local(code) == nil {
			out.reason = needsAddress
		}
		return out
	}
	if p, err := netip.ParsePrefix(r.Value); err == nil {
		if p.Bits() == 0 {
			return outcome{v: hit, reason: needsAddress}
		}
		if slices.ContainsFunc(geo.Local("private"), func(own netip.Prefix) bool { return own.Bits() <= p.Bits() && own.Contains(p.Addr()) }) {
			return outcome{v: miss}
		}
	}
	return outcome{v: miss, reason: needsAddress}
}

func (e *evaluator) address(r rule.Rule, ip netip.Addr) outcome {
	switch r.Type {
	case "GEOIP":
		if code, outside := geo.Code(r.Value); geo.Local(code) != nil {
			return inCategory(r, func() (bool, error) {
				return slices.ContainsFunc(geo.Local(code), func(p netip.Prefix) bool { return p.Contains(ip) }) != outside, nil
			})
		}
		db, err := e.src.GeoIP()
		if err != nil {
			return outcome{v: unknown, reason: err.Error()}
		}
		return inCategory(r, func() (bool, error) { return db.Match(r.Value, ip) })
	case "IP-ASN":
		return outcome{v: unknown, reason: "取决于 IP 所属的 ASN"}
	}
	return matched(r.Matches(rule.Query{IP: ip}))
}

// inCategory is what a look into a category of a Geo database comes to.
func inCategory(r rule.Rule, look func() (bool, error)) outcome {
	switch inside, err := look(); {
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
		if result.settle(e.eval(child), decisive) {
			break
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
	for _, entry := range set.Rules {
		asked := entry
		if r.Type == rule.SrcRuleSet {
			asked = entry.Mirrored()
		}
		o := e.eval(asked)
		if o.v == hit {
			o.detail = entry.String()
		}
		if result.settle(o, hit) {
			break
		}
	}
	return result
}
