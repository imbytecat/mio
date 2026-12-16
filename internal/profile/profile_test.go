package profile

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	P "github.com/metacubex/mihomo/constant/provider"
	RP "github.com/metacubex/mihomo/rules/provider"
	"go.yaml.in/yaml/v3"
)

func mustParse(t *testing.T, text string) *Config {
	t.Helper()
	c, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return c
}

func messages(list []Diagnostic) []string {
	out := make([]string, len(list))
	for i, d := range list {
		out[i] = d.Level + ": " + d.Message
	}
	return out
}

func TestParseRule(t *testing.T) {
	cases := []struct {
		line, kind, payload, target string
		params                      []string
		err                         string
	}{
		{line: "DOMAIN-SUFFIX,google.com,Proxy", kind: "DOMAIN-SUFFIX", payload: "google.com", target: "Proxy"},
		{line: "domain-suffix, google.com ,Proxy", kind: "DOMAIN-SUFFIX", payload: "google.com", target: "Proxy"},
		{line: "IP-CIDR,1.1.1.0/24,DIRECT,no-resolve", kind: "IP-CIDR", payload: "1.1.1.0/24", target: "DIRECT", params: []string{"no-resolve"}},
		{line: "AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT", kind: "AND", payload: "((DOMAIN,a.com),(NETWORK,udp))", target: "REJECT"},
		{line: "SUB-RULE,(NETWORK,tcp),web", err: "Mio 不支持子规则（SUB-RULE）"},
		{line: "MATCH,Proxy", kind: "MATCH", target: "Proxy"},
		{line: "GEOSITE,cn,DIRECT", kind: "GEOSITE", payload: "cn", target: "DIRECT"},
		{line: "DST-PORT,80/443,DIRECT", kind: "DST-PORT", payload: "80/443", target: "DIRECT"},
		{line: "DOMAIN,example.com", err: "缺少出口"},
		{line: "OR,((DOMAIN,a.com),(DOMAIN,b.com),DIRECT", err: "括号不配对"},
		{line: "NOT,((DOMAIN,a.com),(DOMAIN,b.com)),DIRECT", err: "NOT 只能包含一个条件"},
		{line: "AND,((MATCH)),DIRECT", err: "逻辑规则里不能使用 MATCH"},
		{line: "FOO,bar,DIRECT", err: "不认识的规则类型 FOO"},
		{line: "IP-CIDR,not-an-ip,DIRECT", err: "IP-CIDR 的内容有误"},
		{line: "IP-ASN,abc,DIRECT", err: "ASN 需要是数字"},
		{line: "  ", err: "规则是空的"},
	}
	for _, tc := range cases {
		r := ParseRule(tc.line)
		if tc.err != "" {
			if !strings.Contains(r.Err, tc.err) {
				t.Errorf("%q: error %q, want %q", tc.line, r.Err, tc.err)
			}
			continue
		}
		if r.Err != "" {
			t.Errorf("%q: unexpected error %q", tc.line, r.Err)
			continue
		}
		if r.Type != tc.kind || r.Payload != tc.payload || r.Target != tc.target || !slices.Equal(r.Params, tc.params) && len(tc.params) > 0 {
			t.Errorf("%q: got %s|%s|%s|%v", tc.line, r.Type, r.Payload, r.Target, r.Params)
		}
	}
}

// placedNodes places nodes of sources by name, with their type.
func placedNodes(c *Config, nodes map[string][]string) map[string][]ProviderNode {
	known := map[string][]node.Summary{}
	for provider, names := range nodes {
		known[provider] = []node.Summary{}
		for _, name := range names {
			known[provider] = append(known[provider], node.Summary{Name: name, Type: "ss", Source: provider})
		}
	}
	return c.Place(known)
}

