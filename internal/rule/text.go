package rule

import (
	"net/netip"
	"regexp"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// reader reads the lines of one text list.
type reader struct {
	// dotSuffix: ".example.com" also matches example.com, as in Surge's
	// DOMAIN-SET.
	dotSuffix bool
	// plainSuffix: "example.com" also matches its subdomains, as in v2fly's
	// domain lists.
	plainSuffix bool
	// own: the list is one of a config, or was written here. What stands behind
	// a rule there is a mistake rather than something of an app.
	own  bool
	list List
	// How many lines each syntax has, and the rule types only Quantumult X
	// or only Surge and Loon write, to name the format.
	rules, domains, ips, hosts, adblock, v2fly int
	qx, surge                                  bool
}

var (
	structured = regexp.MustCompile(`(?m)^(?:payload|rules)\s*:`)
	// object is how one of JSON begins, but no Nunjucks tag of a Surgio snippet.
	object = regexp.MustCompile(`^\{(?:[^%#{]|$)`)
	// AdBlock's domain rules: "||example.com^" is the domain and its
	// subdomains. Without "^" it also matches longer names, which DNS
	// filters rarely mean.
	adblockDomain = regexp.MustCompile(`^\|\|([^/^$*|]+)\^?\|?(?:\$(.*))?$`)

	// Surgio's remote snippets are Surge lists inside Nunjucks macros, with
	// placeholders for the policy.
	surgioComment     = regexp.MustCompile(`(?s)\{#.*?#\}`)
	surgioTag         = regexp.MustCompile(`(?m)^[ \t]*\{[%{].*[%}]\}[ \t]*$`)
	surgioPlaceholder = regexp.MustCompile(`\s*,\s*\{\{[^{}]*\}\}`)

	// Other apps' names for rule types.
	aliases = map[string]string{
		"HOST":          Domain,
		"HOST-SUFFIX":   DomainSuffix,
		"HOST-KEYWORD":  DomainKeyword,
		"HOST-WILDCARD": DomainWildcard,
		"HOST-REGEX":    DomainRegex,
		"IP-CIDR6":      IPCIDR,
		"IP6-CIDR":      IPCIDR,
		"DEST-PORT":     DstPort,
		"SRC-IP":        SrcIPCIDR,
		"FINAL":         Match,
		// Surge's name for a set with nothing but domains.
		"DOMAIN-SET": "RULE-SET",
	}
	// What a condition on an address becomes when it says "src", which is to
	// compare the source of the connection. The last one is Mio's own.
	sourceTypes = map[string]string{
		IPCIDR:      SrcIPCIDR,
		"GEOIP":     "SRC-GEOIP",
		"IP-ASN":    "SRC-IP-ASN",
		"IP-SUFFIX": "SRC-IP-SUFFIX",
		"RULE-SET":  SrcRuleSet,
	}
	surgeOnly = setOf("DEST-PORT", "SRC-IP", "PROTOCOL", "USER-AGENT", "URL-REGEX", "SUBNET",
		"SCRIPT", "DEVICE-NAME", "HOSTNAME-TYPE", "CELLULAR-RADIO", "CELLULAR-CARRIER", "DOMAIN-SET")

	// Names a hosts file gives the machine itself.
	hostsLocal = setOf("localhost", "localhost.localdomain", "local", "broadcasthost", "ip6-localhost",
		"ip6-loopback", "ip6-localnet", "ip6-mcastprefix", "ip6-allnodes", "ip6-allrouters", "ip6-allhosts", "0.0.0.0")
)

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

// stripSurgio drops Nunjucks comments, macro lines and policy placeholders.
func stripSurgio(text string) (string, bool) {
	if !strings.Contains(text, "{%") && !strings.Contains(text, "{{") && !strings.Contains(text, "{#") {
		return text, false
	}
	text = surgioComment.ReplaceAllString(text, "")
	text = surgioTag.ReplaceAllString(text, "")
	return surgioPlaceholder.ReplaceAllString(text, ""), true
}

func (r *reader) add(rule Rule) { r.list.Rules = append(r.list.Rules, rule) }

// maxLine is how long a line can be, for all the rules on one to fit in a list.
const maxLine = 1 << 20

func (r *reader) read(line string) {
	switch {
	case len(line) > maxLine:
		r.list.skip(strings.ToValidUTF8(line[:64], "")+"…", &problem{Invalid, tree.ErrTooMuch.Error()})
	case line[0] == '{':
		r.rules++
		r.readObject(line)
	case strings.HasPrefix(line, "@@"):
		r.adblock++
		r.list.skip(line, unsupported("AdBlock 的例外规则（@@）无法转换"))
	case strings.HasPrefix(line, "|"):
		r.adblock++
		r.readAdblock(line)
	case len(line) > 2 && line[0] == '/' && line[len(line)-1] == '/':
		r.adblock++
		r.list.skip(line, unsupported("正则表达式格式的过滤规则无法转换"))
	case strings.Contains(line, "##") || strings.Contains(line, "#@#"):
		r.adblock++
		r.list.skip(line, unsupported("网页元素过滤规则无法转换"))
	case strings.Contains(line, ",") || canonical(line) == Match:
		r.rules++
		rule, p := readRule(line, 0)
		if p == nil && r.own {
			p = second(line)
		}
		if p != nil {
			r.list.skip(line, p)
			return
		}
		head, _, _ := strings.Cut(line, ",")
		head = strings.TrimSpace(head)
		upper := strings.ToUpper(head)
		r.qx = r.qx || head != upper || strings.HasPrefix(upper, "HOST") || upper == "IP6-CIDR"
		r.surge = r.surge || surgeOnly[upper]
		r.add(rule)
	default:
		r.readWord(line)
	}
}

// readObject reads a rule of sing-box on a line of its own. What a route does
// with a connection is as little a part of a list as the outbound of a rule.
func (r *reader) readObject(line string) {
	m, ok := decoded(line).(map[string]any)
	if !ok {
		r.list.skip(line, invalid("JSON 不完整"))
		return
	}
	if _, p := singBoxAction(m); p != nil {
		r.list.skip(line, p)
		return
	}
	singBoxSet.read(&r.list, m)
}

// maxDepth is how deep AND, OR and NOT may nest. People write a few levels,
// and as every level reads all below it again, a limit is what keeps the
// time a list takes in proportion to its length.
const maxDepth = 32

// Foreign has the types only Surge, Loon, Shadowrocket or Quantumult X knows,
// after translating aliases, with why Mihomo cannot do the same.
var Foreign = map[string]string{
	"PROTOCOL":         "仅支持匹配 TCP 和 UDP，不支持其他协议",
	"USER-AGENT":       "不支持按 User-Agent 匹配",
	"URL-REGEX":        "不支持按网址匹配",
	"SUBNET":           "不支持按所在网络匹配",
	"SCRIPT":           "不支持脚本匹配",
	"DEVICE-NAME":      "不支持按设备名称匹配",
	"HOSTNAME-TYPE":    "不支持按主机名类型匹配",
	"CELLULAR-RADIO":   "不支持按蜂窝网络制式匹配",
	"CELLULAR-CARRIER": "不支持按运营商匹配",
}

// canonical is the type a line begins with by its usual name.
func canonical(typ string) string {
	typ = strings.ToUpper(strings.TrimSpace(typ))
	if to, ok := aliases[typ]; ok {
		return to
	}
	return typ
}

// isType reports whether there is such a type of rules in any app.
func isType(typ string) bool {
	return clashTypes[typ] || Foreign[typ] != ""
}

// readRule reads a rule of Mihomo, Clash, Stash, Surge, Loon, Shadowrocket
// or Quantumult X: "TYPE,value", maybe followed by a policy and options.
// Only no-resolve and src mean anything without the policy. depth counts the
// combinations around the rule.
func readRule(line string, depth int) (Rule, *problem) {
	head, rest, _ := strings.Cut(line, ",")
	head = strings.TrimSpace(head)
	typ := canonical(head)
	switch {
	case isType(typ):
	case strings.ContainsAny(head, ".:"):
		return Rule{}, invalid("%s 前面缺少规则类型，例如 DOMAIN-SUFFIX", head)
	default:
		return Rule{}, invalid("未知规则类型 %s", head)
	}
	rest = strings.TrimSpace(rest)
	r := Rule{Type: typ, Line: line}
	switch {
	case typ == And || typ == Or || typ == Not:
		return readLogic(r, rest, depth)
	case restOfLine[typ]:
		r.Value = rest
		return r, r.check()
	}
	fields := strings.Split(rest, ",")
	r.Value = strings.TrimSpace(fields[0])
	for _, f := range fields[1:] {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case "no-resolve":
			r.NoResolve = true
		case "src":
			if to, ok := sourceTypes[r.Type]; ok {
				r.Type = to
			}
		}
	}
	if typ == "PROTOCOL" {
		if v := strings.ToLower(r.Value); v == "tcp" || v == "udp" {
			r.Type, r.Value = Network, v
		}
	}
	return r, r.check()
}

