package profile

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"

	C "github.com/metacubex/mihomo/constant"
	R "github.com/metacubex/mihomo/rules"
	RC "github.com/metacubex/mihomo/rules/common"
)

// Rule is one line of `rules` or `sub-rules`.
type Rule struct {
	Raw     string   `json:"raw"`
	Type    string   `json:"type"`
	Payload string   `json:"payload"`
	Target  string   `json:"target"`
	Params  []string `json:"params,omitempty"`
	Line    int      `json:"-"`
	Err     string   `json:"error,omitempty"`
	cond    *cond
}

// ParseRule splits a rule exactly like Mihomo and checks its condition
// without loading Geo databases or rule providers.
func ParseRule(line string) Rule {
	r := Rule{Raw: line}
	r.Type, r.Payload, r.Target, r.Params = RC.ParseRulePayload(line, true)
	if strings.TrimSpace(line) == "" {
		r.Err = "规则是空的"
		return r
	}
	if r.Target == "" {
		r.Err = "缺少出口：规则的最后一项需要是策略组或节点"
		return r
	}
	c, err := parseCond(r.Type, r.Payload, r.Params)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	r.cond = c
	return r
}

// cond is a rule without its target.
type cond struct {
	kind     string
	payload  string
	params   []string
	children []*cond
	// rule evaluates the condition offline when Mihomo has a matcher that
	// does not need Geo data. Nil for geo, provider and logic conditions.
	rule C.Rule
}

var errNoPayload = errors.New("缺少匹配内容")

func parseCond(kind, payload string, params []string) (*cond, error) {
	c := &cond{kind: kind, payload: payload, params: params}
	if kind != "MATCH" && payload == "" {
		return nil, errNoPayload
	}
	switch kind {
	case "MATCH":
	case "AND", "OR", "NOT":
		parts, err := splitLogic(payload)
		if err != nil {
			return nil, err
		}
		if kind == "NOT" && len(parts) != 1 {
			return nil, errors.New("NOT 只能包含一个条件")
		}
		if len(parts) == 0 {
			return nil, errors.New("逻辑规则至少需要一个条件")
		}
		for _, part := range parts {
			child, err := parseSubCond(part)
			if err != nil {
				return nil, err
			}
			c.children = append(c.children, child)
		}
	case "SUB-RULE":
		parts, err := splitLogic("(" + payload + ")")
		if err != nil {
			return nil, err
		}
		if len(parts) != 1 {
			return nil, errors.New("SUB-RULE 只能包含一个条件")
		}
		child, err := parseSubCond(parts[0])
		if err != nil {
			return nil, err
		}
		c.children = []*cond{child}
	case "GEOSITE", "GEOIP", "SRC-GEOIP":
		// Validated against the device's databases at runtime.
	case "IP-ASN", "SRC-IP-ASN":
		if _, err := strconv.ParseUint(payload, 10, 32); err != nil {
			return nil, errors.New("ASN 需要是数字")
		}
	case "RULE-SET":
		// Checked against rule-providers by the caller.
	default:
		rule, err := R.ParseRule(kind, payload, "", params, nil)
		if err != nil {
			if strings.HasPrefix(err.Error(), "unsupported rule type") {
				return nil, fmt.Errorf("不认识的规则类型 %s", kind)
			}
			return nil, fmt.Errorf("%s 的内容有误：%s", kind, err.Error())
		}
		c.rule = rule
	}
	return c, nil
}

func parseSubCond(text string) (*cond, error) {
	kind, payload, _, params := RC.ParseRulePayload(text, false)
	switch kind {
	case "":
		return nil, fmt.Errorf("条件 %q 格式有误", text)
	case "MATCH", "SUB-RULE":
		return nil, fmt.Errorf("逻辑规则里不能使用 %s", kind)
	}
	return parseCond(kind, payload, params)
}

