package profile

import (
	"math"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
)

// A syntax is how the text of a setting has to be written, beyond being a
// text, and what else of the config it names. Mihomo refuses a whole file for
// one text it cannot read, or quietly does something else, so a config has to
// have it right before it is published.
type syntax struct {
	// name says what such a text is, for messages.
	name string
	// read writes a text the one way Mio does, or reports that it is
	// something else.
	read func(text string) (string, bool)
	// outbound finds the outbound a text names, "" for none, and without is
	// what is left of the text when that is gone.
	outbound func(text string) string
	without  func(text string) []string
	// rules reads the conditions in a text, which can be on categories and
	// rule sets.
	rules func(text string) []rule.Rule
	// sets writes a text with others in the place of the rule sets it names,
	// which can take several texts, or none when nothing is left. The setting
	// goes by the names in the sets, or by the addresses.
	sets      func(text string, others func(set string) []string) []string
	addresses bool
}

// The syntaxes of settings.
var (
	urlText    = &syntax{name: "以 http:// 或 https:// 开头的网址", read: func(s string) (string, bool) { return s, validURL(s) }}
	originText = &syntax{name: "网页的来源，例如 https://example.com，或表示所有来源的 *", read: readOrigin}
	pathText   = &syntax{name: "以 / 开头的路径，例如 /dns-query", read: func(s string) (string, bool) { return s, strings.HasPrefix(s, "/") }}
	folderText = &syntax{name: "配置目录里的一个子目录，例如 ui", read: func(s string) (string, bool) { return s, filepath.IsLocal(s) }}
	loginText  = &syntax{name: "“用户名:密码”", read: readLogin}
	statusText = &syntax{name: "状态码，例如 204、200/204 或 200-299", read: readStatuses}
	rateText   = &syntax{name: "速度，例如 100 Mbps", read: node.Rate}

	addressText = &syntax{name: "IP 地址", read: func(s string) (string, bool) { ip, ok := readAddress(s); return ip.String(), ok }}
	prefixText  = &syntax{name: "IP 网段，例如 10.0.0.0/8", read: rule.Prefix}
	listenText  = &syntax{name: "“IP:端口”或“:端口”", read: readListen}
	bindText    = &syntax{name: "IP 地址，或表示所有地址的 *", read: readBind}
	hijackText  = &syntax{name: "地址和端口，例如 any:53 或 tcp://any:53", read: readHijack}
	macText     = &syntax{name: "MAC 地址，例如 00:11:22:33:44:55", read: func(s string) (string, bool) { _, err := net.ParseMAC(s); return s, err == nil }}
	card6Text   = &syntax{name: "IPv6 网段，至少包含 4 个地址，例如 fdfe:dcba:9876::1/126", read: network(false, 126)}
	pool4Text   = &syntax{name: "IPv4 网段，至少包含 8 个地址，例如 198.18.0.1/16", read: network(true, 29)}
	pool6Text   = &syntax{name: "IPv6 网段，至少包含 8 个地址，例如 fdfe:dcba:9876::1/64", read: network(false, 125)}

	portsText     = &syntax{name: "端口或端口范围，例如 443 或 8000-9000", read: readPorts}
	uidRangeText  = &syntax{name: "“起始:结束”，例如 1000:2000", read: ranged(math.MaxUint32)}
	portRangeText = &syntax{name: "“起始:结束”，例如 8000:9000", read: ranged(math.MaxUint16)}
	manyPortsText = &syntax{name: "端口，例如 7890、80,443 或 8000-9000", read: readManyPorts}

	snifferText   = oneOf(strings.ToUpper, "HTTP", "TLS", "QUIC")
	hostText      = &syntax{name: "IP 地址或另一个域名", read: readHost}
	domainText    = &syntax{name: "域名，例如 www.example.com 或 +.example.com", read: readName}
	serverText    = &syntax{name: "DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query", read: readServer, outbound: serverOutbound, without: withoutOutbound}
	bootstrapText = &syntax{name: "用 IP 填写的 DNS 服务器，例如 223.5.5.5", read: readBootstrap, outbound: serverOutbound, without: withoutOutbound}

	namesText    = &syntax{name: "域名、geosite:分类 或 rule-set:规则集 ID，多个用逗号分隔", read: readNames, rules: nameRules, sets: listedSets}
	nameText     = &syntax{name: "域名、geosite:分类 或 rule-set:规则集 ID", read: readFilter, rules: nameRules, sets: listedSets}
	sniffedText  = &syntax{name: "域名、geosite:分类 或 rule-set:规则集 ID", read: readSniffed, rules: nameRules, sets: listedSets}
	fakeRuleText = &syntax{name: "按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip", read: readFakeRule, rules: lineRules, sets: lineSets}
	placesText   = &syntax{name: "IP 网段、geoip:分类 或 rule-set:规则集 ID", read: readPlaces, rules: placeRules, sets: listedSets, addresses: true}
	setText      = &syntax{name: "规则集的 ID", read: some, addresses: true,
		rules: func(s string) []rule.Rule { return []rule.Rule{{Type: "RULE-SET", Value: s}} },
		sets:  func(s string, others func(string) []string) []string { return others(s) }}
	countryText = &syntax{name: "一个 GEOIP 分类，例如 CN", read: func(s string) (string, bool) { return s, !strings.HasPrefix(s, "!") && isCategory(s) },
		rules: func(s string) []rule.Rule { return []rule.Rule{{Type: "GEOIP", Value: s}} }}
	categoryText = &syntax{name: "GEOSITE 分类，例如 gfw", read: func(s string) (string, bool) { return s, isCategory(s) },
		rules: func(s string) []rule.Rule { return []rule.Rule{{Type: "GEOSITE", Value: s}} }}

	outboundText = &syntax{name: "出口的名称", read: some, outbound: func(s string) string { return s }, without: func(string) []string { return nil }}
	tunnelText   = &syntax{name: "“网络,监听地址,目标地址,出口”，例如 tcp/udp,127.0.0.1:6553,8.8.8.8:53,DIRECT", read: readTunnel,
		outbound: func(s string) string { _, to := cutTunnel(s); return to },
		without:  func(s string) []string { rest, _ := cutTunnel(s); return []string{rest} }}
	// rulesText names a list of sub-rules.
	rulesText = &syntax{name: "子规则的名称", read: some}
)

