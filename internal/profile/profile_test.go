package profile

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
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
	for _, tc := range []struct{ line, condition, target, err string }{
		{line: "DOMAIN-SUFFIX,google.com,Proxy", condition: "DOMAIN-SUFFIX,google.com", target: "Proxy"},
		{line: "domain-suffix, google.com ,Proxy", condition: "DOMAIN-SUFFIX,google.com", target: "Proxy"},
		{line: "IP-CIDR,1.1.1.0/24,DIRECT,no-resolve", condition: "IP-CIDR,1.1.1.0/24", target: "DIRECT"},
		{line: "AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT", condition: "AND,((DOMAIN,a.com),(NETWORK,udp))", target: "REJECT"},
		{line: "SUB-RULE,(NETWORK,tcp),web", err: "当前不支持子规则（SUB-RULE）"},
		{line: "MATCH,Proxy", condition: "MATCH", target: "Proxy"},
		{line: "GEOSITE,cn,DIRECT", condition: "GEOSITE,cn", target: "DIRECT"},
		{line: "DST-PORT,80/443,DIRECT", condition: "DST-PORT,80/443", target: "DIRECT"},
		{line: "DOMAIN,example.com", err: "缺少规则出口"},
		{line: "OR,((DOMAIN,a.com),(DOMAIN,b.com),DIRECT", err: "括号不配对"},
		{line: "NOT,((DOMAIN,a.com),(DOMAIN,b.com)),DIRECT", err: "NOT 只能包含一个条件"},
		{line: "AND,((MATCH)),DIRECT", err: "逻辑规则不支持 MATCH"},
		{line: "FOO,bar,DIRECT", err: "未知规则类型 FOO"},
		{line: "IP-CIDR,not-an-ip,DIRECT", err: "不是有效的 IP 段"},
		{line: "IP-ASN,abc,DIRECT", err: "ASN 需要是数字"},
		{line: "  ", err: "规则是空的"},
	} {
		r := ParseRule(tc.line)
		if tc.err != "" || r.Err != "" {
			if tc.err == "" || !strings.Contains(r.Err, tc.err) {
				t.Errorf("%q: error %q, want %q", tc.line, r.Err, tc.err)
			}
			continue
		}
		if r.Condition.String() != tc.condition || r.Type != r.Condition.Type || r.Target != tc.target || r.Condition.NoResolve != strings.Contains(tc.line, "no-resolve") {
			t.Errorf("%q: got %+v", tc.line, r)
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
  - {name: DIRECT, type: direct}
  - {name: c, type: ss, server: c.example.com}
  - d
proxy-providers:
  sub:
    type: http
    url: not-a-url
  raw: {type: http, url: "https://example.com/sub"}
  home:
    type: inline
    payload:
      - {name: x, type: direct}
      - {name: x, type: direct}
  half: {type: inline, payload: [{name: x, type: trojan, server: x.example.com, port: 443}]}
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
  - {name: G7, type: select, proxies: [美 1, 港 1], default-selected: 港 1}
  - {name: G8, type: select, proxies: [美 1, 港 1], default-selected: 港 2}
rule-providers:
  unused: {type: http, url: mio://rulesets/u1}
  ads: {type: inline, behavior: domain, payload: [example.com]}
  bad: {type: file, behavior: classical, path: ./a.yaml}
  broken: {type: http, url: "mio://rulesets/"}
  more: {type: http, url: mio://rulesets/u2, interval: 60, behavior: domain}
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
  - AND,((RULE-SET,nested),(NETWORK,udp)),G1
  - {rule: "RULE-SET,off,gone", disabled: true}
  - DOMAIN-SUFFIX,例子.中国,G1
  - OR,((DOMAIN,a.com),(DOMAIN-KEYWORD,例子)),G1
  - MATCH,G1
  - DOMAIN,late.com,G1
`)
	placed := placedNodes(c, map[string][]string{"机场": {"港 1", "美 1"}, "落地": {"落地 1"}, "idle": {"闲 1"}})
	got := messages(c.Check(placed))
	want := []string{
		"error: 节点不能命名为内置出口 DIRECT",
		"error: 节点「c」：缺少端口",
		"error: 有一项：不是节点",
		"error: 配置包含 3 个内联节点，节点不能命名为内置出口 DIRECT，请修正后导入节点库",
		"error: 节点来源 sub 需要完整的 HTTP 或 HTTPS 订阅地址，无法导入节点库，请修改或删除",
		"error: 节点来源 raw 为内联定义，请先导入节点库",
		"error: 节点来源 home 中节点名称重复：x，无法导入节点库，请修改或删除",
		"error: 节点来源 half 中节点「x」：缺少密码，无法导入节点库，请修改或删除",
		"error: 节点来源 dev 为设备本地文件，Mio 无法读取，无法导入节点库，请修改或删除",
		"error: 机场 引用节点库时不支持 health-check，请在节点库管理来源",
		"error: 前置代理循环：机场 → 落地 → 机场",
		"warning: idle 的节点未被策略组引用",
		"error: 策略组循环引用：G1 → G2 → G1",
		"error: 成员 missing 不存在",
		"error: 策略组 G3 的类型 relay 无效",
		"error: sub 为代理集合，请通过 use 引用",
		"error: 策略组 G5 未配置成员，请设置 proxies、use 或启用 include-all",
		"error: 策略组 G6 的 empty-fallback 需要是节点或内置出口",
		"warning: 策略组 G8 的默认成员 港 2 不存在，将使用第一个成员",
		"warning: 规则集 unused 未被引用",
		"error: 规则集 ads 为内联定义，请先导入规则库",
		"error: 规则集 bad 为设备本地文件，Mio 无法读取，无法导入规则库，请修改或删除",
		"error: 规则集 more 引用规则库时不支持 behavior、interval，请在规则库管理规则集",
		"error: 规则集 broken 的规则集地址无效，无法导入规则库，请修改或删除",
		"error: 当前不支持子规则（sub-rules），请删除",
		"error: 规则集 nope 不存在",
		"error: 出口 nowhere 不存在",
		"error: 未知规则类型 FOO",
		"error: 当前不支持子规则（SUB-RULE）",
		"error: 规则集 nested 不存在",
		"warning: 「例子」里的中文等文字匹配不到域名：连接中的域名是 xn-- 开头的形式。请使用 DOMAIN 或 DOMAIN-SUFFIX",
		"warning: MATCH 之后的规则不会生效",
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("missing diagnostic %q", w)
		}
	}
	if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, " off ") || strings.Contains(s, " gone ") }) {
		t.Errorf("a disabled rule is checked: %q", got)
	}
	// Nodes of the sources are outbounds like any other.
	for _, name := range []string{"港 1", "美 1", "落地 1"} {
		if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, name+" 不存在") }) {
			t.Errorf("%s reported missing: %q", name, got)
		}
	}
	if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "G7") }) {
		t.Errorf("a default member that is there: %q", got)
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
	if !slices.Equal(fixable, []string{"[proxy-providers raw]", "[rule-providers ads]"}) {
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
		"warning: 成员 家 1 不存在，来源「home」尚未下载完成，暂无法确认",
		"warning: 出口 家 1 不存在，来源「home」尚未下载完成，暂无法确认",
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
		"warning: 策略组 Proxy 的 include-all-proxies 仅包含内联节点。请使用 include-all 或 use 引用节点库中的节点",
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
	if got, want := messages(c.Check(nil)), []string{"error: 机场 尚未关联节点来源，请在「节点」页选择来源"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRules(t *testing.T) {
	c := mustParse(t, `shared: &off {disabled: true}
rules:
  - DOMAIN,a.test,DIRECT
  - name: 国内
    note: 直连
    rules:
      - GEOSITE,cn,DIRECT
      - rule: GEOIP,CN,DIRECT
        note: 暂时不用
        disabled: true
  - {rule: "DOMAIN,b.test,DIRECT", <<: *off}
  - {name: 广告, disabled: true, rules: ["GEOSITE,ads,REJECT", {rule: "DOMAIN,ads.test,REJECT", disabled: false}]}
  - {name: 空的, rules: []}
  - MATCH,DIRECT
`)
	if d := c.Check(nil); len(d) != 0 {
		t.Errorf("problems: %q", messages(d))
	}
	want := []Rule{
		{Raw: "DOMAIN,a.test,DIRECT", Path: []any{"rules", 0}, Line: 3},
		{Raw: "GEOSITE,cn,DIRECT", Group: "国内", Path: []any{"rules", 1, "rules", 0}, Line: 7},
		{Raw: "GEOIP,CN,DIRECT", Group: "国内", Note: "暂时不用", Disabled: true, Path: []any{"rules", 1, "rules", 1}, Line: 8},
		{Raw: "DOMAIN,b.test,DIRECT", Disabled: true, Path: []any{"rules", 2}, Line: 11},
		{Raw: "GEOSITE,ads,REJECT", Group: "广告", Disabled: true, Path: []any{"rules", 3, "rules", 0}, Line: 12},
		{Raw: "DOMAIN,ads.test,REJECT", Group: "广告", Disabled: true, Path: []any{"rules", 3, "rules", 1}, Line: 12},
		{Raw: "MATCH,DIRECT", Path: []any{"rules", 5}, Line: 14},
	}
	if len(c.Rules) != len(want) {
		t.Fatalf("rules: %+v", c.Rules)
	}
	for i, r := range c.Rules {
		got := Rule{Raw: r.Raw, Note: r.Note, Group: r.Group, Disabled: r.Disabled, Path: r.Path, Line: r.Line, Err: r.Err}
		if !reflect.DeepEqual(got, want[i]) {
			t.Errorf("rule %d: %+v, want %+v", i, got, want[i])
		}
	}
	p, err := c.Plan(Sources{})
	if err != nil {
		t.Fatal(err)
	}
	var planned []string
	for _, r := range p.Rules {
		planned = append(planned, fmt.Sprintf("%v %s", r.Path, r.Line))
	}
	if want := []string{"[rules 0] DOMAIN,a.test,DIRECT", "[rules 1 rules 0] GEOSITE,cn,DIRECT", "[rules 5] MATCH,DIRECT"}; !slices.Equal(planned, want) {
		t.Errorf("planned: %q, want %q", planned, want)
	}
	if got := texts(lookup(p.Document(), "rules")); !slices.Equal(got, []string{"DOMAIN,a.test,DIRECT", "GEOSITE,cn,DIRECT", "MATCH,DIRECT"}) {
		t.Errorf("document: %q", got)
	}
}

func TestBrokenRules(t *testing.T) {
	c := mustParse(t, `rules:
  - [DOMAIN, a.test, DIRECT]
  - {rule: "DOMAIN,b.test,DIRECT", enabled: false}
  - {note: x}
  - {rule: "DOMAIN,c.test,DIRECT", disabled: maybe}
  - {rule: [a]}
  - {name: 甲, rules: [{name: 乙, rules: []}, "DOMAIN,d.test"]}
  - {name: 丙}
  - {rules: ["DOMAIN,e.test,DIRECT"]}
  - {name: 丁, rules: {}, icon: x}
  - MATCH,DIRECT
`)
	var got []string
	for _, d := range c.Check(nil) {
		got = append(got, fmt.Sprintf("%d %v %s", d.Line, d.Path, d.Message))
	}
	want := []string{
		"8 [rules 6] 规则分组 丙 有误：缺少 rules",
		"9 [rules 7] 规则分组 有误：缺少 name",
		"10 [rules 8] 规则分组 丁 有误：不支持 icon，可用的有 name、note、disabled、rules",
		"2 [rules 0] 每条规则需要是一行文本，或带 rule 的一组键值",
		"3 [rules 1] 不支持 enabled，可用的有 rule、note、disabled",
		"4 [rules 2] 缺少 rule",
		"5 [rules 3] disabled 需要是 true 或 false",
		"6 [rules 4] rule 需要是文本",
		"7 [rules 5 rules 0] 规则分组不能再包含分组",
		"7 [rules 5 rules 1] 缺少规则出口，请指定策略组、节点或内置出口",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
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
  - {name: Own, type: select, proxies: [EX-1, HK-1]}
  - {name: Listed, type: select, proxies: [RE-1], empty-fallback: EX-1}
  - {name: Entry, type: select, proxies: [Own, Listed]}
rules:
  - MATCH,Proxy
`)
	placed := c.Place(map[string][]node.Summary{
		"机场": {{Name: "HK-1", Type: "ss"}},
		"落地": {{Name: "EX-1", Type: "ss"}},
		// Through a node of 落地, so through Dialer as well.
		"中转": {{Name: "RE-1", Type: "ss", Dialer: "EX-1"}},
	})
	got := c.Members(placed)
	// include-all takes providers sorted by name: 中转, 机场, 落地.
	for group, want := range map[string]GroupMembers{
		"UrlTest": {Members: []string{"HK-1"}, Through: []string{"RE-1", "EX-1"}},
		"Dialer":  {Members: []string{"UrlTest", "DIRECT", "HK-1"}, Through: []string{"RE-1", "EX-1"}},
		"Proxy":   {Members: []string{"UrlTest", "Dialer", "RE-1", "HK-1", "EX-1"}},
		"Exit":    {Members: []string{"EX-1"}},
		"Own":     {Members: []string{"EX-1", "HK-1"}},
		"Listed":  {Members: []string{"RE-1"}},
	} {
		if g := got[group]; !slices.Equal(g.Members, want.Members) || !slices.Equal(g.Through, want.Through) {
			t.Errorf("%s = %+v, want %+v", group, g, want)
		}
	}
	if list := messages(c.Check(placed)); len(list) > 0 {
		t.Errorf("reported: %q", list)
	}

	// A group must not list such a node either: Mihomo crashes the first
	// time it is used.
	c = mustParse(t, memberLoops)
	placed = c.Place(map[string][]node.Summary{"机场": {{Name: "HK-1", Type: "ss"}}, "落地": {{Name: "EX-1", Type: "ss"}}})
	if list := messages(c.Check(placed)); !slices.Equal(list, []string{
		"error: 节点 EX-1 通过策略组 Dialer 连接，Dialer 又包含 Inner，因此不能作为 Inner 的成员",
		"error: 节点 EX-1 通过策略组 Dialer 连接，不能作为它的成员",
		"error: 节点 EX-1 通过策略组 Dialer 连接，Dialer 又包含 Empty，因此不能作为 Empty 的 empty-fallback",
	}) {
		t.Errorf("loops: %q", list)
	}
	got = c.Members(placed)
	for group, want := range map[string][]string{"Inner": {"HK-1"}, "Dialer": {"Inner", "Empty"}, "Empty": {"COMPATIBLE"}} {
		if !slices.Equal(got[group].Members, want) {
			t.Errorf("%s = %+v, want %v", group, got[group], want)
		}
	}
}

const memberLoops = `
proxy-providers:
  机场: {type: http, url: mio://sources/airport}
  落地: {type: http, url: mio://sources/exit, dialer-proxy: Dialer}
proxy-groups:
  - {name: Inner, type: select, proxies: [EX-1, HK-1]}
  - {name: Dialer, type: select, proxies: [Inner, EX-1, Empty]}
  - {name: Empty, type: select, use: [机场], filter: nothing, empty-fallback: EX-1}
  - {name: Out, type: select, use: [落地]}
rules:
  - MATCH,Out
`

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
	src := Sources{RuleSet: func(p RuleProvider) (*RuleSet, error) { return InlineRuleSet(p.Behavior, p.Payload) }}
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
		res := c.Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: network}, src)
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

