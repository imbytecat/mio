package profile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
)

func said(rules []rule.Rule) string {
	var out []string
	for _, r := range rules {
		out = append(out, r.Type+","+r.Value)
	}
	return strings.Join(out, " ")
}

func TestDomainRules(t *testing.T) {
	for entry, want := range map[string]string{
		"A.test":             "DOMAIN,a.test",
		"+.a.test":           "DOMAIN-SUFFIX,a.test",
		"*.a.test":           rule.DomainPattern + ",*.a.test",
		".a.test":            rule.DomainPattern + ",.a.test",
		"+.*.a.test":         rule.DomainPattern + ",+.*.a.test",
		"+.例子.测试":            "DOMAIN-SUFFIX,xn--fsqu00a.xn--0zwm56d",
		"geosite:cn,!us":     "GEOSITE,cn GEOSITE,!us",
		"GeoSite:cn@ads":     "GEOSITE,cn@ads",
		"rule-set:a, b":      "RULE-SET,a RULE-SET,b",
		"a.test, +.b.test, ": "DOMAIN,a.test DOMAIN-SUFFIX,b.test",
	} {
		if got := said(DomainRules(entry)); got != want {
			t.Errorf("%s: %s, want %s", entry, got, want)
		}
	}
}

func TestParseDNSServer(t *testing.T) {
	for raw, want := range map[string]DNSServer{
		"223.5.5.5":                            {Type: "udp", Host: "223.5.5.5", Port: 53},
		" 223.5.5.5 ":                          {Type: "udp", Host: "223.5.5.5", Port: 53},
		"223.5.5.5/24":                         {Type: "udp", Host: "223.5.5.5", Port: 53},
		"2400:3200::1":                         {Type: "udp", Host: "2400:3200::1", Port: 53},
		"[2400:3200::1]:5353":                  {Type: "udp", Host: "2400:3200::1", Port: 5353},
		"8.8.8.8:5353#节点选择":                    {Type: "udp", Host: "8.8.8.8", Port: 5353, Outbound: "节点选择"},
		"tcp://8.8.8.8":                        {Type: "tcp", Host: "8.8.8.8", Port: 53},
		"tls://dns.test#skip-cert-verify=true": {Type: "tls", Host: "dns.test", Port: 853, SkipVerify: true},
		"quic://dns.test:784":                  {Type: "quic", Host: "dns.test", Port: 784},
		"https://dns.test":                     {Type: "https", Host: "dns.test", Port: 443, Path: "/dns-query"},
		"https://1.1.1.1/q#Proxy&h3=true":      {Type: "h3", Host: "1.1.1.1", Port: 443, Path: "/q", Outbound: "Proxy"},
		"https://dns.test/dns-query#RULES":     {Type: "https", Host: "dns.test", Port: 443, Path: "/dns-query", Outbound: ByRules},
		"https://me:p%40ss@dns.test/q":         {Type: "https", Host: "dns.test", Port: 443, Path: "/q", Login: "me:p@ss"},
		"TLS://Dns.Test#ecs=1.1.1.0/24&A&disable-ipv6=true&disable-ipv4=false&h3=true": {Type: "tls", Host: "Dns.Test", Port: 853,
			Outbound: "A", Extra: "ecs、disable-ipv6"},
		"http://1.1.1.1:8053": {Type: "http", Host: "1.1.1.1", Port: 8053, Path: "/dns-query"},
		"ts://My-Net":         {Type: "tailscale", Host: "My-Net"},
		"easytier://net":      {Type: "easytier", Host: "net"},
		"system":              {Type: "system"},
		"dhcp://en0":          {Type: "dhcp", Host: "en0"},
		"dhcp://system":       {Type: "system"},
		"rcode://refused":     {Type: "rcode", Host: "refused"},
	} {
		want.Raw = raw
		if got, ok := ParseDNSServer(raw); !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "ftp://a.test", "https://", "sdns://AgcAAAAAAAAAB", "h3://a.test", "1.1.1.1:99999", "1.1.1.1:0", "a:b", "x y",
		"geosite:cn", "2400:3200::1/64", "fe80::1%eth0", "rcode://nope", "dhcp://", "ts://", "*", "a..b"} {
		if got, ok := ParseDNSServer(raw); ok {
			t.Errorf("%s: %+v", raw, got)
		}
	}
}

