package profile

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// switchedOff has something of every kind that is switched off, and something
// that goes by each.
const switchedOff = `proxy-providers:
  机场: {type: http, url: mio://sources/airport}
  备用: {type: http, url: mio://sources/spare, disabled: true}
  落地: {type: http, url: mio://sources/exit, dialer-proxy: 旧分组}
  停售: {type: http, url: mio://sources/gone}
proxy-groups:
  - {name: 代理, type: select, proxies: [旧分组, 香港 01, 香港 03, 备用 01, 停售 01, 自动, DIRECT], include-all: true, default-selected: 旧分组}
  - {name: 自动, type: url-test, use: [机场, 备用, 停售], empty-fallback: 备用 01}
  - {name: 旧分组, type: select, disabled: true, proxies: [香港 01], include-all: true}
  - {name: 只有停用的, type: select, use: [备用]}
  - {name: 中转, type: select, proxies: [只有停用的, 自动]}
dns:
  nameserver: [https://1.1.1.1/dns-query, "https://8.8.8.8/dns-query#旧分组"]
tunnels: ["tcp,127.0.0.1:8080,a.com:80,旧分组"]
ntp: {enable: true, dialer-proxy: 备用 01}
rules:
  - DOMAIN,a.com,旧分组
  - DOMAIN,b.com,备用 01
  - {rule: "DOMAIN,c.com,旧分组", disabled: true}
  - DOMAIN,d.com,香港 01
  - MATCH,代理
`

// offNodes are what the library has for it: a node of the airport is off, and
// those of a source that is off have been seen once.
func offNodes() map[string][]node.Node {
	nodes := nodesOf(map[string][]node.Summary{
		"机场": {{Name: "香港 01"}, {Name: "香港 03"}, {Name: "香港 02", Dialer: "香港 03"}},
		"备用": {{Name: "备用 01"}, {Name: "香港 01"}},
		"落地": {{Name: "落地 01"}},
		"停售": {{Name: "停售 01"}},
	})
	nodes["机场"][1][disabled] = true
	return nodes
}

// What is switched off is not there for devices, and all the rest goes on
// without it.
func TestSwitchedOff(t *testing.T) {
	c := mustParse(t, switchedOff)
	p := c.Place(offNodes(), "停售")
	if got, want := messages(p.Check(nothingYet)), []string{
		"warning: 策略组“代理”的默认成员“旧分组”已停用或被排除，将使用首个成员",
		"warning: 策略组“自动”的备用策略“备用 01”已停用或被排除，暂不生效",
		"warning: 策略“旧分组”已停用或被排除，使用此策略的规则暂不生效",
		"warning: 策略“备用 01”已停用或被排除，使用此策略的规则暂不生效",
		"warning: DNS 服务器“https://8.8.8.8/dns-query#旧分组”的策略“旧分组”已停用或被排除，暂按分流规则连接",
		"warning: tunnels 第 1 项：策略“旧分组”已停用或被排除，暂按分流规则连接",
		"warning: ntp.dialer-proxy：策略“备用 01”已停用或被排除，该设置暂不生效",
		"warning: 来源“落地”的前置代理“旧分组”已停用或被排除，设备暂时无法获取其节点",
		"warning: 来源“机场”的节点“香港 02”的前置代理“香港 03”已停用或被排除，设备暂时无法获取该节点",
	}; !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("found\n%s", strings.Join(got, "\n"))
	}

	// Names of what is off do not get in the way of others.
	names := func(all map[string][]ProviderNode) map[string][]string {
		out := map[string][]string{}
		for provider, nodes := range all {
			for _, n := range nodes {
				out[provider] = append(out[provider], n.As)
			}
		}
		return out
	}
	if on, off := names(p.Nodes), names(p.Off); !maps.EqualFunc(on, map[string][]string{"机场": {"香港 01", "香港 02"}, "落地": {"落地 01"}}, slices.Equal) ||
		!maps.EqualFunc(off, map[string][]string{"机场": {"香港 03"}, "备用": {"备用 01", "香港 01 (2)"}, "停售": {"停售 01"}}, slices.Equal) {
		t.Errorf("on %v, off %v", on, off)
	}
	if _, ok := p.Members["旧分组"]; ok {
		t.Error("there are members of a group that is off")
	}

	text, err := p.Write(testSources)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"代理": {"香港 01", "自动", "DIRECT"}, "自动": {"香港 01"}, "中转": {"自动"}}; !maps.EqualFunc(groupsIn(t, text), want, slices.Equal) {
		t.Errorf("devices get the groups %v, want %v", groupsIn(t, text), want)
	}
	if got, want := texts(tree.Lookup(mustParse(t, string(text)).root, "rules")), []string{"DOMAIN,d.com,香港 01", "MATCH,代理"}; !slices.Equal(got, want) {
		t.Errorf("devices get the rules %q, want %q", got, want)
	}
	// Mihomo passes over a default member it does not find.
	file := strings.Replace(string(text), "default-selected: 旧分组", "", 1)
	for _, not := range []string{disabled, "旧分组", "备用", "停售", "落地", "香港 02", "香港 03", "dialer-proxy"} {
		if strings.Contains(file, not) {
			t.Errorf("devices get %s:\n%s", not, file)
		}
	}
	for _, line := range []string{"https://8.8.8.8/dns-query#RULES", "tcp,127.0.0.1:8080,a.com:80"} {
		if !strings.Contains(file, line) {
			t.Errorf("devices do without %s:\n%s", line, file)
		}
	}

	r := p.Resolve(rule.Query{Host: "a.com", Network: "tcp"}, nothingYet)
	if len(r.Skipped) != 1 || r.Skipped[0].Reason != "“旧分组”已停用或被排除" || r.Match == nil || r.Match.Outbound != "代理" {
		t.Errorf("a.com: skipped %+v, matched %+v", r.Skipped, r.Match)
	}
}

