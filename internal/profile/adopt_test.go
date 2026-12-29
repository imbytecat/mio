package profile

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// library is a rule library and a node library kept in memory.
type library struct {
	sets    []Item[ruleset.Spec]
	sources []Item[source.Spec]
}

func (l *library) lib() Library {
	set := func(it Item[ruleset.Spec]) Item[ruleset.Spec] {
		it.Spec.Name = it.Name
		it.Spec, it.Key = it.Spec.Keyed(hasKey(l.sets), it.Key)
		return it
	}
	src := func(it Item[source.Spec]) Item[source.Spec] {
		it.Spec.Name = it.Name
		it.Spec, it.Key = it.Spec.Keyed(hasKey(l.sources), it.Key)
		return it
	}
	// Those a test puts in need not have a key.
	for i, it := range l.sets {
		if it.Key == "" {
			l.sets[i] = set(it)
		}
	}
	for i, it := range l.sources {
		if it.Key == "" {
			l.sources[i] = src(it)
		}
	}
	return Library{
		Sets: Shelf[ruleset.Spec]{Items: l.sets, Add: func(wanted, name string, spec ruleset.Spec) (Item[ruleset.Spec], error) {
			it := set(Item[ruleset.Spec]{ID: fmt.Sprintf("s%d", len(l.sets)+1), Key: wanted, Name: name, Spec: spec})
			l.sets = append(l.sets, it)
			return it, it.Spec.Validate()
		}},
		Sources: Shelf[source.Spec]{Items: l.sources, Add: func(wanted, name string, spec source.Spec) (Item[source.Spec], error) {
			it := src(Item[source.Spec]{ID: fmt.Sprintf("n%d", len(l.sources)+1), Key: wanted, Name: name, Spec: spec})
			l.sources = append(l.sources, it)
			return it, it.Spec.Validate()
		}},
		Nodes: "家里",
	}
}

func hasKey[T any](items []Item[T]) func(string) bool {
	return func(key string) bool {
		return slices.ContainsFunc(items, func(it Item[T]) bool { return it.Key == key })
	}
}

// place puts the nodes of the library where a config uses them, and those a
// provider of the config has itself.
func (l *library) place(c *Config) *Placed {
	nodes := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		var list []node.Node
		if id, ok := p.Library(); ok {
			for _, it := range l.sources {
				if it.ID == id {
					// None of them may be left, which the check speaks of.
					own, _ := it.Spec.Local()
					outcomes, _ := it.Spec.Apply(own.Nodes)
					list = node.Given(outcomes)
				}
			}
		}
		for _, own := range p.Payload {
			if own.Err == "" {
				list = append(list, own.Spec)
			}
		}
		if outcomes, err := node.Process(list, p.Processing); err == nil {
			nodes[p.Key] = node.Given(outcomes)
		}
	}
	return c.Place(nodes)
}

// supply gives the rule sets of the library, those of a config for what the
// library would make of them, and small Geo databases.
func (l *library) supply() Sources {
	src := sources(geoBase)
	src.RuleSet = func(p RuleProvider) (*ruleset.Set, error) {
		id, ok := p.Library()
		if !ok {
			spec := ruleset.Spec{Kind: ruleset.Manual, Text: strings.Join(p.Payload, "\n")}
			spec.Clean()
			return spec.Local(), nil
		}
		for _, it := range l.sets {
			if it.ID == id {
				return it.Spec.Local(), nil
			}
		}
		return nil, errors.New("不在规则库中")
	}
	return src
}

