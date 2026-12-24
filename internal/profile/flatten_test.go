package profile

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/node"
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

// document is the YAML of a config with everything worked out, sections
// left out: what Mihomo gets.
func document(c *Config, src Sources) ([]byte, error) {
	p, err := c.Plan(src)
	if err != nil {
		return nil, err
	}
	return EncodeYAML(p.Document())
}

func TestPlanFlattens(t *testing.T) {
	out, err := document(mustParse(t, flattenSource), flattenSources)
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

func TestPlanChains(t *testing.T) {
	compile := func(nodes ...node.Node) error {
		_, err := mustParse(t, "proxy-providers:\n  set: {type: http, url: mio://sources/set}\n").
			Plan(sourcesOf(map[string][]node.Node{"set": nodes}))
		return err
	}
	err := compile(node.Node{"name": "A", "type": "socks5", "server": "1.1.1.1", "port": 1, "dialer-proxy": "Nowhere"})
	if err == nil || err.Error() != "节点「A」的前置代理「Nowhere」不存在" {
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

func ss(name string) string {
	return "{name: " + name + ", type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}"
}

// providerGroups is a config that leaves all the work to Mihomo: providers
// with rules of their own, and groups that pick nodes from them.
var providerGroups = `proxies:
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

// membersInMihomo is what Mihomo makes of it, which the kernel tests confirm.
var membersInMihomo = map[string][]string{
	"All":      {"HK-1", "JP-1", "US-1", "A·HK 01", "A·US 01", "A·JP 01", "A·SG 01", "B-US", "B-HK"},
	"HK":       {"HK-1", "A·HK 01", "B-HK"},
	"Manual":   {"HK", "DIRECT", "A·JP 01"},
	"NoVmess":  {"HK-1", "JP-1"},
	"Empty":    {"COMPATIBLE"},
	"Fallback": {"DIRECT"},
	"Ordered":  {"US-1", "A·US 01", "B-US", "A·HK 01", "B-HK", "JP-1"},
	"Excluded": {"A·HK 01", "A·JP 01", "A·SG 01", "B-HK"},
	"Mixed":    {"All", "US-1", "A·HK 01", "A·US 01", "B-US"},
	"Nested":   {"Manual", "HK", "REJECT"},
}

// flattenedGroups is what devices get for providerGroups, with the nodes in
// Mio's library processed as the providers did.
func flattenedGroups(t *testing.T) []byte {
	t.Helper()
	library := map[string][]node.Node{}
	for _, p := range mustParse(t, providerGroups).ProxyProviders {
		var nodes []node.Node
		for _, n := range p.Payload {
			nodes = append(nodes, n.Spec)
		}
		outcomes, err := node.Process(nodes, node.Rules{Filter: p.Filter, ExcludeFilter: p.ExcludeFilter, ExcludeType: p.ExcludeType, Override: p.Override})
		if err != nil {
			t.Fatal(err)
		}
		library[p.Name] = node.Kept(outcomes)
	}
	start, end := strings.Index(providerGroups, "proxy-providers:"), strings.Index(providerGroups, "proxy-groups:")
	text := providerGroups[:start] + "proxy-providers:\n  subA: {type: http, url: mio://sources/subA}\n  subB: {type: http, url: mio://sources/subB}\n" + providerGroups[end:]
	out, err := document(mustParse(t, text), sourcesOf(library))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameGroups(t *testing.T, who string, got map[string][]string) {
	t.Helper()
	for name, want := range membersInMihomo {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s has %q in %s, want %q", who, got[name], name, want)
		}
	}
}

// Mio puts in every group what Mihomo would.
func TestFlattenedGroups(t *testing.T) {
	var doc struct {
		Groups []struct {
			Name    string
			Proxies []string
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(flattenedGroups(t), &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, g := range doc.Groups {
		got[g.Name] = g.Proxies
	}
	if len(got) != len(membersInMihomo) {
		t.Errorf("%d groups, want %d", len(got), len(membersInMihomo))
	}
	sameGroups(t, "Mio", got)
}

func TestFlattenedGroupsInMihomo(t *testing.T) {
	kerneltest.Mihomo.Program(t)
	sameGroups(t, "Mihomo with providers", kerneltest.Groups(t, []byte(providerGroups)))
	sameGroups(t, "Mihomo with Mio's file", kerneltest.Groups(t, flattenedGroups(t)))
}
