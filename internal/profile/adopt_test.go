package profile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
)

// library is a rule library kept in memory, which takes sets with the same
// rules for one another like Mio's.
type library struct{ sets []ruleset.Set }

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
	out, err := Adopt([]byte(text), l.add)
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, string(out))
	for _, d := range c.Check() {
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
  direct: { type: http, url: mio://rulesets/s1 }
  lan: { type: http, url: mio://rulesets/s2 }
  # 已在库里
  shared: { type: http, url: mio://rulesets/old }
  device: {type: file, behavior: domain, path: ./x.yaml}
  odd: { type: http, url: mio://rulesets/s3 }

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
	again, err := Adopt([]byte(out), func(ruleset.Spec) (string, string, error) {
		t.Fatal("added a set")
		return "", "", nil
	})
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
  广告（域名）: { type: http, url: mio://rulesets/s1 }
  广告（其他）: { type: http, url: mio://rulesets/s2 }
  Proxy 规则（IP 段）: { type: http, url: mio://rulesets/s3 }
  Proxy 规则（域名）: { type: http, url: mio://rulesets/s4 }
  Proxy 规则（IP 段） 2: { type: http, url: mio://rulesets/s5 }
  DIRECT 规则（域名）: { type: http, url: mio://rulesets/s6 }
  DIRECT 规则（其他）: { type: http, url: mio://rulesets/s7 }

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
	want := "rule-providers:\n  DIRECT 规则: { type: http, url: mio://rulesets/s1 }\n\n" +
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
	if !strings.HasPrefix(out, "x-base: &base {type: http, behavior: ipcidr}\nrule-providers:\n  lan: { type: http, url: mio://rulesets/s1 }\nrules:\n") {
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
	out, err := Adopt([]byte(text), func(ruleset.Spec) (string, string, error) {
		t.Fatal("added a set")
		return "", "", nil
	})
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
		for _, d := range c.Check() {
			if strings.Contains(d.Message, "没有被任何规则使用") && !strings.Contains(d.Message, " c ") {
				t.Errorf("%s", d.Message)
			}
		}
	}
}