func some(s string) (string, bool) { return s, s != "" }

// oneOf is the syntax of a text that is one of a few, in any case. fold gives
// the case it is written in.
func oneOf(fold func(string) string, words ...string) *syntax {
	name := words[0]
	if last := len(words) - 1; last > 0 {
		name = strings.Join(words[:last], "、") + " 或 " + words[last]
	}
	return &syntax{name: name, read: func(s string) (string, bool) {
		s = fold(s)
		return s, slices.Contains(words, s)
	}}
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && validPort(u.Port(), true)
}

func validPort(port string, optional bool) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return n > 0 && err == nil || optional && port == ""
}

// readAddress reads an IP address without a zone, which only means something
// on one device.
func readAddress(s string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(s)
	return ip, err == nil && ip.Zone() == ""
}

func isAddress(s string) bool {
	_, ok := readAddress(s)
	return ok
}

func readListen(s string) (string, bool) {
	host, port, err := net.SplitHostPort(s)
	if err != nil || !validPort(port, false) {
		return "", false
	}
	switch strings.ToLower(host) {
	case "", "*":
		host = ""
	case "localhost":
		host = "127.0.0.1"
	default:
		if !isAddress(host) {
			return "", false
		}
	}
	return net.JoinHostPort(host, port), true
}

// readBind writes IPv6 addresses in brackets, as a port goes after them.
func readBind(s string) (string, bool) {
	if s == "*" {
		return s, true
	}
	ip, ok := readAddress(strings.Trim(s, "[]"))
	if ok && !ip.Is4() {
		return "[" + ip.String() + "]", true
	}
	return ip.String(), ok
}

func readLogin(s string) (string, bool) {
	name, _, ok := strings.Cut(s, ":")
	return s, ok && name != ""
}

func readOrigin(s string) (string, bool) {
	u, err := url.Parse(s)
	if s == "*" || err != nil {
		return s, s == "*"
	}
	// Browsers send it without a slash.
	return strings.TrimSuffix(s, "/"), u.Scheme != "" && u.Hostname() != "" && validPort(u.Port(), true) && u.User == nil &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

func readHijack(s string) (string, bool) {
	network, address, ok := strings.Cut(s, "://")
	if !ok {
		network, address = "udp", s
	}
	to, err := netip.ParseAddrPort(strings.Replace(address, "any", "0.0.0.0", 1))
	return s, err == nil && to.Port() > 0 && (network == "udp" || network == "tcp")
}

// network is an IP prefix of at most some length.
func network(is4 bool, longest int) func(string) (string, bool) {
	return func(s string) (string, bool) {
		p, err := netip.ParsePrefix(s)
		return s, err == nil && p.Addr().Is4() == is4 && p.Bits() <= longest
	}
}

// readPorts reads a port, or a range of them.
func readPorts(s string) (string, bool) {
	from, to, ranged := strings.Cut(s, "-")
	return s, validPort(from, false) && (!ranged || validPort(to, false))
}

// readManyPorts reads what a listener has: ports and ranges.
func readManyPorts(s string) (string, bool) {
	list := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '/' })
	return s, len(list) > 0 && !slices.ContainsFunc(list, func(part string) bool {
		_, ok := readPorts(strings.TrimSpace(part))
		return !ok
	})
}

