package mihomo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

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
		{line: "SUB-RULE,(NETWORK,tcp),web", kind: "SUB-RULE", payload: "(NETWORK,tcp)", target: "web"},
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

func TestCheck(t *testing.T) {
	c := mustParse(t, `
proxies:
  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x, dialer-proxy: b}
  - {name: b, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x, dialer-proxy: a}
  - {name: DIRECT, type: ss}
  - {name: c, type: ss, dialer-proxy: ghost}
proxy-providers:
  sub:
    type: http
    url: not-a-url
  Clash: {type: inline, payload: []}
  home:
    type: inline
    payload:
      - {name: x, type: ss, dialer-proxy: ghost2}
      - {name: x, type: ss}
      - {type: ss}
      - {name: y}
proxy-groups:
  - {name: G1, type: select, proxies: [G2]}
  - {name: G2, type: select, proxies: [G1, missing]}
  - {name: G3, type: relay, proxies: [a]}
  - {name: G4, type: select, proxies: [sub]}
  - {name: G5, type: select}
  - {name: G6, type: select, proxies: [a], empty-fallback: G1, filter: "(unclosed"}
  - {name: Clash, type: select, proxies: [a]}
rule-providers:
  unused: {type: inline, behavior: domain, payload: [example.com]}
  bad: {type: http, behavior: classical, format: mrs, url: "https://x.test/a.mrs"}
rules:
  - DOMAIN-SUFFIX,google.com,G1
  - RULE-SET,bad,G1
  - RULE-SET,nope,G1
  - DOMAIN,example.com,nowhere
  - FOO,bar,G1
  - SUB-RULE,(NETWORK,tcp),absent
  - MATCH,G1
  - DOMAIN,late.com,G1
`)
	got := messages(c.Check())
	want := []string{
		"error: 节点不能命名为内置出口 DIRECT",
		"error: 节点 c 的前置代理 ghost 不存在",
		"error: 前置代理循环：a → b → a",
		"error: 代理集合 sub 需要完整的 http(s) 订阅地址",
		"warning: 代理集合 sub 没有被任何策略组使用",
		"error: 策略组循环引用：G1 → G2 → G1",
		"error: 成员 missing 不存在",
		"error: 策略组 G3 的类型 relay 无效",
		"error: sub 是代理集合，请放到 use 而不是 proxies",
		"error: 策略组 G5 没有成员：添加 proxies、use 或打开 include-all",
		"error: 策略组 G6 的 empty-fallback 需要是节点或内置出口",
		"error: 策略组 Clash 与代理集合重名",
		"warning: 代理集合 Clash 还没有节点",
		"error: 节点 x 的前置代理 ghost2 不存在",
		"warning: 代理集合 home 里有多个节点叫 x，只有第一个生效",
		"error: 代理集合 home 的第 3 个节点缺少 name",
		"error: 节点 y 缺少 type",
		"error: 规则集合 bad：mrs 格式只支持 domain 和 ipcidr",
		"warning: 规则集合 unused 没有被任何规则使用",
		"error: 规则集合 nope 不存在",
		"error: 出口 nowhere 不存在",
		"error: 不认识的规则类型 FOO",
		"error: 子规则 absent 不存在",
		"warning: MATCH 之后的规则不会生效",
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("missing diagnostic %q", w)
		}
	}
	if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "error: 策略组 G6 的 filter：") }) {
		t.Error("invalid filter regex not reported")
	}
	if n := strings.Count(strings.Join(got, "\n"), "前置代理循环"); n != 1 {
		t.Errorf("dialer cycle reported %d times", n)
	}

	clean := mustParse(t, `
proxies:
  - {name: hk, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-providers:
  sub: {type: http, url: "https://example.com/sub"}
  home:
    type: inline
    payload:
      - {name: h1, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x, dialer-proxy: Proxy}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
rules:
  - MATCH,Proxy
`)
	if d := clean.Check(); len(d) != 0 {
		t.Errorf("clean config reported %v", messages(d))
	}
}