// refuse is a library that fails the test when anything is added.
func refuse(t *testing.T) Library {
	return Library{
		Sets: Shelf[ruleset.Spec]{Add: func(_, name string, _ ruleset.Spec) (it Item[ruleset.Spec], err error) {
			t.Fatalf("added the set %s", name)
			return it, nil
		}},
		Sources: Shelf[source.Spec]{Add: func(_, name string, _ source.Spec) (it Item[source.Spec], err error) {
			t.Fatalf("added the source %s", name)
			return it, nil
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
	for _, d := range mustParse(t, string(a.Text)).Place(nil).Check(nothingYet) {
		if d.Fix == FixAdopt {
			t.Errorf("left to adopt: %s", d.Message)
		}
	}
	if again, err := Adopt(a.Text, refuse(t)); err != nil || string(again.Text) != string(a.Text) || len(again.Removed) > 0 {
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
		{Key: "direct", Name: "direct", Kind: ruleset.Manual,
			Text: "# 本机\nDOMAIN-SUFFIX,localhost\nIP-CIDR,127.0.0.0/8,no-resolve # 回环\n\n# 局域网\nIP-CIDR,10.0.0.0/8,no-resolve"},
		{Key: "lan", Name: "lan", Kind: ruleset.Remote, URL: "https://rules.test/Lan.list", Interval: 86400},
		{Key: "odd", Name: "odd", Kind: ruleset.Remote, URL: "https://rules.test/odd.txt"},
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

// The comments of an entry stay when it moves, unless they go along.
func TestAdoptKeepsComments(t *testing.T) {
	l := &library{}
	out := adoptText(t, l, `proxy-providers:
  # 主力
  机场: # 便宜
    type: http
    # 一年一付
    url: https://a.test/sub # 备用地址见邮件
    # interval: 3600

rule-providers:
  广告:
    # 每天更新
    type: inline
    payload:
      # 第一条
      - DOMAIN,a.test

rules:
  - RULE-SET,广告,REJECT
  - MATCH,DIRECT
`)
	diff(t, out, `proxy-providers:
  # 主力
  # 一年一付
  # 备用地址见邮件
  # interval: 3600
  sub: { type: http, url: mio://sources/n1 } # 便宜

rule-providers:
  # 每天更新
  rules: { type: http, url: mio://rulesets/s1 }

rules:
  - RULE-SET,rules,REJECT
  - MATCH,DIRECT
`)
	if want := "# 第一条\nDOMAIN,a.test"; l.sets[0].Spec.Text != want {
		t.Errorf("list %q, want %q", l.sets[0].Spec.Text, want)
	}

	// Also those YAML knows no place for: of entries that are turned off, of
	// an entry on the line of another, behind a key and behind a merge key.
	l = &library{}
	out = adoptText(t, l, `x: &x
  type: select
  timeout: 2000
tun: {enable: true}
# 第零列

geox-url: {mmdb: "https://a.test/mmdb"}
dns:
  enable: true
  cache-algorithm: arc
  # ipv6: false
  # nameserver:
  #   - 1.1.1.1

experimental:
  # quic-go-disable-gso: true

rule-providers:
  # 广告

  ads: {type: inline, payload: [a.test]}
  # 视频

  tv:
    type: inline
    payload: # 手写
      - b.test # 甲
      # - c.test
    # 完
  # old: {type: inline, payload: [d.test]}
proxy-groups:
  - name: A
    <<: *x # 照旧
    proxies: [DIRECT]
    # hidden: true
rules:
  - RULE-SET,ads,REJECT
  # - RULE-SET,tv,A
`)
	diff(t, out, `x: &x
  type: select
  timeout: 2000
tun: {enable: true}
# 第零列

dns:
  enable: true
  cache-algorithm: arc
  # ipv6: false
  # nameserver:
  #   - 1.1.1.1

experimental:
  # quic-go-disable-gso: true

rule-providers:
  # 广告

  ads: {type: http, url: mio://rulesets/s1}
  # 视频

  # 手写
  # 完
  tv: {type: http, url: mio://rulesets/s2}
  # old: {type: inline, payload: [d.test]}
proxy-groups:
  - name: A
    <<: *x # 照旧
    proxies: [DIRECT]
    # hidden: true
rules:
  - RULE-SET,ads,REJECT
  # - RULE-SET,tv,A
`)
	if want := "b.test # 甲\n# - c.test"; l.sets[1].Spec.Text != want {
		t.Errorf("list %q, want %q", l.sets[1].Spec.Text, want)
	}

	// One that starts the file may be about all of it, whatever comes first.
	const title = "# 我的配置\n# 2026 年起\n"
	const shared = "auto: &auto {type: select, lazy: true}\n"
	for first, left := range map[string]string{
		"p: &p {type: http, url: \"https://a.test/x\"}\nproxy-providers:\n  a: *p\n" + shared: "\nproxy-providers:\n  a: {type: http, url: mio://sources/n1}\n" + shared,
		"geox-url: {mmdb: https://a.test/x}\n\n\n" + shared:                                   "\n" + shared,
		"mode: rule\n" + shared: "mode: rule\n" + shared,
	} {
		const group = "proxy-groups:\n  - {name: A, <<: *auto, proxies: [DIRECT]}\n"
		diff(t, adoptText(t, &library{}, title+first+group), title+left+group)
	}
}

// Names too long for the library are cut, with room for a number.
func TestAdoptLongNames(t *testing.T) {
	l, long := &library{}, strings.Repeat("长", 70)
	adoptText(t, l, "rule-providers:\n"+
		"  "+long+"A: {type: inline, behavior: domain, payload: [a.com]}\n"+
		"  "+long+"B: {type: inline, behavior: domain, payload: [b.com]}\n"+
		"rules: [\"RULE-SET,"+long+"A,DIRECT\", \"RULE-SET,"+long+"B,DIRECT\"]\n")
	want := []string{strings.Repeat("长", 64), strings.Repeat("长", 62) + " 2"}
	var got []string
	for _, set := range l.sets {
		got = append(got, set.Name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("names: %q", got)
	}
}

func TestAdoptRewrites(t *testing.T) {
	// A config on one line is written anew.
	l := &library{}
	out := adoptText(t, l, `{rule-providers: {cn: {type: http, behavior: domain, url: "https://rules.test/cn.txt"}}, rules: ["RULE-SET,cn,DIRECT", "MATCH,DIRECT"]}`)
	diff(t, out, `rule-providers:
  cn: {type: http, url: mio://rulesets/s1}
rules:
  - "RULE-SET,cn,DIRECT"
  - "MATCH,DIRECT"
`)

	// So are line ends, and what is written the way YAML asks for.
	l = &library{}
	out = adoptText(t, l, "\ufeffmode: rule # 模式\r\nproxy-providers:\r\n  a: {type: file, url: 'https://a.test/?a=1', path: \"x y\"}\r\n  b: {type: http, url: 'https://b.test/?b=1'}\r\n")
	diff(t, out, `mode: rule # 模式
proxy-providers:
  a: {type: file, url: 'https://a.test/?a=1', path: "x y"}
  b: {type: http, url: mio://sources/n1}
`)
	if want := "https://b.test/?b=1"; l.sources[0].Spec.URL != want {
		t.Errorf("address %q, want %q", l.sources[0].Spec.URL, want)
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
	if l.sets[0].Spec != (ruleset.Spec{Key: "lan", Name: "lan", Kind: ruleset.Remote, URL: "https://rules.test/lan.txt", Interval: 60}) {
		t.Errorf("merged provider: %+v", l.sets[0].Spec)
	}

	// Nor does what was shared get lost that nothing uses yet.
	out = adoptText(t, &library{}, `# 备用的写法
spare: &spare
  # 慢一点
  interval: 600
auto: &auto {type: select, filter: 港}
more: &more {<<: *auto, exclude-filter: 日}
inside: {one: &one 1, two: *auto}
rule-providers:
  a: &a {type: http, behavior: domain, url: "https://rules.test/a.txt"}
experimental:
  x: *a
proxy-groups:
  - {name: G, <<: *auto, proxies: [DIRECT]}
`)
	diff(t, out, `# 备用的写法
spare: &spare
  # 慢一点
  interval: 600
auto: &auto {type: select, filter: 港}
more: &more {<<: *auto, exclude-filter: 日}
inside: {one: &one 1, two: *auto}
rule-providers:
  a: {type: http, url: mio://rulesets/s1}
experimental:
  x: {type: http, behavior: domain, url: "https://rules.test/a.txt"}
proxy-groups:
  - {name: G, <<: *auto, proxies: [DIRECT]}
`)

	// Something else says the same as what moved: it is written out there.
	out = adoptText(t, &library{}, `rule-providers:
  a: &a {type: http, behavior: domain, url: "https://rules.test/a.txt"}
experimental:
  x: *a # 备用
`)
	diff(t, out, `rule-providers:
  a: {type: http, url: mio://rulesets/s1}
experimental:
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
// what the library says about them (web/src/components/profiles/share.ts).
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
		{Key: "ads", Name: "广告拦截", Note: "拦截广告和跟踪", Kind: ruleset.Remote, URL: "https://example.com/ads.txt?key=abc", Interval: 43200},
		{Key: "work", Name: "公司", Kind: ruleset.Manual, Text: "DOMAIN-SUFFIX,corp.example\nIP-CIDR,10.8.0.0/16,no-resolve"},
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
  ads: {type: http, url: mio://rulesets/s1}
  work: {type: http, url: mio://rulesets/s2}
rules:
  # 这里的注释不是标题
  - name: 直连
    rules:
      - RULE-SET,work,DIRECT # 内网
  - RULE-SET,ads,REJECT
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

  # 流媒体
  # - DOMAIN-SUFFIX,video.test,DIRECT
  - DOMAIN-SUFFIX,music.test,DIRECT

  # - DOMAIN-SUFFIX,tv.test,DIRECT
  - DOMAIN-SUFFIX,radio.test,DIRECT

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

  - name: 流媒体
    rules:
      # - DOMAIN-SUFFIX,video.test,DIRECT
      - DOMAIN-SUFFIX,music.test,DIRECT

      # - DOMAIN-SUFFIX,tv.test,DIRECT
      - DOMAIN-SUFFIX,radio.test,DIRECT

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

// Rules that are commented out are in the groups they would be in without that.
func TestImportGroupsRulesThatAreOff(t *testing.T) {
	diff(t, importText(t, &library{}, `rules:
  # - DOMAIN,zero.test,DIRECT
  # 广告
  - DOMAIN,ad.test,REJECT
  # - DOMAIN,ad2.test,REJECT
  # 国内
  - DOMAIN,cn.test,DIRECT
  # - DOMAIN,cn2.test,DIRECT

  # - DOMAIN,cn3.test,DIRECT

  # 电报
  # - DOMAIN,t.test,PROXY

  # 公司
  - DOMAIN,work.test,DIRECT
  # - DOMAIN,work2.test,DIRECT

  # 这一行太长了，不像一个名字，更像是一段说明文字而已，所以保持原样
  - DOMAIN,other.test,DIRECT

  # 游戏
  - DOMAIN,game.test,DIRECT
  # - DOMAIN,game2.test,DIRECT
  # 其余的
  - MATCH,DIRECT
`), `rules:
  # - DOMAIN,zero.test,DIRECT
  - name: 广告
    rules:
      - DOMAIN,ad.test,REJECT
      # - DOMAIN,ad2.test,REJECT
  - name: 国内
    rules:
      - DOMAIN,cn.test,DIRECT
      # - DOMAIN,cn2.test,DIRECT

      # - DOMAIN,cn3.test,DIRECT

  # 电报
  # - DOMAIN,t.test,PROXY

  - name: 公司
    rules:
      - DOMAIN,work.test,DIRECT
      # - DOMAIN,work2.test,DIRECT

  # 这一行太长了，不像一个名字，更像是一段说明文字而已，所以保持原样
  - DOMAIN,other.test,DIRECT

  - name: 游戏
    rules:
      - DOMAIN,game.test,DIRECT
      # - DOMAIN,game2.test,DIRECT
  # 其余的
  - MATCH,DIRECT
`)
	diff(t, importText(t, &library{}, `rules:
  # 广告
  # - 'DOMAIN,ad.test,REJECT'
  - 'DOMAIN,ad2.test,REJECT'
  # - "DOMAIN,ad3.test,REJECT"
  # 国内
  - 'DOMAIN,cn.test,DIRECT'
`), `rules:
  - name: 广告
    rules:
      # - 'DOMAIN,ad.test,REJECT'
      - 'DOMAIN,ad2.test,REJECT'
      # - "DOMAIN,ad3.test,REJECT"
  - name: 国内
    rules:
      - 'DOMAIN,cn.test,DIRECT'
`)
	diff(t, importText(t, &library{}, "rules:\n  # 国内\n  - DOMAIN,cn.test,DIRECT\n  # - DOMAIN,cn2.test,DIRECT\n  # 完\n"),
		"rules:\n  - name: 国内\n    rules:\n      - DOMAIN,cn.test,DIRECT\n      # - DOMAIN,cn2.test,DIRECT\n  # 完\n")
}

func TestAdoptKeepsUnmovable(t *testing.T) {
	text := "rule-providers:\n  f: {type: file, path: ./f.yaml, behavior: domain}\nrules:\n  - RULE-SET,f,DIRECT\n  - SUB-RULE,(NETWORK,tcp),x\n  - MATCH,DIRECT\n"
	out, err := Adopt([]byte(text), refuse(t))
	if err != nil || string(out.Text) != text {
		t.Errorf("changed what cannot move: %v\n%s", err, out.Text)
	}
}

func TestHeading(t *testing.T) {
	cases := []struct {
		comment string
		title
	}{
		{"", title{}},
		{"\n", title{}},
		{"#\n", title{}},
		{"# ------\n", title{}},
		{"# 名称\n", title{name: "名称"}},
		{"# ==== 广告 ====\n# 拦截广告\n", title{name: "广告", note: "拦截广告"}},
		{"\n# ------\n# 广告\n# ------\n#\n# 拦截广告\n", title{name: "广告", note: "拦截广告", above: "\n"}},
		{"\n# Old section\n\n# Stripe\n# Payments and the\n# risk scripts\n",
			title{name: "Stripe", note: "Payments and the risk scripts", above: "\n# Old section\n\n"}},
		// Also with a blank line below it, and with what is drawn there.
		{"\n# 名称\n\n", title{name: "名称", above: "\n"}},
		{"# 名称\n\n# ------\n", title{name: "名称"}},
		{"# 这一行太长了，不像一个名字，更像是一段说明文字而已\n", title{}},
		{"\n# 这一行太长了，不像一个名字，更像是一段说明文字而已\n", title{apart: true}},
		{"# a, b\n", title{name: "a, b"}},
		// Rules that are commented out are no words about the others.
		{"#DOMAIN,a.test,DIRECT\n", title{}},
		{"\n# - DOMAIN,a.test,DIRECT\n", title{}},
		{"\n# 名称\n# 说明\n\n# - DOMAIN,a.test,DIRECT\n\n# DOMAIN,b.test,DIRECT\n",
			title{name: "名称", note: "说明", above: "\n", below: "# - DOMAIN,a.test,DIRECT\n# DOMAIN,b.test,DIRECT\n"}},
		// They have comments of their own, and what is long is about a few.
		{"# 广告\n# - DOMAIN,a.test,REJECT\n# 国内\n# - DOMAIN,b.test,DIRECT\n",
			title{name: "国内", above: "# 广告\n# - DOMAIN,a.test,REJECT\n", below: "# - DOMAIN,b.test,DIRECT\n"}},
		{"# 国内\n# - DOMAIN,a.test,DIRECT\n# 这一行太长了，不像一个名字，更像是一段说明文字而已\n",
			title{name: "国内", below: "# - DOMAIN,a.test,DIRECT\n# 这一行太长了，不像一个名字，更像是一段说明文字而已\n"}},
		{"# 国内\n# - DOMAIN,a.test,DIRECT\n\n# 这一行太长了，不像一个名字，更像是一段说明文字而已\n", title{apart: true}},
		// As they are written in a list, also for other apps.
		{"# - \"DOMAIN,a.test,DIRECT\"\n#- 'DOMAIN,b.test,DIRECT' # 说明\n# - URL-REGEX,^a,REJECT\n", title{}},
		{"# - 广告\n", title{name: "广告"}},
		{"# AI, 流媒体\n", title{name: "AI, 流媒体"}},
	}
	for _, tc := range cases {
		if got := heading(tc.comment); got != tc.title {
			t.Errorf("%q: %+v, want %+v", tc.comment, got, tc.title)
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
  sniffed: {type: http, url: mio://rulesets/i}
  unused: {type: http, url: mio://rulesets/h}
dns:
  fake-ip-filter-mode: rule
  fake-ip-filter: ["RULE-SET,filter,real-ip", "MATCH,fake-ip"]
  nameserver-policy: {"rule-set:policy,policy2": 223.5.5.5}
sniffer: {skip-src-address: ["rule-set:sniffed"]}
tun: {route-address-set: [tun], route-exclude-address-set: [route]}
sub-rules: {some: ["RULE-SET,line,DIRECT", "AND,((NETWORK,udp),(RULE-SET,nested)),DIRECT"]}
rules: ["MATCH,DIRECT"]
`)
	got := slices.Sorted(maps.Keys(c.ruleSetRefs()))
	if want := []string{"filter", "line", "nested", "policy", "policy2", "route", "sniffed", "tun"}; !slices.Equal(got, want) {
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
    health-check: {enable: true, url: https://cp.test/204, interval: 600, lazy: false}
  friends:
    type: inline
    payload:
      - {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
  mine: {type: http, url: mio://sources/old}
  dev: {type: file, path: ./x.yaml}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽, " 公司 ", DIRECT]}
  - {name: 机场, type: url-test, use: [airport]}
  - {name: 自己测, type: fallback, include-all: true, url: https://own.test, interval: 60}

rules:
  - GEOIP,private,家宽
  - MATCH,节点选择
`)
	want := `mode: rule

proxy-providers:
  # 自建
  # 家里和公司的机器
  nodes: {type: http, url: mio://sources/n3}
  # 机场
  airport: {type: http, url: mio://sources/n1, dialer-proxy: 家宽}
  friends: {type: http, url: mio://sources/n2}
  mine: {type: http, url: mio://sources/old}
  dev: {type: file, path: ./x.yaml}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽, "公司", DIRECT]}
  - {name: 机场, type: url-test, use: [airport], url: https://cp.test/204, interval: 600, lazy: false}
  - {name: 自己测, type: fallback, include-all: true, url: https://own.test, interval: 60, lazy: false}

rules:
  - GEOIP,private,家宽
  - MATCH,节点选择
`
	diff(t, out, want)
	wantSources := []source.Spec{
		{Key: "airport", Name: "airport", Kind: source.Subscription, URL: "https://sub.test/a?token=x", Interval: 3600,
			Processing: node.Processing{Filter: "港|日", ExcludeFilter: node.Notices, Prefix: "✈ ", Set: map[string]bool{"udp": true}}},
		{Key: "friends", Name: "friends", Kind: source.Nodes, Nodes: "- {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"},
		{Key: "nodes", Name: "家里", Kind: source.Nodes, Nodes: "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n" +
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
	placed := placedNodes(c, map[string][]string{"airport": {"✈ 港"}, "friends": {"朋友"}, "mine": {"旧"}, "nodes": {"家宽", "公司"}})
	for _, d := range placed.Check(nothingYet) {
		if !strings.Contains(d.Message, "dev") {
			t.Errorf("after adopting: %s", d.Message)
		}
	}
	// The same nodes are the source the library has.
	adoptText(t, l, "proxies:\n  - {name: 朋友, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n")
	if len(l.sources) != 3 {
		t.Errorf("sources: %+v", l.sources)
	}

	// The comment behind the key says what the nodes are, wherever they start.
	for _, nodes := range []string{
		"proxies: # 朋友的\n  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n",
		"proxies: [{name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}] # 朋友的\n",
	} {
		l := &library{}
		diff(t, adoptText(t, l, "# 节点\n"+nodes), `# 节点
proxy-providers:
  # 朋友的
  nodes: {type: http, url: mio://sources/n1}
`)
		if want := "- {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"; l.sources[0].Spec.Nodes != want {
			t.Errorf("nodes: %q", l.sources[0].Spec.Nodes)
		}
	}
}

// The first section of providers has the place and the title of the nodes it
// has now. Nodes that come later have a title of their own among them.
func TestAdoptNodesUnderTitles(t *testing.T) {
	const nodes = "proxies:\n  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n"
	const settings = "mode: rule\n\n"
	const groups = "\n# ---- 策略组 ----\nproxy-groups:\n  - {name: G, type: select, include-all: true}\n"
	l := &library{}
	once := adoptText(t, l, settings+"# ---- 节点 ----\n"+nodes+groups)
	diff(t, once, settings+`# ---- 节点 ----
proxy-providers:
  nodes: {type: http, url: mio://sources/n1}
`+groups)
	more := strings.ReplaceAll(nodes, "a, type", "b, type")
	diff(t, adoptText(t, l, strings.Replace(once, "\n# ---- 策略组", "\n# 朋友的\n"+more+"\n# ---- 策略组", 1)), settings+`# ---- 节点 ----
proxy-providers:
  # 朋友的
  nodes-2: {type: http, url: mio://sources/n2}
  nodes: {type: http, url: mio://sources/n1}
`+groups)
	// Below the groups as well.
	l = &library{}
	diff(t, adoptText(t, l, strings.TrimPrefix(groups, "\n")+"\n# 节点\n"+nodes), strings.TrimPrefix(groups, "\n")+`
# 节点
proxy-providers:
  nodes: {type: http, url: mio://sources/n1}
`)
}

// Nodes the config has already do not come twice, however often they are
// pasted.
func TestAdoptNodesAgain(t *testing.T) {
	const nodes = "proxies:\n  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n"
	l := &library{}
	rest := "proxy-groups:\n  - {name: G, type: select, include-all: true}\n"
	once := adoptText(t, l, nodes+rest)
	diff(t, adoptText(t, l, nodes+once), once)
	// A part of them, or under other names, they are something else.
	some := strings.Replace(once, "mio://sources/n1", "mio://sources/n1, filter: b", 1)
	diff(t, adoptText(t, l, nodes+some), strings.Replace(some, "proxy-providers:\n", "proxy-providers:\n  nodes-2: {type: http, url: mio://sources/n1}\n", 1))
	if len(l.sources) != 1 {
		t.Errorf("sources: %+v", l.sources)
	}
}

// A subscription the library has is that one, whether or not it leaves out
// what new ones do.
// What the library has already need not have the comments of a config that
// brings the same.
func TestAdoptKnownKeepsComments(t *testing.T) {
	const a, b = "{name: A, type: ss, server: a.example, port: 1, cipher: none, password: x}", "{name: B, type: ss, server: b.example, port: 1, cipher: none, password: x}"
	l := &library{
		sources: []Item[source.Spec]{{ID: "n1", Name: "家里", Spec: source.Spec{Name: "家里", Kind: source.Nodes, Nodes: "- " + a}},
			{ID: "n2", Name: "公司", Spec: source.Spec{Name: "公司", Kind: source.Nodes, Nodes: "- " + b + " # 别动"}}},
		sets: []Item[ruleset.Spec]{{ID: "s1", Name: "广告", Spec: ruleset.Spec{Name: "广告", Kind: ruleset.Manual, Text: "DOMAIN,ads.test # 已知"}}},
	}
	proxies := `
# 我的节点
proxies: # 都在这里
  # 客厅
  - ` + a + ` # 家里的
  #
  # - ` + b + `
`
	text := `mode: rule
` + proxies + `
proxy-providers:
  office:
    type: inline
    payload:
      # 二楼
      - ` + b + ` # 别动
rule-providers:
  ads:
    type: inline
    behavior: classical
    payload:
      # 只有一条
      - DOMAIN,ads.test # 已知
      # - DOMAIN,more.test
rules: ["RULE-SET,ads,REJECT", "MATCH,DIRECT"]
`
	once := adoptText(t, l, text)
	diff(t, once, `mode: rule

proxy-providers:
  # 我的节点
  # 都在这里
  # 客厅
  # 家里的
  # - `+b+`
  nodes: {type: http, url: mio://sources/n1}
  # 二楼
  office: {type: http, url: mio://sources/n2}
rule-providers:
  # 只有一条
  # - DOMAIN,more.test
  ads: {type: http, url: mio://rulesets/s1}
rules: ["RULE-SET,ads,REJECT", "MATCH,DIRECT"]
`)
	// Those that are pasted again are there already.
	diff(t, adoptText(t, l, once+proxies), once)
	diff(t, adoptText(t, l, once+strings.Replace(proxies, "客厅", "阳台", 1)), strings.Replace(once, "  nodes:", "  # 阳台\n  nodes:", 1))
	if len(l.sources) != 2 || len(l.sets) != 1 {
		t.Errorf("added: %+v %+v", l.sources, l.sets)
	}
}

// What stays keeps its look, also when a config ends in the middle of a text.
func TestAdoptWithoutLastLineBreak(t *testing.T) {
	diff(t, adoptText(t, &library{}, "geox-url: {asn: x}\nmode:   rule\ntls:\n  certificate: |\n    A\n    B"),
		"mode:   rule\ntls:\n  certificate: |\n    A\n    B\n")
	const tidy = "mode:   rule"
	diff(t, adoptText(t, &library{}, tidy), tidy)
}

// What counts of a payload is what the library makes of it, such as the rules
// next to each other of a list that has lost its line breaks.
func TestAdoptPayloadOnOneLine(t *testing.T) {
	l := &library{}
	diff(t, adoptText(t, l, "rule-providers:\n  a: {type: inline, payload: [\"DOMAIN,a.test DOMAIN,b.test\"]}\n"),
		"rule-providers:\n  a: {type: http, url: mio://rulesets/s1}\n")
	if got, want := l.sets[0].Spec.Text, "DOMAIN,a.test\nDOMAIN,b.test"; got != want {
		t.Errorf("list %q, want %q", got, want)
	}
}

func TestAdoptKnownSubscription(t *testing.T) {
	l := &library{sources: []Item[source.Spec]{{ID: "old", Name: "机场", Spec: source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://sub.test/a"}}}}
	out := adoptText(t, l, `proxy-providers:
  一: {type: http, url: "https://sub.test/a"}
  二: {type: http, url: "https://sub.test/a", exclude-filter: 美}
`)
	diff(t, out, `proxy-providers:
  sub: {type: http, url: mio://sources/old}
  sub-2: {type: http, url: mio://sources/n2}
`)
	if len(l.sources) != 2 || l.sources[1].Spec.ExcludeFilter != "美" {
		t.Errorf("sources: %+v", l.sources)
	}
}

// Whoever moves a config may not know of everything in the library.
func TestAdoptLeavesHidden(t *testing.T) {
	const url = "https://airport.example/sub"
	l := &library{
		sources: []Item[source.Spec]{{ID: "n1", Name: "机场", Spec: source.Spec{Name: "机场", Kind: source.Subscription, URL: url}, Hidden: true}},
		sets:    []Item[ruleset.Spec]{{ID: "s1", Name: "广告", Spec: ruleset.Spec{Name: "广告", Kind: ruleset.Manual, Text: "DOMAIN,ads.test"}, Hidden: true}},
	}
	text := adoptText(t, l, "proxy-providers:\n  机场: {type: http, url: '"+url+"'}\nrule-providers:\n  广告: {type: inline, behavior: classical, payload: ['DOMAIN,ads.test']}\n")
	if !strings.Contains(text, "mio://sources/n2") || !strings.Contains(text, "mio://rulesets/s2") || l.sources[1].Name != "机场 2" || l.sets[1].Name != "广告 2" {
		t.Errorf("%+v %+v\n%s", l.sources, l.sets, text)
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
	key := c.ProxyProviders[0].Key
	if id, _ := c.ProxyProviders[0].Library(); id != "n1" || key != "nodes" || l.sources[0].Name != "家里" {
		t.Errorf("provider %+v, source %+v", c.ProxyProviders[0], l.sources[0])
	}
	g := c.Groups[0]
	if g.AllProxies || !slices.Equal(g.Use, []string{key}) || g.Filter != "a" || g.Type != "select" {
		t.Errorf("group G: %+v\n%s", g, out)
	}
	if h := c.Groups[1]; !h.All || len(h.Use) != 0 || !strings.Contains(out, "{name: 家里, type: select, include-all: true}") {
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
	// Its own nodes come first, as on Mihomo.
	diff(t, out, `proxy-providers:
  nodes: {type: http, url: mio://sources/n3}
  sub: {type: http, url: mio://sources/n1, dialer-proxy: 乙}
  friends: {type: http, url: mio://sources/n2, dialer-proxy: 甲}
proxy-groups:
  - {name: 机场节点, type: select, use: [sub, friends], filter: 港}
  - {name: 自己的, type: select, use: [nodes, friends]}
  - {name: 全部, type: select, include-all: true}
  - {name: 甲, type: select, proxies: [a]}
`)
	// Without nodes of its own, a config draws them all from its providers.
	out = adoptText(t, &library{}, `proxy-providers:
  机场: {type: http, url: https://sub.test/a}
proxy-groups:
  - {name: 一, type: select, include-all: false, include-all-providers: true, filter: 港}
  - {name: 二, type: select, use: [机场], include-all-proxies: true}
  - {name: 三, type: select, include-all-proxies: true}
`)
	diff(t, out, `proxy-providers:
  sub: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: 一, type: select, include-all: true, filter: 港}
  - {name: 二, type: select, use: [sub]}
  - {name: 三, type: select, proxies: [DIRECT]}
`)
	// With nothing to draw from at all, it takes what there will be.
	out = adoptText(t, &library{}, "proxy-groups:\n  - {name: 一, type: select, include-all-proxies: true}\n")
	diff(t, out, "proxy-groups:\n  - {name: 一, type: select, include-all: true}\n")
}

// The key that says what several did has the comments of all of them.
func TestAdoptKeepsCommentsOfGroups(t *testing.T) {
	out := adoptText(t, &library{}, `proxies:
  - {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-providers:
  机场: {type: http, url: https://sub.test/a}
proxy-groups:
  - name: 一
    type: select
    # 所有机场
    include-all-providers: true # 自动加入
    filter: 港
  - name: 二
    type: select
    use: [机场] # 主力
    # 和自己的
    include-all-proxies: true # 备用
    url: https://a.test
  - name: 三
    type: select
    include-all-proxies: true # 自己的
    # 机场的
    include-all-providers: true
`)
	diff(t, out, `proxy-providers:
  nodes: {type: http, url: mio://sources/n2}
  sub: {type: http, url: mio://sources/n1}
proxy-groups:
  - name: 一
    type: select
    # 所有机场
    use: [sub] # 自动加入
    filter: 港
  - name: 二
    type: select
    # 和自己的
    # 备用
    use: [nodes, sub] # 主力
    url: https://a.test
  - name: 三
    type: select
    # 机场的
    include-all: true # 自己的
`)
}

// What groups share goes on without the keys that draw nothing, together with
// what is said about it. Nothing is left of what only had those.
func TestAdoptKeepsWhatGroupsShare(t *testing.T) {
	out := adoptText(t, &library{}, `base: &base
  # 自己的节点
  include-all-proxies: true
  # 切换阈值
  tolerance: 50
all: &all {include-all-proxies: true}
proxy-providers:
  机场: {type: http, url: https://sub.test/a}
proxy-groups:
  - name: 一
    type: url-test
    # 共用的设置
    <<: *base # 见上
    use: [机场]
  - {name: 二, type: url-test, <<: *base}
  - name: 三
    type: select
    # 所有节点
    <<: *all
    use: [机场]
  - {name: 四, type: url-test, <<: [*all, *base], use: [机场]}
`)
	diff(t, out, `base: &base
  # 切换阈值
  tolerance: 50
proxy-providers:
  sub: {type: http, url: mio://sources/n1}
proxy-groups:
  - name: 一
    type: url-test
    # 共用的设置
    <<: *base # 见上
    use: [sub]
  - {name: 二, type: url-test, proxies: [DIRECT], <<: *base}
  - name: 三
    type: select
    use: [sub]
  - {name: 四, type: url-test, <<: [*base], use: [sub]}
`)
	// Others need it the way it is, so the group has what it says itself.
	out = adoptText(t, &library{}, `base: &base {include-all-proxies: true, interval: 60, lazy: false}
proxy-providers:
  机场: {type: http, url: https://sub.test/a, health-check: {<<: *base, enable: true, url: https://cp.test/204}}
proxy-groups:
  - name: 一
    type: url-test
    # 共用的设置
    <<: *base # 见上
    use: [机场]
`)
	diff(t, out, `proxy-providers:
  sub: {type: http, url: mio://sources/n1}
proxy-groups:
  - name: 一
    type: url-test
    # 共用的设置
    # 见上
    interval: 60
    lazy: false
    use: [sub]
    url: https://cp.test/204
`)
}

// Sections may be somewhere else, or merged into the config.
func TestAdoptSharedSections(t *testing.T) {
	out := adoptText(t, &library{}, `# 说明

providers: &providers
  # 机场
  sub: {type: http, url: https://sub.test/a}
sets: &sets
  ads: {type: http, behavior: domain, url: https://rules.test/ads}
nodes: &nodes [{name: a, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}]
groups: &groups
  - {name: G, type: select, include-all-proxies: true, hidden: true}
proxies: *nodes
proxy-providers: *providers
rule-providers: *sets
proxy-groups: *groups
rules: ["RULE-SET,ads,REJECT", "MATCH,G"] # 规则
`)
	diff(t, out, `# 说明

proxy-providers:
  nodes: {type: http, url: mio://sources/n2}
  # 机场
  sub: {type: http, url: mio://sources/n1}
rule-providers:
  ads: {type: http, url: mio://rulesets/s1}
proxy-groups:
  - {name: G, type: select, use: [nodes], hidden: true}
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
tcp-concurrent: true
proxy-providers:
  sub: {type: http, url: mio://sources/n1}
rules: ["MATCH,DIRECT"]
# 端口
mixed-port: 7890
`)
}

// What a provider sets for the place a config is used in stays with the config,
// as other configs can share the source.
func TestAdoptExtraSettings(t *testing.T) {
	l := &library{}
	out := adoptText(t, l, `proxy-providers:
  # 机场
  airport:
    type: http
    url: https://sub.test/a
    override:
      additional-prefix: "✈ "
      ip-version: ipv4-prefer # 家里的 IPv6 不稳定
      up: 100 Mbps
      skip-cert-verify: false
rules: ["MATCH,DIRECT"]
`)
	diff(t, out, `proxy-providers:
  # 机场
  # 家里的 IPv6 不稳定
  airport: {type: http, url: mio://sources/n1, override: {ip-version: ipv4-prefer, up: 100 Mbps}}
rules: ["MATCH,DIRECT"]
`)
	want := node.Processing{Prefix: "✈ ", ExcludeFilter: node.Notices, Set: map[string]bool{"skip-cert-verify": false}}
	if got := l.sources[0].Spec.Processing; !got.Same(want) {
		t.Errorf("in the library: %+v, want %+v", got, want)
	}
}

func TestAdoptKeepsUnmovableNodes(t *testing.T) {
	for _, text := range []string{
		"proxies:\n  - {name: DIRECT, type: direct}\n",
		"proxies:\n  - {name: b, type: ss}\nproxy-groups:\n  - {name: G, type: select, include-all-proxies: true}\n",
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", override: {up: fast}}\n",
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", override: {override-expr: [\"name = 'x'\"]}}\n",
		"proxy-providers:\n  p: {type: inline, payload: [{name: x}]}\n",
		"proxy-providers:\n  p: {type: inline, payload: [x]}\n",
		"proxy-providers:\n  p: {type: http, url: \"mio://sources/\"}\n",
		// Nor can one that would lose what it says.
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", filter: [港, 日]}\n",
		"proxy-providers:\n  p: {type: http, url: \"https://a.test/sub\", override: 港}\n",
	} {
		if out, err := Adopt([]byte(text), refuse(t)); err != nil || string(out.Text) != text {
			t.Errorf("changed what cannot move: %v\n%s", err, out.Text)
		}
	}
}

// Subscriptions move with the way to test their nodes, whether or not any node
// of the config does.
func TestAdoptHealthChecksWithoutNodes(t *testing.T) {
	const providers = `proxy-providers:
  A: {type: http, url: "https://a.test/sub", health-check: {enable: true, url: https://cp.test/204, interval: 60}}
  B: {type: http, url: "https://b.test/sub"}
proxy-groups:
`
	for _, tt := range []struct{ proxies, group, want string }{
		{"", "include-all-providers: true", "include-all: true, "},
		{"  - {name: x, type: gone}\n", "include-all-providers: true", "use: [A, B], "},
		{"  - {name: x, type: gone}\n", "include-all-providers: true, include-all-proxies: true", "include-all: true, "},
		{"  - {name: x, type: gone}\n", "include-all-providers: true, include-all-proxies: false", "use: [A, B], "},
		// What it draws from there has no name yet.
		{"  - {name: x, type: gone}\n", "use: [A], include-all-proxies: true", "use: [A], include-all-proxies: true, "},
		{"  - {name: x, type: gone}\n", "use: [A], include-all-proxies: false", "use: [A], "},
		{"  - {name: x, type: gone}\n", "use: [B]", "use: [B]"},
	} {
		if tt.proxies != "" {
			tt.proxies = "proxies:\n" + tt.proxies
		}
		out, err := Adopt([]byte(tt.proxies+providers+"  - {name: G, type: url-test, "+tt.group+"}\n"), (&library{}).lib())
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(tt.want, ", ") {
			tt.want += "url: https://cp.test/204, interval: 60"
		}
		diff(t, string(out.Text), tt.proxies+`proxy-providers:
  A: {type: http, url: mio://sources/n1}
  B: {type: http, url: mio://sources/n2}
proxy-groups:
  - {name: G, type: url-test, `+tt.want+"}\n")
	}
}

// Nodes nobody could use do not keep the others from moving.
// Nodes may be given by the links they are shared by.
func TestAdoptLinks(t *testing.T) {
	l := &library{}
	out, err := Adopt([]byte(`proxies:
  # 家里
  - trojan://pw@a.test:443?sni=b.test#%E5%AE%B6 # 备用
  - {name: B, type: ss, server: b.test, port: 1, cipher: none, password: x}
  - "ss://bm9uZTpwdw==@[2001:db8::1]:8388#C D"
  - trojan://a.test:443#E
  - https://a.test/sub?token=secret
  - trojan://pw@a.test:443#F trojan://pw@b.test:443#G
proxy-providers:
  in: {type: inline, payload: ["socks5://c.test:1080#S"]}
proxy-groups:
  - {name: X, type: select, proxies: [家, B, C D], use: [in]}
rules: ["MATCH,X"]
`), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	want := `proxies:
  - trojan://a.test:443#E
  - https://a.test/sub?token=secret
  - trojan://pw@a.test:443#F trojan://pw@b.test:443#G
proxy-providers:
  nodes: {type: http, url: mio://sources/n2}
  in: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: X, type: select, proxies: [家, B, C D], use: [in]}
rules: ["MATCH,X"]
`
	if string(out.Text) != want {
		t.Errorf("got\n%s", out.Text)
	}
	var nodes []string
	for _, src := range l.sources {
		nodes = append(nodes, src.Spec.Nodes)
	}
	if want := []string{"- {name: S, type: socks5, server: c.test, port: 1080}", `# 家里
- {name: 家, type: trojan, server: a.test, port: 443, client-fingerprint: chrome, password: pw, sni: b.test, udp: true} # 备用
- {name: B, type: ss, server: b.test, port: 1, cipher: none, password: x}
- {name: C D, type: ss, server: '2001:db8::1', port: 8388, cipher: none, password: pw, udp: true}`}; !slices.Equal(nodes, want) {
		t.Errorf("in the library:\n%s", strings.Join(nodes, "\n---\n"))
	}
	var got []string
	for _, d := range placedNodes(mustParse(t, string(out.Text)), map[string][]string{"nodes": {"家", "B", "C D"}, "in": {"S"}}).Check(nothingYet) {
		got = append(got, d.Message)
	}
	const stays = "，无法移至节点库，请修改或删除"
	if want := []string{"节点“E”：缺少密码" + stays, "节点“https://…”：这是网址，不是节点链接" + stays, "其中一项：每项只能包含一个节点" + stays}; !slices.Equal(got, want) {
		t.Errorf("problems: %q", got)
	}
}

func TestAdoptLeavesUnusableNodes(t *testing.T) {
	l := &library{}
	out, err := Adopt([]byte(`mode: rule
base: &base {type: ss, server: example.com}
# 我的节点
proxies:
  - {name: a, type: direct}
  # 没有端口
  - {<<: *base, name: b}
  - {name: a, type: direct}
  - c
  - {name: d, type: direct, dialer-proxy: b}
proxy-groups:
  - {name: G, type: select, proxies: [a, b, d]}
  - {name: All, type: select, include-all-proxies: true}
`), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	if want := `mode: rule
base: &base {type: ss, server: example.com}
# 我的节点
proxies:
  - {name: a, type: direct}
  # 没有端口
  - {<<: *base, name: b}
  - {name: a, type: direct}
  - c
proxy-providers:
  nodes: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: G, type: select, proxies: [a, b, d]}
  - {name: All, type: select, use: [nodes]}
`; string(out.Text) != want {
		t.Errorf("got\n%s\nwant\n%s", out.Text, want)
	}
	if want := "- {name: d, type: direct, dialer-proxy: b}"; len(l.sources) != 1 || l.sources[0].Spec.Nodes != want {
		t.Errorf("in the library: %+v", l.sources)
	}
	c := mustParse(t, string(out.Text))
	const stays = "，无法移至节点库，请修改或删除"
	if got, want := messages(placedNodes(c, map[string][]string{"nodes": {"d"}}).Check(nothingYet)), []string{"error: 节点名称“a”重复" + stays,
		"error: 节点“b”：缺少端口" + stays, "error: 节点名称“a”重复" + stays, "error: 其中一项：不是节点" + stays}; !slices.Equal(got, want) {
		t.Errorf("problems: %q, want %q", got, want)
	}
	if again, err := Adopt(out.Text, refuse(t)); err != nil || string(again.Text) != string(out.Text) {
		t.Errorf("again: %v\n%s", err, again.Text)
	}

	// Once they are put right they go where the others are.
	l.sources = append(l.sources, Item[source.Spec]{ID: "n2", Name: "家里人", Spec: source.Spec{Kind: source.Nodes}}, Item[source.Spec]{ID: "n3", Name: "机场", Spec: source.Spec{Kind: source.Subscription}})
	text := `proxies:
  - {name: b, type: direct}
proxy-providers:
  家里: {type: http, url: mio://sources/n1}
  家里人: {type: http, url: mio://sources/n2}
  机场: {type: http, url: mio://sources/n3}
proxy-groups:
  - {name: All, type: select, use: [家里, 机场]} # 全部
  - name: One
    type: select
    use: 家里
  - name: Lines
    type: select
    use:
      - 机场
      # 自己的
      - 家里 # 先前的
      # - 旧的
  - {name: Others, type: select, use: [家里人, 机场], proxies: [b]}
  - {name: Everything, type: select, include-all: true}
`
	first := adoptText(t, l, text)
	diff(t, first, `proxy-providers:
  nodes-3: {type: http, url: mio://sources/n4}
  nodes: {type: http, url: mio://sources/n1}
  nodes-2: {type: http, url: mio://sources/n2}
  sub: {type: http, url: mio://sources/n3}
proxy-groups:
  - {name: All, type: select, use: [nodes, nodes-3, sub]} # 全部
  - name: One
    type: select
    use: [nodes, nodes-3]
  - name: Lines
    type: select
    use:
      - sub
      # 自己的
      - nodes # 先前的
      - nodes-3
      # - 旧的
  - {name: Others, type: select, use: [nodes-2, sub], proxies: [b]}
  - {name: Everything, type: select, include-all: true}
`)
	// A group that leaves some of them out does so with the next as well.
	diff(t, adoptText(t, l, `proxies: [{name: c, type: direct}]
proxy-providers:
  家里 2: {type: http, url: mio://sources/n4}
  家里: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: All, type: select, use: [家里, 家里 2]}
  - {name: Second, type: select, use: [家里 2]}
`), `proxy-providers:
  nodes-4: {type: http, url: mio://sources/n5}
  nodes-3: {type: http, url: mio://sources/n4}
  nodes: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: All, type: select, use: [nodes, nodes-3, nodes-4]}
  - {name: Second, type: select, use: [nodes-3]}
`)
}

func TestUseSources(t *testing.T) {
	refs := []Item[source.Spec]{{ID: "n1", Key: "airport", Name: "机场"}, {ID: "n2", Key: "home", Name: "家里"}}
	out, err := UseSources([]byte("# 模板\nproxy-providers: {}\n\nproxy-groups:\n  - {name: airport, type: select, include-all: true}\n"), refs)
	want := "# 模板\nproxy-providers:\n  airport-2: {type: http, url: mio://sources/n1}\n  home: {type: http, url: mio://sources/n2}\n\n" +
		"proxy-groups:\n  - {name: airport, type: select, include-all: true}\n"
	if err != nil || string(out) != want {
		t.Errorf("used: %v\n%s\nwant:\n%s", err, out, want)
	}
	// Sources the config uses already stay as they are.
	out, err = UseSources([]byte("proxy-providers:\n  mine: {type: http, url: mio://sources/n1, dialer-proxy: x}\n"), refs)
	if want := "proxy-providers:\n  mine: {type: http, url: mio://sources/n1, dialer-proxy: x}\n  home: {type: http, url: mio://sources/n2}\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	// Written as the config writes its own.
	out, err = UseSources([]byte("proxy-providers:\n  mine: { type: http, url: mio://sources/n1 }\n"), refs)
	if want := "proxy-providers:\n  mine: { type: http, url: mio://sources/n1 }\n  home: { type: http, url: mio://sources/n2 }\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	// A config without providers gets them above the groups.
	out, err = UseSources([]byte("mode: rule\n\n# 策略组\nproxy-groups:\n  - {name: P, type: select, include-all: true}\n"), refs[:1])
	if want := "mode: rule\n\nproxy-providers:\n  airport: {type: http, url: mio://sources/n1}\n\n# 策略组\nproxy-groups:\n  - {name: P, type: select, include-all: true}\n"; err != nil || string(out) != want {
		t.Errorf("used: %v\n%s", err, out)
	}
	if out, err := UseSources([]byte("mode: rule\n"), nil); err != nil || string(out) != "mode: rule\n" {
		t.Errorf("nothing to use: %v\n%s", err, out)
	}
	// Those it has stay, wherever they are written.
	for text, want := range map[string]string{
		"p: &p\n  mine: {type: http, url: mio://sources/n1}\nproxy-providers: *p\n":          "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n  home: {type: http, url: mio://sources/n2}\n",
		"p: &p\n  mine: {type: http, url: mio://sources/n1}\nproxy-providers:\n  <<: *p\n":   "p: &p\n  mine: {type: http, url: mio://sources/n1}\nproxy-providers:\n  <<: *p\n  home: {type: http, url: mio://sources/n2}\n",
		"p: &p\n  proxy-providers:\n    mine: {type: http, url: mio://sources/n1}\n<<: *p\n": "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n  home: {type: http, url: mio://sources/n2}\n",
	} {
		if out, err := UseSources([]byte(text), refs); err != nil || string(out) != want {
			t.Errorf("%s: %v\n%s", text, err, out)
		}
	}
	if out, err := UseSources([]byte("proxy-providers: [a]\n"), refs); err == nil {
		t.Errorf("replaced what it cannot read:\n%s", out)
	}
}
