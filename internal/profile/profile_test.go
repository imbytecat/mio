package profile

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/geotest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The Geo databases the tests use.
var (
	testSite = geotest.GeoSite(map[string][]string{
		"cn":    {"domain:example.cn @ads", "full:full.test", "keyword:keyword"},
		"empty": {},
	})
	testIP = geotest.GeoIP(map[string][]string{"cn": {"1.0.1.0/24", "2001:db8::/32"}, "private": {"10.0.0.0/8"}})
)

// nothingYet is what Mio has while everything is still on its way.
var nothingYet = Sources{
	RuleSet: func(RuleProvider) (*ruleset.Set, error) { return nil, errors.New("正在下载") },
	GeoSite: func() (*geo.Site, error) { return nil, errors.New("正在下载") },
	GeoIP:   func() (*geo.IP, error) { return nil, errors.New("正在下载") },
}

func mustParse(t testing.TB, text string) *Config {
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
		{line: "IP-CIDR,1.1.1.0/24,DIRECT,no-resolve", condition: "IP-CIDR,1.1.1.0/24,no-resolve", target: "DIRECT"},
		{line: "AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT", condition: "AND,((DOMAIN,a.com),(NETWORK,udp))", target: "REJECT"},
		{line: "MATCH,Proxy", condition: "MATCH", target: "Proxy"},
		// "- |" with the rule on the next line.
		{line: "MATCH,Proxy\n", condition: "MATCH", target: "Proxy"},
		{line: "GEOSITE,cn,DIRECT", condition: "GEOSITE,cn", target: "DIRECT"},
		{line: "DST-PORT,80/443,DIRECT", condition: "DST-PORT,80/443", target: "DIRECT"},
		{line: "DOMAIN,example.com", err: "缺少策略"},
		{line: "OR,((DOMAIN,a.com),(DOMAIN,b.com),DIRECT", err: "括号不匹配"},
		{line: "NOT,((DOMAIN,a.com),(DOMAIN,b.com)),DIRECT", err: "NOT 只能包含一个条件"},
		{line: "AND,((MATCH)),DIRECT", err: "逻辑规则不支持 MATCH"},
		{line: "FOO,bar,DIRECT", err: "未知规则类型 FOO"},
		{line: "FINAL,Proxy", err: "未知规则类型 FINAL，应为 MATCH"},
		{line: ",a.com,Proxy", err: "缺少规则类型"},
		{line: "IP-CIDR,not-an-ip,DIRECT", err: "不是有效的 IP 段"},
		{line: "IP-ASN,abc,DIRECT", err: "ASN 应为数字"},
		{line: "  ", err: "规则为空"},
	} {
		r := parseRule(tc.line)
		if tc.err != "" || r.Err != "" {
			if tc.err == "" || !strings.Contains(r.Err, tc.err) {
				t.Errorf("%q: error %q, want %q", tc.line, r.Err, tc.err)
			}
			continue
		}
		if r.Condition.String() != tc.condition || r.Type != r.Condition.Type || r.Outbound != tc.target || r.Condition.NoResolve != strings.Contains(tc.line, "no-resolve") {
			t.Errorf("%q: got %+v", tc.line, r)
		}
	}
}

// nodesOf makes nodes that are like their summaries.
func nodesOf(lists map[string][]node.Summary) map[string][]node.Node {
	out := map[string][]node.Node{}
	for provider, list := range lists {
		out[provider] = []node.Node{}
		for _, s := range list {
			n := node.Node{"name": s.Name, "type": cmp.Or(s.Type, "socks5"), "server": "1.1.1.1", "port": 1, "udp": true}
			if s.Dialer != "" {
				n["dialer-proxy"] = s.Dialer
			}
			out[provider] = append(out[provider], n)
		}
	}
	return out
}

// placedNodes places nodes of sources by name, with their type.
func placedNodes(c *Config, nodes map[string][]string) *Placed {
	known := map[string][]node.Summary{}
	for provider, names := range nodes {
		known[provider] = nil
		for _, name := range names {
			known[provider] = append(known[provider], node.Summary{Name: name, Type: "ss"})
		}
	}
	return c.Place(nodesOf(known))
}

// placed places the nodes sources have, by their IDs, as the providers want
// them.
func placed(c *Config, sources map[string][]node.Node) (*Placed, error) {
	nodes := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		id, _ := p.Library()
		outcomes, err := node.Process(sources[id], p.Processing)
		if err != nil {
			return nil, err
		}
		nodes[p.Key] = node.Given(outcomes)
	}
	return c.Place(nodes), nil
}

// written is the file of a config with the nodes sources have.
func written(c *Config, sources map[string][]node.Node, src Sources) ([]byte, error) {
	p, err := placed(c, sources)
	if err != nil {
		return nil, err
	}
	return p.Write(src)
}

