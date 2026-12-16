package profile

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/adapter/provider"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"go.yaml.in/yaml/v3"
)

func TestPlace(t *testing.T) {
	c := mustParse(t, `
proxies:
  - {name: HK, type: ss}
proxy-providers:
  a: {type: http, url: "https://a.test/sub"}
  b: {type: http, url: "https://b.test/sub"}
  c: {type: http, url: "https://c.test/sub"}
proxy-groups:
  - {name: Proxy, type: select, use: [a, b]}
`)
	placed := c.Place(map[string][]node.Summary{
		"b": {{Name: "HK"}, {Name: "JP"}, {Name: "Proxy"}, {Name: "DIRECT"}, {Name: "GLOBAL"}},
		"a": {{Name: "JP"}, {Name: "HK (2)"}, {Name: "JP"}},
	})
	names := func(list []ProviderNode) (out []string) {
		for _, n := range list {
			out = append(out, n.As)
		}
		return out
	}
	// Providers in the config's order; a name is taken by the proxies,
	// groups and builtins, then by every node before it.
	if got := names(placed["a"]); !slices.Equal(got, []string{"JP", "HK (2)", "JP (2)"}) {
		t.Errorf("a: %v", got)
	}
	if got := names(placed["b"]); !slices.Equal(got, []string{"HK (3)", "JP (3)", "Proxy (2)", "DIRECT (2)", "GLOBAL (2)"}) {
		t.Errorf("b: %v", got)
	}
	if _, ok := placed["c"]; ok {
		t.Error("a provider not known yet got nodes")
	}
	if placed["b"][0].Name != "HK" {
		t.Errorf("the name in the provider is lost: %+v", placed["b"][0])
	}
}

const flattenSource = `# 我的配置
x-groups: &auto {type: url-test, include-all: true, tolerance: 50}
proxy-providers:
  airport: {type: http, url: "mio://sources/airport"}
  chain: {type: http, url: "mio://sources/chain"}
  home: {type: http, url: "mio://sources/home", dialer-proxy: 🇯🇵 JP 01}
proxy-groups:
  # 全部节点
  - {<<: *auto, name: Auto, url: "https://cp.test/204", interval: 600}
  - name: HK
    type: select
    include-all: true
    filter: "HK" # 香港
  - name: Pick
    type: select
    proxies:
      - Auto
      - DIRECT
      - 🏠 Home
    use: [chain]
rules:
  - GEOIP,private,🏠 Home
  - MATCH,Auto
`

// sourcesOf has every source give the nodes listed for it.
func sourcesOf(nodes map[string][]node.Node) Sources {
	return Sources{
		ProxyNodes: func(p ProxyProvider) ([]node.Node, error) {
			id, _ := p.Library()
			return nodes[id], nil
		},
		GeoBase: "https://mio.test/sub/TOKEN/geo",
	}
}

var flattenSources = sourcesOf(map[string][]node.Node{
	"airport": {
		{"name": "🇭🇰 HK 01", "type": "ss", "server": "1.1.1.1", "port": 1, "cipher": "aes-128-gcm", "password": "x"},
		{"name": "🇯🇵 JP 01", "type": "ss", "server": "1.1.1.2", "port": 1, "cipher": "aes-128-gcm", "password": "x"},
	},
	"chain": {
		{"name": "Exit", "type": "socks5", "server": "10.0.0.2", "port": 1080, "dialer-proxy": "🇭🇰 HK 01"},
		{"name": "🇭🇰 HK 01", "type": "socks5", "server": "10.0.0.3", "port": 1080},
	},
	"home": {{"name": "🏠 Home", "type": "socks5", "server": "10.0.0.1", "port": 1080}},
})

