package profile

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// library is a rule library and a node library kept in memory.
type library struct {
	sets    []Item[ruleset.Spec]
	sources []Item[source.Spec]
}

func (l *library) lib() Library {
	return Library{
		Sets: Shelf[ruleset.Spec]{Items: l.sets, Add: func(name string, spec ruleset.Spec) (string, error) {
			spec.Name = name
			id := fmt.Sprintf("s%d", len(l.sets)+1)
			l.sets = append(l.sets, Item[ruleset.Spec]{id, name, spec})
			return id, spec.Validate()
		}},
		Sources: Shelf[source.Spec]{Items: l.sources, Add: func(name string, spec source.Spec) (string, error) {
			spec.Name = name
			id := fmt.Sprintf("n%d", len(l.sources)+1)
			l.sources = append(l.sources, Item[source.Spec]{id, name, spec})
			return id, spec.Validate()
		}},
		Nodes: "家里",
	}
}

// refuse is a library that fails the test when anything is added.
func refuse(t *testing.T) Library {
	return Library{
		Sets: Shelf[ruleset.Spec]{Add: func(name string, _ ruleset.Spec) (string, error) {
			t.Fatalf("added the set %s", name)
			return "", nil
		}},
		Sources: Shelf[source.Spec]{Add: func(name string, _ source.Spec) (string, error) {
			t.Fatalf("added the source %s", name)
			return "", nil
		}},
	}
}

