package profile

import (
	"maps"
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
	placed := c.Place(nodesOf(map[string][]node.Summary{
		"b": {{Name: "HK"}, {Name: "JP"}, {Name: "Proxy"}, {Name: "DIRECT"}, {Name: "GLOBAL"}},
		"a": {{Name: "JP"}, {Name: "HK (2)"}, {Name: "JP"}},
	}))
	names := func(list []ProviderNode) (out []string) {
		for _, n := range list {
			out = append(out, n.As)
		}
		return out
	}
	// Providers in the config's order; a name is taken by the proxies,
	// groups and builtins, then by every node before it.
	if got := names(placed.Nodes["a"]); !slices.Equal(got, []string{"JP", "HK (2)", "JP (2)"}) {
		t.Errorf("a: %v", got)
	}
	if got := names(placed.Nodes["b"]); !slices.Equal(got, []string{"HK (3)", "JP (3)", "Proxy (2)", "DIRECT (2)", "GLOBAL (2)"}) {
		t.Errorf("b: %v", got)
	}
	if _, ok := placed.Nodes["c"]; ok {
		t.Error("a provider not known yet got nodes")
	}
	if placed.Nodes["b"][0].Name != "HK" {
		t.Errorf("the name in the provider is lost: %+v", placed.Nodes["b"][0])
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

// planned works a config out with the nodes sources have, by their IDs.
func planned(c *Config, sources map[string][]node.Node, src Sources) (*Plan, error) {
	nodes := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		id, _ := p.Library()
		outcomes, err := node.Process(sources[id], p.Processing)
		if err != nil {
			return nil, err
		}
		nodes[p.Name] = node.Kept(outcomes)
	}
	return c.Place(nodes).Plan(src)
}

var flattenNodes = map[string][]node.Node{
	"airport": {
		{"name": "🇭🇰 HK 01", "type": "ss", "server": "1.1.1.1", "port": 1, "cipher": "aes-128-gcm", "password": "x"},
		{"name": "🇯🇵 JP 01", "type": "ss", "server": "1.1.1.2", "port": 1, "cipher": "aes-128-gcm", "password": "x"},
	},
	"chain": {
		{"name": "Exit", "type": "socks5", "server": "10.0.0.2", "port": 1080, "dialer-proxy": "🇭🇰 HK 01"},
		{"name": "🇭🇰 HK 01", "type": "socks5", "server": "10.0.0.3", "port": 1080},
	},
	"home": {{"name": "🏠 Home", "type": "socks5", "server": "10.0.0.1", "port": 1080}},
}

// document is the YAML of a config with everything worked out, sections
// left out: what Mihomo gets.
func document(c *Config, sources map[string][]node.Node, src Sources) ([]byte, error) {
	p, err := planned(c, sources, src)
	if err != nil {
		return nil, err
	}
	return EncodeYAML(p.Document())
}

func TestPlanFlattens(t *testing.T) {
	out, err := document(mustParse(t, flattenSource), flattenNodes, Sources{})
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

// Devices refuse the whole file for a node that connects through nothing or
// through itself, so they get the others.
func TestPlanChains(t *testing.T) {
	for _, tc := range []struct {
		nodes      []node.Summary
		left, fail string
	}{
		{[]node.Summary{{Name: "A", Dialer: "B"}, {Name: "B", Dialer: "DIRECT"}}, "A B", ""},
		{[]node.Summary{{Name: "A", Dialer: "Nowhere"}, {Name: "B", Dialer: "A"}, {Name: "C"}}, "C", ""},
		{[]node.Summary{{Name: "A", Dialer: "B"}, {Name: "B", Dialer: "A"}, {Name: "C", Dialer: "G"}}, "C", ""},
		{[]node.Summary{{Name: "A", Dialer: "Nowhere"}}, "", "所有节点来源都没有可用节点"},
	} {
		c := mustParse(t, "proxy-providers:\n  set: {type: http, url: mio://sources/set}\nproxy-groups:\n  - {name: G, type: select, proxies: [DIRECT, A]}\n")
		p, err := planned(c, nodesOf(map[string][]node.Summary{"set": tc.nodes}), Sources{})
		if err != nil {
			if err.Error() != tc.fail {
				t.Errorf("%+v: %v, want %q", tc.nodes, err, tc.fail)
			}
			continue
		}
		var left []string
		for _, n := range p.Nodes {
			left = append(left, node.Str(n["name"]))
		}
		if strings.Join(left, " ") != tc.left || slices.Contains(p.Groups[0].Members, "A") != slices.Contains(left, "A") {
			t.Errorf("%+v: left %q, group %v", tc.nodes, left, p.Groups[0].Members)
		}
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
  - {name: Nested, type: select, proxies: [Manual, Empty, HK, REJECT]}
  - {name: Vacant, type: select, proxies: [Empty]}
rules:
  - DOMAIN,example.com,Vacant
  - MATCH,Nested
`

// providerMembers are the members of its groups. Nothing offers one without
// members, and devices only get it when a rule names it.
var providerMembers = map[string][]string{
	"All":      {"HK-1", "JP-1", "US-1", "A·HK 01", "A·US 01", "A·JP 01", "A·SG 01", "B-US", "B-HK"},
	"HK":       {"HK-1", "A·HK 01", "B-HK"},
	"Manual":   {"HK", "DIRECT", "A·JP 01"},
	"NoVmess":  {"JP-1"},
	"Fallback": {"DIRECT"},
	"Ordered":  {"JP-1", "US-1", "A·US 01", "B-US", "A·HK 01", "B-HK"},
	"Excluded": {"A·HK 01", "A·JP 01", "A·SG 01", "B-HK"},
	"Mixed":    {"All", "US-1", "A·HK 01", "A·US 01", "B-US"},
	"Nested":   {"Manual", "HK", "REJECT"},
	"Vacant":   {"DIRECT"},
}

// membersInMihomo are those Mihomo gives them. It filters and orders the
// members a group lists along with the nodes it draws, types go by one of
// their names in a group, and a group without members is as good as any.
func membersInMihomo() map[string][]string {
	out := maps.Clone(providerMembers)
	out["Empty"] = []string{"COMPATIBLE"}
	out["Nested"] = []string{"Manual", "Empty", "HK", "REJECT"}
	out["Vacant"] = []string{"Empty"}
	out["NoVmess"] = []string{"HK-1", "JP-1"}
	out["Ordered"] = []string{"US-1", "A·US 01", "B-US", "A·HK 01", "B-HK", "JP-1"}
	return out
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
		outcomes, err := node.Process(nodes, p.Processing)
		if err != nil {
			t.Fatal(err)
		}
		library[p.Name] = node.Kept(outcomes)
	}
	start, end := strings.Index(providerGroups, "proxy-providers:"), strings.Index(providerGroups, "proxy-groups:")
	text := providerGroups[:start] + "proxy-providers:\n  subA: {type: http, url: mio://sources/subA}\n  subB: {type: http, url: mio://sources/subB}\n" + providerGroups[end:]
	out, err := document(mustParse(t, text), library, Sources{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameGroups(t *testing.T, who string, got, want map[string][]string) {
	t.Helper()
	for name, list := range want {
		if !slices.Equal(got[name], list) {
			t.Errorf("%s has %q in %s, want %q", who, got[name], name, list)
		}
	}
}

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
	if len(got) != len(providerMembers) {
		t.Errorf("%d groups, want %d", len(got), len(providerMembers))
	}
	sameGroups(t, "Mio", got, providerMembers)
}

func TestFlattenedGroupsInMihomo(t *testing.T) {
	kerneltest.Mihomo.Program(t)
	sameGroups(t, "Mihomo with providers", kerneltest.Groups(t, []byte(providerGroups)), membersInMihomo())
	sameGroups(t, "Mihomo with Mio's file", kerneltest.Groups(t, flattenedGroups(t)), providerMembers)
}
