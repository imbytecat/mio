package profile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// library is a rule library and a node library kept in memory, which take
// sets and sources that give the same for one another like Mio's.
type library struct {
	sets    []ruleset.Set
	sources []source.Source
}

func (l *library) lib() Library {
	return Library{AddSet: l.add, AddSource: l.addSource, Nodes: "家里"}
}

func (l *library) addSource(spec source.Spec) (string, string, error) {
	spec.Clean()
	if err := spec.Validate(); err != nil {
		return "", "", err
	}
	for _, s := range l.sources {
		if s.Same(spec) {
			return s.ID, s.Name, nil
		}
	}
	base := spec.Name
	for i := 2; slices.ContainsFunc(l.sources, func(s source.Source) bool { return s.Name == spec.Name }); i++ {
		spec.Name = fmt.Sprintf("%s %d", base, i)
	}
	id := fmt.Sprintf("n%d", len(l.sources)+1)
	l.sources = append(l.sources, source.Source{ID: id, Spec: spec})
	return id, spec.Name, nil
}

// refuse is a library that fails the test when anything is added.
func refuse(t *testing.T) Library {
	return Library{
		AddSet: func(spec ruleset.Spec) (string, string, error) {
			t.Fatalf("added a set: %+v", spec)
			return "", "", nil
		},
		AddSource: func(spec source.Spec) (string, string, error) {
			t.Fatalf("added a source: %+v", spec)
			return "", "", nil
		},
	}
}

func (l *library) add(spec ruleset.Spec) (string, string, error) {
	spec.Clean()
	if err := spec.Validate(); err != nil {
		return "", "", err
	}
	for _, s := range l.sets {
		if s.Same(spec) {
			return s.ID, s.Name, nil
		}
	}
	base := spec.Name
	for i := 2; slices.ContainsFunc(l.sets, func(s ruleset.Set) bool { return s.Name == spec.Name }); i++ {
		spec.Name = fmt.Sprintf("%s %d", base, i)
	}
	id := fmt.Sprintf("s%d", len(l.sets)+1)
	l.sets = append(l.sets, ruleset.Set{ID: id, Spec: spec})
	return id, spec.Name, nil
}

func adopt(t *testing.T, l *library, text string) string {
	t.Helper()
	out, err := Adopt([]byte(text), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, string(out))
	for _, d := range c.Check(nil) {
		if d.Fix == FixAdopt {
			t.Errorf("left to adopt: %s", d.Message)
		}
	}
	return string(out)
}