func adoptText(t *testing.T, l *library, text string) string {
	t.Helper()
	out, err := Adopt([]byte(text), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	return adopted(t, out)
}

func importText(t *testing.T, l *library, text string) string {
	t.Helper()
	out, err := Import([]byte(text), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	return adopted(t, out)
}

// adopted checks that nothing is left to adopt, and that adopting again
// changes nothing.
func adopted(t *testing.T, a *Adopted) string {
	t.Helper()
	for _, d := range mustParse(t, string(a.Text)).Check(nil) {
		if d.Fix == FixAdopt {
			t.Errorf("left to adopt: %s", d.Message)
		}
	}
	if again, err := Adopt(a.Text, refuse(t)); err != nil || string(again.Text) != string(a.Text) || len(again.Settings) > 0 {
		t.Errorf("adopted twice: %v\n%s", err, again.Text)
	}
	return string(a.Text)
}

func diff(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAdoptRuleSets(t *testing.T) {
	l := &library{}
	out := adoptText(t, l, `# 我的配置
mode: rule   # 原样保留

rule-providers:

  # 本机与私有网络
  # 无需下载远程规则即可访问本机
  direct:
    type: inline
    behavior: classical
    payload:
      # 本机
      - DOMAIN-SUFFIX,localhost
      - IP-CIDR,127.0.0.0/8,no-resolve # 回环

      # 局域网
      - IP-CIDR,10.0.0.0/8,no-resolve

  lan:
    type: http
    behavior: classical
    url: https://rules.test/Lan.list
    interval: 86400

  # 已在库里
  shared: {type: http, url: mio://rulesets/old}
  device: {type: file, behavior: domain, path: ./x.yaml}
  odd: {type: http, url: "https://rules.test/odd.txt"} # 奇怪的列表

# 规则
rules:
  - RULE-SET,direct,DIRECT

  - RULE-SET,lan,DIRECT
  - RULE-SET,shared,DIRECT
  - RULE-SET,odd,DIRECT
  - MATCH,DIRECT
`)
	diff(t, out, `# 我的配置
mode: rule   # 原样保留

rule-providers:
  # 本机与私有网络
  # 无需下载远程规则即可访问本机
  direct: {type: http, url: mio://rulesets/s1}
  lan: {type: http, url: mio://rulesets/s2}
  # 已在库里
  shared: {type: http, url: mio://rulesets/old}
  device: {type: file, behavior: domain, path: ./x.yaml}
  odd: {type: http, url: mio://rulesets/s3} # 奇怪的列表

# 规则
rules:
  - RULE-SET,direct,DIRECT

  - RULE-SET,lan,DIRECT
  - RULE-SET,shared,DIRECT
  - RULE-SET,odd,DIRECT
  - MATCH,DIRECT
`)
	wantSets := []ruleset.Spec{
		{Name: "direct", Kind: ruleset.Manual, Behavior: "classical",
			Text: "# 本机\nDOMAIN-SUFFIX,localhost\nIP-CIDR,127.0.0.0/8,no-resolve # 回环\n\n# 局域网\nIP-CIDR,10.0.0.0/8,no-resolve"},
		{Name: "lan", Kind: ruleset.Remote, Behavior: "classical", URL: "https://rules.test/Lan.list", Interval: 86400},
		// Mio reads any list for a classical set.
		{Name: "odd", Kind: ruleset.Remote, Behavior: "classical", URL: "https://rules.test/odd.txt"},
	}
	if len(l.sets) != len(wantSets) {
		t.Fatalf("sets: %+v", l.sets)
	}
	for i, w := range wantSets {
		if l.sets[i].Spec != w {
			t.Errorf("set %d:\n got %+v\nwant %+v", i, l.sets[i].Spec, w)
		}
	}
}

func TestAdoptRewrites(t *testing.T) {
	// A config on one line is written anew.
	l := &library{}
	out := adoptText(t, l, `{rule-providers: {cn: {type: http, behavior: domain, url: "https://rules.test/cn.txt"}}, rules: ["RULE-SET,cn,DIRECT", "MATCH,DIRECT"]}`)
	if c := mustParse(t, out); len(c.Rules) != 2 || c.RuleProviders[0].URL != "mio://rulesets/s1" {
		t.Errorf("adopted:\n%s", out)
	}

	// What only the moved ones shared goes with them.
	l = &library{}
	out = adoptText(t, l, `x-base: &base {type: http, behavior: ipcidr, interval: 60}
rule-providers:
  lan:
    <<: *base
    url: https://rules.test/lan.txt
rules:
  - RULE-SET,lan,DIRECT,no-resolve
  - MATCH,DIRECT
`)
	diff(t, out, `rule-providers:
  lan: {type: http, url: mio://rulesets/s1}
rules:
  - RULE-SET,lan,DIRECT,no-resolve
  - MATCH,DIRECT
`)
	if l.sets[0].Spec != (ruleset.Spec{Name: "lan", Kind: ruleset.Remote, Behavior: "ipcidr", URL: "https://rules.test/lan.txt", Interval: 60}) {
		t.Errorf("merged provider: %+v", l.sets[0].Spec)
	}

	// Something else says the same as what moved: it is written out there.
	out = adoptText(t, &library{}, `rule-providers:
  a: &a {type: http, behavior: domain, url: "https://rules.test/a.txt"}
sing-box:
  x: *a # 备用
`)
	diff(t, out, `rule-providers:
  a: {type: http, url: mio://rulesets/s1}
sing-box:
  x: {type: http, behavior: domain, url: "https://rules.test/a.txt"} # 备用
`)
}

// What Mio writes looks like the rest of the config.
func TestAdoptFollowsLayout(t *testing.T) {
	out := adoptText(t, &library{}, `mode: rule
rule-providers:
    a: { type: http, behavior: domain, url: "https://rules.test/a.txt" }
    b: { type: file, path: x, list: [ 1, { x: "a, b", it's: '{' } ] }
rules:
- RULE-SET,a,DIRECT
- MATCH,DIRECT
`)
	diff(t, out, `mode: rule
rule-providers:
    a: { type: http, url: mio://rulesets/s1 }
    b: { type: file, path: x, list: [ 1, { x: "a, b", it's: '{' } ] }
rules:
- RULE-SET,a,DIRECT
- MATCH,DIRECT
`)
}

// A profile shared from another Mio writes the sets of its library out, with
// what the library says about them (web/src/components/distribution/share.ts).
func TestImportSharedProfile(t *testing.T) {
	l := &library{}
	out := importText(t, l, `rule-providers:
  广告: {name: 广告拦截, note: 拦截广告和跟踪, type: http, behavior: domain, url: "https://example.com/ads.txt?key=abc", interval: 43200}
  work:
    name: 公司
    type: inline
    behavior: classical
    payload:
      - DOMAIN-SUFFIX,corp.example
      - IP-CIDR,10.8.0.0/16,no-resolve
rules:
  # 这里的注释不是标题
  - name: 直连
    rules:
      - RULE-SET,work,DIRECT # 内网
  - RULE-SET,广告,REJECT
  - MATCH,DIRECT
`)
	want := []ruleset.Spec{
		{Name: "广告拦截", Note: "拦截广告和跟踪", Kind: ruleset.Remote, Behavior: "domain", URL: "https://example.com/ads.txt?key=abc", Interval: 43200},
		{Name: "公司", Kind: ruleset.Manual, Behavior: "classical", Text: "DOMAIN-SUFFIX,corp.example\nIP-CIDR,10.8.0.0/16,no-resolve"},
	}
	if len(l.sets) != len(want) {
		t.Fatalf("sets %+v\n%s", l.sets, out)
	}
	for i, set := range l.sets {
		if set.Spec != want[i] {
			t.Errorf("set %d: %+v, want %+v", i, set.Spec, want[i])
		}
	}
	diff(t, out, `rule-providers:
  广告: {type: http, url: mio://rulesets/s1}
  work: {type: http, url: mio://rulesets/s2}
rules:
  # 这里的注释不是标题
  - name: 直连
    rules:
      - RULE-SET,work,DIRECT # 内网
  - RULE-SET,广告,REJECT
  - MATCH,DIRECT
`)
}

// Comments of a config from elsewhere are all it has to group rules with.
func TestImportGroupsRules(t *testing.T) {
	text := `rules:
  - DOMAIN,first.test,DIRECT

  # 大标题

  # ==== 广告 ====
  # 拦截广告和跟踪，
  # see also the
  # list below
  - GEOSITE,category-ads-all,REJECT # 全部
  # - DOMAIN,off.test,REJECT
  - DOMAIN-REGEX,^ads\.,REJECT

  # 这一行太长了，不像一个名字，更像是一段说明文字而已，所以保持原样
  - "DOMAIN-SUFFIX,a.test,DIRECT"

  # 国内
  - GEOSITE,cn,DIRECT
  # 没有匹配到的都走这里
  - MATCH,DIRECT
  - DOMAIN,last.test,DIRECT
`
	diff(t, importText(t, &library{}, text), `rules:
  - DOMAIN,first.test,DIRECT
  # 大标题
  - name: 广告
    note: 拦截广告和跟踪，see also the list below
    rules:
      - rule: GEOSITE,category-ads-all,REJECT
        note: 全部
      # - DOMAIN,off.test,REJECT
      - DOMAIN-REGEX,^ads\.,REJECT
      # 这一行太长了，不像一个名字，更像是一段说明文字而已，所以保持原样
      - "DOMAIN-SUFFIX,a.test,DIRECT"
  - name: 国内
    rules:
      - GEOSITE,cn,DIRECT
  # 没有匹配到的都走这里
  - MATCH,DIRECT
  - DOMAIN,last.test,DIRECT
`)
	// In a profile of Mio's own, comments are only comments.
	diff(t, adoptText(t, &library{}, text), text)
}

func TestAdoptKeepsUnmovable(t *testing.T) {
	text := "rule-providers:\n  f: {type: file, path: ./f.yaml, behavior: domain}\nrules:\n  - RULE-SET,f,DIRECT\n  - SUB-RULE,(NETWORK,tcp),x\n  - MATCH,DIRECT\n"
	out, err := Adopt([]byte(text), refuse(t))
	if err != nil || string(out.Text) != text {
		t.Errorf("changed what cannot move: %v\n%s", err, out.Text)
	}
}

func TestHeading(t *testing.T) {
	cases := []struct{ comment, name, note, above string }{
		{"", "", "", ""},
		{"#", "", "", ""},
		{"# 名称", "名称", "", ""},
		{"# ==== 广告 ====\n# 拦截广告", "广告", "拦截广告", ""},
		{"# Old section\n\n# Stripe\n# Payments and the\n# risk scripts", "Stripe", "Payments and the risk scripts", "# Old section"},
		{"# 这一行太长了，不像一个名字，更像是一段说明文字而已", "", "", ""},
		{"# a, b", "a, b", "", ""},
		{"# 关闭\n# - DOMAIN,a.test,DIRECT", "", "", ""},
		{"#DOMAIN,a.test,DIRECT", "", "", ""},
	}
	for _, tc := range cases {
		if name, note, above := heading(tc.comment); name != tc.name || note != tc.note || above != tc.above {
			t.Errorf("%q: %q %q %q, want %q %q %q", tc.comment, name, note, above, tc.name, tc.note, tc.above)
		}
	}
}

// Rules that are off keep their sets.
func TestRuleSetRefsSeeDisabledRules(t *testing.T) {
	c := mustParse(t, `rule-providers:
  a: {type: http, url: mio://rulesets/a}
  b: {type: http, url: mio://rulesets/b}
  c: {type: http, url: mio://rulesets/c}
  d: {type: http, url: mio://rulesets/d}
rules:
  - {rule: "RULE-SET,a,DIRECT", disabled: true}
  - {name: x, disabled: true, rules: ["RULE-SET,b,DIRECT", {rule: "AND,((RULE-SET,c),(NETWORK,udp)),DIRECT"}]}
  # - RULE-SET,d,DIRECT
  - MATCH,DIRECT
`)
	if got := slices.Sorted(maps.Keys(c.ruleSetRefs())); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("used: %v", got)
	}
}

// Sets are also used outside of the rules.
func TestRuleSetRefsInSettings(t *testing.T) {
	c := mustParse(t, `rule-providers:
  filter: {type: http, url: mio://rulesets/a}
  policy: {type: http, url: mio://rulesets/b}
  policy2: {type: http, url: mio://rulesets/c}
  tun: {type: http, url: mio://rulesets/d}
  route: {type: http, url: mio://rulesets/e}
  line: {type: http, url: mio://rulesets/f}
  nested: {type: http, url: mio://rulesets/g}
  unused: {type: http, url: mio://rulesets/h}
dns:
  fake-ip-filter-mode: rule
  fake-ip-filter: ["RULE-SET,filter,real-ip", "MATCH,fake-ip"]
  nameserver-policy: {"rule-set:policy,policy2": 223.5.5.5}
mihomo:
  tun: {route-address-set: [tun]}
  +rules: ["RULE-SET,line,DIRECT", "AND,((NETWORK,udp),(RULE-SET,nested)),DIRECT"]
sing-box:
  route:
    rules+: [{rule_set: route, action: reject}]
rules: ["MATCH,DIRECT"]
`)
	got := slices.Sorted(maps.Keys(c.ruleSetRefs()))
	if want := []string{"filter", "line", "nested", "policy", "policy2", "route", "tun"}; !slices.Equal(got, want) {
		t.Errorf("used: %v, want %v", got, want)
	}
}

func TestAdoptNodes(t *testing.T) {
	l := &library{}
	out := adoptText(t, l, `mode: rule

# 自建
# 家里和公司的机器
proxies:
  - {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}
  - name: 公司
    type: http
    server: 10.8.0.1
    port: 3128 # 代理端口

proxy-providers:
  # 机场
  airport:
    type: http
    url: https://sub.test/a?token=x
    interval: 3600
    filter: "港|日"
    override:
      additional-prefix: "✈ "
      udp: true
      dialer-proxy: 家宽
    health-check: {enable: true, url: https://cp.test/204}
  friends:
    type: inline
    payload:
      - {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
  mine: {type: http, url: mio://sources/old}
  dev: {type: file, path: ./x.yaml}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽, 公司, DIRECT]}
  - {name: 机场, type: url-test, use: [airport]}

rules:
  - GEOIP,private,家宽
  - MATCH,节点选择
`)
	want := `mode: rule

proxy-providers:
  # 机场
  airport: {type: http, url: mio://sources/n1, dialer-proxy: 家宽}
  friends: {type: http, url: mio://sources/n2}
  mine: {type: http, url: mio://sources/old}
  dev: {type: file, path: ./x.yaml}
  # 自建
  # 家里和公司的机器
  家里: {type: http, url: mio://sources/n3}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽, 公司, DIRECT]}
  - {name: 机场, type: url-test, use: [airport]}

rules:
  - GEOIP,private,家宽
  - MATCH,节点选择
`
	diff(t, out, want)
	wantSources := []source.Spec{
		{Name: "airport", Kind: source.Subscription, URL: "https://sub.test/a?token=x", Interval: 3600, Filter: "港|日",
			Prefix: "✈ ", Set: map[string]bool{"udp": true}},
		{Name: "friends", Kind: source.Nodes, Nodes: "- {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"},
		{Name: "家里", Kind: source.Nodes, Nodes: "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n" +
			"- name: 公司\n  type: http\n  server: 10.8.0.1\n  port: 3128 # 代理端口"},
	}
	if len(l.sources) != len(wantSources) {
		t.Fatalf("sources: %+v", l.sources)
	}
	for i, w := range wantSources {
		if got := l.sources[i].Spec; !reflect.DeepEqual(got, w) {
			t.Errorf("source %d:\n got %+v\nwant %+v", i, got, w)
		}
	}
	// Nodes that moved are named as before.
	c := mustParse(t, out)
	placed := placedNodes(c, map[string][]string{"airport": {"✈ 港"}, "friends": {"朋友"}, "mine": {"旧"}, "家里": {"家宽", "公司"}})
	for _, d := range c.Check(placed) {
		if !strings.Contains(d.Message, "dev") {
			t.Errorf("after adopting: %s", d.Message)
		}
	}
	// The same nodes are the source the library has.
	adoptText(t, l, "proxies:\n  - {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n")
	if len(l.sources) != 3 {
		t.Errorf("sources: %+v", l.sources)
	}
}

func TestAdoptNodesRegroups(t *testing.T) {
	// A group drawing every node of proxies uses the set they became.
	l := &library{}
	out := adoptText(t, l, `proxies:
  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
x-base: &base {type: select, include-all-proxies: true}
proxy-groups:
  - {name: G, <<: *base, filter: a}
  - {name: 家里, type: select, include-all-proxies: true, include-all-providers: true}
rules:
  - MATCH,G
`)
	c := mustParse(t, out)
	if len(c.Proxies) != 0 || len(c.ProxyProviders) != 1 {
		t.Fatalf("adopted:\n%s", out)
	}
	key := c.ProxyProviders[0].Name
	if id, _ := c.ProxyProviders[0].Library(); id != "n1" || key != "家里 2" || l.sources[0].Name != "家里" {
		t.Errorf("provider %+v, source %+v", c.ProxyProviders[0], l.sources[0])
	}
	g := c.Groups[0]
	if g.IncludeAllProxies || !slices.Equal(g.Use, []string{key}) || g.Filter != "a" || g.Type != "select" {
		t.Errorf("group G: %+v\n%s", g, out)
	}
	if h := c.Groups[1]; !h.IncludeAllProviders || len(h.Use) != 0 {
		t.Errorf("group 家里: %+v", h)
	}
}

// Groups draw the same nodes as before when those of proxies become a source
// like any other, and overrides win on Mihomo.
func TestAdoptKeepsMembers(t *testing.T) {
	out := adoptText(t, &library{}, `proxies:
  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-providers:
  机场: {type: http, url: https://sub.test/a, dialer-proxy: 甲, override: {dialer-proxy: 乙}}
  friends: {type: http, url: https://sub.test/b, dialer-proxy: 甲}
proxy-groups:
  - {name: 机场节点, type: select, include-all-providers: true, use: [机场], filter: 港}
  - {name: 自己的, type: select, include-all-proxies: true, use: [friends]}
  - {name: 全部, type: select, include-all: true}
  - {name: 甲, type: select, proxies: [a], include-all-providers: false}
`)
	diff(t, out, `proxy-providers:
  机场: {type: http, url: mio://sources/n1, dialer-proxy: 乙}
  friends: {type: http, url: mio://sources/n2, dialer-proxy: 甲}
  家里: {type: http, url: mio://sources/n3}
proxy-groups:
  - {name: 机场节点, type: select, use: [friends, 机场], filter: 港}
  - {name: 自己的, type: select, use: [friends, 家里]}
  - {name: 全部, type: select, include-all: true}
  - {name: 甲, type: select, proxies: [a], include-all-providers: false}
`)
}

// Sections may be somewhere else, or merged into the config.
func TestAdoptSharedSections(t *testing.T) {
	out := adoptText(t, &library{}, `# 说明

own: &own {unified-delay: true}
providers: &providers
  # 机场
  sub: {type: http, url: https://sub.test/a}
sets: &sets
  ads: {type: http, behavior: domain, url: https://rules.test/ads}
nodes: &nodes [{name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}]
groups: &groups
  - {name: G, type: select, include-all-proxies: true, hidden: true}
mihomo: *own
tcp-concurrent: true
proxies: *nodes
proxy-providers: *providers
rule-providers: *sets
proxy-groups: *groups
rules: ["RULE-SET,ads,REJECT", "MATCH,G"] # 规则
`)
	diff(t, out, `# 说明

mihomo: {unified-delay: true, tcp-concurrent: true}
proxy-providers:
  # 机场
  sub: {type: http, url: mio://sources/n1}
  家里: {type: http, url: mio://sources/n2}
rule-providers:
  ads: {type: http, url: mio://rulesets/s1}
proxy-groups:
  - {name: G, type: select, use: [家里], mihomo: {hidden: true}}
rules: ["RULE-SET,ads,REJECT", "MATCH,G"] # 规则
`)

	out = adoptText(t, &library{}, `# 说明

base: &base
  mode: rule
  tcp-concurrent: true
  proxy-providers:
    # 机场
    sub: {type: http, url: https://sub.test/a}
  rules: ["MATCH,DIRECT"]
<<: *base
# 端口
mixed-port: 7890
`)
	diff(t, out, `# 说明

mode: rule
proxy-providers:
  sub: {type: http, url: mio://sources/n1}
rules: ["MATCH,DIRECT"]
# 端口
mixed-port: 7890
mihomo:
  tcp-concurrent: true
`)
}

func TestAdoptKeepsUnmovableNodes(t *testing.T) {
	for _, text := range []string{
		"proxies:\n  - {name: a, type: direct}\n  - {name: a, type: direct}\n",
		"proxies:\n  - {name: DIRECT, type: direct}\n",
		// One no client could use keeps the others.
		"proxies:\n  - {name: a, type: direct}\n  - {name: b, type: ss}\n",
		"proxies:\n  - {name: a, type: direct}\n  - b\n",
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", override: {up: 10}}\n",
		"proxy-providers:\n  p: {type: inline, payload: [{name: x}]}\n",
		"proxy-providers:\n  p: {type: inline, payload: [x]}\n",
		"proxy-providers:\n  p: {type: http, url: \"mio://sources/\"}\n",
	} {
		if out, err := Adopt([]byte(text), refuse(t)); err != nil || string(out.Text) != text {
			t.Errorf("changed what cannot move: %v\n%s", err, out.Text)
		}
	}
}

func TestUseSources(t *testing.T) {
	refs := []Item[source.Spec]{{ID: "n1", Name: "机场"}, {ID: "n2", Name: "家里"}}
	out, err := UseSources([]byte("# 模板\nproxy-providers: {}\n\nproxy-groups:\n  - {name: 机场, type: select, include-all: true}\n"), refs)
	want := "# 模板\nproxy-providers:\n  机场 2: {type: http, url: mio://sources/n1}\n  家里: {type: http, url: mio://sources/n2}\n\n" +
		"proxy-groups:\n  - {name: 机场, type: select, include-all: true}\n"
	if err != nil || string(out) != want {
		t.Errorf("used: %v\n%s\nwant:\n%s", err, out, want)
	}
	// Sources the config uses already stay as they are.
	out, err = UseSources([]byte("proxy-providers:\n  mine: {type: http, url: mio://sources/n1, dialer-proxy: x}\n"), refs)
	if want := "proxy-providers:\n  mine: {type: http, url: mio://sources/n1, dialer-proxy: x}\n  家里: {type: http, url: mio://sources/n2}\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	// Written as the config writes its own.
	out, err = UseSources([]byte("proxy-providers:\n  mine: { type: http, url: mio://sources/n1 }\n"), refs)
	if want := "proxy-providers:\n  mine: { type: http, url: mio://sources/n1 }\n  家里: { type: http, url: mio://sources/n2 }\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	// A config without providers gets them above the groups.
	out, err = UseSources([]byte("mode: rule\n\n# 策略组\nproxy-groups:\n  - {name: P, type: select, include-all: true}\n"), refs[:1])
	if want := "mode: rule\n\nproxy-providers:\n  机场: {type: http, url: mio://sources/n1}\n\n# 策略组\nproxy-groups:\n  - {name: P, type: select, include-all: true}\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	if out, err := UseSources([]byte("mode: rule\n"), nil); err != nil || string(out) != "mode: rule\n" {
		t.Errorf("nothing to use: %v\n%s", err, out)
	}
	// Those it has stay, wherever they are written.
	for text, want := range map[string]string{
		"p: &p\n  mine: {type: http, url: mio://sources/n1}\nproxy-providers: *p\n":          "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n  家里: {type: http, url: mio://sources/n2}\n",
		"p: &p\n  mine: {type: http, url: mio://sources/n1}\nproxy-providers:\n  <<: *p\n":   "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n  家里: {type: http, url: mio://sources/n2}\n",
		"p: &p\n  proxy-providers:\n    mine: {type: http, url: mio://sources/n1}\n<<: *p\n": "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n  家里: {type: http, url: mio://sources/n2}\n",
	} {
		if out, err := UseSources([]byte(text), refs); err != nil || string(out) != want {
			t.Errorf("%s: %v\n%s", text, err, out)
		}
	}
	if out, err := UseSources([]byte("proxy-providers: [a]\n"), refs); err == nil {
		t.Errorf("replaced what it cannot read:\n%s", out)
	}
}