func TestCheck(t *testing.T) {
	c := mustParse(t, `
proxies:
  - {name: DIRECT, type: ss}
  - {name: c, type: ss}
proxy-providers:
  sub:
    type: http
    url: not-a-url
  raw: {type: http, url: "https://example.com/sub"}
  home:
    type: inline
    payload:
      - {name: x, type: ss}
      - {name: x, type: ss}
  dev: {type: file, path: ./a.yaml}
  机场: {type: http, url: mio://sources/s1, dialer-proxy: 落地 1, health-check: {enable: true}}
  落地: {type: http, url: mio://sources/s2, dialer-proxy: 港 1}
  idle: {type: http, url: mio://sources/s3}
proxy-groups:
  - {name: G1, type: select, proxies: [G2]}
  - {name: G2, type: select, proxies: [G1, missing]}
  - {name: G3, type: relay, proxies: [港 1]}
  - {name: G4, type: select, proxies: [sub]}
  - {name: G5, type: select}
  - {name: G6, type: select, proxies: [美 1], empty-fallback: G1, filter: "(unclosed"}
rule-providers:
  unused: {type: http, url: mio://rulesets/u1}
  ads: {type: inline, behavior: domain, payload: [example.com]}
  bad: {type: file, behavior: classical, path: ./a.yaml}
  broken: {type: http, url: "mio://rulesets/"}
dns:
  fake-ip-filter: ["rule-set:dns"]
  nameserver-policy: {"rule-set:policy,more": 1.1.1.1}
sub-rules:
  web: [MATCH,DIRECT]
rules:
  - DOMAIN-SUFFIX,google.com,G1
  - RULE-SET,ads,G1
  - RULE-SET,bad,G1
  - RULE-SET,broken,G1
  - RULE-SET,nope,G1
  - GEOSITE,cn,港 1
  - DOMAIN,example.com,nowhere
  - FOO,bar,G1
  - SUB-RULE,(NETWORK,tcp),absent
  - AND,((RULE-SET,ads),(NETWORK,udp)),G1
  - MATCH,G1
  - DOMAIN,late.com,G1
`)
	placed := placedNodes(c, map[string][]string{"机场": {"港 1", "美 1"}, "落地": {"落地 1"}, "idle": {"闲 1"}})
	got := messages(c.Check(placed))
	want := []string{
		"error: 节点不能命名为内置出口 DIRECT",
		"error: 有 2 个节点直接写在配置里，节点不能命名为内置出口 DIRECT，改好后移入节点库才能使用",
		"error: 代理集合 sub 需要完整的 http(s) 订阅地址，移不进节点库，请删除或改写",
		"error: 代理集合 raw 写在配置里，移入节点库后才能使用",
		"error: 代理集合 home 里有多个节点叫 x，移不进节点库，请删除或改写",
		"error: 代理集合 dev 是设备上的文件，Mio 读不到，移不进节点库，请删除或改写",
		"error: 机场 的 health-check 在节点库里设置，配置里只能给它选前置代理（dialer-proxy）",
		"error: 前置代理循环：机场 → 落地 → 机场",
		"warning: idle 的节点没有用在任何策略组里",
		"error: 策略组循环引用：G1 → G2 → G1",
		"error: 成员 missing 不存在",
		"error: 策略组 G3 的类型 relay 无效",
		"error: sub 是代理集合，请放到 use 而不是 proxies",
		"error: 策略组 G5 没有成员：添加 proxies、use 或打开 include-all",
		"error: 策略组 G6 的 empty-fallback 需要是节点或内置出口",
		"warning: 规则集合 unused 没有被任何规则使用",
		"error: 规则集合 ads 写在配置里，移入规则库后才能使用",
		"error: 规则集合 bad 是设备上的文件，Mio 读不到，移不进规则库，请删除或改写",
		"error: 规则集合 broken 的地址不是规则库里的集合，移不进规则库，请删除或改写",
		"error: Mio 不支持子规则（sub-rules），请删除",
		"error: DOMAIN-SUFFIX 规则要放进规则集合才能使用",
		"error: 规则集合 nope 不存在",
		"error: 出口 nowhere 不存在",
		"error: 不认识的规则类型 FOO",
		"error: Mio 不支持子规则（SUB-RULE）",
		"error: 规则只能用规则集合、GEOSITE、GEOIP 或 MATCH，这条也放不进规则集合，请改写或删除",
		"warning: MATCH 之后的规则不会生效",
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("missing diagnostic %q", w)
		}
	}
	// Nodes of the sources are outbounds like any other.
	for _, name := range []string{"港 1", "美 1", "落地 1"} {
		if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, name+" 不存在") }) {
			t.Errorf("%s reported missing: %q", name, got)
		}
	}
	if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "error: 策略组 G6 的 filter：") }) {
		t.Error("invalid filter regex not reported")
	}
	if n := strings.Count(strings.Join(got, "\n"), "前置代理循环"); n != 1 {
		t.Errorf("dialer cycle reported %d times", n)
	}
	// Moving into the libraries fixes what is written into the config.
	var fixable []string
	for _, d := range c.Check(placed) {
		if d.Fix == FixAdopt {
			fixable = append(fixable, fmt.Sprintf("%v", d.Path))
		}
	}
	if !slices.Equal(fixable, []string{"[rules 0]", "[rules 6]", "[rules 11]", "[proxy-providers raw]", "[rule-providers ads]"}) {
		t.Errorf("fixable: %v", fixable)
	}
	// Settings that match on sets use them too.
	used := c.ruleSetRefs()
	for _, name := range []string{"ads", "dns", "policy", "more"} {
		if !used[name] {
			t.Errorf("%s not counted as used", name)
		}
	}

	clean := mustParse(t, `
proxy-providers:
  sub: {type: http, url: "mio://sources/s1"}
  home: {type: http, url: "mio://sources/s2", dialer-proxy: 港 1}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
  - {name: 家, type: select, proxies: [家 1, Proxy]}
rules:
  - GEOIP,private,家 1
  - MATCH,Proxy
`)
	if d := clean.Check(placedNodes(clean, map[string][]string{"sub": {"港 1"}, "home": {"家 1"}})); len(d) != 0 {
		t.Errorf("clean config reported %v", messages(d))
	}
	// Until Mio has the nodes of a source, a name may be one of them.
	if got := messages(clean.Check(placedNodes(clean, map[string][]string{"sub": {"港 1"}}))); !slices.Equal(got, []string{
		"warning: 成员 家 1 不存在，除非它在还没下载好的「home」里",
		"warning: 出口 家 1 不存在，除非它在还没下载好的「home」里",
	}) {
		t.Errorf("pending: %q", got)
	}
	// All proxies are the ones written into the config.
	own := mustParse(t, `
proxy-providers:
  sub: {type: http, url: "mio://sources/s1"}
proxy-groups:
  - {name: Proxy, type: select, include-all-proxies: true, use: [sub]}
rules:
  - MATCH,Proxy
`)
	if got := messages(own.Check(placedNodes(own, map[string][]string{"sub": {"港 1"}}))); !slices.Equal(got, []string{
		"warning: 策略组 Proxy 的 include-all-proxies 只选直接写在配置里的节点，这里没有；节点库的节点用 include-all 或 use 选",
	}) {
		t.Errorf("include-all-proxies: %q", got)
	}
}