func TestResolveGeo(t *testing.T) {
	c := mustParse(t, "rules:\n  - GEOSITE,CN,DIRECT\n  - GEOIP,cn,REJECT\n  - GEOIP,!private,PASS\n  - GEOSITE,other,PASS\n  - MATCH,DIRECT\n")
	resolve := func(target string, src Sources) string {
		host, ip, port, err := ParseTarget(target)
		if err != nil {
			t.Fatal(err)
		}
		res := c.Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: "tcp"}, src)
		out := fmt.Sprintf("%d %s", res.Match.Index, res.Match.Detail)
		for _, u := range res.Unknown {
			out += fmt.Sprintf(", %d %s", u.Index, u.Reason)
		}
		return out
	}
	loaded := Sources{
		GeoSite: func() (*GeoSite, error) { return LoadGeoSite(testSite) },
		GeoIP:   func() (*GeoIP, error) { return LoadGeoIP(testIP) },
	}
	missing := errors.New("正在下载")
	pending := Sources{
		GeoSite: func() (*GeoSite, error) { return nil, missing },
		GeoIP:   func() (*GeoIP, error) { return nil, missing },
	}
	for _, tc := range []struct {
		target string
		src    Sources
		want   string
	}{
		{"www.example.cn", loaded, "0 geosite:cn"},
		{"google.com", loaded, "4 , 1 需要先解析域名的 IP, 2 需要先解析域名的 IP, 3 未找到 GEOSITE 分类 other"},
		{"1.0.1.9", loaded, "1 geoip:cn"},
		{"1.0.2.9", loaded, "2 geoip:!private"},
		{"10.1.2.3", loaded, "4 "},
		{"www.example.cn", pending, "4 , 0 正在下载, 1 需要先解析域名的 IP, 2 需要先解析域名的 IP, 3 正在下载"},
		{"1.0.1.9", pending, "4 , 1 正在下载, 2 正在下载"},
	} {
		if got := resolve(tc.target, tc.src); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.target, got, tc.want)
		}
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
	if set.Format != "Surge" || !slices.Equal(set.Entries, want) {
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
	if rules := set.Rules(); len(rules) != len(set.Entries) || rules[5].Type != rule.ProcessName || rules[9].Rules[1].Value != "443" {
		t.Errorf("rules: %+v", rules)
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
	for host, want := range map[string]string{"google.com": "+.google.com", "sub.example.org": "", "a.cdn.x.example.net": "+.cdn.*.example.net"} {
		if got := entryFor(set, host); got != want {
			t.Errorf("%s meets %q, want %q", host, got, want)
		}
	}

	// Clash's ".example.com" keeps meaning the subdomains only.
	set, _ = ParseRuleSet("domain", []byte("payload:\n  - '.sub.test'\n  - '+.both.test'\n"))
	if !slices.Equal(set.Entries, []string{".sub.test", "+.both.test"}) || set.Format != "Mihomo" {
		t.Errorf("clash yaml: %v %s", set.Entries, set.Format)
	}
	if got := entryFor(set, "sub.test"); got != "" {
		t.Errorf("sub.test meets %s", got)
	}

	// Mihomo rejects a bare address in an IP set: it becomes a prefix.
	set, _ = ParseRuleSet("ipcidr", []byte("1.1.1.1\n10.0.0.0/8\n2001:db8::1\nexample.com\n"))
	if !slices.Equal(set.Entries, []string{"1.1.1.1/32", "10.0.0.0/8", "2001:db8::1/128"}) || len(set.Skipped) != 1 || set.Skipped[0].Kind != Misfit {
		t.Errorf("ipcidr: %v %+v", set.Entries, set.Skipped)
	}
	if got := entryFor(set, "[2001:db8::1]"); got != "2001:db8::1/128" {
		t.Errorf("single address: %q", got)
	}

	// Patterns only domain sets understand become regular expressions.
	set, _ = InlineRuleSet("classical", []string{"*.wild.test", "+.*.both.test", ".sub.test"})
	if !slices.Equal(set.Entries, []string{`DOMAIN-REGEX,^[^.]+\.wild\.test$`, `DOMAIN-REGEX,^(?:.+\.)?[^.]+\.both\.test$`, "DOMAIN-WILDCARD,*.sub.test"}) {
		t.Errorf("patterns: %v", set.Entries)
	}

	if _, err := ParseRuleSet("domain", []byte("<html><body>login</body></html>")); err == nil || !strings.Contains(err.Error(), "网页") {
		t.Errorf("html body: %v", err)
	}
	if _, err := ParseRuleSet("rules", []byte("a.com")); err == nil {
		t.Error("unknown behavior accepted")
	}
}

func TestParseRuleSetMRS(t *testing.T) {
	// Made by mihomo convert-ruleset, see package rule.
	read := func(name string) []byte {
		body, err := os.ReadFile("../rule/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	domains, cidrs := read("domain.mrs"), read("ipcidr.mrs")
	set, err := ParseRuleSet("domain", domains)
	if err != nil {
		t.Fatal(err)
	}
	if set.Format != "MRS" || set.Count() != 5 || len(set.Skipped) != 0 {
		t.Errorf("mrs domains: %v %+v", set.Entries, set.Skipped)
	}
	for host, want := range map[string]string{"google.com": "+.google.com", "www.google.com": "+.google.com", "example.org": "example.org",
		"a.wild.test": "*.wild.test", "a.sub.test": ".sub.test", "www.例子.中国": "+.xn--fsqu00a.xn--fiqs8s", "www.example.org": "", "sub.test": ""} {
		if got := entryFor(set, host); got != want {
			t.Errorf("%s meets %q, want %q", host, got, want)
		}
	}
	// A domain MRS for an IP set: nothing fits, and the set says so.
	set, err = ParseRuleSet("ipcidr", domains)
	if err != nil || set.Count() != 0 || set.Fit() != "domain" || set.Keeps["domain"] != 5 {
		t.Errorf("behavior mismatch: %v %v %v", err, set.Entries, set.Keeps)
	}

	set, err = ParseRuleSet("ipcidr", cidrs)
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]string{"10.9.8.7": "10.0.0.0/8", "[2001:db8::5]": "2001:db8::/32", "1.1.1.2": ""} {
		if got := entryFor(set, ip); got != want {
			t.Errorf("%s meets %q, want %q", ip, got, want)
		}
	}
	set, _ = ParseRuleSet("classical", cidrs)
	if !slices.Equal(set.Entries, []string{"IP-CIDR,1.1.1.1/32", "IP-CIDR,10.0.0.0/8", "IP-CIDR6,2001:db8::/32"}) {
		t.Errorf("mrs as classical: %v", set.Entries)
	}
	if _, err := ParseRuleSet("domain", append([]byte{0x28, 0xb5, 0x2f, 0xfd}, "garbage"...)); err == nil {
		t.Error("corrupt mrs accepted")
	}
}

// entryFor names the entry of a rule set that a target meets.
func entryFor(set *RuleSet, target string) string {
	host, ip, port, _ := ParseTarget(target)
	c := &Config{Rules: []Rule{ParseRule("RULE-SET,x,DIRECT")}, RuleProviders: []RuleProvider{{Name: "x"}}}
	res := c.Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: "tcp"},
		Sources{RuleSet: func(RuleProvider) (*RuleSet, error) { return set, nil }})
	if res.Match == nil {
		return ""
	}
	return res.Match.Detail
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
	RuleSet: func(p RuleProvider) (*RuleSet, error) {
		if p.Name == "ads" {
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

func TestPlanDocument(t *testing.T) {
	c := mustParse(t, compileSource)
	if got := c.GeoURL("geosite"); got != "https://geo.test/geosite.dat" {
		t.Errorf("configured geosite = %s", got)
	}
	if got := c.GeoURL("mmdb"); got != DefaultGeoURL("mmdb") || got == "" {
		t.Errorf("default mmdb = %s", got)
	}
	out, err := document(c, testSources)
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

func TestPlanErrors(t *testing.T) {
	missing := testSources
	missing.RuleSet = func(RuleProvider) (*RuleSet, error) { return nil, errors.New("尚未成功下载") }
	if _, err := mustParse(t, compileSource).Plan(missing); err == nil || err.Error() != "规则集「ads」尚未成功下载" {
		t.Errorf("missing rule list: %v", err)
	}
	empty := testSources
	empty.ProxyNodes = func(ProxyProvider) ([]node.Node, error) { return nil, nil }
	if _, err := mustParse(t, compileSource).Plan(empty); err == nil || err.Error() != "「airport」中无可用节点" {
		t.Errorf("empty subscription: %v", err)
	}
	// A node the source no longer has leaves the groups that name it; a
	// rule cannot do without it.
	gone := "proxy-providers:\n  airport: {type: http, url: mio://sources/airport}\nproxy-groups:\n" +
		"  - {name: P, type: select, proxies: [HK 9, HK 1]}\n  - {name: Q, type: select, proxies: [HK 9], empty-fallback: HK 8}\n"
	if out, err := document(mustParse(t, gone), testSources); err != nil ||
		!strings.Contains(string(out), "  - {name: P, type: select, proxies: [HK 1]}\n  - {name: Q, type: select, proxies: [COMPATIBLE]}\n") {
		t.Errorf("node gone from a group: %v\n%s", err, out)
	}
	if _, err := mustParse(t, gone+"rules:\n  - MATCH,HK 9\n").Plan(testSources); err == nil || err.Error() != "规则「MATCH,HK 9」的出口「HK 9」不存在" {
		t.Errorf("node gone from a rule: %v", err)
	}
	// A config without geox-url gets one.
	out, err := document(mustParse(t, "mode: rule\nrules:\n  - GEOIP,CN,DIRECT\n"), testSources)
	if err != nil || !strings.Contains(string(out), "geox-url:\n  geoip: https://mio.test/sub/TOKEN/geo/geoip\n") {
		t.Errorf("geox-url not added: %v\n%s", err, out)
	}
}
