package profile

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
)

// The panel has the same test, see web/src/lib/references.test.ts.
func TestReferences(t *testing.T) {
	text, err := os.ReadFile("testdata/references.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, string(text))
	names := func(kind string, in ...string) []string {
		var out []string
		for _, text := range in {
			for _, match := range regexp.MustCompile(`\b(?:must_)?(`+kind+`-\d+)`).FindAllStringSubmatch(text, -1) {
				out = append(out, match[1])
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	_, body, _ := strings.Cut(string(text), "\n\n")
	var missing []string
	for _, d := range c.Place(nodesOf(map[string][]node.Summary{"no-2": {{Name: "x", Type: "ss"}}})).Check() {
		if !strings.Contains(d.Message, "不存在") {
			continue
		}
		missing = append(missing, d.Message)
		if value := names("out", d.Message); len(value) > 0 && !strings.Contains(strings.Split(string(text), "\n")[d.Line-1], value[0]) &&
			// These are told by the entry they are in.
			d.Path[0] != "proxy-groups" {
			t.Errorf("line %d of %v is not where %q is", d.Line, d.Path, d.Message)
		}
	}
	// dae has names of its own beside those of the profile, so what it lacks is
	// found in the finished file.
	NeedsOutbounds("dae", c.Section("dae"), func(name string, _ []any) { missing = append(missing, name) })
	if got, want := names("out", missing...), names("out", body); !slices.Equal(got, want) {
		t.Errorf("outbounds: got %v\nwant %v", got, want)
	}
	if got := names("no", missing...); len(got) > 0 {
		// The places are named by what they are in.
		for _, m := range missing {
			if regexp.MustCompile(`(出口|成员|代理) no-`).MatchString(m) {
				t.Errorf("no outbound: %s", m)
			}
		}
	}
	var sets []string
	for name := range c.ruleSetRefs() {
		sets = append(sets, name)
	}
	if got, want := names("set", sets...), names("set", body); !slices.Equal(got, want) {
		t.Errorf("rule sets: got %v\nwant %v", got, want)
	}
	if got := names("no", sets...); len(got) > 0 {
		t.Errorf("no rule sets: %v", got)
	}
}

// Keys that someone chose say nothing about the values under them, and only
// Mihomo's servers have an outbound behind a #.
func TestNamedKeys(t *testing.T) {
	c := mustParse(t, `proxy-groups:
  - {name: 'G #1', type: select, proxies: [DIRECT]}
rules: ['MATCH,G #1']
mihomo:
  hosts: {proxy: 192.0.2.1, default: a.test}
  listeners: [{name: in, type: hysteria2, port: 1, users: {default: secret}, proxy: 'G #1'}]
  dns: {nameserver-policy: {proxy: 1.1.1.1, final: '1.1.1.1#G1'}}
sing-box:
  dns:
    servers+:
      - {type: udp, tag: a, server: 1.1.1.1, detour: 'G #1'}
      - {type: udp, tag: b, server: 1.1.1.1, detour: 'G #2'}
      - {type: hosts, tag: c, predefined: {proxy: 192.0.2.1}}
`)
	want := []string{"warning: mihomo 部分使用的出口「G1」不存在", "error: sing-box 部分使用的出口「G #2」不存在"}
	if got := messages(c.Place(nil).Check()); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// What a section only changes has to be there.
func TestClientsChange(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a}
proxy-groups:
  - {name: G, type: select, include-all: true}
  - {name: Exit, type: select, include-all: true, mihomo: {proxies: [Own, Gone]}}
rules: ['MATCH,G']
mihomo:
  proxy-groups:
    - {name: G, lazy: false}
    - {name: Old, lazy: false}
  proxies:
    HK-1: {interface-name: eth1}
    HK-2: {interface-name: eth1}
    Own: {interface-name: eth1}
  proxies+:
    - {name: Own, type: direct}
sing-box:
  outbounds: {DIRECT: {tcp_fast_open: true}, Exit: {default: HK-1, outbounds: [HK-1, HK-3]}, Old: {default: HK-2}}
`)
	check := func(nodes map[string][]node.Summary) []string {
		var got []string
		for _, d := range c.Place(nodesOf(nodes)).Check() {
			got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
		}
		return got
	}
	want := []string{
		"warning 10 [mihomo proxy-groups 1] mihomo 部分修改的出口「Old」不存在，不会生效",
		"warning 13 [mihomo proxies HK-2] mihomo 部分修改的出口「HK-2」不存在，不会生效",
		"error 5 [proxy-groups 1 mihomo proxies 1] 策略组「Exit」的 mihomo 部分使用的出口「Gone」不存在",
		// What it says about an outbound that is not there does not matter.
		"warning 18 [sing-box outbounds Old] sing-box 部分修改的出口「Old」不存在，不会生效",
		"error 18 [sing-box outbounds Exit outbounds 1] sing-box 部分使用的出口「HK-3」不存在",
	}
	if got := check(map[string][]node.Summary{"a": {{Name: "HK-1", Type: "ss"}}}); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	for _, m := range check(nil) {
		if strings.Contains(m, "HK-1") && !strings.HasSuffix(m, "的节点尚未取得，暂无法确认") {
			t.Errorf("while the nodes are not known: %s", m)
		}
	}
	// There is no room for another outbound with the name of a group. Nodes
	// leave theirs to one that is added.
	c = mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a}
proxy-groups:
  - {name: G, type: select, include-all: true}
rules: ['MATCH,G']
mihomo:
  proxies: [{name: HK-1, type: direct}, {name: G, type: direct}, {name: Own, type: direct}]
  proxy-groups: [{name: G, type: fallback}, {name: HK-1, type: select}]
  proxy-groups+: [{name: G, type: select}]
sing-box:
  outbounds: [{tag: HK-1, type: direct}, {tag: G, type: urltest}]
  outbounds+: [{tag: G, type: direct}]
  endpoints: [{tag: G, type: tailscale}]
`)
	const taken = "。写了 type 的是新出口，修改已有的出口时不要写"
	want = []string{
		"error 7 [mihomo proxies 1] mihomo 部分添加的出口「G」与策略组重名" + taken,
		"error 8 [mihomo proxy-groups 0] mihomo 部分添加的出口「G」与策略组重名" + taken,
		"error 9 [mihomo proxy-groups+ 0] mihomo 部分添加的出口「G」与策略组重名" + taken,
		"error 11 [sing-box outbounds 1] sing-box 部分添加的出口「G」与策略组重名" + taken,
		"error 12 [sing-box outbounds+ 0] sing-box 部分添加的出口「G」与策略组重名" + taken,
		"error 13 [sing-box endpoints 0] sing-box 部分添加的出口「G」与策略组重名" + taken,
		"warning 2 [proxy-providers a] 来源「a」有 1 个节点与别的出口重名，在设备上改名为「HK-1 (2)」。给这个来源的节点加上名称前缀可以区分",
	}
	if got := check(map[string][]node.Summary{"a": {{Name: "HK-1", Type: "ss"}}}); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	// A list that takes the place of what is generated leaves its names free,
	// and has nothing to change in it.
	c = mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a}
proxy-groups:
  - {name: G, type: select, include-all: true}
rules: ['MATCH,G']
mihomo:
  proxies!: [{name: HK-1, type: direct}, {name: G, type: direct}]
  proxy-groups!: [{name: G, type: select, proxies: [HK-1]}, {name: H, lazy: false}]
sing-box:
  outbounds!: [{tag: HK-1, type: direct}, {tag: G, type: urltest}, {tag: DIRECT, type: direct}]
  endpoints!: [{tag: G, type: tailscale}]
`)
	want = []string{
		"error 7 [mihomo proxies! 1] mihomo 部分添加的出口「G」与策略组重名" + taken,
		"warning 8 [mihomo proxy-groups! 1] mihomo 部分的 proxy-groups! 取代了原有的出口，其中的「H」没有写 type，不会生效",
		"error 11 [sing-box endpoints! 0] sing-box 部分添加的出口「G」与策略组重名" + taken,
	}
	if got := check(map[string][]node.Summary{"a": {{Name: "HK-1", Type: "ss"}}}); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	// One entry to add needs no list around it, and names sing-box has for what
	// Mio adds are no more free than those of the profile.
	c = mustParse(t, `proxy-groups:
  - {name: G, type: select, proxies: [DIRECT]}
rules: ['MATCH,G']
mihomo:
  +proxies: {name: Own, type: direct}
  proxies+: {name: G, type: direct}
  proxy-groups+: {name: GLOBAL, type: select, proxies: [Own]}
  listeners: [{name: l, type: socks, port: 1, proxy: Own}]
sing-box:
  +outbounds: {tag: Tunnel, type: direct}
  outbounds+: {tag: GLOBAL, type: selector, outbounds: [Tunnel, G]}
  endpoints+: {tag: Gone, mtu: 1400}
  route: {final: Tunnel}
`)
	want = []string{
		"error 6 [mihomo proxies+] mihomo 部分添加的出口「G」与策略组重名" + taken,
		"error 11 [sing-box outbounds+] sing-box 部分添加的出口「GLOBAL」与内置出口重名" + taken,
		"warning 12 [sing-box endpoints+] sing-box 部分修改的出口「Gone」不存在，不会生效",
	}
	if got := check(nil); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	// Nodes from elsewhere may have any name, where they can be named.
	c = mustParse(t, "mihomo:\n  proxy-providers: {b: {type: http, url: https://b.test}}\n  listeners: [{name: l, type: socks, port: 1, proxy: X}]\n  +rules: ['DOMAIN,a.test,X']\nrules: ['MATCH,DIRECT']\n")
	want = []string{"error 4 [mihomo +rules 0] mihomo 部分使用的出口「X」不存在"}
	if got := check(nil); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

// Names of a profile can have in them what ends a name for dae. The panel's
// inLine finds the same.
func TestAim(t *testing.T) {
	names := []string{"G", "G (1)", "#1", "a->b", "must_a", "rules"}
	known := func(name string) bool { return slices.Contains(names, name) }
	for line, want := range map[string][3]string{
		"dport(1) -> G":                       {"dport(1) -> ", "G", ""},
		"dport(1)->G(must)":                   {"dport(1)->", "G", "(must)"},
		"dport(1) -> G (1)(mark: 1) # G":      {"dport(1) -> ", "G (1)", "(mark: 1) # G"},
		"dport(1) -> G (2)":                   {"dport(1) -> ", "G", " (2)"},
		"dport(1) -> other (2) # x":           {"dport(1) -> ", "other", " (2) # x"},
		"domain(regex: 'a->G') -> must_#1 # ": {"domain(regex: 'a->G') -> must_", "#1", " # "},
		"dport(1) -> a->b":                    {"dport(1) -> ", "a->b", ""},
		"dport(1) -> must_a":                  {"dport(1) -> ", "must_a", ""},
		"dport(1) -> must_must_a":             {"dport(1) -> must_", "must_a", ""},
		"dport(1) -> must_rules":              {"dport(1) -> ", "must_rules", ""},
		"dport(1) -> rules":                   {"dport(1) -> ", "rules", ""},
		"#1":                                  {"", "#1", ""},
		" # note":                             {" ", "", "# note"},
		"dport(1)":                            {"", "dport", "(1)"},
		"dport(1) -> ":                        {"dport(1) -> ", "", ""},
		"":                                    {"", "", ""},
	} {
		if front, name, rest := Aim(line, known); [3]string{front, name, rest} != want {
			t.Errorf("%q: %q %q %q", line, front, name, rest)
		}
	}
	if _, name, _ := Aim("dport(1) -> G (1)", nil); name != "G" {
		t.Errorf("nothing known: %q", name)
	}
}