// deviceOf is a device while its file is being made.
func deviceOf(t testing.TB, c *Config, sources map[string][]node.Node, src Sources) *device {
	t.Helper()
	p, err := placed(c, sources)
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.device(src)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// groupsIn are the members of the groups in a file.
func groupsIn(t testing.TB, out []byte) map[string][]string {
	t.Helper()
	var doc struct {
		Groups []struct {
			Name    string
			Proxies []string
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	groups := map[string][]string{}
	for _, g := range doc.Groups {
		groups[g.Name] = g.Proxies
	}
	return groups
}

func texts(n *yaml.Node) []string {
	var out []string
	for _, item := range tree.Items(n) {
		out = append(out, item.Value)
	}
	return out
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
  none: {type: inline, exclude-type: direct, payload: [{name: x, type: direct}]}
  dev: {type: file, path: ./a.yaml}
  机场: {type: http, url: mio://sources/s1, dialer-proxy: 落地 1, health-check: {enable: true}}
  落地: {type: http, url: mio://sources/s2, dialer-proxy: 港 1}
  idle: {type: http, url: mio://sources/s3}
  fine: {type: http, url: mio://sources/s4}
proxy-groups:
  - {name: G1, type: select, proxies: [G2]}
  - {name: G2, type: select, proxies: [G1, missing]}
  - {name: G3, type: relay, proxies: [港 1]}
  - {name: G4, type: select, proxies: [sub]}
  - {name: G5, type: select}
  - {name: G6, type: select, proxies: [美 1], empty-fallback: G6, filter: "(unclosed"}
  - {name: G7, type: select, proxies: [好 1, 好 2], default-selected: 好 2}
  - {name: G8, type: select, proxies: [好 1, 好 2], default-selected: 好 3}
  - {name: G9, type: select, proxies: [好 1], default-selected: 好 2}
  - {name: PASS-RULE, type: select, proxies: [美 1]}
rule-providers:
  unused: {type: http, url: mio://rulesets/u1}
  ads: {type: inline, payload: [example.com]}
  bad: {type: file, path: ./a.yaml}
  broken: {type: http, url: "mio://rulesets/"}
  more: {type: http, url: mio://rulesets/u2, interval: 60, behavior: domain}
dns:
  fake-ip-filter: ["rule-set:dns"]
  nameserver-policy: {"rule-set:policy,more": 1.1.1.1}
sub-rules:
  web: ["MATCH,DIRECT", "DOMAIN,a.com,DIRECT"]
  around: ["SUB-RULE,(NETWORK,udp),again", "MATCH,PASS-RULE"]
  again: ["SUB-RULE,(NETWORK,tcp),around", "DOMAIN,b.com,nothing"]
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
  - DOMAIN,https://a.com/,G1
  - IP-CIDR,10.0.0.0/8,G1,no_resolve
  - MATCH,G1
  - DOMAIN,late.com,G1
`)
	// Where the nodes of every source are known, a name is right or wrong. See
	// below for the others.
	all := placedNodes(c, map[string][]string{"机场": {"港 1", "美 1"}, "落地": {"落地 1"}, "idle": {"闲 1"}, "fine": {"好 1", "好 2"},
		"sub": nil, "raw": nil, "home": nil, "half": nil, "none": nil, "dev": nil})
	got := messages(all.Check(nothingYet))
	want := []string{
		"error: 节点名称不能与内置策略“DIRECT”相同，无法移至节点库，请修改或删除",
		"error: 节点“c”：缺少端口，无法移至节点库，请修改或删除",
		"error: 其中一项：不是节点，无法移至节点库，请修改或删除",
		"error: 节点来源“sub”的地址需要以 http:// 或 https:// 开头，无法移至节点库，请修改或删除",
		"error: 节点来源“raw”直接定义在配置中，请先移至节点库",
		"error: 节点来源“home”中节点名称“x”重复，无法移至节点库，请修改或删除",
		"error: 节点来源“half”中节点“x”：缺少密码，无法移至节点库，请修改或删除",
		"error: 节点来源“none”中 1 个节点均被筛选条件排除，例如“x”，无法移至节点库，请修改或删除",
		"error: 节点来源“dev”是设备上的文件，Mio 无法读取，无法移至节点库，请修改或删除",
		"error: 来源“机场”由节点库管理，不能在配置中设置 health-check，请在节点库中修改",
		"error: 前置代理循环：港 1 → 落地 1 → 港 1",
		"warning: 来源“idle”的节点未被策略组使用",
		"error: 策略组循环引用：G1 → G2 → G1",
		"error: 策略组“G2”的成员“missing”不存在",
		"error: 策略组“G3”的类型“relay”无效",
		"error: 策略组“G4”的成员“sub”是节点来源，请通过 use 引入",
		"error: 策略组“G5”没有成员，请添加固定成员或引入节点",
		"error: 策略组“G6”的 filter 的正则表达式“(unclosed”有误：括号未闭合",
		"warning: 策略组“G8”的默认成员“好 3”不存在，将使用首个成员",
		"warning: 策略组“G9”的默认成员“好 2”不在成员中，将使用首个成员",
		"error: 策略组“PASS-RULE”与内置策略重名",
		"warning: 规则集“unused”未被使用",
		"error: 规则集“ads”直接定义在配置中，请先移至规则库",
		"error: 规则集“bad”是设备上的文件，Mio 无法读取，无法移至规则库，请修改或删除",
		"error: 规则集“more”由规则库管理，不能在配置中设置 interval、behavior，请在规则库中修改",
		"error: 规则集“broken”的地址无效，无法移至规则库，请修改或删除",
		"error: 规则集“nope”不存在",
		"error: 策略“nowhere”不存在",
		"error: 未知规则类型 FOO",
		"error: 子规则“absent”不存在",
		"error: 子规则循环调用：around → again → around",
		"error: 策略“nothing”不存在",
		"error: 规则集“nested”不存在",
		"warning: “例子”不会匹配任何连接：包含中文等字符，而连接中的域名以 xn-- 开头的形式出现，请使用 DOMAIN 或 DOMAIN-SUFFIX",
		"warning: “https://a.com/”不会匹配任何连接：不是有效的域名",
		"warning: 规则末尾的 no_resolve 不生效，可用的参数为 no-resolve 和 src",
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
	if n := strings.Count(strings.Join(got, "\n"), "前置代理循环"); n != 1 {
		t.Errorf("dialer cycle reported %d times", n)
	}
	// Moving into the libraries fixes what is written into the config.
	var fixable []string
	for _, d := range all.Check(nothingYet) {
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

	// A default rule that passes everything on is none.
	passing := messages(mustParse(t, "rules: ['MATCH,PASS', 'DOMAIN,a.test,DIRECT']").Place(nil).Check(nothingYet))
	if want := []string{"warning: 没有 MATCH 规则，其余连接将直连"}; !slices.Equal(passing, want) {
		t.Errorf("MATCH,PASS: %q, want %q", passing, want)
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
	if d := placedNodes(clean, map[string][]string{"sub": {"港 1"}, "home": {"家 1"}}).Check(nothingYet); len(d) != 0 {
		t.Errorf("clean config reported %v", messages(d))
	}
	// Until Mio has the nodes of a source, a name may be one of them.
	if got := messages(placedNodes(clean, map[string][]string{"sub": {"港 1"}}).Check(nothingYet)); !slices.Equal(got, []string{
		"warning: 策略组“家”的成员“家 1”不存在，但来源“home”的节点尚未获取，暂时无法确认",
		"warning: 策略“家 1”不存在，但来源“home”的节点尚未获取，暂时无法确认",
	}) {
		t.Errorf("pending: %q", got)
	}
	// Adopting writes the halves of include-all as profiles do.
	halves := mustParse(t, `
proxy-providers:
  sub: {type: http, url: "mio://sources/s1"}
proxy-groups:
  - {name: Proxy, type: select, include-all-proxies: true, use: [sub]}
rules:
  - MATCH,Proxy
`)
	if d := placedNodes(halves, map[string][]string{"sub": {"港 1"}}).Check(nothingYet); len(d) != 1 || d[0].Fix != FixAdopt ||
		d[0].Message != "策略组“Proxy”的 include-all-proxies 请改用 include-all" {
		t.Errorf("include-all-proxies: %+v", d)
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
	if got, want := messages(c.Place(nil).Check(nothingYet)), []string{"error: 来源“机场”未选择订阅或节点，请在“节点”页选择"}; !slices.Equal(got, want) {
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
	if d := c.Place(nil).Check(nothingYet); len(d) != 0 {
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
	out, err := written(c, nil, nothingYet)
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(tree.Lookup(parsed(t, string(out)), "rules")); !slices.Equal(got, []string{"DOMAIN,a.test,DIRECT", "GEOSITE,cn,DIRECT", "MATCH,DIRECT"}) {
		t.Errorf("written: %q", got)
	}
}

// Without a name, that is all there is to say about a group.
func TestNamelessGroup(t *testing.T) {
	c := mustParse(t, `proxies: [{name: a, type: socks5, server: a.test, port: 1, dialer-proxy: G}]
proxy-groups:
  - {type: select, proxies: ["", a, gone]}
  - {name: G, type: select, proxies: [DIRECT]}
rules: ["MATCH,G"]
`)
	var got []string
	for _, d := range c.Place(nil).Check(nothingYet) {
		if len(d.Path) > 1 && d.Path[0] == "proxy-groups" {
			got = append(got, d.Message)
		}
	}
	if !slices.Equal(got, []string{"策略组缺少 name"}) {
		t.Errorf("%q", got)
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
	for _, d := range c.Place(nil).Check(nothingYet) {
		got = append(got, fmt.Sprintf("%d %v %s", d.Line, d.Path, d.Message))
	}
	want := []string{
		"8 [rules 6] 规则分组 丙 有误：缺少 rules",
		"9 [rules 7] 规则分组 有误：缺少 name",
		"10 [rules 8] 规则分组 丁 有误：不支持 icon，可用的有 name、note、disabled、rules",
		"2 [rules 0] 每条规则应为一行文本，或包含 rule 的键值映射",
		"3 [rules 1] 不支持 enabled，可用的有 rule、note、disabled",
		"4 [rules 2] 缺少 rule",
		"5 [rules 3] disabled 应为 true 或 false",
		"6 [rules 4] rule 应为文本",
		"7 [rules 5 rules 0] 规则分组不支持嵌套",
		"7 [rules 5 rules 1] 缺少策略，请选择策略组、节点或内置策略",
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
	if got := messages(c.Place(nil).Check(nothingYet)); !slices.Contains(got, "error: proxies 应为列表") {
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

// What reads like a number or a date in YAML is the text it is written as.
func TestProvidersKeepTexts(t *testing.T) {
	text := `proxy-providers:
  A: {type: http, url: "https://a.test", header: {X-Key: 1_000, X-Days: [2024-01-01, 0x10, null]}}
rule-providers:
  B: {type: inline, note: 2024-01-01, payload: [a.test, 1_000, 2024-01-01, null]}
`
	c := mustParse(t, text)
	if header := c.ProxyProviders[0].Header; !reflect.DeepEqual(header, map[string][]string{"X-Key": {"1_000"}, "X-Days": {"2024-01-01", "0x10", ""}}) {
		t.Errorf("header: %q", header)
	}
	set := c.RuleProviders[0]
	if payload := strings.Join(set.Payload, "|"); set.Note != "2024-01-01" || payload != "a.test|1_000|2024-01-01|" {
		t.Errorf("rule set: note %q, payload %q", set.Note, payload)
	}
	l := &library{}
	if adoptText(t, l, text); l.sets[0].Spec.Text != "a.test\n1_000\n2024-01-01" || l.sources[0].Spec.Header["X-Key"][0] != "1_000" {
		t.Errorf("in the library: %+v %+v", l.sets[0].Spec, l.sources[0].Spec)
	}
}

// The library has the last word on what people call something. Those with one
// name are told apart by their keys.
func TestNamed(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  airport: {type: http, url: mio://sources/n1}
  airport-hk: {type: http, url: mio://sources/n1, name: 香港}
  old: {type: http, url: mio://sources/gone, name: 旧的}
  slot: {type: http, url: mio://sources/}
rule-providers:
  ads: {type: http, url: mio://rulesets/s1, name: 去广告}
  cn: {type: http, url: "https://cn.test/cn.yaml", name: 中国}
  中国: {type: http, url: "https://cn.test/cn.mrs"}
`)
	var sources, sets []string
	named := c.Named(map[string]string{"mio://sources/n1": "机场"}, map[string]string{"mio://rulesets/s1": "广告"})
	for _, p := range named.ProxyProviders {
		sources = append(sources, p.Name)
	}
	for _, p := range named.RuleProviders {
		sets = append(sets, p.Name)
	}
	if want := []string{"机场（airport）", "机场（airport-hk）", "旧的", "slot"}; !slices.Equal(sources, want) {
		t.Errorf("sources are called %q, want %q", sources, want)
	}
	if want := []string{"广告", "中国（cn）", "中国"}; !slices.Equal(sets, want) {
		t.Errorf("rule sets are called %q, want %q", sets, want)
	}
	if c.ProxyProviders[2].Name != "旧的" || c.RuleProviders[0].Name != "去广告" {
		t.Errorf("the config itself is another one: %+v, %+v", c.ProxyProviders, c.RuleProviders)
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
  - {name: Types, type: select, include-all-proxies: true, exclude-type: "Shadowsocks|vmess"}
  - {name: Empty, type: select, include-all-proxies: true, filter: "nothing"}
  - {name: Fallback, type: select, use: [subA], filter: "nothing", empty-fallback: DIRECT}
  - {name: Ordered, type: select, proxies: [JP-1], use: [subB, subA], filter: "US`+"`"+`HK"}
  - {name: Listed, type: select, proxies: [US-1, A-US], use: [subA], exclude-filter: "US", exclude-type: vmess}
  - {name: Pending, type: select, use: [subC]}
  - {name: Excluded, type: select, use: [subA, subB], exclude-filter: "US"}
  - {name: Missing, type: select, use: [subA, nope]}
`)
	nodes := map[string][]node.Summary{
		"subA": {{Name: "A-HK", Type: "ss"}, {Name: "A-US", Type: "ss"}, {Name: "A-JP", Type: "vmess"}},
		"subB": {{Name: "B-US", Type: "ss"}, {Name: "B-HK", Type: "trojan"}},
	}
	got := c.Place(nodesOf(nodes)).Members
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
	// include-all: the nodes of the config, then its providers, all as listed.
	check("All", []string{"US-1", "HK-1", "JP-1", "B-US", "B-HK", "A-HK", "A-US", "A-JP"}, "subC")
	check("HK", []string{"HK-1", "B-HK", "A-HK"}, "subC")
	// The filter is for the nodes a group draws, not for the members it lists.
	check("Manual", []string{"HK", "DIRECT", "A-JP"})
	check("Listed", []string{"US-1", "A-US", "A-HK"})
	// Either name of a type will do.
	check("Types", []string{"JP-1"})
	check("Empty", nil)
	check("Fallback", []string{"DIRECT"})
	// Members come first, then what each pattern matches.
	check("Ordered", []string{"JP-1", "B-US", "A-US", "B-HK", "A-HK"})
	check("Pending", []string{}, "subC")
	check("Excluded", []string{"A-HK", "A-JP", "B-HK"})
	// A provider that does not exist is an error, not a download in progress.
	check("Missing", []string{"A-HK", "A-US", "A-JP"})
}

const emptyGroups = `
proxy-providers:
  sub: {type: http, url: mio://sources/s1}
  late: {type: http, url: mio://sources/s2}
proxy-groups:
  - {name: Entry, type: select, proxies: [None, Nested, HK, DIRECT], default-selected: None}
  - {name: None, type: select, use: [sub], filter: nothing}
  - {name: Nested, type: url-test, proxies: [None]}
  - {name: HK, type: select, use: [sub]}
  - {name: Spare, type: select, use: [sub], filter: nothing, empty-fallback: HK}
  - {name: Useless, type: select, proxies: [None], empty-fallback: Nested}
  - {name: Outer, type: select, proxies: [Spare, Useless]}
  - {name: Waiting, type: select, use: [late], filter: nothing}
  - {name: Hopeful, type: select, proxies: [Waiting, None]}
`

func TestMembersOfEmptyGroups(t *testing.T) {
	c := mustParse(t, emptyGroups)
	members := c.Place(nodesOf(map[string][]node.Summary{"sub": {{Name: "HK-1", Type: "ss"}}})).Members
	for group, want := range map[string]GroupMembers{
		"Entry":   {Members: []string{"HK", "DIRECT"}},
		"None":    {},
		"Nested":  {},
		"HK":      {Members: []string{"HK-1"}},
		"Spare":   {Members: []string{"HK"}, Fallback: true},
		"Useless": {},
		"Outer":   {Members: []string{"Spare"}},
		// Whether there are any is not known yet.
		"Waiting": {Pending: []string{"late"}},
		"Hopeful": {Members: []string{"Waiting"}},
	} {
		if g := members[group]; !slices.Equal(g.Members, want.Members) || g.Fallback != want.Fallback || !slices.Equal(g.Pending, want.Pending) {
			t.Errorf("%s = %+v, want %+v", group, g, want)
		}
	}
}

// Devices do not get groups without members, unless something else than a
// group needs them.
func TestEmptyGroupsInUse(t *testing.T) {
	for use, want := range map[string]struct {
		group   string
		message string
	}{
		"rules: ['MATCH,Entry']\n":                                              {},
		"rules: ['DOMAIN,a.com,None', 'MATCH,Entry']\n":                         {"None", "warning: 策略组“None”没有成员，经过该策略组的连接将直连"},
		"rules: [{rule: 'DOMAIN,a.com,None', disabled: true}, 'MATCH,Entry']\n": {},
		"rules: ['MATCH,Entry']\nsub-rules: {a: ['DOMAIN,a.com,None']}\n":       {"None", "warning: 策略组“None”没有成员，经过该策略组的连接将直连"},
		"rules: ['MATCH,Entry']\ndns: {nameserver: ['1.1.1.1#Nested']}\n":       {"Nested", "warning: 策略组“Nested”没有成员，经过该策略组的连接将直连"},
		"rules: ['MATCH,Entry']\ntunnels: ['tcp,:1,a.com:1,Useless']\n":         {"Useless", "warning: 策略组“Useless”没有成员，经过该策略组的连接将直连"},
		"rules: ['MATCH,Spare']\n":                                              {},
	} {
		c := mustParse(t, emptyGroups+use)
		var got []string
		for _, m := range messages(placedNodes(c, map[string][]string{"sub": {"HK-1"}, "late": {"JP-1"}}).Check(nothingYet)) {
			if strings.Contains(m, "没有成员") {
				got = append(got, m)
			}
		}
		if strings.Join(got, "\n") != want.message {
			t.Errorf("%s: %q, want %q", use, got, want.message)
		}
		out, err := written(c, nodesOf(map[string][]node.Summary{"s1": {{Name: "HK-1"}}, "s2": {{Name: "JP-1"}}}), nothingYet)
		if err != nil {
			t.Fatal(err)
		}
		groups := groupsIn(t, out)
		expect := map[string][]string{"Entry": {"HK", "DIRECT"}, "HK": {"HK-1"}, "Spare": {"HK"}, "Outer": {"Spare"}}
		if want.group != "" {
			expect[want.group] = []string{"DIRECT"}
		}
		if !maps.EqualFunc(groups, expect, slices.Equal) {
			t.Errorf("%s: devices get %v, want %v", use, groups, expect)
		}
	}
}

// Without any node, groups that are to have some are left with the members
// they list, which is mostly DIRECT.
func TestNoNodes(t *testing.T) {
	const none = "warning: 配置中没有可用的节点，需要代理的连接将直连"
	const source = "proxy-providers:\n  s: {type: http, url: mio://sources/s}\n"
	const group = "proxy-groups: [{name: G, type: select, proxies: [DIRECT], include-all: true}]\nrules: ['MATCH,G']\n"
	for text, want := range map[string]bool{
		group:          true,
		source + group: true,
		"proxies: [{name: A, type: ss, server: 1.1.1.1, port: 1, cipher: none, password: x}]\n" + group: false,
		// Nothing is missing where nobody wants any.
		"proxy-groups: [{name: G, type: select, proxies: [REJECT, DIRECT]}]\nrules: ['MATCH,G']\n": false,
	} {
		if got := messages(placedNodes(mustParse(t, text), map[string][]string{"s": nil}).Check(nothingYet)); slices.Contains(got, none) != want {
			t.Errorf("%s: %q", text, got)
		}
	}
	// Those of a source nobody has read yet may still come.
	if got := messages(placedNodes(mustParse(t, source+group), nil).Check(nothingYet)); slices.Contains(got, none) {
		t.Errorf("not known: %q", got)
	}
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
	all := c.Place(nodesOf(map[string][]node.Summary{
		"机场": {{Name: "HK-1", Type: "ss"}},
		"落地": {{Name: "EX-1", Type: "ss"}},
		// Through a node of 落地, so through Dialer as well.
		"中转": {{Name: "RE-1", Type: "ss", Dialer: "EX-1"}},
	}))
	for group, want := range map[string]GroupMembers{
		"UrlTest": {Members: []string{"HK-1"}, Through: []string{"EX-1", "RE-1"}},
		"Dialer":  {Members: []string{"UrlTest", "DIRECT", "HK-1"}, Through: []string{"EX-1", "RE-1"}},
		"Proxy":   {Members: []string{"UrlTest", "Dialer", "HK-1", "EX-1", "RE-1"}},
		"Exit":    {Members: []string{"EX-1"}},
		"Own":     {Members: []string{"EX-1", "HK-1"}},
		"Listed":  {Members: []string{"RE-1"}},
	} {
		if g := all.Members[group]; !slices.Equal(g.Members, want.Members) || !slices.Equal(g.Through, want.Through) {
			t.Errorf("%s = %+v, want %+v", group, g, want)
		}
	}
	if list := messages(all.Check(nothingYet)); len(list) > 0 {
		t.Errorf("reported: %q", list)
	}

	// A group must not list such a node either: Mihomo crashes the first
	// time it is used.
	c = mustParse(t, memberLoops)
	all = c.Place(nodesOf(map[string][]node.Summary{"机场": {{Name: "HK-1", Type: "ss"}}, "落地": {{Name: "EX-1", Type: "ss"}}}))
	if list := messages(all.Check(nothingYet)); !slices.Equal(list, []string{
		"error: 节点“EX-1”通过策略组“Dialer”连接，“Dialer”又经过“Inner”，因此不能作为“Inner”的成员",
		"error: 节点“EX-1”通过策略组“Dialer”连接，不能作为其成员",
		"error: 节点“EX-1”通过策略组“Dialer”连接，“Dialer”又经过“Empty”，因此不能作为“Empty”的备用策略",
	}) {
		t.Errorf("loops: %q", list)
	}
	for group, want := range map[string][]string{"Inner": {"HK-1"}, "Dialer": {"Inner"}, "Empty": nil} {
		if got := all.Members[group]; !slices.Equal(got.Members, want) {
			t.Errorf("%s = %+v, want %v", group, got, want)
		}
	}
}

// The panel shows what is wrong with an expression next to it.
func TestBrokenFilters(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a, filter: "[", exclude-filter: "HK`+"`"+`*"}
  b: {type: http, url: mio://sources/b, override: {proxy-name: [{pattern: "a)", target: ""}]}}
proxy-groups:
  - {name: G, type: select, proxies: [DIRECT], include-all: true, filter: "HK", exclude-filter: "("}
rules: ['MATCH,G']
`)
	all := c.Place(nodesOf(map[string][]node.Summary{"a": nil, "b": {{Name: "HK-1", Type: "ss"}}}))
	var got []string
	for _, d := range all.Check(nothingYet) {
		got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
	}
	want := []string{
		"error 5 [proxy-groups 0 exclude-filter] 策略组“G”的 exclude-filter 的正则表达式“(”有误：括号未闭合",
		"error 2 [proxy-providers a filter] 来源“a”的 filter 的正则表达式“[”有误：方括号未闭合",
		"error 2 [proxy-providers a exclude-filter] 来源“a”的 exclude-filter 的正则表达式“*”有误：* + ? 前面缺少内容",
		"error 3 [proxy-providers b override proxy-name] 来源“b”的 override.proxy-name 的正则表达式“a)”有误：有多余的右括号",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	if m := all.Members["G"]; !slices.Equal(m.Members, []string{"DIRECT"}) {
		t.Errorf("members without a filter that can be read: %v", m)
	}
}

// What a profile sets for the nodes of a source is written the one way Mihomo
// reads it. The rest is a mistake, and none of the nodes gets it.
func TestSourceSettings(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a, override: {ip-version: IPv4-Prefer, interface-name: eth1, routing-mark: 0xff, up: 100M, udp-over-tcp: true}}
  b: {type: http, url: mio://sources/b, override: {ip-version: ipv5, up: fast, routing-mark: x, override-expr: ["name = 'x'"]}}
proxy-groups:
  - {name: G, type: select, include-all: true}
rules: ['MATCH,G']
`)
	want := map[string]any{"ip-version": "ipv4-prefer", "interface-name": "eth1", "routing-mark": 255, "up": "100 Mbps", "udp-over-tcp": true}
	if got := c.ProxyProviders[0].Extra; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := c.ProxyProviders[1].Extra; got != nil {
		t.Errorf("mistakes set %v", got)
	}
	var got []string
	for _, d := range placedNodes(c, map[string][]string{"a": {"A"}, "b": {"B"}}).Check(nothingYet) {
		got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
	}
	if want := []string{
		"warning 3 [proxy-providers b override ip-version] 来源“b”的 override.ip-version 应为 dual、ipv4、ipv6、ipv4-prefer 或 ipv6-prefer，否则不生效",
		"error 3 [proxy-providers b override up] 来源“b”的 override.up 应为速度，例如 100 Mbps",
		"error 3 [proxy-providers b override routing-mark] 来源“b”的 override.routing-mark 应为整数",
		"error 3 [proxy-providers b override override-expr] 来源“b”的 override.override-expr 不受支持",
	}; !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

// Two groups that draw nodes which connect through the other one. No single
// one is to blame, so nothing is left out.
func TestLoopsAcrossGroups(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a, dialer-proxy: G2}
  b: {type: http, url: mio://sources/b, dialer-proxy: G1}
  c: {type: http, url: mio://sources/c, dialer-proxy: C1}
proxy-groups:
  - {name: G1, type: select, include-all: true}
  - {name: G2, type: select, include-all: true}
rules:
  - MATCH,G1
`)
	all := placedNodes(c, map[string][]string{"a": {"A1", "A2"}, "b": {"B1"}, "c": {"C1", "C2"}})
	want := []string{"error: 前置代理循环：G1 → A1 → G2 → B1 → G1", "error: 来源“c”的节点不能将同一来源的节点设为前置代理"}
	if got := messages(all.Check(nothingYet)); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, d := range all.Check(nothingYet) {
		if len(d.Path) != 2 || d.Path[0] != "proxy-providers" || d.Line == 0 {
			t.Errorf("place of %q: %v, line %d", d.Message, d.Path, d.Line)
		}
	}
	if _, err := all.Write(nothingYet); err == nil || "error: "+err.Error() != want[0] {
		t.Errorf("written: %v", err)
	}

	// A node one group lists is there on purpose, so the other one is without
	// what would come back to it.
	c = mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a, dialer-proxy: G2}
  b: {type: http, url: mio://sources/b, dialer-proxy: G1}
proxy-groups:
  - {name: G1, type: select, proxies: [DIRECT], include-all: true}
  - {name: G2, type: select, proxies: [B1]}
rules:
  - MATCH,G1
`)
	all = placedNodes(c, map[string][]string{"a": {"A1"}, "b": {"B1"}})
	if got := messages(all.Check(nothingYet)); len(got) > 0 {
		t.Errorf("reported: %q", got)
	}
	if g := all.Members["G1"]; !slices.Equal(g.Members, []string{"DIRECT"}) || !slices.Equal(g.Through, []string{"A1", "B1"}) {
		t.Errorf("G1: %+v", g)
	}
}

// Large sources in many groups are worked out while someone types.
func TestManyMembers(t *testing.T) {
	var text strings.Builder
	text.WriteString("proxy-providers:\n  a: {type: http, url: mio://sources/a}\nproxy-groups:\n")
	for i := range 100 {
		fmt.Fprintf(&text, "  - {name: G%d, type: select, include-all: true}\n", i)
	}
	names := make([]string, 5000)
	for i := range names {
		names[i] = fmt.Sprintf("节点 %d", i)
	}
	c, start := mustParse(t, text.String()), time.Now()
	all := placedNodes(c, map[string][]string{"a": names})
	all.Check(nothingYet)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if n := len(all.Members["G99"].Members); n != len(names) {
		t.Errorf("%d members", n)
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
  ads: {type: inline, payload: ["+.ads.example", "tracker.example", ".sub-only.example", "*.wild.example"]}
  lan: {type: inline, payload: ["10.0.0.0/8"]}
  mixed: {type: inline, payload: ["DOMAIN-KEYWORD,stream", "IP-CIDR,1.2.3.0/24"]}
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
	src := Sources{RuleSet: func(p RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines(p.Payload), nil }}
	cases := []struct {
		target, network string
		index           int
		to, detail      string
		unknown         []int
	}{
		{target: "www.ads.example", index: 0, to: "REJECT", detail: "DOMAIN-SUFFIX,ads.example"},
		{target: "ads.example", index: 0, to: "REJECT", detail: "DOMAIN-SUFFIX,ads.example"},
		{target: "x.wild.example", index: 0, to: "REJECT", detail: `DOMAIN-REGEX,^[^.]+\.wild\.example$`},
		// The address is known to the fifth, though it says no-resolve: the
		// third has looked it up.
		{target: "a.b.wild.example", index: 9, to: "Proxy", unknown: []int{3, 4, 5, 7, 8}},
		{target: "sub-only.example", index: 9, to: "Proxy", unknown: []int{3, 4, 5, 7, 8}},
		{target: "https://www.google.com/search", index: 2, to: "Proxy"},
		{target: "www.google.com", network: "udp", index: 1, to: "REJECT"},
		{target: "10.1.2.3", index: 3, to: "DIRECT", detail: "IP-CIDR,10.0.0.0/8"},
		{target: "1.2.3.4", index: 4, to: "Proxy", detail: "IP-CIDR,1.2.3.0/24"},
		{target: "192.168.1.1", index: 5, to: "DIRECT"},
		{target: "8.8.8.8", index: 7, to: "Proxy"},
		{target: "web.example:8443", index: 6, to: "DIRECT", unknown: []int{3, 4, 5}},
		{target: "video.stream.example", index: 4, to: "Proxy", detail: "DOMAIN-KEYWORD,stream", unknown: []int{3}},
	}
	for _, tc := range cases {
		host, ip, port, err := ParseDestination(tc.target)
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		network := tc.network
		if network == "" {
			network = "tcp"
		}
		res := c.Place(nil).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: network}, src)
		if res.Match == nil {
			t.Errorf("%s: no match", tc.target)
			continue
		}
		if res.Match.Index != tc.index || res.Match.Outbound != tc.to || tc.detail != "" && res.Match.Detail != tc.detail {
			t.Errorf("%s: matched #%d %s → %s (%s), want #%d → %s (%s)", tc.target, res.Match.Index, res.Match.Rule,
				res.Match.Outbound, res.Match.Detail, tc.index, tc.to, tc.detail)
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
	c := mustParse(t, "rules:\n  - GEOSITE,CN,DIRECT\n  - GEOIP,cn,REJECT\n  - GEOIP,!private,REJECT\n  - GEOSITE,other,REJECT\n  - MATCH,DIRECT\n")
	resolve := func(target string, src Sources) string {
		host, ip, port, err := ParseDestination(target)
		if err != nil {
			t.Fatal(err)
		}
		res := c.Place(nil).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: "tcp"}, src)
		out := fmt.Sprint(res.Match.Index)
		for _, u := range res.Unknown {
			out += fmt.Sprintf(", %d %s", u.Index, u.Reason)
		}
		return out
	}
	loaded := Sources{
		GeoSite: func() (*geo.Site, error) { return geo.LoadSite(testSite) },
		GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(testIP) },
	}
	missing := errors.New("正在下载")
	pending := Sources{
		GeoSite: func() (*geo.Site, error) { return nil, missing },
		GeoIP:   func() (*geo.IP, error) { return nil, missing },
	}
	for _, tc := range []struct {
		target string
		src    Sources
		want   string
	}{
		{"www.example.cn", loaded, "0"},
		{"google.com", loaded, "4, 1 需要先解析域名的 IP, 2 需要先解析域名的 IP, 3 没有 GEOSITE 分类“other”"},
		{"1.0.1.9", loaded, "1"},
		{"1.0.2.9", loaded, "2"},
		{"10.1.2.3", loaded, "4"},
		{"www.example.cn", pending, "4, 0 正在下载, 1 需要先解析域名的 IP, 2 需要先解析域名的 IP, 3 正在下载"},
		// Those takes no database.
		{"1.0.1.9", pending, "2, 1 正在下载"},
	} {
		if got := resolve(tc.target, tc.src); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.target, got, tc.want)
		}
	}
}

// Rules that pass connections on do not decide, but have names looked up.
func TestResolvePasses(t *testing.T) {
	for _, tc := range []struct {
		rules, target    string
		index            int
		unknown, skipped []int
	}{
		{"DOMAIN-SUFFIX,a.test,PASS; DOMAIN-SUFFIX,test,DIRECT; MATCH,REJECT", "x.a.test", 1, nil, nil},
		{"PROCESS-NAME,curl,PASS; MATCH,DIRECT", "a.test", 1, nil, nil},
		{"MATCH,PASS; DOMAIN,a.test,DIRECT; MATCH,REJECT", "a.test", 1, nil, nil},
		{"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve; MATCH,REJECT", "a.test", 1, nil, nil},
		{"IP-CIDR,10.0.0.0/8,PASS; IP-CIDR,10.0.0.0/8,DIRECT,no-resolve; MATCH,REJECT", "a.test", 2, []int{1}, nil},
		{"IP-CIDR,10.0.0.0/8,PASS; IP-CIDR,10.0.0.0/8,DIRECT,no-resolve; MATCH,REJECT", "10.1.1.1", 1, nil, nil},
		// The same through groups, as long as nobody chooses something else.
		{"DOMAIN,a.test,Skip; DOMAIN,b.test,Skip; MATCH,REJECT", "a.test", 2, nil, []int{0}},
		{"PROCESS-NAME,curl,Skip; MATCH,REJECT", "a.test", 1, nil, nil},
		{"DOMAIN,a.test,May; MATCH,REJECT", "a.test", 0, nil, nil},
		{"DOMAIN,a.test,Does; MATCH,REJECT", "a.test", 1, nil, []int{0}},
		{"DOMAIN,a.test,Not; MATCH,REJECT", "a.test", 0, nil, nil},
	} {
		c := mustParse(t, "rules: ['"+strings.ReplaceAll(tc.rules, "; ", "', '")+`']
proxy-groups:
  - {name: Skip, type: select, proxies: [To, DIRECT]}
  - {name: To, type: select, proxies: [PASS, DIRECT]}
  - {name: May, type: select, proxies: [DIRECT, PASS]}
  - {name: Does, type: select, proxies: [DIRECT, PASS], default-selected: PASS}
  - {name: Not, type: select, proxies: [PASS, DIRECT], default-selected: DIRECT}
`)
		res := meets(t, c, tc.target, "tcp", nil)
		if res.Match == nil || res.Match.Index != tc.index || !slices.Equal(numbers(res.Unknown), tc.unknown) || !slices.Equal(numbers(res.Skipped), tc.skipped) {
			t.Errorf("%s: %s meets %+v, undecided %v, skipped %v", tc.rules, tc.target, res.Match, res.Unknown, res.Skipped)
		}
	}
}

// meets tells what becomes of a connection. The config's own rule sets are all
// there are.
func meets(t *testing.T, c *Config, target, network string, nodes map[string][]node.Node) Resolution {
	t.Helper()
	host, ip, port, err := ParseDestination(target)
	if err != nil {
		t.Fatal(err)
	}
	return c.Place(nodes).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: network}, Sources{
		RuleSet: func(p RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines(p.Payload), nil }})
}

func numbers(list []RuleMatch) (out []int) {
	for _, m := range list {
		out = append(out, m.Index)
	}
	return out
}

// UDP passes over the rules for outbounds it cannot get through.
func TestResolveUDP(t *testing.T) {
	c := mustParse(t, `
proxies:
  - {name: Yes, type: ss, server: a.test, port: 1, cipher: aes-128-gcm, password: p, udp: true}
  - {name: No, type: ss, server: a.test, port: 1, cipher: aes-128-gcm, password: p}
  - {name: Web, type: http, server: a.test, port: 1}
  - {name: Quic, type: hysteria2, server: a.test, port: 1, password: p}
  - {name: Shared, type: vmess, server: a.test, port: 1, uuid: 7d8b4a1e-5b7c-4b3a-9f0e-1c2d3e4f5a6b, alterId: 0, cipher: auto, smux: {enabled: true}}
proxy-providers: {s: {type: http, url: mio://sources/s}, late: {type: http, url: mio://sources/late}}
proxy-groups:
  - {name: First, type: select, proxies: [No, Yes]}
  - {name: Chosen, type: select, proxies: [No, Yes], default-selected: Yes}
  - {name: Some, type: url-test, proxies: [No, Yes]}
  - {name: None, type: fallback, proxies: [No, Web]}
  - {name: Webs, type: fallback, proxies: [Web, Off]}
  - {name: Alone, type: url-test, proxies: [No]}
  - {name: Spread, type: load-balance, proxies: [No, Web]}
  - {name: Nested, type: select, proxies: [Some]}
  - {name: Library, type: select, use: [s]}
  - {name: Late, type: url-test, use: [late]}
  - {name: Off, type: select, proxies: [Yes], disable-udp: true}
  - {name: Empty, type: select, use: [s], filter: nothing}
  - {name: Round, type: url-test, proxies: [Trip, No]}
  - {name: Trip, type: url-test, proxies: [Round, No]}
rules: ["MATCH,X", "MATCH,REJECT"]
`)
	nodes := map[string][]node.Node{"s": {{"name": "Lib", "type": "trojan", "server": "a.test", "port": 1, "password": "p"}}}
	for _, tc := range []struct {
		outbound string
		what     string // taken, skipped or unknown
		reason   string
		way      []string
	}{
		{"DIRECT", "taken", "", []string{"DIRECT"}},
		{"Yes", "taken", "", []string{"Yes"}},
		{"No", "skipped", "“No”未开启 UDP", nil},
		{"Web", "skipped", "“Web”不支持 UDP", nil},
		{"Quic", "taken", "", []string{"Quic"}},
		{"Shared", "taken", "", []string{"Shared"}},
		{"First", "skipped", "“No”未开启 UDP", nil},
		{"Chosen", "taken", "", []string{"Chosen", "Yes"}},
		{"Some", "unknown", "“Some”的部分成员不支持 UDP", nil},
		{"None", "skipped", "“None”的节点未开启 UDP", nil},
		{"Webs", "skipped", "“Webs”的成员均不支持 UDP", nil},
		{"Alone", "skipped", "“No”未开启 UDP", nil},
		{"Spread", "taken", "", []string{"Spread"}},
		{"Nested", "unknown", "“Some”的部分成员不支持 UDP", nil},
		{"Library", "skipped", "“Lib”未开启 UDP", nil},
		{"Late", "taken", "", []string{"Late"}},
		{"Off", "skipped", "“Off”禁用了 UDP", nil},
		{"Empty", "taken", "", []string{"Empty", "DIRECT"}},
		{"Round", "unknown", "“Round”的部分成员不支持 UDP", nil},
	} {
		c.Rules[0].Outbound = tc.outbound
		if res := meets(t, c, "a.test", "tcp", nodes); res.Match == nil || res.Match.Index != 0 {
			t.Errorf("%s over TCP: %+v", tc.outbound, res)
		}
		res := meets(t, c, "a.test", "udp", nodes)
		got, reason := "taken", ""
		if len(res.Unknown) > 0 {
			got, reason = "unknown", res.Unknown[0].Reason
		}
		if len(res.Skipped) > 0 {
			got, reason = "skipped", res.Skipped[0].Reason
		}
		if got != tc.what || reason != tc.reason || tc.way != nil && !slices.Equal(res.Way, tc.way) {
			t.Errorf("%s: %s %s, by way of %v; want %s %s", tc.outbound, got, reason, res.Way, tc.what, tc.reason)
		}
	}
}

// UDP that no rule sends anywhere goes out directly. Turning it on for the
// nodes mends that, unless they or their groups take none.
func TestStrayUDP(t *testing.T) {
	const stray = "，QUIC 等 UDP 连接将直连"
	remedy := func(rule string) string { return "。可在规则“" + rule + "”前添加 NETWORK,udp,REJECT" }
	nodes := map[string][]node.Node{"s": {
		{"name": "SS", "type": "ss", "server": "192.0.2.1", "port": 1, "cipher": "aes-128-gcm", "password": "p"},
		{"name": "Web", "type": "http", "server": "192.0.2.1", "port": 1},
	}}
	for _, tc := range []struct{ settings, rules, want, fix string }{
		{"", `"MATCH,SS"`, "“SS”未开启 UDP" + stray, FixUDP},
		{"", `"MATCH,Pick"`, "“Auto”的节点未开启 UDP" + stray, FixUDP},
		{"exclude-type: http", `"MATCH,Auto"`, "“SS”未开启 UDP" + stray, FixUDP},
		{"exclude-type: ss", `"MATCH,Auto"`, "“Web”不支持 UDP" + stray + remedy("MATCH,Auto"), ""},
		{"", `"MATCH,Off"`, "“Off”禁用了 UDP" + stray + remedy("MATCH,Off"), ""},
		{"", `"MATCH,Offs"`, "“Offs”的成员均不支持 UDP" + stray + remedy("MATCH,Offs"), ""},
		{"override: {udp: true}", `"MATCH,Auto"`, "", ""},
		{"", `"NETWORK,udp,REJECT", "MATCH,Auto"`, "", ""},
		{"", `"DOMAIN,a.test,Auto", "MATCH,DIRECT"`, "", ""},
	} {
		c := mustParse(t, `
dns: {enable: true, nameserver: [192.0.2.53]}
proxy-providers: {s: {type: http, url: mio://sources/s, `+tc.settings+`}}
proxy-groups:
  - {name: Pick, type: select, proxies: [Auto, DIRECT]}
  - {name: Auto, type: url-test, use: [s]}
  - {name: Off, type: select, use: [s], disable-udp: true}
  - {name: Shut, type: url-test, use: [s], disable-udp: true}
  - {name: Offs, type: fallback, proxies: [Off, Shut]}
rules: [`+tc.rules+`]
`)
		p, err := placed(c, nodes)
		if err != nil {
			t.Fatal(err)
		}
		var want []Diagnostic
		if last := c.Rules[len(c.Rules)-1]; tc.want != "" {
			want = []Diagnostic{{Level: "warning", Path: last.Path, Line: last.Line, Message: tc.want, Fix: tc.fix}}
		}
		if got := p.Check(nothingYet); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s: %+v, want %+v", tc.settings, tc.rules, got, want)
		}
	}
}

// Sub-rules are asked in order, like `rules`. What they do not find is left to
// the rules after the one that asked them.
func TestResolveSubRules(t *testing.T) {
	where := func(m RuleMatch) string { return strings.TrimSpace(fmt.Sprintf("%s %d", m.List, m.Index)) }
	all := func(list []RuleMatch) string {
		var out []string
		for _, m := range list {
			out = append(out, where(m))
		}
		return strings.Join(out, ", ")
	}
	const lists = `
proxies: [{name: No, type: ss, server: a.test, port: 1, cipher: aes-128-gcm, password: p}]
proxy-groups:
  - {name: Skip, type: select, proxies: [PASS, DIRECT]}
  - {name: Back, type: select, proxies: [PASS-RULE, DIRECT]}
sub-rules:
  web: ["DOMAIN,a.test,REJECT", "DOMAIN,b.test,PASS-RULE", "DOMAIN,b.test,DIRECT", "DOMAIN,c.test,PASS", "DOMAIN,c.test,DIRECT", "DOMAIN,d.test,No",
    "DOMAIN,d.test,DIRECT", "DOMAIN,e.test,Skip", "DOMAIN,e.test,DIRECT", "DOMAIN,f.test,Back", "DOMAIN,f.test,DIRECT"]
  outer: ["SUB-RULE,(DOMAIN-SUFFIX,test),web", "DOMAIN-SUFFIX,test,COMPATIBLE"]
  last: ["MATCH,DIRECT"]
  none: []
  asks: ["SRC-PORT,1,PASS-RULE", "IP-CIDR,10.0.0.0/8,DIRECT", "DOMAIN,a.test,REJECT"]
  round: ["SUB-RULE,(DOMAIN,a.test),round", "DOMAIN,a.test,REJECT"]
  leaves: ["PROCESS-NAME,curl,PASS", "MATCH,REJECT"]
  within: ["SUB-RULE,(NETWORK,tcp),leaves", "MATCH,DIRECT"]
`
	for _, tc := range []struct{ rules, target, network, match, unknown, skipped string }{
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "a.test", "tcp", "web 0", "", ""},
		// Another network, and a name nothing says anything about.
		{"SUB-RULE,(NETWORK,udp),web; MATCH,DIRECT", "a.test", "tcp", "1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "z.test", "tcp", "1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),none; MATCH,DIRECT", "a.test", "tcp", "1", "", ""},
		// PASS-RULE goes on where it is, PASS behind the rule that asked.
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "b.test", "tcp", "web 2", "", ""},
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "f.test", "tcp", "web 10", "", ""},
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "c.test", "tcp", "1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),web; MATCH,DIRECT", "e.test", "tcp", "1", "", "web 7"},
		// UDP a node does not take leaves the lists as well.
		{"SUB-RULE,(DOMAIN-SUFFIX,test),web; MATCH,DIRECT", "d.test", "tcp", "web 5", "", ""},
		{"SUB-RULE,(DOMAIN-SUFFIX,test),web; MATCH,DIRECT", "d.test", "udp", "1", "", "web 5"},
		// One list asks another, and goes on if that finds nothing. PASS
		// leaves both.
		{"SUB-RULE,(NETWORK,tcp),outer; MATCH,DIRECT", "a.test", "tcp", "web 0", "", ""},
		{"SUB-RULE,(NETWORK,tcp),outer; MATCH,DIRECT", "z.test", "tcp", "outer 1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),outer; MATCH,DIRECT", "c.test", "tcp", "1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),outer; SUB-RULE,(NETWORK,tcp),last; MATCH,REJECT", "c.test", "tcp", "last 0", "", ""},
		// What only the device knows leaves everything behind it open.
		{"SUB-RULE,(PROCESS-NAME,curl),web; MATCH,DIRECT", "a.test", "tcp", "1", "web 0", ""},
		{"SUB-RULE,(PROCESS-NAME,curl),web; MATCH,DIRECT", "z.test", "tcp", "1", "", ""},
		{"SUB-RULE,(NETWORK,tcp),asks; MATCH,DIRECT", "a.test", "tcp", "asks 2", "asks 1", ""},
		{"SUB-RULE,(PROCESS-NAME,curl),last; SUB-RULE,(NETWORK,tcp),asks; MATCH,DIRECT", "10.0.0.1", "tcp", "asks 1", "last 0", ""},
		{"SUB-RULE,(DOMAIN,a.test),round; MATCH,DIRECT", "a.test", "tcp", "round 1", "", ""},
		// It may have left the list by then, for the next rules.
		{"SUB-RULE,(NETWORK,tcp),leaves; DOMAIN,b.test,REJECT; DOMAIN,a.test,DIRECT; MATCH,DIRECT", "a.test", "tcp", "leaves 1", "leaves 0, 2", ""},
		{"SUB-RULE,(NETWORK,tcp),within; MATCH,DIRECT", "a.test", "tcp", "leaves 1", "leaves 0, 1", ""},
		{"SUB-RULE,(NETWORK,udp),within; MATCH,DIRECT", "a.test", "tcp", "1", "", ""},
	} {
		c := mustParse(t, lists+"rules: ['"+strings.ReplaceAll(tc.rules, "; ", "', '")+"']")
		res := meets(t, c, tc.target, tc.network, nil)
		if res.Match == nil {
			t.Errorf("%s: %s meets nothing", tc.rules, tc.target)
			continue
		}
		if where(*res.Match) != tc.match || all(res.Unknown) != tc.unknown || all(res.Skipped) != tc.skipped {
			t.Errorf("%s: %s over %s meets %s, undecided %s, skipped %s", tc.rules, tc.target, tc.network, where(*res.Match), all(res.Unknown), all(res.Skipped))
		}
	}
}

// Rules see names as the config's own hosts have them.
func TestResolveHosts(t *testing.T) {
	c := mustParse(t, `
hosts:
  nas.lan: 192.168.1.10
  alias.lan: real.example.com
  far.lan: alias.lan
  both.lan: [192.168.1.11, "fd00::11"]
  own.lan: lan
  "+.wild.lan": 192.168.1.12
  known.lan: nas.lan
rules:
  - DOMAIN,real.example.com,REJECT
  - DOMAIN,alias.lan,REJECT-DROP
  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve
  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve
  - MATCH,COMPATIBLE
`)
	for _, tc := range []struct {
		target, host string
		addresses    string
		index        int
		unknown      []int
	}{
		{"nas.lan", "nas.lan", "192.168.1.10", 2, nil},
		{"http://NAS.lan./x", "nas.lan", "192.168.1.10", 2, nil},
		{"alias.lan", "real.example.com", "", 0, nil},
		// One name further, no more.
		{"far.lan", "alias.lan", "", 1, nil},
		{"known.lan", "nas.lan", "192.168.1.10", 2, nil},
		{"both.lan", "both.lan", "192.168.1.11 fd00::11", 4, []int{2}},
		{"own.lan", "own.lan", "", 4, nil},
		{"a.b.wild.lan", "a.b.wild.lan", "192.168.1.12", 2, nil},
		{"localhost", "localhost", "127.0.0.1", 3, nil},
		{"other.lan", "other.lan", "", 4, nil},
		{"192.168.9.9", "", "192.168.9.9", 2, nil},
	} {
		res := meets(t, c, tc.target, "tcp", nil)
		addresses := strings.Trim(fmt.Sprint(res.Addresses), "[]")
		if res.Host != tc.host || addresses != tc.addresses || res.Match == nil || res.Match.Index != tc.index || !slices.Equal(numbers(res.Unknown), tc.unknown) {
			t.Errorf("%s: %q %s meets %+v, undecided %v", tc.target, res.Host, addresses, res.Match, res.Unknown)
		}
	}
}

// Some modes have no use for rules.
func TestResolveBeyondRules(t *testing.T) {
	for text, want := range map[string]string{"": "", "mode: rule": "", "mode: Global": "global", "mode: direct": "direct"} {
		if res := meets(t, mustParse(t, text), "a.test", "tcp", nil); res.Mode != want {
			t.Errorf("%s: %q, want %q", text, res.Mode, want)
		}
	}
}

func TestParseDestination(t *testing.T) {
	cases := []struct {
		in, host, ip string
		port         uint16
	}{
		{"example.com", "example.com", "", 443},
		{"http://Example.COM./path", "example.com", "", 80},
		{"example.com..", "example.com", "", 443},
		{"https://example.com:8443/x", "example.com", "", 8443},
		{"例子.测试", "xn--fsqu00a.xn--0zwm56d", "", 443},
		{"Example。com。", "example.com", "", 443},
		{"my_nas.lan", "my_nas.lan", "", 443},
		{"1。1。1。1", "", "1.1.1.1", 443},
		{"1.1.1.1", "", "1.1.1.1", 443},
		{"[::ffff:1.2.3.4]:80", "", "1.2.3.4", 80},
		{"::1", "", "::1", 443},
		{" 2001:db8::1 ", "", "2001:db8::1", 443},
		{"http://[2001:db8::1]/", "", "2001:db8::1", 80},
		{"fe80::1%eth0", "", "fe80::1", 443},
		{"http://[fe80::1%25eth0]/", "", "fe80::1", 80},
	}
	for _, tc := range cases {
		host, ip, port, err := ParseDestination(tc.in)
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
	for _, empty := range []string{"   ", ".", "https://", "https://./x", "\u034f"} {
		if _, _, _, err := ParseDestination(empty); err == nil {
			t.Errorf("%q accepted", empty)
		}
	}
}

// The tester says which entry of a rule set a connection meets.
func TestResolveInSets(t *testing.T) {
	c := &Config{Rules: []Rule{parseRule("RULE-SET,x,DIRECT")}, RuleProviders: []RuleProvider{{Key: "x"}}}
	entryFor := func(set *ruleset.Set, target string) string {
		host, ip, port, err := ParseDestination(target)
		if err != nil {
			t.Fatal(err)
		}
		res := c.Place(nil).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: "tcp"},
			Sources{RuleSet: func(RuleProvider) (*ruleset.Set, error) { return set, nil }})
		if res.Match == nil {
			return ""
		}
		return res.Match.Detail
	}
	read := func(body string) *ruleset.Set {
		set, err := ruleset.Read([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	file := func(name string) *ruleset.Set {
		body, err := os.ReadFile("../rule/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return read(string(body))
	}
	const cdn = `DOMAIN-REGEX,^(?:.+\.)?cdn\.[^.]+\.example\.net$`
	for _, tc := range []struct {
		set  *ruleset.Set
		want map[string]string
	}{
		{read(".google.com\nexample.org.\n.cdn.*.example.net\n"), map[string]string{
			"google.com": "DOMAIN-SUFFIX,google.com", "sub.example.org": "", "a.cdn.x.example.net": cdn}},
		{read("payload: ['.sub.test', '+.both.test']"), map[string]string{"sub.test": "", "a.sub.test": "DOMAIN-WILDCARD,*.sub.test"}},
		{read("1.1.1.1\n10.0.0.0/8\n2001:db8::1\n"), map[string]string{"[2001:db8::1]": "IP-CIDR6,2001:db8::1/128", "1.1.1.2": ""}},
		{file("domain.mrs"), map[string]string{"google.com": "DOMAIN-SUFFIX,google.com", "www.google.com": "DOMAIN-SUFFIX,google.com",
			"example.org": "DOMAIN,example.org", "a.wild.test": `DOMAIN-REGEX,^[^.]+\.wild\.test$`, "a.sub.test": "DOMAIN-WILDCARD,*.sub.test",
			"www.例子.中国": "DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s", "www.example.org": "", "sub.test": ""}},
		{file("ipcidr.mrs"), map[string]string{"10.9.8.7": "IP-CIDR,10.0.0.0/8", "[2001:db8::5]": "IP-CIDR6,2001:db8::/32", "1.1.1.2": ""}},
	} {
		for host, want := range tc.want {
			if got := entryFor(tc.set, host); got != want {
				t.Errorf("%s meets %q, want %q", host, got, want)
			}
		}
	}
}

// A set compared with the source still has the names asked for in it.
func TestResolveSourceSets(t *testing.T) {
	c := &Config{Rules: []Rule{parseRule("RULE-SET,x,DIRECT,src")}, RuleProviders: []RuleProvider{{Key: "x"}}}
	set := ruleset.ReadLines([]string{"DOMAIN,a.test", "IP-CIDR,10.0.0.0/8", "SRC-IP-CIDR,9.0.0.0/8"})
	src := Sources{RuleSet: func(RuleProvider) (*ruleset.Set, error) { return set, nil }}
	for target, want := range map[string]string{"a.test": "DOMAIN,a.test", "9.9.9.9": "SRC-IP-CIDR,9.0.0.0/8", "b.test": "", "10.0.0.1": ""} {
		host, ip, port, err := ParseDestination(target)
		if err != nil {
			t.Fatal(err)
		}
		res := c.Place(nil).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: "tcp"}, src)
		switch {
		case want != "" && (res.Match == nil || res.Match.Detail != want):
			t.Errorf("%s: %+v, want %s", target, res, want)
		case want == "" && (res.Match != nil || len(res.Unknown) != 1):
			t.Errorf("%s: %+v, want it to depend on the source", target, res)
		}
	}
}

const compileSource = `# 我的配置
mixed-port: 7890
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

var testNodes = map[string][]node.Node{
	"airport": {{"name": "HK 1", "type": "ss", "server": "1.1.1.1", "port": 1, "cipher": "aes-128-gcm", "password": "x"}},
}

var testSources = Sources{
	RuleSet: func(p RuleProvider) (*ruleset.Set, error) {
		if p.Key == "ads" {
			// A Surge DOMAIN-SET: ".ads.test" includes ads.test.
			return ruleset.Read([]byte(".ads.test\nads.example\n"))
		}
		return ruleset.ReadLines([]string{"HOST-SUFFIX, example.com, Proxy", "USER-AGENT,Foo*"}), nil
	},
	GeoBase: "https://mio.test/sub/TOKEN/geo",
}

func TestWrite(t *testing.T) {
	c := mustParse(t, compileSource)
	out, err := written(c, testNodes, testSources)
	if err != nil {
		t.Fatal(err)
	}
	// Devices get the nodes the provider keeps, groups that list them, and the
	// rules of sets as Mio has them. Only the Geo databases stay files.
	const want = `mixed-port: 7890
geox-url:
  geoip: https://mio.test/sub/TOKEN/geo/geoip
  geosite: https://mio.test/sub/TOKEN/geo/geosite
  mmdb: https://mio.test/sub/TOKEN/geo/mmdb
  asn: https://mio.test/sub/TOKEN/geo/asn
proxies:
  - {name: HK 1, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-groups:
  - {name: Proxy, type: select, proxies: [HK 1]}
rule-providers:
  ads:
    type: inline
    behavior: domain
    payload:
      - +.ads.test
      - ads.example
  local:
    type: inline
    behavior: domain
    payload:
      - +.example.com
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,local,DIRECT
  - GEOSITE,cn,DIRECT
  - MATCH,Proxy
`
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestWriteErrors(t *testing.T) {
	missing := testSources
	missing.RuleSet = func(RuleProvider) (*ruleset.Set, error) { return nil, errors.New("尚未成功下载") }
	if _, err := written(mustParse(t, compileSource), testNodes, missing); err == nil || err.Error() != "规则集“ads”尚未成功下载" {
		t.Errorf("missing rule list: %v", err)
	}
	if _, err := written(mustParse(t, compileSource), nil, testSources); err == nil || err.Error() != "没有可用的节点" {
		t.Errorf("empty subscription: %v", err)
	}
	if _, err := mustParse(t, compileSource).Place(nil).Write(testSources); err == nil || err.Error() != "“airport”的节点尚未就绪" {
		t.Errorf("nodes not known: %v", err)
	}
}

// Sources change after a config is published. Devices get what is left of it.
func TestWriteWithoutWhatIsGone(t *testing.T) {
	const config = `proxy-providers:
  airport: {type: http, url: mio://sources/airport}
  other: {type: http, url: mio://sources/other}
proxy-groups:
  - {name: P, type: select, proxies: [HK 9, HK 1]}
  - {name: Q, type: select, proxies: [HK 9], empty-fallback: HK 8}
dns:
  nameserver: ["https://a.test/dns-query#HK 9&h3=true", "1.1.1.1#P", 8.8.8.8]
listeners:
  - {name: in, type: socks, port: 1, proxy: HK 9}
tunnels: ["tcp,127.0.0.1:1,a.test:1,HK 9", "tcp,127.0.0.1:2,a.test:1,HK 1"]
sub-rules:
  x: ["DOMAIN,c.test,HK 9", "DOMAIN,d.test,HK 1"]
rules:
  - DOMAIN,a.test,HK 9
  - DOMAIN,b.test,HK 1
  - SUB-RULE,(NETWORK,tcp),x
`
	out, err := written(mustParse(t, config+"  - MATCH,Q\n"), testNodes, testSources)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  - {name: P, type: select, proxies: [HK 1]}\n  - {name: Q, type: select, proxies: [DIRECT]}\n",
		`nameserver: ["https://a.test/dns-query#RULES&h3=true", "1.1.1.1#P", 8.8.8.8]`,
		"rules:\n  - DOMAIN,b.test,HK 1\n  - SUB-RULE,(NETWORK,tcp),x\n  - MATCH,Q\n",
		"sub-rules:\n  x:\n    - DOMAIN,d.test,HK 1\n",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("no\n%s\nin\n%s", want, out)
		}
	}
	// What is left would go out without a proxy.
	if _, err := written(mustParse(t, config+"  - MATCH,HK 9\n"), testNodes, testSources); err == nil || err.Error() != "规则“MATCH,HK 9”的策略“HK 9”不存在" {
		t.Errorf("the last rule: %v", err)
	}
}

func TestUses(t *testing.T) {
	for text, want := range map[string]string{
		compileSource: "airport ads local",
		"# mio://sources/a\nx: mio://sources/b\nproxy-providers: {s: {type: http, url: mio://sources/}, i: {type: inline, url: mio://sources/c}}\n": "",
		"a: &a {type: http, url: mio://sources/a}\nproxy-providers: {x: *a, y: {<<: *a, filter: HK}}\n":                                             "a",
		"# mio://sources/a\nfoo: bar: mio://rulesets/b mio://sources/a\n":                                                                           "a b",
	} {
		if got := strings.Join(Uses([]byte(text)), " "); got != want {
			t.Errorf("%s\nuses %q, want %q", text, got, want)
		}
	}
}