// splitLogic returns the top-level parenthesized parts of "((A),(B))".
// It follows Mihomo's own bracket matching.
func splitLogic(payload string) ([]string, error) {
	if !strings.HasPrefix(payload, "(") || !strings.HasSuffix(payload, ")") {
		return nil, errors.New("逻辑规则的条件需要写成 ((条件1),(条件2))")
	}
	type span struct{ start, end int }
	var stack []int
	var spans []span
	for i, ch := range payload {
		switch ch {
		case '(':
			stack = append(stack, i)
		case ')':
			if len(stack) == 0 {
				return nil, errors.New("括号不配对：多了 )")
			}
			start := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			spans = append(spans, span{start, i})
		}
	}
	if len(stack) != 0 {
		return nil, errors.New("括号不配对：缺少 )")
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var top []span
	for _, s := range spans {
		if s.start == 0 && s.end == len(payload)-1 {
			continue
		}
		inside := false
		for _, t := range top {
			if t.start < s.start && t.end > s.end {
				inside = true
				break
			}
		}
		if !inside {
			top = append(top, s)
		}
	}
	parts := make([]string, len(top))
	for i, s := range top {
		parts[i] = payload[s.start+1 : s.end]
	}
	return parts, nil
}

// ProviderNames lists the rule-providers a condition refers to.
func (c *cond) providerNames(out []string) []string {
	if c == nil {
		return out
	}
	if c.kind == "RULE-SET" {
		out = append(out, c.payload)
	}
	for _, child := range c.children {
		out = child.providerNames(out)
	}
	return out
}

func (r Rule) Providers() []string { return r.cond.providerNames(nil) }

type verdict int8

const (
	miss verdict = iota
	hit
	unknown
)

// Query describes the connection being explained. Mihomo would know more
// (source address, process, inbound); those conditions stay unknown.
type Query struct {
	Host    string
	IP      netip.Addr
	Port    uint16
	Network string
}

func (q Query) metadata() *C.Metadata {
	m := &C.Metadata{Host: q.Host, DstIP: q.IP, DstPort: q.Port, NetWork: C.TCP}
	if q.Network == "udp" {
		m.NetWork = C.UDP
	}
	return m
}

type evaluator struct {
	q        Query
	meta     *C.Metadata
	sets     func(name string) (*RuleSet, string)
	geosite  func(code, host string) (bool, error)
	subRules map[string][]Rule
	depth    int
}

// outcome explains one evaluation. Detail names the entry that matched,
// Reason why the result is unknown.
type outcome struct {
	v      verdict
	detail string
	reason string
}

var deviceOnly = map[string]string{
	"SRC-IP-CIDR": "来源地址", "SRC-IP-SUFFIX": "来源地址", "SRC-GEOIP": "来源地址", "SRC-IP-ASN": "来源地址",
	"SRC-PORT": "来源端口", "IN-PORT": "入站端口", "IN-TYPE": "入站类型", "IN-USER": "入站用户", "IN-NAME": "入站名称",
	"PROCESS-NAME": "发起连接的进程", "PROCESS-PATH": "发起连接的进程", "PROCESS-NAME-REGEX": "发起连接的进程",
	"PROCESS-PATH-REGEX": "发起连接的进程", "PROCESS-NAME-WILDCARD": "发起连接的进程", "PROCESS-PATH-WILDCARD": "发起连接的进程",
	"UID": "发起连接的用户", "DSCP": "DSCP 标记", "REMATCH-NAME": "重新匹配",
}

func noResolve(params []string) bool {
	return slices.Contains(params, "no-resolve") || slices.Contains(params, "src")
}

func (e *evaluator) eval(c *cond) outcome {
	switch c.kind {
	case "MATCH":
		return outcome{v: hit}
	case "AND", "OR":
		result, decisive := hit, miss
		if c.kind == "OR" {
			result, decisive = miss, hit
		}
		var reason, detail string
		for _, child := range c.children {
			o := e.eval(child)
			if o.v == decisive {
				return o
			}
			if o.v == unknown {
				result, reason = unknown, o.reason
			}
			if o.detail != "" {
				detail = o.detail
			}
		}
		if c.kind == "OR" {
			detail = ""
		}
		return outcome{v: result, reason: reason, detail: detail}
	case "NOT":
		o := e.eval(c.children[0])
		switch o.v {
		case hit:
			return outcome{v: miss}
		case miss:
			return outcome{v: hit}
		}
		return o
	case "SUB-RULE":
		return e.eval(c.children[0])
	case "GEOSITE":
		if e.q.Host == "" {
			return outcome{v: miss}
		}
		if e.geosite == nil {
			return outcome{v: unknown, reason: "需要 geosite 数据"}
		}
		ok, err := e.geosite(c.payload, e.q.Host)
		if err != nil {
			return outcome{v: unknown, reason: err.Error()}
		}
		if ok {
			return outcome{v: hit, detail: "geosite:" + strings.ToLower(c.payload)}
		}
		return outcome{v: miss}
	case "GEOIP", "IP-ASN":
		if noResolve(c.params) && !e.q.IP.IsValid() {
			return outcome{v: miss}
		}
		if e.q.IP.IsValid() && c.kind == "GEOIP" {
			if inside, known := localIP(c.payload, e.q.IP); known {
				if inside {
					return outcome{v: hit}
				}
				return outcome{v: miss}
			}
		}
		if e.q.IP.IsValid() {
			return outcome{v: unknown, reason: "需要 IP 地理数据库"}
		}
		return outcome{v: unknown, reason: "需要先解析域名的 IP"}
	case "RULE-SET":
		return e.ruleSet(c)
	}
	if what, ok := deviceOnly[c.kind]; ok {
		return outcome{v: unknown, reason: "取决于" + what}
	}
	if c.rule == nil {
		return outcome{v: unknown, reason: "无法离线判断"}
	}
	needIP := false
	helper := C.RuleMatchHelper{ResolveIP: func() { needIP = true }, FindProcess: func() {}}
	matched, _ := c.rule.Match(e.meta, helper)
	if matched {
		return outcome{v: hit}
	}
	if needIP && !e.q.IP.IsValid() {
		return outcome{v: unknown, reason: "需要先解析域名的 IP"}
	}
	return outcome{v: miss}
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
		for _, p := range privateRanges {
			if p.Contains(ip) {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

func (e *evaluator) ruleSet(c *cond) outcome {
	set, problem := e.sets(c.payload)
	if set == nil {
		return outcome{v: unknown, reason: problem}
	}
	switch set.Behavior {
	case "domain":
		if e.q.Host == "" {
			return outcome{v: miss}
		}
		if entry, ok := set.matchDomain(e.q.Host); ok {
			return outcome{v: hit, detail: entry}
		}
		return outcome{v: miss}
	case "ipcidr":
		if e.q.IP.IsValid() {
			if p, ok := set.matchIP(e.q.IP); ok {
				return outcome{v: hit, detail: p}
			}
			return outcome{v: miss}
		}
		if noResolve(c.params) {
			return outcome{v: miss}
		}
		return outcome{v: unknown, reason: "需要先解析域名的 IP"}
	}
	if e.depth > 4 {
		return outcome{v: unknown, reason: "规则集合嵌套过深"}
	}
	e.depth++
	defer func() { e.depth-- }()
	// Order inside a set does not matter: every entry shares the target.
	result := outcome{v: miss}
	for i, child := range set.classical {
		o := e.eval(child)
		if o.v == hit {
			return outcome{v: hit, detail: set.Entries[i]}
		}
		if o.v == unknown && result.v == miss {
			if noResolve(c.params) && o.reason == "需要先解析域名的 IP" {
				continue
			}
			result = outcome{v: unknown, reason: o.reason}
		}
	}
	return result
}