func servers(list []DNSServer) string {
	var out []string
	for _, s := range list {
		text := s.Type
		if s.Host != "" {
			text += ":" + s.Host
		}
		if s.Outbound != "" {
			text += "#" + s.Outbound
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func TestDNSServers(t *testing.T) {
	read := func(text string) DNSServers { return readSettings(mustParse(t, "dns:\n"+text).root).DNS.Servers() }
	s := read(`  enable: true
  respect-rules: true
  prefer-h3: true
  nameserver: [https://a.test/q, 'tls://b.test#Proxy', http://c.test]
  default-nameserver: [1.1.1.1, dns.test, system]
  proxy-server-nameserver: [223.5.5.5]
  direct-nameserver: [system]
  fallback: [8.8.8.8]
  nameserver-policy:
    '+.test': 1.0.0.1
    'geosite:cn': 2.0.0.1
    '+.example.com,a.example.com': 3.0.0.1
    'b.example.com': [4.0.0.1]
    'broken.test': [ts://x]
`)
	for _, tc := range []struct{ what, got, want string }{
		{"main", servers(s.Main), "h3:a.test#RULES tls:b.test#Proxy"},
		{"bootstrap", servers(s.Bootstrap), "udp:1.1.1.1 system"},
		{"nodes", servers(s.Nodes), "udp:223.5.5.5"},
		{"direct", servers(s.Direct), "system"},
		{"fallback", servers(s.Fallback), "udp:8.8.8.8#RULES"},
		{"skipped", strings.Join(s.Skipped, " "), "http://c.test ts://x"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %s, want %s", tc.what, tc.got, tc.want)
		}
	}
	// The closest name wins whatever the order; categories stay in place.
	var policy []string
	for _, p := range s.Policy {
		policy = append(policy, said(p.Names)+" → "+servers(p.Servers))
	}
	if want := []string{
		"DOMAIN-SUFFIX,test → udp:1.0.0.1#RULES",
		"GEOSITE,cn → udp:2.0.0.1#RULES",
		"DOMAIN,a.example.com → udp:3.0.0.1#RULES",
		"DOMAIN,b.example.com → udp:4.0.0.1#RULES",
		"DOMAIN-SUFFIX,example.com → udp:3.0.0.1#RULES",
	}; !slices.Equal(policy, want) {
		t.Errorf("policy: %q", policy)
	}

	// Without settings the device's own server answers; with too few, what
	// Mihomo would use.
	if s := read("  enable: false\n  nameserver: [1.1.1.1]\n"); servers(s.Main) != "system" || servers(s.Bootstrap) != "system" {
		t.Errorf("off: %+v", s)
	}
	if s := read("  enable: true\n"); servers(s.Main) != "https:doh.pub tls:223.5.5.5" || len(s.Bootstrap) != 4 {
		t.Errorf("defaults: %+v", s)
	}
	if s := read("  enable: true\n  nameserver: [http://a]\n  default-nameserver: [dns.test]\n"); servers(s.Main) != "system" || servers(s.Bootstrap) != "system" {
		t.Errorf("none it can ask: %+v", s)
	}
}

func TestFakeRules(t *testing.T) {
	for _, tc := range []struct {
		dns  DNS
		want string
	}{
		{DNS{}, "DOMAIN,dns.msftncsi.com:false DOMAIN,www.msftncsi.com:false DOMAIN,www.msftconnecttest.com:false MATCH,:true"},
		{DNS{FakeIPFilter: []string{}}, "MATCH,:true"},
		{DNS{FakeIPFilter: []string{"+.lan", "geosite:cn"}}, "DOMAIN-SUFFIX,lan:false GEOSITE,cn:false MATCH,:true"},
		{DNS{FakeIPFilterMode: "whitelist", FakeIPFilter: []string{"+.a.test"}}, "DOMAIN-SUFFIX,a.test:true MATCH,:false"},
		{DNS{FakeIPFilterMode: "rule", FakeIPFilter: []string{"DOMAIN-SUFFIX,a.test,fake-ip", "DOMAIN,b.test,real-ip", "nonsense", "MATCH,real-ip", "DOMAIN,c.test,fake-ip"}},
			"DOMAIN-SUFFIX,a.test:true DOMAIN,b.test:false MATCH,:false"},
		{DNS{FakeIPFilterMode: "rule", FakeIPFilter: []string{"DOMAIN,b.test,real-ip"}}, "DOMAIN,b.test:false MATCH,:true"},
	} {
		var got []string
		for _, r := range tc.dns.FakeRules() {
			got = append(got, fmt.Sprintf("%s,%s:%v", r.Type, r.Value, r.Fake))
		}
		if text := strings.Join(got, " "); text != tc.want {
			t.Errorf("%+v:\n got %s\nwant %s", tc.dns, text, tc.want)
		}
	}
}

func TestRoute(t *testing.T) {
	src := testSources
	src.GeoSite = func() (*GeoSite, error) { return LoadGeoSite(testSite) }
	src.GeoIP = func() (*GeoIP, error) { return LoadGeoIP(testIP) }
	src.RuleSet = func(RuleProvider) (*RuleSet, error) { return ParseRuleSet("domain", []byte("+.set.test\n")) }
	p, err := mustParse(t, `rule-providers:
  s: {type: http, url: mio://rulesets/s}
rules:
  - {rule: "MATCH,DIRECT", disabled: true}
  - DST-PORT,853,REJECT
  - RULE-SET,s,A
  - GEOSITE,cn,B
  - GEOIP,cn,C
  - IP-CIDR,10.0.0.0/8,D
  - PROCESS-NAME,x,E
  - MATCH,F
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT]}
  - {name: B, type: select, proxies: [DIRECT]}
  - {name: C, type: select, proxies: [DIRECT]}
  - {name: D, type: select, proxies: [DIRECT]}
  - {name: E, type: select, proxies: [DIRECT]}
  - {name: F, type: select, proxies: [DIRECT]}
`).Plan(src)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"a.set.test": "A", "www.example.cn": "B", "1.0.1.1": "C", "10.1.1.1": "D", "other.test": "F", "9.9.9.9": "F"} {
		if got := p.Route(host, 443); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	if got := p.Route("other.test", 853); got != "REJECT" {
		t.Errorf("port: %s", got)
	}
	// Categories the databases lack hold nothing.
	if rules, err := p.GeoRules("GEOSITE", "nope"); err != nil || len(rules) != 0 {
		t.Errorf("missing category: %v %v", rules, err)
	}
	if rules, err := p.GeoRules("GEOIP", "private"); err != nil || said(rules) != "IP-CIDR,10.0.0.0/8" {
		t.Errorf("private: %v %v", rules, err)
	}
	if got := p.GeoFile("geosite-geolocation-!cn.srs"); got != "https://mio.test/sub/TOKEN/geo/geosite-geolocation-%21cn.srs" {
		t.Errorf("file: %s", got)
	}
}

func TestPlanGroups(t *testing.T) {
	p, err := mustParse(t, `auto: &auto {type: url-test, include-all: true, interval: '300', mihomo: {lazy: false}}
mihomo: {tcp-concurrent: true}
proxy-providers:
  airport: {type: http, url: mio://sources/airport}
proxy-groups:
  - {name: A, <<: *auto, tolerance: 50, url: https://cp.test}
  - {name: B, type: load-balance, proxies: [A], strategy: round-robin}
rules:
  - DOMAIN-SUFFIX,中国,DIRECT
  - DOMAIN,Example.COM,节点
  - MATCH,B
`+"proxies:\n  - {name: 节点, type: direct}\n").Plan(testSources)
	if err != nil {
		t.Fatal(err)
	}
	if want := (GroupOptions{URL: "https://cp.test", Interval: 300, Tolerance: 50}); p.Groups[0].GroupOptions != want || p.Groups[1].Strategy != "round-robin" {
		t.Errorf("options: %+v %+v", p.Groups[0].GroupOptions, p.Groups[1].GroupOptions)
	}
	if !slices.Equal(p.Groups[0].Members, []string{"节点", "HK 1"}) || !slices.Equal(p.Groups[1].Members, []string{"A"}) {
		t.Errorf("members: %v %v", p.Groups[0].Members, p.Groups[1].Members)
	}
	m, _ := decodeMap(p.Section("mihomo"))
	g, _ := decodeMap(p.Groups[0].Section("mihomo"))
	if !reflect.DeepEqual(m, map[string]any{"tcp-concurrent": true}) || !reflect.DeepEqual(g, map[string]any{"lazy": false}) ||
		p.Section("dae") != nil || p.Groups[1].Section("mihomo") != nil {
		t.Errorf("sections: %v %v", m, g)
	}
	// The document has none of them, and names in the ASCII connections use.
	out, err := EncodeYAML(p.Document())
	if err != nil || strings.Contains(string(out), "mihomo") || strings.Contains(string(out), "auto") {
		t.Errorf("document: %v\n%s", err, out)
	}
	if want := "rules:\n  - DOMAIN-SUFFIX,xn--fiqs8s,DIRECT\n  - DOMAIN,Example.COM,节点\n  - MATCH,B\n"; !strings.Contains(string(out), want) {
		t.Errorf("rules in\n%s", out)
	}
}

func TestCheckChains(t *testing.T) {
	c := mustParse(t, `proxy-providers:
  a: {type: http, url: mio://sources/a}
  b: {type: http, url: mio://sources/b}
proxy-groups:
  - {name: Exit, type: select, include-all: true}
rules:
  - MATCH,Exit
`)
	place := func(dialers map[string]string, known ...string) map[string][]ProviderNode {
		placed := placedNodes(c, map[string][]string{"a": {"A1", "A2", "X"}, "b": {"B1", "X"}})
		for provider, nodes := range placed {
			if !slices.Contains(known, provider) {
				delete(placed, provider)
				continue
			}
			for i, n := range nodes {
				nodes[i].Via = dialers[n.As]
			}
		}
		return placed
	}
	for _, tc := range []struct {
		placed map[string][]ProviderNode
		want   []string
	}{
		{place(map[string]string{"A1": "B1", "B1": "DIRECT"}, "a", "b"), nil},
		{place(map[string]string{"A1": "Gone", "A2": "Gone", "B1": "Gone"}, "a", "b"), []string{
			"error: a 的节点 A1 的前置代理 Gone 不存在", "error: b 的节点 B1 的前置代理 Gone 不存在"}},
		{place(map[string]string{"A1": "B1"}, "a"), []string{
			"warning: a 的节点 A1 的前置代理 B1 不存在，来源「b」尚未下载完成，暂无法确认"}},
		{place(map[string]string{"A1": "B1", "B1": "X (2)", "X (2)": "A1"}, "a", "b"), []string{
			"error: 前置代理循环：A1 → B1 → X (2) → A1"}},
	} {
		if got := messages(c.Check(tc.placed)); !slices.Equal(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	// A node's own dialer is one of its source, whatever it is called now.
	placed := c.Place(map[string][]node.Summary{"a": {{Name: "X"}}, "b": {{Name: "X"}, {Name: "Y", Dialer: "X"}, {Name: "Z", Dialer: "Exit"}}})
	if got := placed["b"]; got[1].Via != "X (2)" || got[2].Via != "Exit" {
		t.Errorf("placed: %+v", got)
	}
}

// Neither planning nor writing a file changes what it is made from.
func TestPlanOnlyReads(t *testing.T) {
	const text = "shared: &shared {type: select}\n" + flattenSource + "\nmihomo:\n  tcp-concurrent: true\n"
	c := mustParse(t, text)
	first, err := document(c, flattenSources)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Plan(flattenSources)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		root := p.Document()
		if p.Section("mihomo") == nil || c.Section("mihomo") == nil || lookup(root, "mihomo") != nil {
			t.Fatal("the section moved")
		}
		out, err := EncodeYAML(root)
		if err != nil || string(out) != string(first) {
			t.Fatalf("%v: another document:\n%s\nafter\n%s", err, out, first)
		}
	}
	if c.GeoURL("geosite") != mustParse(t, text).GeoURL("geosite") {
		t.Error("the config gets its databases elsewhere")
	}
}