func sorted(list []string) []string { return slices.Sorted(slices.Values(list)) }

// Whatever is switched off, all the rest stays as it is: the others go by the same
// names, and none of them gets what is meant for it.
func TestSwitchedOffNames(t *testing.T) {
	const text = `proxy-providers:
  a: {type: http, url: mio://sources/a}
  b: {type: http, url: mio://sources/b}
proxy-groups:
  - {name: HK, type: select, proxies: [DIRECT]}
  - {name: 全部, type: select, include-all: true}
rules:
  - DOMAIN,a.com,HK
  - DOMAIN,b.com,JP
  - MATCH,全部
`
	off := func(what string) string { return strings.Replace(text, what, what+", disabled: true", 1) }
	for name, c := range map[string]struct {
		text string
		// jp is what the first JP says of itself.
		jp          any
		stopped     []string
		all, places string
	}{
		"nothing":                 {text: text, all: "HK (2), JP, HK (3), JP (2), US", places: "HK, JP, 全部"},
		"a group":                 {text: off("name: HK"), all: "HK (2), JP, HK (3), JP (2), US", places: "JP, 全部"},
		"a source in the config":  {text: off("sources/a"), all: "HK (3), JP (2), US", places: "HK, 全部"},
		"a source in the library": {text: text, stopped: []string{"a"}, all: "HK (3), JP (2), US", places: "HK, 全部"},
		"a node":                  {text: text, jp: true, all: "HK (2), HK (3), JP (2), US", places: "HK, 全部"},
		// To the config, there is no such node.
		"what a filter leaves out": {text: text, jp: "filter", all: "HK (2), HK (3), JP, US", places: "HK, JP, 全部"},
	} {
		nodes := nodesOf(map[string][]node.Summary{"a": {{Name: "HK"}, {Name: "JP"}}, "b": {{Name: "HK"}, {Name: "JP"}, {Name: "US"}}})
		if c.jp != nil {
			nodes["a"][1][disabled] = c.jp
		}
		file, err := mustParse(t, c.text).Place(nodes, c.stopped...).Write(testSources)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(groupsIn(t, file)["全部"], ", "); got != c.all {
			t.Errorf("%s is off: there are %s, want %s", name, got, c.all)
		}
		var to []string
		for _, r := range mustParse(t, string(file)).Rules {
			to = append(to, r.Outbound)
		}
		if got := strings.Join(to, ", "); got != c.places {
			t.Errorf("%s is off: rules lead to %s, want %s", name, got, c.places)
		}
	}

	// Nor does a node that is written into the config have to do with others.
	p := mustParse(t, strings.Replace(off("name: HK"), "proxy-groups:", "proxies: [{name: JP, type: direct, disabled: true, dialer-proxy: HK}]\nproxy-groups:", 1)).
		Place(nodesOf(map[string][]node.Summary{"a": {{Name: "JP"}}, "b": {}}))
	if got := p.Members["全部"].Members; !slices.Equal(got, []string{"JP (2)"}) {
		t.Errorf("next to a node in the config that is off: %q", got)
	}
}

