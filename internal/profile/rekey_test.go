package profile

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

func TestRekey(t *testing.T) {
	const source, set = "mio://sources/n1", "mio://rulesets/s1"
	for _, c := range []struct{ name, address, was, now, text, want string }{
		{"a source", source, "机场", "airport", `proxy-providers:
  # 便宜
  机场: {type: http, url: mio://sources/n1} # 月付
  '机场 2': {type: http, url: mio://sources/n1, dialer-proxy: 机场}
proxy-groups:
  - {name: 机场, type: select, use: [机场, "机场 2"], filter: 机场}
  - name: 节点
    type: select
    proxies: [机场]
    use:
      - 机场 2
      - "机场" # 主力
rules:
  - DOMAIN-KEYWORD,机场,机场
  - MATCH,机场
`, `proxy-providers:
  # 便宜
  airport: {type: http, url: mio://sources/n1} # 月付
  '机场 2': {type: http, url: mio://sources/n1, dialer-proxy: 机场}
proxy-groups:
  - {name: 机场, type: select, use: [airport, "机场 2"], filter: 机场}
  - name: 节点
    type: select
    proxies: [机场]
    use:
      - 机场 2
      - "airport" # 主力
rules:
  - DOMAIN-KEYWORD,机场,机场
  - MATCH,机场
`},
		{"a rule set", set, "ads", "block", `dns:
  nameserver-policy:
    "rule-set:lan,ads": 10.0.0.1 # 内网
    geosite:ads: 1.1.1.1
  proxy-server-nameserver-policy: {'RULE-SET:ads': 1.1.1.1}
  fake-ip-filter: ["rule-set:ads", +.ads]
  direct-nameserver: [1.1.1.1#ads]
sniffer:
  force-domain: ["rule-set:ads"]
  skip-dst-address: ["rule-set:ads,lan"]
tun:
  route-address-set: [ads, lan]
  route-exclude-address-set: [ads]
listeners:
  - {name: ads, type: tun, route-address-set: [ads]}
rule-providers:
  ads: {type: http, url: mio://rulesets/s1}
  lan: {type: http, url: mio://rulesets/s2}
rules:
  - RULE-SET, ads , ads , no-resolve # 广告
  - rule-set,ads,REJECT
  - name: ads
    rules:
      - {rule: "RULE-SET,ads,REJECT", note: ads, disabled: true}
      - AND,((RULE-SET,ads),(NOT,((RULE-SET,lan,src),(RULE-SET,ads,src))),(DOMAIN,ads)),REJECT
  - SUB-RULE,(RULE-SET,ads),ads
  - RULE-SET,ads
  - DOMAIN,ads,DIRECT
  - MATCH,DIRECT
sub-rules:
  ads:
    - RULE-SET,ads,REJECT
    - {name: x, disabled: true, rules: ["RULE-SET,ads,DIRECT"]}
`, `dns:
  nameserver-policy:
    "rule-set:lan,block": 10.0.0.1 # 内网
    geosite:ads: 1.1.1.1
  proxy-server-nameserver-policy: {'rule-set:block': 1.1.1.1}
  fake-ip-filter: ["rule-set:block", +.ads]
  direct-nameserver: [1.1.1.1#ads]
sniffer:
  force-domain: ["rule-set:block"]
  skip-dst-address: ["rule-set:block,lan"]
tun:
  route-address-set: [block, lan]
  route-exclude-address-set: [block]
listeners:
  - {name: ads, type: tun, route-address-set: [block]}
rule-providers:
  block: {type: http, url: mio://rulesets/s1}
  lan: {type: http, url: mio://rulesets/s2}
rules:
  - RULE-SET,block,ads,no-resolve # 广告
  - RULE-SET,block,REJECT
  - name: ads
    rules:
      - {rule: "RULE-SET,block,REJECT", note: ads, disabled: true}
      - AND,((RULE-SET,block),(NOT,((RULE-SET,lan,src),(RULE-SET,block,src))),(DOMAIN,ads)),REJECT
  - SUB-RULE,(RULE-SET,block),ads
  - RULE-SET,block
  - DOMAIN,ads,DIRECT
  - MATCH,DIRECT
sub-rules:
  ads:
    - RULE-SET,block,REJECT
    - {name: x, disabled: true, rules: ["RULE-SET,block,DIRECT"]}
`},
		// What entries share is changed once.
		{"shared by groups", source, "home", "family", `select: &select {type: select, use: &all [home, work]}
proxy-providers:
  &home home: &http {type: http, url: mio://sources/n1}
  work: {<<: *http, url: mio://sources/n2}
proxy-groups:
  - {name: A, <<: *select}
  - {name: B, <<: *select, use: [work]}
  - {name: C, type: fallback, use: *all}
rules:
  - MATCH,A
`, `select: &select {type: select, use: &all [family, work]}
proxy-providers:
  &home family: &http {type: http, url: mio://sources/n1}
  work: {<<: *http, url: mio://sources/n2}
proxy-groups:
  - {name: A, <<: *select}
  - {name: B, <<: *select, use: [work]}
  - {name: C, type: fallback, use: *all}
rules:
  - MATCH,A
`},
		{"shared from a list", source, "home", "family", `keys: [&home home, &work work] # 机场
proxy-providers:
  *home : {type: http, url: mio://sources/n1}
  *work : {type: http, url: mio://sources/n2}
proxy-groups:
  - {name: A, type: select, use: [*home, *work]}
  - {name: B, type: select, use: [*home]}
`, `keys: [&home family, &work work] # 机场
proxy-providers:
  *home : {type: http, url: mio://sources/n1}
  *work : {type: http, url: mio://sources/n2}
proxy-groups:
  - {name: A, type: select, use: [*home, *work]}
  - {name: B, type: select, use: [*home]}
`},
		// Unless that means something else to some.
		{"shared with a name", source, "home", "family", `x: &x home
proxy-providers:
  *x : {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: *x , type: select, use: [*x]}
rules:
  - MATCH,home
`, `x: &x home
proxy-providers:
  family: {type: http, url: mio://sources/n1}
proxy-groups:
  - {name: *x, type: select, use: [family]}
rules:
  - MATCH,home
`},
		// Another one has the ID already, or a group.
		{"taken", source, "home", "work", "proxy-providers:\n  home: {type: http, url: mio://sources/n1}\n  work: {type: http, url: mio://sources/n2}\nproxy-groups:\n  - {name: A, type: select, use: [home, work]}\n",
			"proxy-providers:\n  work-2: {type: http, url: mio://sources/n1}\n  work: {type: http, url: mio://sources/n2}\nproxy-groups:\n  - {name: A, type: select, use: [work-2, work]}\n"},
		{"taken by a group", source, "home", "A", "proxy-providers:\n  home: {type: http, url: mio://sources/n1}\nproxy-groups:\n  - {name: A, type: select, use: [home]}\n",
			"proxy-providers:\n  A-2: {type: http, url: mio://sources/n1}\nproxy-groups:\n  - {name: A, type: select, use: [A-2]}\n"},
		// It is called something else there.
		{"another key", source, "home", "family", "proxy-providers:\n  mine: {type: http, url: mio://sources/n1}\n", ""},
		{"another source", source, "home", "family", "proxy-providers:\n  home: {type: http, url: mio://sources/n2}\n", ""},
		{"a source of the name of a set", set, "ads", "block", "proxy-providers:\n  ads: {type: http, url: mio://sources/n2}\n", ""},
	} {
		out, err := Rekey([]byte(c.text), c.address, c.was, c.now)
		if err != nil || string(out) != c.want {
			t.Errorf("%s: %v, got:\n%s\nwant:\n%s", c.name, err, out, c.want)
		}
	}
	if out, err := Rekey([]byte("proxy-providers: ["), source, "home", "family"); err == nil {
		t.Errorf("changed what cannot be read:\n%s", out)
	}
}