func TestAdoptProviders(t *testing.T) {
	l := &library{}
	out := adopt(t, l, `# 我的配置
mode: rule

rule-providers:

  # 本机与私有网络
  # 无需下载远程规则即可访问本机
  # 和局域网。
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
  odd: {type: http, url: "https://rules.test/odd.txt"}

# 规则
rules:
  - RULE-SET,direct,DIRECT
  - RULE-SET,lan,DIRECT
  - RULE-SET,shared,DIRECT
  - RULE-SET,odd,DIRECT
  - MATCH,DIRECT
`)
	want := `# 我的配置
mode: rule

rule-providers:
  direct: {type: http, url: mio://rulesets/s1}
  lan: {type: http, url: mio://rulesets/s2}
  # 已在库里
  shared: {type: http, url: mio://rulesets/old}
  device: {type: file, behavior: domain, path: ./x.yaml}
  odd: {type: http, url: mio://rulesets/s3}

# 规则
rules:
  - RULE-SET,direct,DIRECT
  - RULE-SET,lan,DIRECT
  - RULE-SET,shared,DIRECT
  - RULE-SET,odd,DIRECT
  - MATCH,DIRECT
`
	if out != want {
		t.Errorf("adopted:\n%s\nwant:\n%s", out, want)
	}
	wantSets := []ruleset.Spec{
		{Name: "本机与私有网络", Note: "无需下载远程规则即可访问本机和局域网。", Kind: ruleset.Manual, Behavior: "classical",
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

	// Adopting again changes nothing and adds nothing.
	again, err := Adopt([]byte(out), refuse(t))
	if err != nil || string(again) != out {
		t.Errorf("adopted twice: %v\n%s", err, again)
	}
}

func TestAdoptRules(t *testing.T) {
	l := &library{}
	out := adopt(t, l, `proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rules:
  # 广告
  - DOMAIN-SUFFIX,ads.test,REJECT
  - DOMAIN-KEYWORD,tracker,REJECT
  - DOMAIN,pixel.test,REJECT # 像素
  # - DOMAIN,off.test,REJECT
  - GEOSITE,category-ads,REJECT

  - IP-CIDR,1.2.3.0/24,Proxy,no-resolve
  - DOMAIN-SUFFIX,proxy.test,Proxy

  - IP-CIDR,5.6.7.0/24,Proxy
  - "DOMAIN-SUFFIX,direct.test,DIRECT"
  - AND,((NETWORK,UDP),(DST-PORT,443)),DIRECT
  - GEOIP,CN,DIRECT
  - DOMAIN-SUFFIX,direct.test,DIRECT
  - MATCH,Proxy
`)
	want := `proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  广告（域名）: {type: http, url: mio://rulesets/s1}
  广告（其他）: {type: http, url: mio://rulesets/s2}
  Proxy 规则（IP 段）: {type: http, url: mio://rulesets/s3}
  Proxy 规则（域名）: {type: http, url: mio://rulesets/s4}
  Proxy 规则（IP 段） 2: {type: http, url: mio://rulesets/s5}
  DIRECT 规则（域名）: {type: http, url: mio://rulesets/s6}
  DIRECT 规则（其他）: {type: http, url: mio://rulesets/s7}
rules:
  # 广告
  - RULE-SET,广告（域名）,REJECT
  - RULE-SET,广告（其他）,REJECT
  # - DOMAIN,off.test,REJECT
  - GEOSITE,category-ads,REJECT

  - RULE-SET,Proxy 规则（IP 段）,Proxy,no-resolve
  - RULE-SET,Proxy 规则（域名）,Proxy
  - RULE-SET,Proxy 规则（IP 段） 2,Proxy
  - RULE-SET,DIRECT 规则（域名）,DIRECT
  - RULE-SET,DIRECT 规则（其他）,DIRECT
  - GEOIP,CN,DIRECT
  - RULE-SET,DIRECT 规则（域名）,DIRECT
  - MATCH,Proxy
`
	if out != want {
		t.Errorf("adopted:\n%s\nwant:\n%s", out, want)
	}
	texts := map[string]string{
		"广告（域名）":           "+.ads.test\npixel.test # 像素",
		"广告（其他）":           "DOMAIN-KEYWORD,tracker",
		"Proxy 规则（IP 段）":   "1.2.3.0/24",
		"Proxy 规则（IP 段） 2": "5.6.7.0/24",
		"DIRECT 规则（域名）":    "+.direct.test",
		"DIRECT 规则（其他）":    "AND,((NETWORK,UDP),(DST-PORT,443))",
	}
	for _, s := range l.sets {
		if want, ok := texts[s.Name]; ok && s.Text != want {
			t.Errorf("%s: %q, want %q", s.Name, s.Text, want)
		}
		if s.Kind != ruleset.Manual {
			t.Errorf("%s: kind %s", s.Name, s.Kind)
		}
	}
	// The same rules again are the set the library has.
	if len(l.sets) != 7 {
		t.Errorf("sets: %+v", l.sets)
	}
}

func TestAdoptReusesSets(t *testing.T) {
	l := &library{}
	out := adopt(t, l, "rules:\n  - DOMAIN,a.test,DIRECT\n  - GEOIP,CN,DIRECT\n  - DOMAIN,a.test,DIRECT\n  - MATCH,DIRECT\n")
	want := "rule-providers:\n  DIRECT 规则: { type: http, url: mio://rulesets/s1 }\n" +
		"rules:\n  - RULE-SET,DIRECT 规则,DIRECT\n  - GEOIP,CN,DIRECT\n  - RULE-SET,DIRECT 规则,DIRECT\n  - MATCH,DIRECT\n"
	if out != want || len(l.sets) != 1 {
		t.Errorf("adopted:\n%s\nsets %+v", out, l.sets)
	}
}

func TestAdoptRewrites(t *testing.T) {
	// Flow collections and aliases cannot be spliced: the config is written
	// again, with every alias spelled out.
	l := &library{}
	out := adopt(t, l, `anchors:
  d: &d {type: http, interval: 86400, behavior: domain}
rule-providers: {cn: {<<: *d, url: "https://rules.test/cn.txt"}}
rules: ["DOMAIN,a.test,DIRECT", "RULE-SET,cn,DIRECT", "MATCH,DIRECT"]
`)
	c := mustParse(t, out)
	got := []string{}
	for _, r := range c.Rules {
		got = append(got, r.Raw)
	}
	if !slices.Equal(got, []string{"RULE-SET,DIRECT 规则,DIRECT", "RULE-SET,cn,DIRECT", "MATCH,DIRECT"}) {
		t.Errorf("rules: %v\n%s", got, out)
	}
	for _, name := range []string{"cn", "DIRECT 规则"} {
		if p := c.RuleProvider(name); p == nil {
			t.Errorf("no provider %s:\n%s", name, out)
		} else if _, ok := p.Library(); !ok {
			t.Errorf("%s not in the library: %+v", name, p)
		}
	}
	if l.sets[0].Spec != (ruleset.Spec{Name: "cn", Kind: ruleset.Remote, Behavior: "domain", URL: "https://rules.test/cn.txt", Interval: 86400}) {
		t.Errorf("merged provider: %+v", l.sets[0].Spec)
	}

	// Aliases into what moves stay valid when spliced.
	out = adopt(t, &library{}, `x-base: &base {type: http, behavior: ipcidr}
rule-providers:
  lan:
    <<: *base
    url: https://rules.test/lan.txt
rules:
  - RULE-SET,lan,DIRECT,no-resolve
  - MATCH,DIRECT
`)
	if !strings.HasPrefix(out, "x-base: &base {type: http, behavior: ipcidr}\nrule-providers:\n  lan: {type: http, url: mio://rulesets/s1}\nrules:\n") {
		t.Errorf("spliced with aliases:\n%s", out)
	}
}

// A profile shared from another Mio writes the sets of its library out,
// named in a comment as the library names them (web/src/components/distribution/share.ts).
func TestAdoptSharedProfile(t *testing.T) {
	l := &library{}
	out := adopt(t, l, `rule-providers:
  # 广告
  # 拦截广告和跟踪
  广告: {type: http, behavior: domain, url: "https://example.com/ads.txt?key=abc", interval: 43200}
  # 公司
  work:
    type: inline
    behavior: classical
    payload:
      - DOMAIN-SUFFIX,corp.example
      - IP-CIDR,10.8.0.0/16,no-resolve
rules:
  - RULE-SET,work,DIRECT
  - RULE-SET,广告,REJECT
  - MATCH,DIRECT
`)
	want := []ruleset.Spec{
		{Name: "广告", Note: "拦截广告和跟踪", Kind: ruleset.Remote, Behavior: "domain", URL: "https://example.com/ads.txt?key=abc", Interval: 43200},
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
	if !strings.Contains(out, "rules:\n  - RULE-SET,work,DIRECT\n  - RULE-SET,广告,REJECT\n") {
		t.Errorf("rules changed:\n%s", out)
	}
}

func TestAdoptKeepsUnmovable(t *testing.T) {
	text := "rule-providers:\n  f: {type: file, path: ./f.yaml, behavior: domain}\nrules:\n  - RULE-SET,f,DIRECT\n  - SUB-RULE,(NETWORK,tcp),x\n  - MATCH,DIRECT\n"
	out, err := Adopt([]byte(text), refuse(t))
	if err != nil || string(out) != text {
		t.Errorf("changed what cannot move: %v\n%s", err, out)
	}
}

func TestTitled(t *testing.T) {
	cases := []struct{ comment, name, note string }{
		{"", "key", ""},
		{"# 名称", "名称", ""},
		{"# ==== 广告 ====\n# 拦截广告", "广告", "拦截广告"},
		{"# Old section\n\n# Stripe\n# Payments and the\n# risk scripts", "Stripe", "Payments and the risk scripts"},
		{"# 这一行太长了，不像一个名字，更像是一段说明文字而已", "key", "这一行太长了，不像一个名字，更像是一段说明文字而已"},
		{"# a, b", "a， b", ""},
	}
	for _, tc := range cases {
		if name, note := titled(tc.comment, "key"); name != tc.name || note != tc.note {
			t.Errorf("%q: %q %q, want %q %q", tc.comment, name, note, tc.name, tc.note)
		}
	}
}

// Rules the panel turned off keep their sets.
func TestRuleSetRefsSeeRulesTurnedOff(t *testing.T) {
	for _, text := range []string{`rules:
  # - RULE-SET,a,DIRECT
  - MATCH,DIRECT
  # - RULE-SET,b,DIRECT # 备注
dns:
  enable: true
`, `rules:
  - RULE-SET,a,DIRECT
  #- RULE-SET, b ,DIRECT
  # 广告
  - MATCH,DIRECT
  # - RULE-SET,b,REJECT
`} {
		c := mustParse(t, "rule-providers:\n  a: {type: http, url: mio://rulesets/a}\n  b: {type: http, url: mio://rulesets/b}\n  c: {type: http, url: mio://rulesets/c}\n"+text)
		got := c.ruleSetRefs()
		if !got["a"] || !got["b"] || got["c"] || len(got) != 2 {
			t.Errorf("%v from\n%s", got, text)
		}
		for _, d := range c.Check(nil) {
			if strings.Contains(d.Message, "没有被任何规则使用") && !strings.Contains(d.Message, " c ") {
				t.Errorf("%s", d.Message)
			}
		}
	}
}

func TestAdoptNodes(t *testing.T) {
	l := &library{}
	out := adopt(t, l, `mode: rule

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
  airport: {type: http, url: mio://sources/n1, dialer-proxy: 家宽}
  friends: {type: http, url: mio://sources/n2}
  mine: {type: http, url: mio://sources/old}
  dev: {type: file, path: ./x.yaml}
  自建: {type: http, url: mio://sources/n3}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽, 公司, DIRECT]}
  - {name: 机场, type: url-test, use: [airport]}

rules:
  - GEOIP,private,家宽
  - MATCH,节点选择
`
	if out != want {
		t.Errorf("adopted:\n%s\nwant:\n%s", out, want)
	}
	wantSources := []source.Spec{
		{Name: "机场", Kind: source.Subscription, URL: "https://sub.test/a?token=x", Interval: 3600, Filter: "港|日",
			Prefix: "✈ ", Set: map[string]bool{"udp": true}},
		{Name: "friends", Kind: source.Nodes, Nodes: "- {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"},
		{Name: "自建", Kind: source.Nodes, Nodes: "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n" +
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
	placed := placedNodes(c, map[string][]string{"airport": {"✈ 港"}, "friends": {"朋友"}, "mine": {"旧"}, "自建": {"家宽", "公司"}})
	for _, d := range c.Check(placed) {
		if !strings.Contains(d.Message, "dev") {
			t.Errorf("after adopting: %s", d.Message)
		}
	}
	// Adopting again changes nothing and adds nothing.
	if again, err := Adopt([]byte(out), refuse(t)); err != nil || string(again) != out {
		t.Errorf("adopted twice: %v\n%s", err, again)
	}
	// The same nodes are the source the library has.
	adopt(t, l, "proxies:\n  - {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n")
	if len(l.sources) != 3 {
		t.Errorf("sources: %+v", l.sources)
	}
}

func TestAdoptNodesRegroups(t *testing.T) {
	// A group drawing every node of proxies uses the set they became.
	l := &library{}
	out := adopt(t, l, `proxies:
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

func TestAdoptKeepsUnmovableNodes(t *testing.T) {
	for _, text := range []string{
		"proxies:\n  - {name: a, type: ss}\n  - {name: a, type: ss}\n",
		"proxies:\n  - {name: DIRECT, type: ss}\n",
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", override: {up: 10}}\n",
		"proxy-providers:\n  p: {type: inline, payload: [{name: x}]}\n",
		"proxy-providers:\n  p: {type: http, url: \"mio://sources/\"}\n",
	} {
		if out, err := Adopt([]byte(text), refuse(t)); err != nil || string(out) != text {
			t.Errorf("changed what cannot move: %v\n%s", err, out)
		}
	}
}

func TestUseSources(t *testing.T) {
	refs := []SourceRef{{"n1", "机场"}, {"n2", "家里"}}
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
}