func TestParseKeepsGoingAfterStructuralErrors(t *testing.T) {
	c := mustParse(t, "proxies: {a: 1}\nrules:\n  - MATCH,DIRECT\n")
	if len(c.Rules) != 1 {
		t.Fatalf("rules not read after a broken section")
	}
	if got := messages(c.Check()); !slices.Contains(got, "error: proxies 需要是列表") {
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
	nodes := map[string][]Node{
		"subA": {{Name: "A-HK", Type: "ss"}, {Name: "A-US", Type: "ss"}, {Name: "A-JP", Type: "vmess"}},
		"subB": {{Name: "B-US", Type: "ss"}, {Name: "B-HK", Type: "trojan"}},
	}
	got := c.Members(nodes)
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

func resolveConfig(t *testing.T) *Config {
	return mustParse(t, `
proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  ads: {type: inline, behavior: domain, payload: ["+.ads.example", "tracker.example", ".sub-only.example", "*.wild.example"]}
  lan: {type: inline, behavior: ipcidr, payload: ["10.0.0.0/8"]}
  mixed: {type: inline, behavior: classical, payload: ["DOMAIN-KEYWORD,stream", "IP-CIDR,1.2.3.0/24"]}
sub-rules:
  web:
    - DST-PORT,443,Proxy
    - MATCH,DIRECT
rules:
  - RULE-SET,ads,REJECT
  - AND,((NETWORK,udp),(DST-PORT,443)),REJECT
  - DOMAIN-SUFFIX,google.com,Proxy
  - RULE-SET,lan,DIRECT
  - RULE-SET,mixed,Proxy
  - GEOIP,private,DIRECT,no-resolve
  - SUB-RULE,(DOMAIN-SUFFIX,web.example),web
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
		{target: "web.example", index: 6, to: "Proxy", detail: "子规则 web：DST-PORT,443,Proxy", unknown: []int{3, 4}},
		{target: "http://web.example", index: 6, to: "DIRECT", detail: "子规则 web：MATCH,DIRECT", unknown: []int{3, 4}},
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
	text := "\ufeff# comment\n// another\n+.google.com # trailing\nexample.org.\nbad domain\n\n"
	set, err := ParseRuleSet("domain", "text", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(set.Entries, []string{"+.google.com", "example.org"}) || set.Skipped != 1 {
		t.Errorf("text: entries %v skipped %d", set.Entries, set.Skipped)
	}
	if e, ok := set.matchDomain("mail.google.com"); !ok || e != "+.google.com" {
		t.Errorf("suffix match: %q %v", e, ok)
	}
	if _, ok := set.matchDomain("sub.example.org"); ok {
		t.Error("plain entry matched a subdomain")
	}

	set, err = ParseRuleSet("ipcidr", "", []byte("payload:\n  - 10.0.0.0/8\n  - 2001:db8::1\n  - nonsense\n"))
	if err != nil {
		t.Fatal(err)
	}
	if set.Count() != 2 || set.Skipped != 1 {
		t.Errorf("yaml: %v skipped %d", set.Entries, set.Skipped)
	}
	if _, ok := set.matchIP(netip.MustParseAddr("2001:db8::1")); !ok {
		t.Error("single address entry did not match")
	}

	set, err = ParseRuleSet("classical", "yaml", []byte("payload:\n  - DOMAIN,a.com\n  - USER-AGENT,foo\n  - IP-CIDR,1.0.0.0/8,no-resolve\n"))
	if err != nil {
		t.Fatal(err)
	}
	if set.Count() != 2 || set.Skipped != 1 {
		t.Errorf("classical: %v skipped %d", set.Entries, set.Skipped)
	}

	if _, err := ParseRuleSet("domain", "yaml", []byte("<html><body>login</body></html>")); err == nil || !strings.Contains(err.Error(), "网页") {
		t.Errorf("html body: %v", err)
	}
	if _, err := ParseRuleSet("domain", "csv", nil); err == nil {
		t.Error("unknown format accepted")
	}
}

func TestParseRuleSetMRS(t *testing.T) {
	var domains bytes.Buffer
	if err := RP.ConvertToMrs([]byte("+.google.com\nexample.org\n*.wild.test\n"), P.Domain, P.TextRule, &domains); err != nil {
		t.Fatal(err)
	}
	set, err := ParseRuleSet("domain", "mrs", domains.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"google.com", "www.google.com", "example.org", "a.wild.test"} {
		if _, ok := set.matchDomain(host); !ok {
			t.Errorf("mrs domain set does not match %s (entries %v)", host, set.Entries)
		}
	}
	if _, ok := set.matchDomain("www.example.org"); ok {
		t.Error("mrs plain domain matched a subdomain")
	}
	if _, err := ParseRuleSet("ipcidr", "mrs", domains.Bytes()); err == nil {
		t.Error("behavior mismatch accepted")
	}

	var cidrs bytes.Buffer
	if err := RP.ConvertToMrs([]byte("10.0.0.0/8\n2001:db8::/32\n"), P.IPCIDR, P.TextRule, &cidrs); err != nil {
		t.Fatal(err)
	}
	set, err = ParseRuleSet("ipcidr", "mrs", cidrs.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"10.9.8.7", "2001:db8::5"} {
		if _, ok := set.matchIP(netip.MustParseAddr(ip)); !ok {
			t.Errorf("mrs ipcidr set does not match %s (entries %v)", ip, set.Entries)
		}
	}
	if _, err := ParseRuleSet("domain", "mrs", []byte("garbage")); err == nil {
		t.Error("corrupt mrs accepted")
	}
}

func TestRunProvider(t *testing.T) {
	proxies := []map[string]any{
		{"name": "HK 01", "type": "ss"},
		{"name": "HK 02", "type": "vmess"},
		{"name": "US 01", "type": "ss"},
		{"name": "剩余流量：10G", "type": "ss"},
		{"name": "HK 01", "type": "ss"},
		{"name": "JP 01", "type": "ss"},
		{"type": "ss"},
	}
	p := ProxyProvider{
		Filter: "US`HK", ExcludeFilter: "流量", ExcludeType: "VMess", DialerProxy: "relay",
		Override: map[string]any{
			"udp":               true,
			"additional-prefix": "[A] ",
			"proxy-name":        []any{map[string]any{"pattern": "(\\d+)$", "target": "#$1"}},
		},
	}
	outcomes, err := RunProvider(p, proxies)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range outcomes {
		if o.Proxy == nil {
			got = append(got, o.Name+" ✗ "+o.Dropped)
			continue
		}
		got = append(got, o.Name+" → "+o.Proxy["name"].(string))
		if o.Proxy["dialer-proxy"] != "relay" || o.Proxy["udp"] != true {
			t.Errorf("%v: override not applied", o.Proxy)
		}
	}
	want := []string{
		"US 01 → [A] US #01", "HK 01 → [A] HK #01",
		"HK 02 ✗ type", "剩余流量：10G ✗ exclude", "HK 01 ✗ duplicate", "JP 01 ✗ filter",
	}
	if !slices.Equal(got, want) {
		t.Errorf("outcomes\n%v\nwant\n%v", got, want)
	}
	if proxies[0]["name"] != "HK 01" {
		t.Error("input was modified")
	}
	if _, err := RunProvider(ProxyProvider{Filter: "("}, proxies); err == nil {
		t.Error("bad filter accepted")
	}
	all, _ := RunProvider(ProxyProvider{}, proxies)
	if len(all) != 6 || all[4].Proxy == nil || all[5].Dropped != "duplicate" {
		t.Errorf("no filters: %+v", all)
	}
}

func TestReadPasted(t *testing.T) {
	links := "ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#HK%2001\ntrojan://secret@example.com:443?sni=example.com#US\nnot a link\n"
	proxies, skipped, err := ReadPasted(links)
	if err != nil {
		t.Fatal(err)
	}
	if len(proxies) != 2 || skipped != 1 || proxies[0]["name"] != "HK 01" || proxies[1]["type"] != "trojan" {
		t.Errorf("links: %v skipped %d", proxies, skipped)
	}
	if proxies[0]["port"] != 8388 || proxies[1]["port"] != 443 {
		t.Errorf("ports should be numbers: %#v %#v", proxies[0]["port"], proxies[1]["port"])
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(links))
	if proxies, _, err := ReadPasted(encoded); err != nil || len(proxies) != 2 {
		t.Errorf("base64: %v %v", proxies, err)
	}
	if proxies, _, err := ReadPasted("proxies:\n  - {name: a, type: ss}\n  - {name: b, type: ss}\n"); err != nil || len(proxies) != 2 {
		t.Errorf("config: %v %v", proxies, err)
	}
	if proxies, _, err := ReadPasted("- {name: a, type: ss}\n"); err != nil || len(proxies) != 1 {
		t.Errorf("list: %v %v", proxies, err)
	}
	if proxies, _, err := ReadPasted("name: a\ntype: ss\nserver: 1.1.1.1\n"); err != nil || len(proxies) != 1 {
		t.Errorf("single: %v %v", proxies, err)
	}
	if _, _, err := ReadPasted("hello world"); err == nil {
		t.Error("garbage accepted")
	}
}

const compileSource = `# 我的配置
mixed-port: 7890
geox-url:
  geosite: https://geo.test/geosite.dat # 自己的镜像
proxy-providers:
  # 机场
  airport:
    type: http
    url: "https://airport.test/sub?token=secret"
    header:
      Authorization: [Bearer secret]
    interval: 3600
    filter: "HK"
proxy-groups:
  - {name: Proxy, type: select, use: [airport]}
rule-providers:
  ads:
    type: http
    behavior: domain
    format: text
    url: "https://rules.test/ads.txt"
    interval: 86400
rules:
  # 广告
  - RULE-SET,ads,REJECT
  - GEOSITE,cn,DIRECT
  - MATCH,Proxy # 兜底
`

var testSources = Sources{
	ProxyBody: func(ProxyProvider) ([]byte, error) {
		return []byte("proxies:\n  - {name: HK 1, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n"), nil
	},
	RuleBody: func(RuleProvider) ([]byte, error) { return []byte("+.ads.test\nads.example\n"), nil },
	GeoBase:  "https://mio.test/sub/TOKEN/geo",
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
	out, err := c.Compile(testSources, " 测试 · 第 1 版")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("compiled YAML does not parse: %v\n%s", err, out)
	}
	text := string(out)
	if !strings.HasPrefix(text, "#  测试 · 第 1 版\n") || !strings.Contains(text, "# 我的配置") || !strings.Contains(text, "# 兜底") {
		t.Errorf("comments lost:\n%s", text)
	}
	if strings.Contains(text, "secret") || strings.Contains(text, "rules.test") {
		t.Errorf("upstream addresses left in the compiled config:\n%s", text)
	}
	airport := section(doc, "proxy-providers", "airport")
	payload, _ := airport["payload"].([]any)
	if airport["type"] != "inline" || len(payload) != 1 || airport["interval"] != nil || airport["header"] != nil || airport["filter"] != "HK" {
		t.Errorf("proxy provider: %v", airport)
	}
	ads := section(doc, "rule-providers", "ads")
	if ads["type"] != "inline" || ads["behavior"] != "domain" || ads["format"] != nil || len(ads["payload"].([]any)) != 2 {
		t.Errorf("rule provider: %v", ads)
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
	missing.RuleBody = func(RuleProvider) ([]byte, error) { return nil, errors.New("还没有下载成功") }
	if _, err := mustParse(t, compileSource).Compile(missing, ""); err == nil || err.Error() != "规则集合「ads」还没有下载成功" {
		t.Errorf("missing rule list: %v", err)
	}
	empty := testSources
	empty.ProxyBody = func(ProxyProvider) ([]byte, error) { return []byte("proxies: []\n"), nil }
	if _, err := mustParse(t, compileSource).Compile(empty, ""); err == nil || !strings.Contains(err.Error(), "没有节点") {
		t.Errorf("empty subscription: %v", err)
	}
	file := "proxy-providers:\n  local: {type: file, path: ./local.yaml}\n"
	if _, err := mustParse(t, file).Compile(testSources, ""); err == nil {
		t.Error("a file on the device compiled")
	}
	// A config without geox-url gets one.
	out, err := mustParse(t, "mode: rule\nrules:\n  - GEOIP,CN,DIRECT\n").Compile(testSources, "")
	if err != nil || !strings.Contains(string(out), "geox-url:\n  geoip: https://mio.test/sub/TOKEN/geo/geoip\n") {
		t.Errorf("geox-url not added: %v\n%s", err, out)
	}
}