// readLogic reads the conditions of AND, OR and NOT: "((A),(B))", maybe
// followed by a policy.
func readLogic(r Rule, rest string, depth int) (Rule, *problem) {
	if depth == maxDepth {
		return Rule{}, invalid("嵌套超过 %d 层", maxDepth)
	}
	conditions, _ := cutConditions(rest)
	parts, p := splitConditions(conditions)
	switch {
	case p != nil:
		return Rule{}, p
	case len(parts) == 0:
		return Rule{}, invalid("逻辑规则至少需要一个条件")
	case r.Type == Not && len(parts) != 1:
		return Rule{}, invalid("NOT 只能包含一个条件")
	}
	for _, part := range parts {
		child, p := readRule(strings.TrimSpace(part), depth+1)
		if p != nil && depth == 0 {
			p = &problem{p.kind, "逻辑规则中的条件：" + p.reason}
		}
		if p != nil {
			return Rule{}, p
		}
		r.Rules = append(r.Rules, child)
	}
	return r, nil
}

// cutConditions takes the conditions of AND, OR and NOT off the start of a
// text: "((A),(B))", or "(A),(B)". Where the brackets do not match, that is
// all of it.
func cutConditions(s string) (conditions, behind string) {
	inner, _ := strings.CutPrefix(s, "(")
	around := strings.HasPrefix(strings.TrimLeft(inner, " "), "(")
	depth, end := 0, len(s)
	for i := range len(s) {
		switch c := s[i]; {
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				end = i + 1
			}
		case depth == 0 && c != ' ' && c != ',':
			return s[:end], s[end:]
		}
		if around && depth == 0 {
			break
		}
	}
	if depth != 0 {
		return s, ""
	}
	return s[:end], s[end:]
}