// ranged is a range of numbers up to most.
func ranged(most uint64) func(string) (string, bool) {
	return func(s string) (string, bool) {
		first, last, _ := strings.Cut(s, ":")
		from, wrong := strconv.ParseUint(first, 0, 64)
		to, wrong2 := strconv.ParseUint(last, 0, 64)
		return s, wrong == nil && wrong2 == nil && from <= to && to <= most
	}
}

// readStatuses reads ranges of numbers, which Mihomo takes 28 of. They can be
// written backwards.
func readStatuses(s string) (string, bool) {
	list := strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == ',' })
	code := func(s string) bool { _, err := strconv.ParseUint(strings.TrimSpace(s), 10, 16); return err == nil }
	wrong := func(part string) bool {
		first, last, more := strings.Cut(part, "-")
		return !code(first) || more && !code(last)
	}
	return s, strings.TrimSpace(s) == "*" || len(list) <= 28 && !slices.ContainsFunc(list, wrong)
}

// readServer reads a DNS server. Nothing at the end of what is behind the
// address would take the outbound back.
func readServer(s string) (string, bool) {
	_, ok := parseDNSServer(s)
	address, more, _ := strings.Cut(strings.TrimSpace(s), "#")
	if parts := strings.FieldsFunc(more, func(r rune) bool { return r == '&' }); len(parts) > 0 {
		address += "#" + strings.Join(parts, "&")
	}
	return address, ok
}

func readBootstrap(s string) (string, bool) {
	srv, _ := parseDNSServer(s)
	s, ok := readServer(s)
	return s, ok && srv.bootstraps()
}

// serverOutbound is the outbound a DNS server is reached through, or the node
// that is in its network.
func serverOutbound(s string) string {
	switch srv, _ := parseDNSServer(s); {
	case srv.ofNode():
		return srv.Host
	case srv.Outbound != byRules:
		return srv.Outbound
	}
	return ""
}

// withoutOutbound is a DNS server that is reached as the rules say; none for
// one that only a node reaches.
func withoutOutbound(s string) []string {
	if srv, _ := parseDNSServer(s); srv.ofNode() {
		return nil
	}
	return []string{throughRules(s)}
}

// readName reads a name as Clash's lists have them, in the letters
// connections use.
func readName(s string) (string, bool) {
	s = idn.ASCII(strings.ToLower(s))
	return s, rule.IsPattern(s)
}

// cutKind takes the kind off names such as "geosite:cn", as the type of the
// rule for them; "" for names of their own.
func cutKind(entry string) (kind, names string) {
	if at := strings.Index(entry, ":"); at >= 0 {
		if kind := strings.ToUpper(strings.TrimSpace(entry[:at])); kind == "GEOSITE" || kind == "GEOIP" || kind == "RULE-SET" {
			return kind, entry[at+1:]
		}
	}
	return "", entry
}

// readListed reads a list of names between commas, or of categories and rule
// sets behind their kind. read reads one of the names.
func readListed(s string, kinds []string, read func(string) (string, bool)) (string, bool) {
	kind, list := cutKind(s)
	if kind != "" && !slices.Contains(kinds, kind) {
		return "", false
	}
	var out []string
	for name := range strings.SplitSeq(list, ",") {
		name, ok := strings.TrimSpace(name), true
		if name == "" {
			continue
		}
		if kind == "" {
			name, ok = read(name)
		}
		if !ok {
			return "", false
		}
		out = append(out, name)
	}
	if kind != "" {
		kind = strings.ToLower(kind) + ":"
	}
	return kind + strings.Join(out, ","), len(out) > 0
}

var nameKinds = []string{"GEOSITE", "RULE-SET"}

func readNames(s string) (string, bool) { return readListed(s, nameKinds, readName) }

// alone reports whether a text has one name at most. Of categories and sets,
// there may be several.
func alone(s string) bool { kind, _ := cutKind(s); return kind != "" || !strings.Contains(s, ",") }

func readFilter(s string) (string, bool) {
	out, ok := readNames(s)
	return out, ok && alone(out)
}

// readSniffed reads names programs send, which can be some no domain could
// have. But wildcards have their places.
func readSniffed(s string) (string, bool) {
	out, ok := readListed(s, nameKinds, func(name string) (string, bool) {
		labels := strings.Split(name, ".")
		for i, l := range labels {
			if l == "*" || (l == "" || l == "+") && i == 0 && len(labels) > 1 {
				continue
			}
			if l == "" || strings.ContainsAny(l, "+*") {
				return "", false
			}
		}
		return idn.ASCII(name), true
	})
	return out, ok && alone(out)
}