// A config with names for keys gets the IDs of the library, and one for what
// waits for a source. That keeps its name.
func TestAdoptGivesIDs(t *testing.T) {
	l := &library{
		sources: []Item[source.Spec]{{ID: "n1", Key: "airport", Name: "机场", Spec: source.Spec{Kind: source.Subscription, URL: "https://a.test"}},
			{ID: "n2", Key: "secret", Name: "别人的", Hidden: true}},
		sets: []Item[ruleset.Spec]{{ID: "s1", Key: "ads", Name: "广告", Spec: ruleset.Spec{Kind: ruleset.Manual, Text: "DOMAIN,ads.test"}}},
	}
	text := `proxy-providers:
  我的机场: {type: http, url: mio://sources/n1}
  同一个: {type: http, url: mio://sources/n1, filter: a}
  mine: {type: http, url: mio://sources/n1, filter: b}
  不知道的: {type: http, url: mio://sources/n2}
  没有了: {type: http, url: mio://sources/gone}
  # 给对方选择
  朋友的: {type: http, url: mio://sources/}
  GitHub 加速:
    type: http
    url: mio://sources/
    filter: x # 只用这些
  spare: {name: 备用, type: http, url: mio://sources/}
proxy-groups:
  - {name: sub, type: select, use: [我的机场, 同一个, mine, 不知道的, 没有了, 朋友的, GitHub 加速, spare]}
rule-providers:
  "广告, 跟踪": {type: http, url: mio://rulesets/s1}
rules:
  - "RULE-SET,广告, 跟踪,REJECT"
  - MATCH,sub
`
	out, err := Adopt([]byte(text), l.lib())
	if err != nil {
		t.Fatal(err)
	}
	want := `proxy-providers:
  airport: {type: http, url: mio://sources/n1}
  airport-2: {type: http, url: mio://sources/n1, filter: a}
  mine: {type: http, url: mio://sources/n1, filter: b}
  不知道的: {type: http, url: mio://sources/n2}
  没有了: {type: http, url: mio://sources/gone}
  # 给对方选择
  sub-2: {name: 朋友的, type: http, url: mio://sources/}
  github:
    name: GitHub 加速
    type: http
    url: mio://sources/
    filter: x # 只用这些
  spare: {name: 备用, type: http, url: mio://sources/}
proxy-groups:
  - {name: sub, type: select, use: [airport, airport-2, mine, 不知道的, 没有了, sub-2, github, spare]}
rule-providers:
  "ads": {type: http, url: mio://rulesets/s1}
rules:
  - "RULE-SET,广告, 跟踪,REJECT"
  - MATCH,sub
`
	diff(t, string(out.Text), want)
	if want := []Rekeyed{{"我的机场", "airport"}, {"同一个", "airport-2"}, {"朋友的", "sub-2"}, {"GitHub 加速", "github"}, {"广告, 跟踪", "ads"}}; !slices.Equal(out.Rekeyed, want) {
		t.Errorf("rekeyed: %v", out.Rekeyed)
	}
	if again, err := Adopt(out.Text, l.lib()); err != nil || string(again.Text) != want || len(again.Rekeyed) != 0 {
		t.Errorf("again: %v %v\n%s", err, again.Rekeyed, again.Text)
	}
}