// notRule says why a line is none, when it could be anything.
const notRule = "不是域名、IP 段或规则"

// readWord reads a line that is not a rule: a domain, an IP prefix, a hosts
// entry or a line of v2fly's domain lists.
func (r *reader) readWord(line string) {
	text := line
	if strings.ContainsAny(line, " \t") {
		fields := strings.Fields(line)
		if _, err := netip.ParseAddr(fields[0]); err == nil {
			r.hosts++
			r.readHosts(line, fields[1:])
			return
		}
		// v2fly attributes: "example.com @cn"
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "@") {
				r.list.skip(line, invalid(notRule))
				return
			}
		}
		text = fields[0]
	}
	if prefix, ok := Prefix(strings.Trim(text, "[]")); ok {
		r.ips++
		r.add(Rule{Type: IPCIDR, Value: prefix, Line: line})
		return
	}
	if kind, value, ok := strings.Cut(text, ":"); ok {
		if r.readV2fly(line, strings.ToLower(kind), value) {
			r.v2fly++
			return
		}
	}
	if strings.ContainsAny(text, "^$") {
		// AdBlock's other filters, such as ".example.com^" or "a.com$badfilter".
		r.adblock++
		r.list.skip(line, unsupported("仅支持转换 ||域名^ 格式的过滤规则"))
		return
	}
	if strings.Contains(text, "://") {
		r.list.skip(line, unsupported("不支持按网址匹配，请仅填写域名"))
		return
	}
	if isRange(text) {
		r.ips++
		r.list.skip(line, unsupported("不支持 IP 范围，请改为 IP 段，例如 192.0.2.0/24"))
		return
	}
	r.domains++
	r.readDomain(line, text)
}

