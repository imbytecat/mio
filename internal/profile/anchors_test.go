package profile

import (
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
)

// Whatever a config shares through anchors, wherever, it says the same as
// one with everything written out.
func TestAnchorsAnywhere(t *testing.T) {
	want, err := written(mustParse(t, `mode: rule
dns: {enable: true, nameserver: [223.5.5.5]}
proxy-providers:
  a: {type: http, url: mio://sources/a}
  b: {type: http, url: mio://sources/b}
proxy-groups:
  - {name: P, type: select, include-all: true}
  - {name: Q, type: select, use: [a]}
rules:
  - {rule: "DOMAIN,a.test,REJECT", disabled: true}
  - name: 分组
    rules: ["DOMAIN,b.test,P", "DOMAIN,c.test,Q"]
  - MATCH,P
`), anchorNodes, nothingYet)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"merged at the top": `base: &base
  mode: global
  dns: {enable: true, nameserver: [223.5.5.5]}
  proxy-providers: {a: {type: http, url: mio://sources/a}, b: {type: http, url: mio://sources/b}}
  proxy-groups: [{name: P, type: select, include-all: true}, {name: Q, type: select, use: [a]}]
<<: *base
mode: rule
rules:
  - {rule: "DOMAIN,a.test,REJECT", disabled: true}
  - {name: 分组, rules: ["DOMAIN,b.test,P", "DOMAIN,c.test,Q"]}
  - MATCH,P
`,
		"whole sections": `mode: rule
s: &servers [223.5.5.5]
d: &dns {enable: true, nameserver: *servers}
p: &providers {a: {type: http, url: mio://sources/a}, b: {type: http, url: mio://sources/b}}
g: &groups [{name: P, type: select, include-all: true}, {name: Q, type: select, use: [a]}]
r: &rules
  - {rule: "DOMAIN,a.test,REJECT", disabled: true}
  - {name: 分组, rules: ["DOMAIN,b.test,P", "DOMAIN,c.test,Q"]}
  - MATCH,P
dns: *dns
proxy-providers: *providers
proxy-groups: *groups
rules: *rules
`,
		"entries": `mode: rule
off: &off {disabled: true}
one: &one DOMAIN,b.test,P
two: &two {name: 分组, rules: [*one, "DOMAIN,c.test,Q"]}
a: &a {type: http, url: mio://sources/a}
q: &q {name: Q, type: select, use: [a]}
more: &more {b: {<<: *a, url: mio://sources/b}}
dns: {enable: true, nameserver: [223.5.5.5]}
proxy-providers: {a: *a, <<: *more}
proxy-groups: [{name: P, <<: [{include-all: true}, *q]}, *q]
rules: [{rule: "DOMAIN,a.test,REJECT", <<: *off}, *two, "MATCH,P"]
`,
	} {
		c := mustParse(t, text)
		if got := c.Place(anchorNodes).Check(nothingYet); Errors(got) > 0 {
			t.Errorf("%s: %+v", name, got)
		}
		got, err := written(c, anchorNodes, nothingYet)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var a, b map[string]any
		if err := errors.Join(yaml.Unmarshal(want, &a), yaml.Unmarshal(got, &b)); err != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %v\n%s\nwant:\n%s", name, err, got, want)
		}
	}
}

var anchorNodes = map[string][]node.Node{
	"a": {{"name": "a1", "type": "socks5", "server": "1.1.1.1", "port": 1, "udp": true}},
	"b": {{"name": "b1", "type": "socks5", "server": "1.1.1.2", "port": 1, "udp": true}},
}

func TestNoConfig(t *testing.T) {
	for text, want := range map[string]string{
		"# mine\n- a\n- b\n":                                         "YAML 语法错误（第 2 行）：配置顶层应为键值映射",
		"just words":                                                 "YAML 语法错误（第 1 行）：配置顶层应为键值映射",
		"a: &a [*a]\nrules: *a\n":                                    "YAML 语法错误（第 1 行）：锚点“a”引用了自身",
		"dns: &d\n  nameserver-policy: *d\n":                         "YAML 语法错误（第 2 行）：锚点“d”引用了自身",
		"proxy-groups: [&g {name: a, <<: *g}]\n":                     "YAML 语法错误（第 1 行）：锚点“g”引用了自身",
		"a: &a [x, x]\nb: &b [" + strings.Repeat("*a,", 90000) + "]": "YAML 语法错误：锚点（&）展开后超出大小限制",
	} {
		if _, err := Parse([]byte(text)); err == nil || err.Error() != want {
			t.Errorf("%.60q: %v, want %s", text, err, want)
		}
	}
	// What cannot be merged is a problem of its line, wherever it is, and
	// nothing else.
	for text, want := range map[string]string{
		"rules: [\"MATCH,DIRECT\"]\n<<: 5\n":                                  "error: 合并（<<）只能用于键值映射",
		"rules: [\"MATCH,DIRECT\"]\nx: &x [1]\ntun: {enable: true, <<: *x}\n": "error: 合并（<<）只能用于键值映射",
	} {
		if got := messages(mustParse(t, text).Place(nil).Check(nothingYet)); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q", text, got)
		}
	}
	// One document may still start and end like one.
	for _, text := range []string{"---\nmode: rule\n", "# x\n---\nmode: rule\n...\n", "", "# x\n"} {
		if _, err := Parse([]byte(text)); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// Keys that begin with x- are never settings, whatever is in them. Others that
// Mio does not know may be some of a newer Mihomo.
func TestSpareKeys(t *testing.T) {
	c := mustParse(t, "x-note: 家里用\nx-lists: {dns: &dns [1.1.1.1], old: &old [8.8.8.8]}\nx-idle: &idle {a: 1}\nnewer: 1\nmode: rule\ndns: {enable: true, nameserver: *dns}\nrules: ['MATCH,DIRECT']\n")
	if got, want := messages(c.Place(nil).Check(nothingYet)), []string{"warning: newer 不是已知的设置，将原样传递给 Mihomo"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got, err := written(c, nil, nothingYet)
	if err != nil || strings.Contains(string(got), "\nx-") || strings.HasPrefix(string(got), "x-") || !strings.Contains(string(got), "newer: 1") || !strings.Contains(string(got), "nameserver: [1.1.1.1]") {
		t.Errorf("%v:\n%s", err, got)
	}
}

// A small text may name a large list many times.
func TestAliasBomb(t *testing.T) {
	text := "x: &x [" + strings.Repeat("\"DOMAIN,a.test,DIRECT\",", 3000) + "]\nrules: [" + strings.Repeat("{name: g, rules: *x},", 3000) + "]\n"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Parse([]byte(text))
	runtime.ReadMemStats(&after)
	if err == nil || err.Error() != "YAML 语法错误：锚点（&）展开后超出大小限制" {
		t.Error(err)
	}
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 150 {
		t.Errorf("%d MB for %d KB", used, len(text)>>10)
	}
}