// readPlaces reads addresses, or their categories and sets.
func readPlaces(s string) (string, bool) {
	out, ok := readListed(s, []string{"GEOIP", "RULE-SET"}, rule.Prefix)
	return out, ok && alone(out)
}

// isCategory tells a category of the Geo databases, or everything outside of
// one, from a list of them.
func isCategory(s string) bool { return s != "" && !strings.ContainsAny(s, ", ") }

// nameRules reads names as DNS settings write them: domains with Clash's
// wildcards, "geosite:cn" and "rule-set:name", several of one kind separated
// by commas.
func nameRules(s string) []rule.Rule {
	kind, names := cutKind(s)
	var out []rule.Rule
	for name := range strings.SplitSeq(names, ",") {
		switch name = strings.TrimSpace(name); {
		case name == "":
		case kind != "":
			out = append(out, rule.Rule{Type: kind, Value: name})
		default:
			out = append(out, domainRule(name))
		}
	}
	return out
}

// domainRule reads an entry of a Clash domain list.
func domainRule(entry string) rule.Rule {
	entry = idn.ASCII(strings.ToLower(entry))
	if rest, ok := strings.CutPrefix(entry, "+."); ok && !strings.Contains(rest, "*") {
		return rule.Rule{Type: rule.DomainSuffix, Value: rest}
	}
	if strings.Contains(entry, "*") || strings.HasPrefix(entry, ".") {
		return rule.Rule{Type: rule.DomainPattern, Value: entry}
	}
	return rule.Rule{Type: rule.Domain, Value: entry}
}

// placeRules reads the categories and sets among addresses.
func placeRules(s string) []rule.Rule {
	if kind, _ := cutKind(s); kind == "" {
		return nil
	}
	return nameRules(s)
}

// listedSets puts others in the place of the sets of "rule-set:a,b".
func listedSets(s string, others func(string) []string) []string {
	kind, names := cutKind(s)
	if kind != "RULE-SET" {
		return []string{s}
	}
	var out []string
	for name := range strings.SplitSeq(names, ",") {
		out = append(out, others(strings.TrimSpace(name))...)
	}
	if len(out) == 0 {
		return nil
	}
	return []string{"rule-set:" + strings.Join(out, ",")}
}

// nameTypes are the conditions that only look at a name.
var nameTypes = []string{rule.Domain, rule.DomainSuffix, rule.DomainKeyword, rule.DomainWildcard, rule.DomainRegex, "GEOSITE", "RULE-SET", rule.Match}

// readFakeRule reads an entry of the fake-ip filter when that is a list of
// rules.
func readFakeRule(s string) (string, bool) {
	r := parseRule(s)
	to := strings.ToLower(r.Outbound)
	if r.Err != "" || to != "fake-ip" && to != "real-ip" || !slices.Contains(nameTypes, r.Type) {
		return "", false
	}
	return rule.InASCII(r.Raw, true), true
}

func lineRules(s string) []rule.Rule {
	if r := parseRule(s); r.Err == "" {
		return []rule.Rule{r.Condition}
	}
	return nil
}

// lineSets writes a line for each set: where rules only look at names, none can
// be put together.
func lineSets(s string, others func(string) []string) []string {
	typ, name, to, _ := rule.Split(s, true)
	if typ != "RULE-SET" {
		return []string{s}
	}
	var out []string
	for _, name := range others(name) {
		out = append(out, strings.Join([]string{typ, name, to}, ","))
	}
	return out
}

func readHost(s string) (string, bool) {
	if isAddress(s) || s == "lan" {
		return s, true
	}
	s = strings.Trim(idn.ASCII(strings.ToLower(s)), ".")
	return s, strings.Contains(s, ".") && rule.IsDomain(s)
}

// readTunnel reads a tunnel on one line.
func readTunnel(s string) (string, bool) {
	parts := strings.Split(s, ",")
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
	}
	if len(parts) != 3 && len(parts) != 4 {
		return "", false
	}
	for network := range strings.SplitSeq(parts[0], "/") {
		if network != "tcp" && network != "udp" {
			return "", false
		}
	}
	for _, address := range parts[1:3] {
		if _, _, err := net.SplitHostPort(address); err != nil {
			return "", false
		}
	}
	return strings.Join(parts, ","), true
}

// cutTunnel takes the outbound off a tunnel, "" when it has none.
func cutTunnel(s string) (rest, outbound string) {
	if parts := strings.Split(s, ","); len(parts) == 4 {
		return strings.Join(parts[:3], ","), strings.TrimSpace(parts[3])
	}
	return s, ""
}