// Wherever a config has the keys of its providers, and however it shares what
// has them, it is the same with others afterwards, and the text besides.
func TestRekeyRandomConfigs(t *testing.T) {
	shared := regexp.MustCompile(`(?m)^x-.*\n( .*\n)*`)
	names := []string{"机场", "work", "广告", "lan"}
	others := []string{"airport", "office", "ads", "home.net"}
	for seed := range uint64(4000) {
		text, whole := referringConfig(seed, names)
		want, _ := referringConfig(seed, others)
		d, err := openDraft([]byte(text))
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, text)
		}
		fail := func(got []byte, format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d: %s\n%s\n-----\n%s", seed, fmt.Sprintf(format, args...), text, got)
		}
		d.rekey(map[string]string{names[0]: others[0], names[1]: others[1]}, map[string]string{names[2]: others[2], names[3]: others[3]})
		got, err := d.write()
		if err != nil {
			fail(got, "%v", err)
		}
		// Nobody uses all that is shared.
		if whole && shared.ReplaceAllString(string(got), "") != shared.ReplaceAllString(want, "") {
			fail(got, "want\n%s", want)
		}
		is, err := Parse(got)
		if err != nil {
			fail(got, "%v", err)
		}
		as, err := Parse([]byte(want))
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, want)
		}
		// It may be the name of something else as well.
		const word = "interface-name"
		drop := func(key string) bool { return key == word || !known(key) }
		if !tree.Alike(tree.Without(is.root, drop), tree.Without(as.root, drop)) {
			fail(got, "means something else, want\n%s", want)
		}
		if n := tree.Lookup(is.root, word); n != nil && n.Value != names[1] {
			fail(got, "changed what is no key")
		}
	}
}