func TestCheckSlot(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  机场: {type: http, url: "mio://sources/"}
proxy-groups:
  - {name: 全部, type: select, use: [机场]}
rules:
  - MATCH,全部
`)
	if got, want := messages(c.Check(nil)), []string{"error: 机场 还没有选用节点库里的订阅或节点，在「节点」页给它选一个"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseKeepsGoingAfterStructuralErrors(t *testing.T) {
	c := mustParse(t, "proxies: {a: 1}\nrules:\n  - MATCH,DIRECT\n")
	if len(c.Rules) != 1 {
		t.Fatalf("rules not read after a broken section")
	}
	if got := messages(c.Check(nil)); !slices.Contains(got, "error: proxies 需要是列表") {
		t.Errorf("got %v", got)
	}
	if _, err := Parse([]byte("rules: [\n")); err == nil {
		t.Error("syntax error not reported")
	}
	if _, err := Parse([]byte("- a\n")); err == nil {
		t.Error("non-mapping root accepted")
	}
	if c := mustParse(t, ""); len(c.Groups) != 0 {
		t.Error("empty document should be an empty config")
	}
}

func TestMembers(t *testing.T) {
	c := mustParse(t, `
proxies:
  - {name: US-1, type: vmess}
  - {name: HK-1, type: ss}
  - {name: JP-1, type: trojan}
proxy-providers:
  subB: {type: http, url: "https://b.test/sub"}
  subA: {type: http, url: "https://a.test/sub"}
  subC: {type: http, url: "https://c.test/sub"}
proxy-groups:
  - {name: All, type: select, include-all: true}
  - {name: HK, type: url-test, include-all: true, filter: "(?i)hk|香港"}
  - {name: Manual, type: select, proxies: [HK, DIRECT], use: [subA], filter: "JP"}
  - {name: NoVmess, type: select, include-all-proxies: true, exclude-type: "ss|Vmess"}
  - {name: Empty, type: select, include-all-proxies: true, filter: "nothing"}
  - {name: Fallback, type: select, use: [subA], filter: "nothing", empty-fallback: DIRECT}
  - {name: Ordered, type: select, proxies: [JP-1], use: [subA, subB], filter: "US`+"`"+`HK"}
  - {name: Pending, type: select, use: [subC]}
  - {name: Excluded, type: select, use: [subA, subB], exclude-filter: "US"}
  - {name: Missing, type: select, use: [subA, nope]}
`)
	nodes := map[string][]node.Summary{
		"subA": {{Name: "A-HK", Type: "ss"}, {Name: "A-US", Type: "ss"}, {Name: "A-JP", Type: "vmess"}},
		"subB": {{Name: "B-US", Type: "ss"}, {Name: "B-HK", Type: "trojan"}},
	}
	got := c.Members(c.Place(nodes))
	check := func(group string, members []string, pending ...string) {
		t.Helper()
		g := got[group]
		if !slices.Equal(g.Members, members) {
			t.Errorf("%s members = %v, want %v", group, g.Members, members)
		}
		if !slices.Equal(g.Pending, pending) {
			t.Errorf("%s pending = %v, want %v", group, g.Pending, pending)
		}
	}
	// include-all: sorted proxies, then sorted providers.
	check("All", []string{"HK-1", "JP-1", "US-1", "A-HK", "A-US", "A-JP", "B-US", "B-HK"}, "subC")
	check("HK", []string{"HK-1", "A-HK", "B-HK"}, "subC")
	// Explicit proxies skip the filter; provider nodes do not.
	check("Manual", []string{"HK", "DIRECT", "A-JP"})
	// Groups compare exclude-type with adapter names only: "ss" excludes nothing.
	check("NoVmess", []string{"HK-1", "JP-1"})
	check("Empty", []string{"COMPATIBLE"})
	check("Fallback", []string{"DIRECT"})
	// Several providers and filters: reordered by filter, unmatched last.
	check("Ordered", []string{"A-US", "B-US", "A-HK", "B-HK", "JP-1"})
	check("Pending", []string{}, "subC")
	check("Excluded", []string{"A-HK", "A-JP", "B-HK"})
	// A provider that does not exist is an error, not a download in progress.
	check("Missing", []string{"A-HK", "A-US", "A-JP"})
}

// Nodes that connect through a group stay out of it, and out of the groups
// it can pick: picked there, they would connect through themselves.
func TestMembersThroughDialer(t *testing.T) {
	c := mustParse(t, `
proxy-providers:
  机场: {type: http, url: mio://sources/airport}
  落地: {type: http, url: mio://sources/exit, dialer-proxy: Dialer}
  中转: {type: http, url: mio://sources/relay}
proxy-groups:
  - {name: UrlTest, type: url-test, include-all: true}
  - {name: Dialer, type: select, proxies: [UrlTest, DIRECT], include-all: true}
  - {name: Proxy, type: select, proxies: [UrlTest, Dialer], include-all: true}
  - {name: Exit, type: select, proxies: [EX-1], use: [落地]}
`)
	got := c.Members(c.Place(map[string][]node.Summary{
		"机场": {{Name: "HK-1", Type: "ss"}},
		"落地": {{Name: "EX-1", Type: "ss"}},
		// Through a node of 落地, so through Dialer as well.
		"中转": {{Name: "RE-1", Type: "ss", Dialer: "EX-1"}},
	}))
	// include-all takes providers sorted by name: 中转, 机场, 落地.
	for group, want := range map[string]GroupMembers{
		"UrlTest": {Members: []string{"HK-1"}, Through: []string{"RE-1", "EX-1"}},
		"Dialer":  {Members: []string{"UrlTest", "DIRECT", "HK-1"}, Through: []string{"RE-1", "EX-1"}},
		"Proxy":   {Members: []string{"UrlTest", "Dialer", "RE-1", "HK-1", "EX-1"}},
		// What a group lists itself stays.
		"Exit": {Members: []string{"EX-1"}},
	} {
		if g := got[group]; !slices.Equal(g.Members, want.Members) || !slices.Equal(g.Through, want.Through) {
			t.Errorf("%s = %+v, want %+v", group, g, want)
		}
	}
}

func resolveConfig(t *testing.T) *Config {
	return mustParse(t, `
proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  ads: {type: inline, behavior: domain, payload: ["+.ads.example", "tracker.example", ".sub-only.example", "*.wild.example"]}
  lan: {type: inline, behavior: ipcidr, payload: ["10.0.0.0/8"]}
  mixed: {type: inline, behavior: classical, payload: ["DOMAIN-KEYWORD,stream", "IP-CIDR,1.2.3.0/24"]}
rules:
  - RULE-SET,ads,REJECT
  - AND,((NETWORK,udp),(DST-PORT,443)),REJECT
  - DOMAIN-SUFFIX,google.com,Proxy
  - RULE-SET,lan,DIRECT
  - RULE-SET,mixed,Proxy
  - GEOIP,private,DIRECT,no-resolve
  - DST-PORT,8443,DIRECT
  - IP-CIDR,8.8.8.0/24,Proxy
  - PROCESS-NAME,curl,DIRECT
  - MATCH,Proxy
`)
}

func TestResolve(t *testing.T) {
	c := resolveConfig(t)
	sets := func(name string) (*RuleSet, string) {
		p := c.RuleProvider(name)
		if p == nil {
			return nil, "missing"
		}
		set, err := InlineRuleSet(p.Behavior, p.Payload)
		if err != nil {
			return nil, err.Error()
		}
		return set, ""
	}
	cases := []struct {
		target, network string
		index           int
		to, detail      string
		unknown         []int
	}{
		{target: "www.ads.example", index: 0, to: "REJECT", detail: "+.ads.example"},
		{target: "ads.example", index: 0, to: "REJECT", detail: "+.ads.example"},
		{target: "x.wild.example", index: 0, to: "REJECT", detail: "*.wild.example"},
		{target: "a.b.wild.example", index: 9, to: "Proxy", unknown: []int{3, 4, 7, 8}},
		{target: "sub-only.example", index: 9, to: "Proxy", unknown: []int{3, 4, 7, 8}},
		{target: "https://www.google.com/search", index: 2, to: "Proxy"},
		{target: "www.google.com", network: "udp", index: 1, to: "REJECT"},
		{target: "10.1.2.3", index: 3, to: "DIRECT", detail: "10.0.0.0/8"},
		{target: "1.2.3.4", index: 4, to: "Proxy", detail: "IP-CIDR,1.2.3.0/24"},
		{target: "192.168.1.1", index: 5, to: "DIRECT"},
		{target: "8.8.8.8", index: 7, to: "Proxy"},
		{target: "web.example:8443", index: 6, to: "DIRECT", unknown: []int{3, 4}},
		{target: "video.stream.example", index: 4, to: "Proxy", detail: "DOMAIN-KEYWORD,stream", unknown: []int{3}},
	}
	for _, tc := range cases {
		host, ip, port, err := ParseTarget(tc.target)
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		network := tc.network
		if network == "" {
			network = "tcp"
		}
		res := c.Resolve(Query{Host: host, IP: ip, Port: port, Network: network}, sets, nil)
		if res.Match == nil {
			t.Errorf("%s: no match", tc.target)
			continue
		}
		if res.Match.Index != tc.index || res.Match.Target != tc.to || tc.detail != "" && res.Match.Detail != tc.detail {
			t.Errorf("%s: matched #%d %s → %s (%s), want #%d → %s (%s)", tc.target, res.Match.Index, res.Match.Rule,
				res.Match.Target, res.Match.Detail, tc.index, tc.to, tc.detail)
		}
		var unknown []int
		for _, u := range res.Unknown {
			unknown = append(unknown, u.Index)
		}
		if !slices.Equal(unknown, tc.unknown) {
			t.Errorf("%s: undecided %v, want %v", tc.target, unknown, tc.unknown)
		}
	}
}

func TestResolveGeoSite(t *testing.T) {
	c := mustParse(t, "rules:\n  - GEOSITE,cn,DIRECT\n  - GEOSITE,geolocation-!cn,REJECT\n  - MATCH,DIRECT\n")
	geo := func(code, host string) (bool, error) {
		cn := strings.HasSuffix(host, ".cn")
		if strings.EqualFold(code, "cn") {
			return cn, nil
		}
		return !cn, nil
	}
	res := c.Resolve(Query{Host: "baidu.cn", Port: 443, Network: "tcp"}, nil, geo)
	if res.Match == nil || res.Match.Index != 0 || res.Match.Detail != "geosite:cn" {
		t.Errorf("baidu.cn: %+v", res.Match)
	}
	res = c.Resolve(Query{Host: "google.com", Port: 443, Network: "tcp"}, nil, geo)
	if res.Match == nil || res.Match.Index != 1 {
		t.Errorf("google.com: %+v", res.Match)
	}
	res = c.Resolve(Query{Host: "google.com", Port: 443, Network: "tcp"}, nil, nil)
	if res.Match == nil || res.Match.Index != 2 || len(res.Unknown) != 2 {
		t.Errorf("without geosite data: %+v %+v", res.Match, res.Unknown)
	}
}

func TestParseTarget(t *testing.T) {
	cases := []struct {
		in, host, ip string
		port         uint16
	}{
		{"example.com", "example.com", "", 443},
		{"http://Example.COM./path", "example.com", "", 80},
		{"https://example.com:8443/x", "example.com", "", 8443},
		{"例子.测试", "xn--fsqu00a.xn--0zwm56d", "", 443},
		{"1.1.1.1", "", "1.1.1.1", 443},
		{"[::ffff:1.2.3.4]:80", "", "1.2.3.4", 80},
	}
	for _, tc := range cases {
		host, ip, port, err := ParseTarget(tc.in)
		if err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		gotIP := ""
		if ip.IsValid() {
			gotIP = ip.String()
		}
		if host != tc.host || gotIP != tc.ip || port != tc.port {
			t.Errorf("%s: got %q %q %d", tc.in, host, gotIP, port)
		}
	}
	if _, _, _, err := ParseTarget("   "); err == nil {
		t.Error("empty target accepted")
	}
}

func TestParseRuleSet(t *testing.T) {
	surge := strings.Join([]string{
		"# NAME: Netflix",
		"DOMAIN,netflix.com",
		"DOMAIN-SUFFIX,nflxvideo.net",
		"DOMAIN-KEYWORD,netflixdnstest",
		"IP-CIDR,23.246.0.0/18,no-resolve",
		"IP-CIDR6,2a00:86c0::/32,no-resolve",
		"USER-AGENT,Argo*",
		"PROCESS-NAME,Netflix",
		"DEST-PORT,8443",
		"SRC-IP,192.168.1.2",
		"PROTOCOL,UDP",
		"PROTOCOL,QUIC",
		"AND,((DOMAIN-SUFFIX,a.com),(DEST-PORT,443)),REJECT",
		"OR,((DOMAIN,b.com),(URL-REGEX,^http://b)),REJECT",
		"RULE-SET,https://example.com/x.list,Proxy",
		"DOMAIN,netflix.com,Proxy",
		"FINAL,DIRECT",
	}, "\n")
	set, err := ParseRuleSet("classical", []byte(surge))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DOMAIN,netflix.com", "DOMAIN-SUFFIX,nflxvideo.net", "DOMAIN-KEYWORD,netflixdnstest",
		"IP-CIDR,23.246.0.0/18,no-resolve", "IP-CIDR6,2a00:86c0::/32,no-resolve", "PROCESS-NAME,Netflix",
		"DST-PORT,8443", "SRC-IP-CIDR,192.168.1.2/32", "NETWORK,udp", "AND,((DOMAIN-SUFFIX,a.com),(DST-PORT,443))",
	}
	if set.Format != "Surge / Loon 规则" || !slices.Equal(set.Entries, want) {
		t.Errorf("surge as classical: %s\n%s", set.Format, strings.Join(set.Entries, "\n"))
	}
	if set.Sources[0] != "" || set.Sources[6] != "DEST-PORT,8443" {
		t.Errorf("sources: %q", set.Sources)
	}
	kinds := map[string]int{}
	for _, sk := range set.Skipped {
		kinds[sk.Kind]++
	}
	// USER-AGENT, QUIC, the OR with URL-REGEX, RULE-SET and FINAL; the repeat.
	if kinds["unsupported"] != 5 || kinds["ignored"] != 1 || len(set.Skipped) != 6 {
		t.Errorf("skipped: %+v", set.Skipped)
	}
	if set.Keeps["classical"] != 11 || set.Keeps["domain"] != 3 || set.Keeps["ipcidr"] != 2 || set.Fit() != "classical" {
		t.Errorf("keeps %v fit %s", set.Keeps, set.Fit())
	}
	if set.classical[0] == nil || len(set.classical) != len(set.Entries) {
		t.Error("conditions not aligned with entries")
	}

	// The same list for a domain set keeps the domains, and says why not the rest.
	set, _ = ParseRuleSet("domain", []byte(surge))
	if !slices.Equal(set.Entries, []string{"netflix.com", "+.nflxvideo.net"}) {
		t.Errorf("surge as domain: %v", set.Entries)
	}
	misfits := 0
	for _, sk := range set.Skipped {
		if sk.Kind == Misfit {
			misfits++
		}
	}
	if misfits != 8 {
		t.Errorf("misfits: %d %+v", misfits, set.Skipped)
	}

	// Surge's DOMAIN-SET: ".example.com" includes example.com.
	set, _ = ParseRuleSet("domain", []byte("# list\n.google.com\nexample.org.\n.cdn.*.example.net\nbad domain\n"))
	if !slices.Equal(set.Entries, []string{"+.google.com", "example.org", "+.cdn.*.example.net"}) || len(set.Skipped) != 1 || set.Fit() != "domain" {
		t.Errorf("domain set: %v %+v", set.Entries, set.Skipped)
	}
	if e, ok := set.matchDomain("google.com"); !ok || e != "+.google.com" {
		t.Errorf("suffix match: %q %v", e, ok)
	}
	if _, ok := set.matchDomain("sub.example.org"); ok {
		t.Error("plain entry matched a subdomain")
	}
	if e, ok := set.matchDomain("a.cdn.x.example.net"); !ok || e != "+.cdn.*.example.net" {
		t.Errorf("pattern match: %q %v", e, ok)
	}

	// Clash's ".example.com" keeps meaning the subdomains only.
	set, _ = ParseRuleSet("domain", []byte("payload:\n  - '.sub.test'\n  - '+.both.test'\n"))
	if !slices.Equal(set.Entries, []string{".sub.test", "+.both.test"}) || set.Format != "Clash YAML" {
		t.Errorf("clash yaml: %v %s", set.Entries, set.Format)
	}
	if _, ok := set.matchDomain("sub.test"); ok {
		t.Error(".sub.test matched sub.test")
	}

	// Mihomo rejects a bare address in an IP set: it becomes a prefix.
	set, _ = ParseRuleSet("ipcidr", []byte("1.1.1.1\n10.0.0.0/8\n2001:db8::1\nexample.com\n"))
	if !slices.Equal(set.Entries, []string{"1.1.1.1/32", "10.0.0.0/8", "2001:db8::1/128"}) || len(set.Skipped) != 1 || set.Skipped[0].Kind != Misfit {
		t.Errorf("ipcidr: %v %+v", set.Entries, set.Skipped)
	}
	if _, ok := set.matchIP(netip.MustParseAddr("2001:db8::1")); !ok {
		t.Error("single address entry did not match")
	}

	// Patterns only domain sets understand become regular expressions.
	set, _ = InlineRuleSet("classical", []string{"*.wild.test", "+.*.both.test", ".sub.test"})
	if !slices.Equal(set.Entries, []string{`DOMAIN-REGEX,^[^.]+\.wild\.test$`, `DOMAIN-REGEX,^(?:.+\.)?[^.]+\.both\.test$`, "DOMAIN-WILDCARD,*.sub.test"}) {
		t.Errorf("patterns: %v", set.Entries)
	}
	for pattern, hosts := range map[string][2]string{
		"*.wild.test":   {"a.wild.test", "a.b.wild.test"},
		"+.*.both.test": {"x.a.both.test", "both.test"},
		".cdn.test":     {"a.b.cdn.test", "cdn.test"},
	} {
		re := regexp.MustCompile(patternRegex(pattern))
		if !re.MatchString(hosts[0]) || re.MatchString(hosts[1]) {
			t.Errorf("%s: %s", pattern, re)
		}
	}

	if _, err := ParseRuleSet("domain", []byte("<html><body>login</body></html>")); err == nil || !strings.Contains(err.Error(), "网页") {
		t.Errorf("html body: %v", err)
	}
	if _, err := ParseRuleSet("rules", []byte("a.com")); err == nil {
		t.Error("unknown behavior accepted")
	}
}

func TestParseRuleSetMRS(t *testing.T) {
	var domains bytes.Buffer
	if err := RP.ConvertToMrs([]byte("+.google.com\nexample.org\n*.wild.test\n.sub.test\n"), P.Domain, P.TextRule, &domains); err != nil {
		t.Fatal(err)
	}
	set, err := ParseRuleSet("domain", domains.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if set.Format != "MRS" || set.Count() != 4 || len(set.Skipped) != 0 || slices.ContainsFunc(set.Sources, func(s string) bool { return s != "" }) {
		t.Errorf("mrs domains: %v %v %+v", set.Entries, set.Sources, set.Skipped)
	}
	for _, host := range []string{"google.com", "www.google.com", "example.org", "a.wild.test", "a.sub.test"} {
		if _, ok := set.matchDomain(host); !ok {
			t.Errorf("mrs domain set does not match %s (entries %v)", host, set.Entries)
		}
	}
	for _, host := range []string{"www.example.org", "sub.test"} {
		if _, ok := set.matchDomain(host); ok {
			t.Errorf("mrs domain set matches %s", host)
		}
	}
	// A domain MRS for an IP set: nothing fits, and the set says so.
	set, err = ParseRuleSet("ipcidr", domains.Bytes())
	if err != nil || set.Count() != 0 || set.Fit() != "domain" || set.Keeps["domain"] != 4 {
		t.Errorf("behavior mismatch: %v %v %v", err, set.Entries, set.Keeps)
	}

	var cidrs bytes.Buffer
	if err := RP.ConvertToMrs([]byte("10.0.0.0/8\n2001:db8::/32\n"), P.IPCIDR, P.TextRule, &cidrs); err != nil {
		t.Fatal(err)
	}
	set, err = ParseRuleSet("ipcidr", cidrs.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"10.9.8.7", "2001:db8::5"} {
		if _, ok := set.matchIP(netip.MustParseAddr(ip)); !ok {
			t.Errorf("mrs ipcidr set does not match %s (entries %v)", ip, set.Entries)
		}
	}
	set, _ = ParseRuleSet("classical", cidrs.Bytes())
	if !slices.Equal(set.Entries, []string{"IP-CIDR,10.0.0.0/8", "IP-CIDR6,2001:db8::/32"}) {
		t.Errorf("mrs as classical: %v", set.Entries)
	}
	if _, err := ParseRuleSet("domain", append([]byte{0x28, 0xb5, 0x2f, 0xfd}, "garbage"...)); err == nil {
		t.Error("corrupt mrs accepted")
	}
}

const compileSource = `# 我的配置
mixed-port: 7890
geox-url:
  geosite: https://geo.test/geosite.dat # 自己的镜像
proxy-providers:
  # 机场
  airport: {type: http, url: mio://sources/airport}
proxy-groups:
  - {name: Proxy, type: select, use: [airport]}
rule-providers:
  ads: {type: http, url: mio://rulesets/ads}
  local: {type: http, url: mio://rulesets/local}
rules:
  # 广告
  - RULE-SET,ads,REJECT
  - RULE-SET,local,DIRECT
  - GEOSITE,cn,DIRECT
  - MATCH,Proxy # 兜底
`

var testSources = Sources{
	ProxyNodes: func(ProxyProvider) ([]node.Node, error) {
		return []node.Node{{"name": "HK 1", "type": "ss", "server": "1.1.1.1", "port": 1, "cipher": "aes-128-gcm", "password": "x"}}, nil
	},
	RuleSet: func(id string) (*RuleSet, error) {
		if id == "ads" {
			// A Surge DOMAIN-SET: ".ads.test" includes ads.test.
			return ParseRuleSet("domain", []byte(".ads.test\nads.example\n"))
		}
		return InlineRuleSet("classical", []string{"HOST-SUFFIX, example.com, Proxy", "USER-AGENT,Foo*"})
	},
	GeoBase: "https://mio.test/sub/TOKEN/geo",
}

func section(doc map[string]any, kind, name string) map[string]any {
	m, _ := doc[kind].(map[string]any)[name].(map[string]any)
	return m
}

func TestCompile(t *testing.T) {
	c := mustParse(t, compileSource)
	if got := c.GeoURL("geosite"); got != "https://geo.test/geosite.dat" {
		t.Errorf("configured geosite = %s", got)
	}
	if got := c.GeoURL("mmdb"); got != DefaultGeoURL("mmdb") || got == "" {
		t.Errorf("default mmdb = %s", got)
	}
	out, err := c.Compile(testSources, true)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("compiled YAML does not parse: %v\n%s", err, out)
	}
	text := string(out)
	if strings.Contains(text, "#") {
		t.Errorf("comments left:\n%s", text)
	}
	if strings.Contains(text, "secret") || strings.Contains(text, "mio://") {
		t.Errorf("upstream addresses left in the compiled config:\n%s", text)
	}
	// Devices get the nodes the provider keeps, and groups that list them.
	if doc["proxy-providers"] != nil {
		t.Errorf("proxy providers left: %v", doc["proxy-providers"])
	}
	if !strings.Contains(text, "proxies:\n  - {name: HK 1, type: ss, server: 1.1.1.1, port: 1, ") {
		t.Errorf("nodes not listed:\n%s", text)
	}
	if !strings.Contains(text, "  - {name: Proxy, type: select, proxies: [HK 1]}\n") {
		t.Errorf("group members not listed:\n%s", text)
	}
	ads := section(doc, "rule-providers", "ads")
	if ads["type"] != "inline" || ads["behavior"] != "domain" || !slices.Equal(strs(ads["payload"]), []string{"+.ads.test", "ads.example"}) {
		t.Errorf("rule provider: %v", ads)
	}
	// Lists written by hand are converted too: devices only get what
	// Mihomo reads.
	if local := section(doc, "rule-providers", "local"); local["behavior"] != "classical" || !slices.Equal(strs(local["payload"]), []string{"DOMAIN-SUFFIX,example.com"}) {
		t.Errorf("inline rule provider: %v", local)
	}
	// Geo databases stay native and come from Mio.
	if !strings.Contains(text, "- GEOSITE,cn,DIRECT") {
		t.Errorf("GEOSITE rule changed:\n%s", text)
	}
	geo, _ := doc["geox-url"].(map[string]any)
	for _, name := range GeoNames {
		if geo[name] != "https://mio.test/sub/TOKEN/geo/"+name {
			t.Errorf("geox-url %s = %v", name, geo[name])
		}
	}
}

func TestCompileErrors(t *testing.T) {
	missing := testSources
	missing.RuleSet = func(string) (*RuleSet, error) { return nil, errors.New("还没有下载成功") }
	if _, err := mustParse(t, compileSource).Compile(missing, false); err == nil || err.Error() != "规则集合「ads」还没有下载成功" {
		t.Errorf("missing rule list: %v", err)
	}
	written := "rule-providers:\n  ads: {type: inline, behavior: domain, payload: [a.test]}\nrules:\n  - RULE-SET,ads,DIRECT\n"
	if _, err := mustParse(t, written).Compile(testSources, false); err == nil || err.Error() != "规则集合「ads」写在配置里，需要先移入规则库" {
		t.Errorf("rule set written into the config: %v", err)
	}
	empty := testSources
	empty.ProxyNodes = func(ProxyProvider) ([]node.Node, error) { return nil, nil }
	if _, err := mustParse(t, compileSource).Compile(empty, false); err == nil || err.Error() != "「airport」里没有节点" {
		t.Errorf("empty subscription: %v", err)
	}
	for text, want := range map[string]string{
		"proxy-providers:\n  local: {type: file, path: ./local.yaml}\n":        "代理集合「local」写在配置里，需要先移入节点库",
		"proxy-providers:\n  sub: {type: http, url: \"https://a.test/sub\"}\n": "代理集合「sub」写在配置里，需要先移入节点库",
		"proxy-providers:\n  sub: {type: http, url: \"mio://sources/\"}\n":     "「sub」还没有选用节点库里的订阅或节点",
	} {
		if _, err := mustParse(t, text).Compile(testSources, false); err == nil || err.Error() != want {
			t.Errorf("%s: %v", text, err)
		}
	}
	// A node the source no longer has leaves the groups that name it; a
	// rule cannot do without it.
	gone := "proxy-providers:\n  airport: {type: http, url: mio://sources/airport}\nproxy-groups:\n" +
		"  - {name: P, type: select, proxies: [HK 9, HK 1]}\n  - {name: Q, type: select, proxies: [HK 9], empty-fallback: HK 8}\n"
	if out, err := mustParse(t, gone).Compile(testSources, true); err != nil ||
		!strings.Contains(string(out), "  - {name: P, type: select, proxies: [HK 1]}\n  - {name: Q, type: select, proxies: [COMPATIBLE]}\n") {
		t.Errorf("node gone from a group: %v\n%s", err, out)
	}
	if _, err := mustParse(t, gone+"rules:\n  - MATCH,HK 9\n").Compile(testSources, false); err == nil || err.Error() != "规则「MATCH,HK 9」的出口「HK 9」不存在" {
		t.Errorf("node gone from a rule: %v", err)
	}
	// A config without geox-url gets one.
	out, err := mustParse(t, "mode: rule\nrules:\n  - GEOIP,CN,DIRECT\n").Compile(testSources, true)
	if err != nil || !strings.Contains(string(out), "geox-url:\n  geoip: https://mio.test/sub/TOKEN/geo/geoip\n") {
		t.Errorf("geox-url not added: %v\n%s", err, out)
	}
}
