package rule

import (
	"net/netip"
	"regexp"
	"strings"
)

// reader reads the lines of one text list.
type reader struct {
	// dotSuffix: ".example.com" also matches example.com, as in Surge's
	// DOMAIN-SET.
	dotSuffix bool
	// plainSuffix: "example.com" also matches its subdomains, as in v2fly's
	// domain lists.
	plainSuffix bool
	list        List
	// How many lines each syntax has, and the rule types only Quantumult X
	// or only Surge and Loon write, to name the format.
	rules, domains, ips, hosts, adblock, v2fly int
	qx, surge                                  bool
}

var (
	structured = regexp.MustCompile(`(?m)^(?:payload|rules)\s*:`)
	// AdBlock's domain rules: "||example.com^" is the domain and its
	// subdomains. Without "^" it also matches longer names, which DNS
	// filters rarely mean.
	adblockDomain = regexp.MustCompile(`^\|\|([^/^$*|]+)\^?\|?(?:\$(.*))?$`)

	// Surgio's remote snippets are Surge lists inside Nunjucks macros, with
	// placeholders for the policy.
	nunjucks          = regexp.MustCompile(`^\{[%#{]`)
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
	}
	// What a condition on an address becomes when it says "src", which is to
	// compare the source of the connection. The last one is Mio's own.
	sourceTypes = map[string]string{
		IPCIDR:      SrcIPCIDR,
		"GEOIP":     "SRC-GEOIP",
		"IP-ASN":    "SRC-IP-ASN",
		"IP-SUFFIX": "SRC-IP-SUFFIX",
		"RULE-SET":  "SRC-RULE-SET",
	}
	// foreignTypes are those a rule set for Mihomo cannot have: the ones only
	// Surge, Loon, Shadowrocket or Quantumult X knows, after translating
	// aliases, and sub-rules, which are a part of a config.
	foreignTypes = setOf("DOMAIN-SET", "SUB-RULE", "USER-AGENT", "URL-REGEX", "PROTOCOL", "SUBNET", "SCRIPT",
		"DEVICE-NAME", "HOSTNAME-TYPE", "CELLULAR-RADIO", "CELLULAR-CARRIER")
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

func (r *reader) read(line string) {
	switch {
	case strings.HasPrefix(line, "@@"):
		r.adblock++
		r.list.skip(line, unsupported("AdBlock 的例外规则（@@）无法转换"))
	case strings.HasPrefix(line, "|"):
		r.adblock++
		r.readAdblock(line)
	case len(line) > 2 && line[0] == '/' && line[len(line)-1] == '/':
		r.adblock++
		r.list.skip(line, unsupported("正则写法的过滤规则无法转换"))
	case strings.Contains(line, "##") || strings.Contains(line, "#@#"):
		r.adblock++
		r.list.skip(line, unsupported("网页元素过滤规则无法转换"))
	case strings.Contains(line, ","):
		r.rules++
		rule, p := readRule(line, 0)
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

// maxDepth is how deep AND, OR and NOT may nest. People write a few levels,
// and as every level reads all below it again, a limit is what keeps the
// time a list takes in proportion to its length.
const maxDepth = 32

// readRule reads a rule of Mihomo, Clash, Stash, Surge, Loon, Shadowrocket
// or Quantumult X: "TYPE,value", maybe followed by a policy and options.
// Only no-resolve and src mean anything without the policy. depth counts the
// combinations around the rule.
func readRule(line string, depth int) (Rule, *problem) {
	head, rest, _ := strings.Cut(line, ",")
	head = strings.TrimSpace(head)
	typ := strings.ToUpper(head)
	if to, ok := aliases[typ]; ok {
		typ = to
	}
	if !clashTypes[typ] && !foreignTypes[typ] {
		return Rule{}, invalid("未知规则类型 %s", head)
	}
	rest = strings.TrimSpace(rest)
	r := Rule{Type: typ, Line: line}
	switch {
	case typ == And || typ == Or || typ == Not:
		return readLogic(r, rest, depth)
	case RestOfLine[typ]:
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
	payload, ok := enclosed(rest)
	if !ok {
		return Rule{}, invalid("组合规则的括号不配对")
	}
	parts, ok := splitGroups(payload)
	switch {
	case !ok || len(parts) == 0:
		return Rule{}, invalid("组合规则格式应为 ((条件1),(条件2))")
	case r.Type == Not && len(parts) != 1:
		return Rule{}, invalid("NOT 只能包含一个条件")
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		child, p := readRule(part, depth+1)
		if p != nil && depth == 0 {
			p = &problem{p.kind, "组合规则中的条件：" + p.reason}
		}
		if p != nil {
			return Rule{}, p
		}
		r.Rules = append(r.Rules, child)
	}
	return r, nil
}

// enclosed returns the parenthesized start of s: "((A),(B))" of
// "((A),(B)),Policy".
func enclosed(s string) (string, bool) {
	if !strings.HasPrefix(s, "(") {
		return "", false
	}
	depth := 0
	for i, ch := range s {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[:i+1], true
			}
		}
	}
	return "", false
}

// splitGroups returns the top-level groups of "((A),(B))": "A" and "B".
func splitGroups(payload string) ([]string, bool) {
	if len(payload) < 2 || payload[0] != '(' || payload[len(payload)-1] != ')' {
		return nil, false
	}
	inner := payload[1 : len(payload)-1]
	var parts []string
	depth, start := 0, 0
	for i, ch := range inner {
		switch ch {
		case '(':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case ')':
			depth--
			switch {
			case depth < 0:
				return nil, false
			case depth == 0:
				parts = append(parts, inner[start:i])
			}
		}
	}
	return parts, depth == 0
}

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
				r.list.skip(line, invalid("无法识别"))
				return
			}
		}
		text = fields[0]
	}
	if prefix, ok := Prefix(text); ok {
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
		r.list.skip(line, unsupported("只能转换 ||域名^ 这种过滤规则"))
		return
	}
	r.domains++
	r.readDomain(line, text)
}

// readDomain reads "example.com", "+.example.com", ".example.com" or a
// pattern with "*" labels.
func (r *reader) readDomain(line, s string) {
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	name, plus, dot := s, false, false
	if rest, ok := strings.CutPrefix(s, "+."); ok {
		name, plus = rest, true
	} else if rest, ok := strings.CutPrefix(s, "."); ok {
		name, dot = rest, true
	}
	if IsDomain(name) {
		name = ASCII(name)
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
	if isPattern(s) {
		r.add(Rule{Type: DomainPattern, Value: ASCII(s), Line: line})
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
		n = strings.ToLower(strings.TrimSuffix(n, "."))
		switch {
		case hostsLocal[n]:
			r.list.skip(line, &problem{Ignored, "hosts 文件中的本地主机名"})
		case IsDomain(n):
			r.add(Rule{Type: Domain, Value: ASCII(n), Line: line})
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
		r.list.skip(line, unsupported("只能转换 ||域名^ 这种过滤规则"))
	case m[2] != "" && m[2] != "important":
		r.list.skip(line, unsupported("带 $ 修饰的过滤规则无法转换"))
	case strings.HasSuffix(m[1], "."):
		r.list.skip(line, unsupported("匹配任意顶级域名的过滤规则无法转换"))
	default:
		rule := Rule{Type: DomainSuffix, Value: m[1], Line: line}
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