// What else there is to say depends on what is left.
func TestOnlySwitchedOff(t *testing.T) {
	const sources = "proxy-providers:\n  a: {type: http, url: mio://sources/a}\n  b: {type: http, url: mio://sources/b%s}\n"
	const group = "proxy-groups: [{name: G, type: select, proxies: [B 1, DIRECT], include-all: true}]\nrules: ['MATCH,G']\n"
	const direct = "warning: 配置中没有可用的节点，需要代理的连接将直连"
	nodes := func(more ...string) map[string][]node.Node {
		all := nodesOf(map[string][]node.Summary{"a": {{Name: "A 1"}}, "b": {{Name: "B 1"}}})
		for _, name := range more {
			all[name][0][disabled] = true
		}
		return all
	}
	text := func(more, rest string) string { return strings.Replace(sources, "%s", more, 1) + rest }
	both := strings.Replace(text(", disabled: true", group), "sources/a}", "sources/a, disabled: true}", 1)
	unknown := nodes()
	delete(unknown, "b")
	for name, c := range map[string]struct {
		text  string
		nodes map[string][]node.Node
		off   []string
		want  []string
		err   string
	}{
		"one in the config":  {text: text(", disabled: true", group), nodes: nodes()},
		"one in the library": {text: text("", group), nodes: nodes(), off: []string{"b"}},
		"one all by itself":  {text: text("", group), nodes: nodes("b")},
		// Nobody knows whether the name is one of its nodes.
		"never seen": {text: text("", group), nodes: unknown, off: []string{"b"},
			want: []string{"warning: 策略组“G”的成员“B 1”不存在，但来源“b”的节点尚未获取，暂时无法确认"}},
		"never seen, off in the config": {text: text(", disabled: true", group), nodes: unknown,
			want: []string{"warning: 策略组“G”的成员“B 1”不存在，但来源“b”的节点尚未获取，暂时无法确认"}},
		// Someone who switches off all there is in a config means it. In the
		// library they may not think of the config.
		"all in the config": {text: both, nodes: nodes(), want: []string{direct}},
		"all in the library": {text: text("", group), nodes: nodes(), off: []string{"a", "b"}, err: "没有可用的节点",
			want: []string{direct, "error: 没有可用的节点：来源“a”已在节点库停用", "error: 没有可用的节点：来源“b”已在节点库停用"}},
		"all by themselves": {text: text("", group), nodes: nodes("a", "b"), err: "没有可用的节点",
			want: []string{direct, "error: 没有可用的节点：来源“a”的节点均已在节点库停用", "error: 没有可用的节点：来源“b”的节点均已在节点库停用"}},
		// All the rest would go out without a proxy.
		"the default": {text: text("", "proxy-groups: [{name: G, type: select, disabled: true, include-all: true}, {name: H, type: select, include-all: true}]\nrules: ['MATCH,G']\n"),
			nodes: nodes(), err: "规则“MATCH,G”的策略“G”已停用或被排除", want: []string{"error: MATCH 的策略“G”已停用或被排除，请更换为其他策略"}},
		"the default of a part": {text: text("", "proxy-groups: [{name: G, type: select, disabled: true, include-all: true}, {name: H, type: select, include-all: true}]\n"+
			"sub-rules: {s: ['MATCH,G']}\nrules: ['SUB-RULE,(NETWORK,tcp),s', 'MATCH,H']\n"),
			nodes: nodes(), want: []string{"warning: 策略“G”已停用或被排除，使用此策略的规则暂不生效"}},
		// Nodes are not there either without what they connect through.
		"the default by way of a group": {text: strings.Replace(text("", "proxy-groups: [{name: R, type: select, disabled: true, include-all: true}, {name: H, type: select, include-all: true}]\nrules: ['DOMAIN,a.com,H', 'MATCH,A 1']\n"),
			"sources/a", "sources/a, dialer-proxy: R", 1), nodes: nodes(), err: "规则“MATCH,A 1”的策略“A 1”的前置代理不可用",
			want: []string{"warning: 来源“a”的前置代理“R”已停用或被排除，设备暂时无法获取其节点", "error: MATCH 的策略“A 1”的前置代理不可用，请更换为其他策略"}},
		"all by way of a group": {text: strings.Replace(text(", disabled: true", "proxy-groups: [{name: R, type: select, disabled: true, include-all: true}, {name: H, type: select, include-all: true}]\nrules: ['MATCH,H']\n"),
			"sources/a", "sources/a, dialer-proxy: R", 1), nodes: nodes(), err: "没有可用的节点",
			want: []string{"error: 来源“a”的前置代理“R”已停用或被排除，设备暂时无法获取其节点", "warning: 策略组“H”没有成员，经过该策略组的连接将直连"}},
		// What is wrong with it can wait until it is on.
		"a group in the making": {text: text("", "proxy-groups: [{name: G, type: select, disabled: true, proxies: [nothing], use: [nowhere]}, {name: H, type: select, include-all: true}]\nrules: ['MATCH,H']\n"),
			nodes: nodes()},
		"a source nobody chose": {text: strings.Replace(text(", disabled: true", strings.Replace(group, "B 1, ", "", 1)), "sources/b", "sources/", 1), nodes: nodes()},
	} {
		p := mustParse(t, c.text).Place(c.nodes, c.off...)
		if got := messages(p.Check(nothingYet)); !slices.Equal(sorted(got), sorted(c.want)) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if _, err := p.Write(testSources); (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
			t.Errorf("%s: written with %v, want %q", name, err, c.err)
		}
	}
}