// referringConfig makes up a config with two sources and two rule sets of some
// names, which it has wherever that can be. It is whole when nothing else in it
// shares one of these.
func referringConfig(seed uint64, names []string) (text string, whole bool) {
	r := random{rand.New(rand.NewPCG(seed, 5))}
	chance := func(n int) bool { return r.IntN(n) == 0 }
	var b strings.Builder
	line := func(parts ...string) { b.WriteString(strings.Join(parts, "") + "\n") }
	// anchors are those above by what they name.
	anchors, count := map[string][]string{}, 0
	anchored := func(kind, value string) string {
		count++
		name := fmt.Sprint("a", count)
		anchors[kind] = append(anchors[kind], name)
		return "&" + name + " " + value
	}
	either := func(kind string, value func() string) string {
		if list := anchors[kind]; len(list) > 0 && chance(2) {
			return "*" + r.one(list...)
		}
		if chance(4) {
			return anchored(kind, value())
		}
		return value()
	}
	some := func(one func() string) string {
		out := one()
		for chance(2) {
			out += ", " + one()
		}
		return out
	}
	source := func() string { return either("source", func() string { return r.one(names[:2]...) }) }
	uses := func() string { return either("uses", func() string { return "[" + some(source) + "]" }) }
	set := func() string { return r.one(names[2:]...) }
	rule := func() string {
		return either("rule", func() string {
			switch r.IntN(5) {
			case 0:
				return `"AND,((RULE-SET,` + set() + `,src),(NOT,((RULE-SET,` + set() + `)))),DIRECT"`
			case 1:
				return "DOMAIN," + r.one("a.test", "work", "lan") + ",G"
			case 2:
				return `{rule: "RULE-SET,` + set() + `,G", disabled: true}`
			case 3:
				return `{name: x, rules: ["RULE-SET,` + set() + `,G,no-resolve"]}`
			}
			return `"RULE-SET,` + set() + `,DIRECT"`
		})
	}
	list := func(indent string) (out string) {
		for range 1 + r.IntN(3) {
			out += "\n" + indent + "- " + rule() + r.one("", "", " # c")
		}
		return out
	}
	rules := func(indent string) string { return either("rules", func() string { return list(indent) }) }
	named := func() string { return strings.ReplaceAll(some(set), ", ", ",") }
	domains := func() string {
		return either("domains", func() string { return `["rule-set:` + named() + `", work.test]` })
	}
	sets := func() string { return either("sets", func() string { return "[" + some(set) + "]" }) }
	policy := func() string {
		return either("policy", func() string { return `{"rule-set:` + named() + `": 1.1.1.1, "geosite:lan": 1.0.0.1}` })
	}
	group := func(text string) string {
		if from := anchors["group"]; len(from) > 0 && chance(2) {
			text += ", <<: *" + r.one(from...)
		}
		if chance(2) {
			text += ", use: " + uses()
		}
		return "{" + text + "}"
	}
	whole = true
	blocks := []func(){
		func() { line("x-use: ", anchored("uses", "["+names[0]+", "+names[1]+"]")) },
		func() {
			before := count
			line("x-group: ", anchored("group", group("type: select")))
			// Groups with sources of their own use none of these.
			whole = whole && count == before+1
		},
		func() { line("x-rules: ", anchored("rules", list("  "))) },
		func() {
			// A word that others have as well.
			line("interface-name: ", anchored("source", names[1]))
			whole = false
		},
		func() {
			line("dns:\n  nameserver-policy: ", policy(), "\n  proxy-server-nameserver-policy: ", policy(), "\n  fake-ip-filter: ", domains())
		},
		func() { line("sniffer: {force-domain: ", domains(), ", skip-src-address: ", domains(), "}") },
		func() { line("tun: {route-address-set: ", sets(), ", route-exclude-address-set: ", sets(), "}") },
	}
	for _, i := range r.Perm(len(blocks))[:r.IntN(len(blocks))] {
		blocks[i]()
	}
	line("proxy-providers:")
	for i, name := range names[:2] {
		if chance(4) {
			name = anchored("source", name)
		}
		line("  ", name, ": {type: http, url: mio://sources/n", fmt.Sprint(i), "}", r.one("", " # c"))
	}
	line("proxy-groups:")
	for i := range 1 + r.IntN(4) {
		line("  - ", group(fmt.Sprintf("name: G%d, type: select", i)))
	}
	line("rule-providers: {", names[2], ": {type: http, url: mio://rulesets/s0}, ", names[3], ": {type: http, url: mio://rulesets/s1}}")
	line("rules: ", rules("  "))
	if chance(2) {
		line("sub-rules:\n  lan: ", rules("    "))
	}
	return b.String(), whole
}
