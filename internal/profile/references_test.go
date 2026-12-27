package profile

import (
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
			out = append(out, regexp.MustCompile(`\b`+kind+`-\d+`).FindAllString(text, -1)...)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	_, body, _ := strings.Cut(string(text), "\n\n")
	var missing []string
	for _, d := range c.Place(nodesOf(map[string][]node.Summary{"no-2": {{Name: "x", Type: "ss"}}})).Check(nothingYet) {
		if !strings.Contains(d.Message, "不存在") || strings.Contains(d.Message, "规则集“") {
			continue
		}
		missing = append(missing, d.Message)
		if value := names("out", d.Message); len(value) > 0 && !strings.Contains(strings.Split(string(text), "\n")[d.Line-1], value[0]) &&
			// These are told by the entry they are in.
			d.Path[0] != "proxy-groups" {
			t.Errorf("line %d of %v is not where %q is", d.Line, d.Path, d.Message)
		}
	}
	if got, want := names("out", missing...), names("out", body); !slices.Equal(got, want) {
		t.Errorf("outbounds: got %v\nwant %v", got, want)
	}
	// The places are named by what they are in.
	for _, m := range missing {
		if regexp.MustCompile(`(出口|成员|代理)“no-`).MatchString(m) {
			t.Errorf("no outbound: %s", m)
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

// Keys that someone chose say nothing about the values under them.
func TestNamedKeys(t *testing.T) {
	c := mustParse(t, `proxy-groups:
  - {name: 'G #1', type: select, proxies: [DIRECT]}
rules: ['MATCH,G #1']
hosts: {proxy: 192.0.2.1, default: a.test}
listeners: [{name: in, type: hysteria2, port: 1, users: {proxy: secret, default: secret}, proxy: 'G #1'}]
dns: {enable: true, nameserver: [1.1.1.1], nameserver-policy: {proxy: 1.1.1.1, final: '1.1.1.1#G1'}}
`)
	want := []string{"error: DNS 服务器“1.1.1.1#G1”的出口“G1”不存在。如果这是网卡的名称，请写成 #interface-name=G1"}
	if got := messages(c.Place(nil).Check(nothingYet)); !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