// Moved into the library, a source stays as it is in the config it is from.
func TestAdoptSwitchedOff(t *testing.T) {
	l := &library{}
	got := adoptText(t, l, `proxy-providers:
  a: {type: http, url: "https://a.test/sub", disabled: true, filter: HK}
  b: {type: inline, disabled: true, payload: [{name: B, type: direct}]}
  c: {type: inline, payload: [{name: C, type: direct, disabled: true}, {name: D, type: direct}]}
proxy-groups:
  - {name: G, type: select, disabled: true, include-all: true}
  - {name: H, type: select, include-all: true}
rules: ['MATCH,H']
`)
	c := mustParse(t, got)
	if off := []bool{c.ProxyProviders[0].Disabled, c.ProxyProviders[1].Disabled, c.ProxyProviders[2].Disabled, c.Groups[0].Disabled, c.Groups[1].Disabled}; !slices.Equal(off, []bool{true, true, false, true, false}) {
		t.Errorf("off: %v\n%s", off, got)
	}
	for _, src := range l.sources {
		if src.Spec.Disabled {
			t.Errorf("%s is off in the library as well", src.Spec.Name)
		}
	}
	if p := l.place(c); len(p.Nodes["c"]) != 1 || len(p.Off["c"]) != 1 || p.Off["c"][0].As != "C" {
		t.Errorf("a node that is off: %+v %+v", p.Nodes["c"], p.Off["c"])
	}
}