// isRange tells the first and the last address of a range.
func isRange(s string) bool {
	first, last, _ := strings.Cut(s, "-")
	_, err := netip.ParseAddr(first)
	_, err2 := netip.ParseAddr(last)
	return err == nil && err2 == nil
}

// readDomain reads "example.com", "+.example.com", ".example.com" or a
// pattern with "*" labels.
func (r *reader) readDomain(line, s string) {
	s = strings.TrimSuffix(idn.ASCII(strings.ToLower(s)), ".")
	name, plus, dot := s, false, false
	if rest, ok := strings.CutPrefix(s, "+."); ok {
		name, plus = rest, true
	} else if rest, ok := strings.CutPrefix(s, "."); ok {
		name, dot = rest, true
	}
	if IsDomain(name) {
		switch {
		case plus || dot && r.dotSuffix || !dot && r.plainSuffix:
			r.add(Rule{Type: DomainSuffix, Value: name, Line: line})
		case dot:
			r.add(Rule{Type: DomainWildcard, Value: "*." + name, Line: line})
		default:
			r.add(Rule{Type: Domain, Value: name, Line: line})
		}
		return
	}
	if dot && r.dotSuffix {
		s = "+" + s
	}
	if IsPattern(s) {
		r.add(Rule{Type: DomainPattern, Value: s, Line: line})
		return
	}
	r.list.skip(line, invalid("不是有效的域名"))
}

// readHosts reads the names of a hosts file line, each the domain only.
func (r *reader) readHosts(line string, names []string) {
	for _, n := range names {
		if strings.HasPrefix(n, "#") {
			break
		}
		n = strings.TrimSuffix(idn.ASCII(strings.ToLower(n)), ".")
		switch {
		case hostsLocal[n]:
			r.list.skip(line, &problem{Ignored, "hosts 文件中的本地主机名"})
		case IsDomain(n):
			r.add(Rule{Type: Domain, Value: n, Line: line})
		default:
			r.list.skip(line, invalid("不是有效的域名"))
		}
	}
}

// readAdblock reads the domain rules of AdGuard and AdBlock filters.
func (r *reader) readAdblock(line string) {
	m := adblockDomain.FindStringSubmatch(line)
	switch {
	case m == nil && strings.Contains(line, "*"):
		r.list.skip(line, unsupported("带通配符的过滤规则无法转换"))
	case m == nil:
		r.list.skip(line, unsupported("仅支持转换 ||域名^ 格式的过滤规则"))
	case m[2] != "" && m[2] != "important":
		r.list.skip(line, unsupported("带 $ 修饰的过滤规则无法转换"))
	case strings.HasSuffix(m[1], "."):
		r.list.skip(line, unsupported("匹配任意顶级域名的过滤规则无法转换"))
	default:
		rule := Rule{Type: DomainSuffix, Value: m[1], Line: line}
		if prefix, ok := Prefix(strings.Trim(m[1], "[]")); ok {
			rule.Type, rule.Value = IPCIDR, prefix
		}
		if p := rule.check(); p != nil {
			r.list.skip(line, p)
			return
		}
		r.add(rule)
	}
}

// readV2fly reads a line of v2fly's domain-list-community data, reporting
// whether the prefix is one of its.
func (r *reader) readV2fly(line, kind, value string) bool {
	rule := Rule{Value: value, Line: line}
	switch kind {
	case "full":
		rule.Type = Domain
	case "domain":
		rule.Type = DomainSuffix
	case "keyword":
		rule.Type = DomainKeyword
	case "regexp":
		rule.Type = DomainRegex
	case "geosite", "geoip":
		// What a route of V2Ray names the categories by.
		rule.Type = strings.ToUpper(kind)
	case "include", "ext":
		r.list.skip(line, unsupported("不支持嵌套规则列表"))
		return true
	default:
		return false
	}
	if p := rule.check(); p != nil {
		r.list.skip(line, p)
		return true
	}
	r.add(rule)
	return true
}