func TestCompileFlattens(t *testing.T) {
	out, err := mustParse(t, flattenSource).Compile(flattenSources, true)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	var doc map[string]any
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("compiled YAML does not parse: %v\n%s", err, out)
	}
	// The nodes of the sources where the providers were, the second
	// 🇭🇰 HK 01 renamed: the chain inside its source still goes through its
	// own node, and the dialer of a provider reaches every node of it.
	for _, want := range []string{
		"proxies:\n" +
			"  - {name: 🇭🇰 HK 01, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n" +
			"  - {name: 🇯🇵 JP 01, type: ss, server: 1.1.1.2, port: 1, cipher: aes-128-gcm, password: x}\n" +
			"  - {name: Exit, type: socks5, server: 10.0.0.2, port: 1080, dialer-proxy: 🇭🇰 HK 01 (2)}\n" +
			"  - {name: 🇭🇰 HK 01 (2), type: socks5, server: 10.0.0.3, port: 1080}\n" +
			"  - {name: 🏠 Home, type: socks5, server: 10.0.0.1, port: 1080, dialer-proxy: 🇯🇵 JP 01}\n",
		// The merge key written out and the name first.
		"  - {name: Auto, type: url-test, proxies: [🇭🇰 HK 01, 🇯🇵 JP 01, Exit, 🇭🇰 HK 01 (2), 🏠 Home], tolerance: 50, " +
			"url: \"https://cp.test/204\", interval: 600}\n",
		"  - name: HK\n    type: select\n    proxies: [🇭🇰 HK 01, 🇭🇰 HK 01 (2)]\n",
		// A list written one per line stays so; a node is named like any
		// outbound.
		"  - name: Pick\n    type: select\n    proxies:\n      - Auto\n      - DIRECT\n      - 🏠 Home\n      - Exit\n      - 🇭🇰 HK 01 (2)\nrules:\n" +
			"  - GEOIP,private,🏠 Home\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("compiled config lacks\n%s\nin:\n%s", want, text)
		}
	}
	// Devices get no comment either.
	for _, gone := range []string{"proxy-providers", "include-all", "filter", "use:", "<<", "&", "*", "x-groups", "\\U", "mio://", "#"} {
		if strings.Contains(text, gone) {
			t.Errorf("compiled config has %q:\n%s", gone, text)
		}
	}
}

// Devices get the same content as JSON on one line.
func TestCompileMinified(t *testing.T) {
	readable, err := mustParse(t, flattenSource).Compile(flattenSources, true)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mustParse(t, flattenSource).Compile(flattenSources, false)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out) || bytes.Contains(out, []byte("\n")) {
		t.Fatalf("not JSON on one line:\n%s", out)
	}
	var a, b any
	if err := yaml.Unmarshal(readable, &a); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(out, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("JSON reads as\n%v\nthe layout as\n%v", b, a)
	}
	// Keys in their order, numbers as numbers.
	if !bytes.HasPrefix(out, []byte(`{"proxies":[{"name":"🇭🇰 HK 01","type":"ss","server":"1.1.1.1","port":1,`)) {
		t.Errorf("not as written:\n%.200s", out)
	}
}

// Every value reads as Mihomo reads it from the config, whatever the YAML
// parser of the client.
func TestMinifiedValues(t *testing.T) {
	text := "a: no\nb: \"no\"\nc: 0x10\nd: 1e3\ne: .5\nf: ~\ng: true\nh: \"true\"\ni: 2001-12-14\n" +
		"j: !!str 123\nk: \"引号\\\" 反斜杠\\\\ 换行\\n 制表\\t \\u2028 \\u0085 \\x01 🇭🇰\"\nl: 1.0\nm: 12345678901234567890\nn: -7\n" +
		"o: [1, \"1\", one]\np: {q: null}\n"
	var want map[string]any
	if err := yaml.Unmarshal([]byte(text), &want); err != nil {
		t.Fatal(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	out, err := minified(doc.Content[0])
	if err != nil {
		t.Fatal(err)
	}
	const expect = `{"a":"no","b":"no","c":16,"d":1000.0,"e":0.5,"f":null,"g":true,"h":"true","i":"2001-12-14",` +
		`"j":"123","k":"引号\" 反斜杠\\ 换行\n 制表\t \u2028 \u0085 \u0001 🇭🇰","l":1.0,"m":12345678901234567890,"n":-7,` +
		`"o":[1,"1","one"],"p":{"q":null}}`
	if string(out) != expect {
		t.Errorf("got\n%s\nwant\n%s", out, expect)
	}
	var got map[string]any
	if err := yaml.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	// A date stays the text it is: Mihomo reads none.
	delete(got, "i")
	delete(want, "i")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reads as\n%v\nnot\n%v", got, want)
	}
	if _, err := minified(mustNode(t, "x: .inf\n")); err == nil {
		t.Error("infinity written into JSON")
	}
}

func mustNode(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Content[0]
}

func TestCompileChains(t *testing.T) {
	compile := func(nodes ...node.Node) error {
		_, err := mustParse(t, "proxy-providers:\n  set: {type: http, url: mio://sources/set}\n").
			Compile(sourcesOf(map[string][]node.Node{"set": nodes}), false)
		return err
	}
	err := compile(node.Node{"name": "A", "type": "socks5", "server": "1.1.1.1", "port": 1, "dialer-proxy": "Nowhere"})
	if err == nil || err.Error() != "「set」的节点「A」的前置代理「Nowhere」不存在" {
		t.Errorf("missing dialer: %v", err)
	}
	// Mihomo found no node of a provider by name; written out, they are
	// found, and refused when they go round in a circle.
	err = compile(node.Node{"name": "A", "type": "socks5", "server": "1.1.1.1", "port": 1, "dialer-proxy": "B"},
		node.Node{"name": "B", "type": "socks5", "server": "1.1.1.2", "port": 1, "dialer-proxy": "A"})
	if err == nil || err.Error() != "前置代理循环：A → B → A" {
		t.Errorf("circle: %v", err)
	}
	if err := compile(node.Node{"name": "A", "type": "socks5", "server": "1.1.1.1", "port": 1, "dialer-proxy": "B"},
		node.Node{"name": "B", "type": "socks5", "server": "1.1.1.2", "port": 1, "dialer-proxy": "DIRECT"}); err != nil {
		t.Errorf("chain: %v", err)
	}
}

func TestEncodeAstral(t *testing.T) {
	var doc yaml.Node
	src := "# 🌐\na: 🇭🇰 HK\nb: MioRune01F1ED\nc: \"🇭🇰: x\"\nd: [🇭🇰, 🇯🇵 JP]\n🔑: |\n  🇭🇰\n  line\n"
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	out, err := encode(&doc)
	if err != nil {
		t.Fatal(err)
	}
	want := "# 🌐\na: 🇭🇰 HK\nb: MioRune01F1ED\nc: '🇭🇰: x'\nd: [🇭🇰, 🇯🇵 JP]\n🔑: |\n  🇭🇰\n  line\n"
	if string(out) != want {
		t.Errorf("encoded:\n%s\nwant:\n%s", out, want)
	}
	if doc.Content[0].Content[1].Value != "🇭🇰 HK" {
		t.Errorf("document changed: %q", doc.Content[0].Content[1].Value)
	}
}

// mihomoGroups has Mihomo's own code load the proxies, providers and groups
// of a config, as its config package does, and lists every group's members.
// Groups must come after the groups they list.
func mihomoGroups(t *testing.T, text string) map[string][]string {
	t.Helper()
	var raw struct {
		Proxies   []map[string]any          `yaml:"proxies"`
		Providers map[string]map[string]any `yaml:"proxy-providers"`
		Groups    []map[string]any          `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		t.Fatal(err)
	}
	proxies := map[string]C.Proxy{
		"DIRECT":      adapter.NewProxy(outbound.NewDirect()),
		"REJECT":      adapter.NewProxy(outbound.NewReject()),
		"REJECT-DROP": adapter.NewProxy(outbound.NewRejectDrop()),
		"COMPATIBLE":  adapter.NewProxy(outbound.NewCompatible()),
		"PASS":        adapter.NewProxy(outbound.NewPass()),
	}
	var all, allProviders []string
	for _, m := range raw.Proxies {
		p, err := adapter.ParseProxy(m)
		if err != nil {
			t.Fatalf("Mihomo refuses proxy %v: %v", m, err)
		}
		proxies[p.Name()] = p
		all = append(all, p.Name())
	}
	providers := map[string]P.ProxyProvider{}
	for name, m := range raw.Providers {
		pd, err := provider.ParseProxyProvider(name, m, nil)
		if err != nil {
			t.Fatalf("Mihomo refuses provider %s: %v", name, err)
		}
		providers[name] = pd
		allProviders = append(allProviders, name)
	}
	slices.Sort(all)
	slices.Sort(allProviders)
	out := map[string][]string{}
	for _, m := range raw.Groups {
		g, err := outboundgroup.ParseProxyGroup(m, proxies, providers, all, allProviders)
		if err != nil {
			t.Fatalf("Mihomo refuses group %v: %v", m["name"], err)
		}
		proxies[g.Name()] = adapter.NewProxy(g)
		names := []string{}
		for _, p := range g.Proxies() {
			names = append(names, p.Name())
		}
		out[g.Name()] = names
	}
	return out
}

func ss(name string) string {
	return "{name: " + name + ", type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"
}

// Mihomo, given the config with its providers, puts in every group what
// Mio writes into it, and reads the same from what Mio writes.
func TestFlattenMatchesMihomo(t *testing.T) {
	text := `proxies:
  - ` + ss("HK-1") + `
  - {name: JP-1, type: trojan, server: 1.1.1.1, port: 443, password: x}
  - {name: US-1, type: vmess, server: 1.1.1.1, port: 443, uuid: 8e7c2a8a-0c3c-4bd4-9b5a-6d5a3e0f8c11, alterId: 0, cipher: auto}
proxy-providers:
  subA:
    type: inline
    filter: "HK|US|JP|SG"
    override: {additional-prefix: "A·"}
    health-check: {enable: true, url: "https://cp.test/204", interval: 600}
    payload:
      - ` + ss("HK 01") + `
      - ` + ss("US 01") + `
      - {name: JP 01, type: vmess, server: 1.1.1.1, port: 443, uuid: 8e7c2a8a-0c3c-4bd4-9b5a-6d5a3e0f8c11, alterId: 0, cipher: auto}
      - ` + ss("HK 01") + `
      - {name: SG 01, type: trojan, server: 1.1.1.1, port: 443, password: x}
      - ` + ss("UK 01") + `
  subB:
    type: inline
    exclude-filter: "UK"
    exclude-type: "vmess"
    payload:
      - ` + ss("B-US") + `
      - {name: B-HK, type: trojan, server: 1.1.1.1, port: 443, password: x}
      - ` + ss("B-UK") + `
      - {name: B-JP, type: vmess, server: 1.1.1.1, port: 443, uuid: 8e7c2a8a-0c3c-4bd4-9b5a-6d5a3e0f8c11, alterId: 0, cipher: auto}
proxy-groups:
  - {name: All, type: select, include-all: true}
  - {name: HK, type: url-test, include-all: true, filter: "(?i)hk"}
  - {name: Manual, type: select, proxies: [HK, DIRECT], use: [subA], filter: "JP"}
  - {name: NoVmess, type: select, include-all-proxies: true, exclude-type: "Vmess|ss"}
  - {name: Empty, type: select, include-all-proxies: true, filter: "nothing"}
  - {name: Fallback, type: select, use: [subA], filter: "nothing", empty-fallback: DIRECT}
  - {name: Ordered, type: select, proxies: [JP-1, US-1], use: [subA, subB], filter: "US` + "`" + `HK"}
  - {name: Excluded, type: fallback, use: [subA, subB], exclude-filter: "US"}
  - {name: Mixed, type: load-balance, proxies: [All, US-1], include-all-providers: true, exclude-filter: "JP", exclude-type: "Trojan"}
  - {name: Nested, type: select, proxies: [Manual, HK, REJECT]}
`
	want := mihomoGroups(t, text)
	// Mio has the nodes in its library, processed as the providers did.
	mihomo := mustParse(t, text)
	library := map[string][]node.Node{}
	for _, p := range mihomo.ProxyProviders {
		outcomes, err := node.Process(p.Payload, node.Rules{Filter: p.Filter, ExcludeFilter: p.ExcludeFilter, ExcludeType: p.ExcludeType, Override: p.Override})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range outcomes {
			if o.Node != nil {
				library[p.Name] = append(library[p.Name], o.Node)
			}
		}
	}
	start, end := strings.Index(text, "proxy-providers:"), strings.Index(text, "proxy-groups:")
	mio := text[:start] + "proxy-providers:\n  subA: {type: http, url: mio://sources/subA}\n  subB: {type: http, url: mio://sources/subB}\n" + text[end:]
	out, err := mustParse(t, mio).Compile(sourcesOf(library), false)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []struct {
			Name    string
			Proxies []string
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	again := mihomoGroups(t, string(out))
	if len(doc.Groups) != len(want) {
		t.Fatalf("%d groups, Mihomo has %d", len(doc.Groups), len(want))
	}
	for _, g := range doc.Groups {
		if !slices.Equal(g.Proxies, want[g.Name]) {
			t.Errorf("%s: Mio writes %v, Mihomo has %v", g.Name, g.Proxies, want[g.Name])
		}
		if !slices.Equal(again[g.Name], want[g.Name]) {
			t.Errorf("%s: Mihomo reads %v from Mio's file, %v from the config", g.Name, again[g.Name], want[g.Name])
		}
	}
	if !slices.Equal(want["Fallback"], []string{"DIRECT"}) || len(want["Ordered"]) < 4 {
		t.Errorf("fixture misses a case: %v", want)
	}
}

func TestCompileAliasBomb(t *testing.T) {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 9; i++ {
		prev := "*a" + string(rune('0'+i-1))
		b.WriteString("a" + string(rune('0'+i)) + ": &a" + string(rune('0'+i)) + " [" + strings.Repeat(prev+", ", 7) + prev + "]\n")
	}
	_, err := mustParse(t, b.String()).Compile(flattenSources, false)
	if err == nil || !strings.Contains(err.Error(), "超出大小限制") {
		t.Errorf("alias bomb: %v", err)
	}
}
