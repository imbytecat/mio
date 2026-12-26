package profile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/tree"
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
		"tailscale://%E5%AE%B6:1/#A&ecs=1.1.1.0/24&x=1": {Type: "tailscale", Host: "家:1", Extra: "ecs", Unknown: "A、x"},
		"easytier://net":  {Type: "easytier", Host: "net"},
		"system":          {Type: "system"},
		"dhcp://en0":      {Type: "dhcp", Host: "en0"},
		"dhcp://system":   {Type: "system"},
		"rcode://refused": {Type: "rcode", Host: "refused"},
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
	settings := func(text string) DNS { return readSettings(mustParse(t, "dns:\n"+text).root).DNS }
	read := func(text string) DNSServers { return settings(text).Servers(DNSServer.OnlyMihomo) }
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
		{"main", servers(s.Main), "https:a.test#RULES tls:b.test#Proxy"},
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

// Names are looked up the way Mihomo's trie does it.
func TestCloseness(t *testing.T) {
	want := []string{"www.a.test", "*.a.test", "a.test", ".a.test", "+.a.test", "x.*.test", "*.*.test", "*.test", ".*.test", "+.*.test", "+.test"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortStableFunc(got, func(a, b string) int { return strings.Compare(closeness(domainRule(a)), closeness(domainRule(b))) })
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if closeness(rule.Rule{Type: "GEOSITE", Value: "cn"}) != "" {
		t.Error("a category")
	}
}

// Every name has one entry, the closest one or else the last, wherever they
// are written.
func TestNamesOfTwoEntries(t *testing.T) {
	for text, want := range map[string]string{
		"{a.test: 1, +.a.test: 2, +.b.test: 3, b.test: 4}":                             "a.test: 1 .a.test: 2 .b.test: 3 b.test: 4",
		"{.a.test: 1, +.a.test: 2}":                                                    ".a.test: 1 a.test: 2",
		"{.a.test: 1, a.test: 2, +.a.test: 3}":                                         ".a.test: 1 a.test: 2",
		"{'a.test,+.b.test': 1, A.test: 2, '+.b.test,+.c.test': 3}":                    "a.test: 2 +.b.test,+.c.test: 3",
		"{'+.a.test,a.test': 1, '*.a.test,*.a.test': 2}":                               "+.a.test,a.test: 1 *.a.test,*.a.test: 2",
		"{'*.a.test': 1, '+.*.a.test': 2}":                                             "*.a.test: 1 .*.a.test: 2",
		"{'+.a.test': 1, 'geosite:cn': 2, a.test: 3, .a.test: 4}":                      "+.a.test: 1 geosite:cn: 2",
		"{'+.a.test,b.test': 1, b.test: 2, 'geosite:cn': 3, +.a.test: 4, +.b.test: 5}": "+.a.test: 1 b.test: 2 geosite:cn: 3 .b.test: 5",
	} {
		p, err := planned(mustParse(t, "rules: ['MATCH,DIRECT']\ndns: {enable: true, nameserver-policy: "+strings.ReplaceAll(text, ": ", ": 1.1.1.")+"}\n"), nil, testSources)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range p.Settings.DNS.Policy {
			got = append(got, e.Key+": "+strings.TrimPrefix(e.Values[0], "1.1.1."))
		}
		if got := strings.Join(got, " "); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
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
	src.GeoSite = func() (*geo.Site, error) { return geo.LoadSite(testSite) }
	src.GeoIP = func() (*geo.IP, error) { return geo.LoadIP(testIP) }
	src.RuleSet = func(RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines([]string{"+.set.test"}), nil }
	p, err := planned(mustParse(t, `hosts: {'*.known.test': alias.test, alias.test: 1.0.1.1}
rule-providers:
  s: {type: http, url: mio://rulesets/s}
rules:
  - {rule: "MATCH,DIRECT", disabled: true}
  - DOMAIN-SUFFIX,test,PASS
  - DST-PORT,853,REJECT
  - AND,((NETWORK,udp),(DST-PORT,53)),D
  - RULE-SET,s,A
  - GEOSITE,cn,B
  - GEOIP,lan,DIRECT,no-resolve
  - GEOIP,cn,C,no-resolve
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
`), nil, src)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"a.set.test": "A", "www.example.cn": "B", "1.0.1.1": "C", "10.1.1.1": "DIRECT", "9.9.9.9": "F",
		"a.known.test": "C", "other.test": "F, or by GEOIP,cn,no-resolve C"} {
		if got := routeOf(p, DNSServer{Type: "https", Host: host, Port: 443}); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	for typ, want := range map[string]string{"tls": "REJECT", "quic": "REJECT", "udp": "D", "tcp": "F"} {
		port := map[bool]int{true: 853, false: 53}[want == "REJECT"]
		if got, _ := p.Route(DNSServer{Type: typ, Host: "other.test", Port: port}); got != want {
			t.Errorf("%s: %s, want %s", typ, got, want)
		}
	}
	// Categories the databases lack hold nothing.
	if rules, err := p.GeoRules("GEOSITE", "nope"); err != nil || len(rules) != 0 {
		t.Errorf("missing category: %v %v", rules, err)
	}
	// The addresses networks use for themselves are known without them.
	for _, code := range []string{"lan", "Private"} {
		if rules, err := (Sources{}).GeoRules("GEOIP", code); err != nil || !strings.Contains(said(rules), "IP-CIDR,10.0.0.0/8") {
			t.Errorf("%s: %v %v", code, rules, err)
		}
	}
	if got := p.GeoFile("geosite-geolocation-!cn.srs"); got != "https://mio.test/sub/TOKEN/geo/geosite-geolocation-%21cn.srs" {
		t.Errorf("file: %s", got)
	}
}

// routeOf is the way to a server, and those it takes with other addresses.
func routeOf(p *Plan, srv DNSServer) string {
	out, turns := p.Route(srv)
	for _, turn := range turns {
		out += ", or by " + turn.Rule.String() + " " + turn.Outbound
	}
	return out
}

// Nobody knows the address of a server here. It is taken for one that no rule
// names, whichever way round the rules are written.
func TestRouteByAddress(t *testing.T) {
	src := testSources
	src.GeoIP = func() (*geo.IP, error) { return geo.LoadIP(testIP) }
	src.RuleSet = func(RuleProvider) (*ruleset.Set, error) {
		return ruleset.ReadLines([]string{"DOMAIN,a.test", "IP-CIDR,8.8.8.0/24", "NOT,((IP-CIDR,9.9.9.0/24))"}), nil
	}
	for _, tc := range []struct{ rules, want string }{
		{"GEOIP,cn,DIRECT;MATCH,G", "G, or by GEOIP,cn DIRECT"},
		{"NOT,((GEOIP,cn)),G;MATCH,DIRECT", "G, or by NOT,((GEOIP,cn)) DIRECT"},
		{"GEOIP,!cn,G;DST-PORT,53,REJECT;MATCH,DIRECT", "G, or by GEOIP,!cn DIRECT"},
		{"NOT,((GEOIP,cn)),G", "G, or by NOT,((GEOIP,cn)) DIRECT"},
		{"NOT,((GEOIP,cn)),G;IP-CIDR,1.0.1.0/24,H;DOMAIN,b.test,DIRECT;MATCH,H",
			"G, or by NOT,((GEOIP,cn)) H, or by NOT,((GEOIP,cn)) DIRECT"},
		{"IP-CIDR,8.8.8.8/32,G", "DIRECT, or by IP-CIDR,8.8.8.8/32 G"},
		{"IP-CIDR,0.0.0.0/0,G", "G, or by IP-CIDR,0.0.0.0/0 DIRECT"},
		// None of the addresses networks use for themselves.
		{"GEOIP,private,DIRECT;IP-CIDR,192.168.1.0/24,DIRECT;MATCH,G", "G"},
		{"NOT,((GEOIP,private)),G;MATCH,DIRECT", "G"},
		{"GEOIP,!lan,G;MATCH,DIRECT", "G"},
		// Other conditions may decide whatever the address is.
		{"AND,((GEOIP,cn),(DST-PORT,53)),DIRECT;MATCH,G", "G"},
		{"AND,((GEOIP,cn),(DST-PORT,443)),DIRECT;MATCH,G", "G, or by AND,((GEOIP,cn),(DST-PORT,443)) DIRECT"},
		{"AND,((NOT,((GEOIP,cn))),(PROCESS-NAME,x)),G;MATCH,DIRECT", "DIRECT"},
		{"OR,((GEOIP,cn),(DOMAIN,b.test)),DIRECT;MATCH,G", "DIRECT"},
		{"OR,((GEOIP,cn),(DOMAIN,c.test)),DIRECT;MATCH,G", "G, or by OR,((GEOIP,cn),(DOMAIN,c.test)) DIRECT"},
		{"OR,((NOT,((GEOIP,cn))),(DOMAIN,b.test)),G;MATCH,DIRECT", "G"},
		{"OR,((NOT,((GEOIP,cn))),(PROCESS-NAME,x)),G;MATCH,DIRECT", "G, or by OR,((NOT,((GEOIP,cn))),(PROCESS-NAME,x)) DIRECT"},
		{"RULE-SET,s,G;MATCH,DIRECT", "G, or by RULE-SET,s DIRECT"},
		// A client's own connections come from nowhere.
		{"NOT,((SRC-IP-CIDR,192.168.1.0/24)),G;MATCH,DIRECT", "G"},
		{"AND,((NOT,((PROCESS-NAME,x))),(NOT,((IN-USER,x)))),G;MATCH,DIRECT", "G"},
	} {
		p, err := planned(mustParse(t, `rule-providers:
  s: {type: http, url: mio://rulesets/s}
proxy-groups:
  - {name: G, type: select, proxies: [DIRECT]}
  - {name: H, type: select, proxies: [DIRECT]}
rules:
  - "`+strings.ReplaceAll(tc.rules, ";", "\"\n  - \"")+`"
`), nil, src)
		if err != nil {
			t.Fatal(err)
		}
		if got := routeOf(p, DNSServer{Type: "https", Host: "b.test", Port: 443}); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.rules, got, tc.want)
		}
	}
}

func TestPlanGroups(t *testing.T) {
	p, err := planned(mustParse(t, `auto: &auto {type: url-test, include-all: true, interval: '60', mihomo: {lazy: false}}
mihomo: {tcp-concurrent: true}
proxy-providers:
  airport: {type: http, url: mio://sources/airport}
proxy-groups:
  - {name: A, <<: *auto, tolerance: 50, url: https://cp.test}
  - {name: B, type: load-balance, proxies: [A], strategy: round-robin}
  - {name: 2024-01-01, type: select, proxies: [A]}
rules:
  - DOMAIN-SUFFIX,中国,DIRECT
  - DOMAIN,Example.COM,节点
  - DOMAIN,a.test,2024-01-01
  - MATCH,B
`+"proxies:\n  - {name: 节点, type: direct}\n"), testNodes, testSources)
	if err != nil {
		t.Fatal(err)
	}
	// Only groups that test their members have to know how often.
	for i, want := range []GroupOptions{{URL: "https://cp.test", Interval: 60, Tolerance: 50}, {Strategy: "round-robin", Interval: 300}, {}} {
		if got := p.Groups[i].GroupOptions; got != want {
			t.Errorf("options: %+v, want %+v", got, want)
		}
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
	for _, want := range []string{"rules:\n  - DOMAIN-SUFFIX,xn--fiqs8s,DIRECT\n  - DOMAIN,Example.COM,节点\n  - DOMAIN,a.test,2024-01-01\n  - MATCH,B\n",
		// What looks like a date is not one.
		`- {name: "2024-01-01", type: select, proxies: [A]}`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestNodeServers(t *testing.T) {
	src := testSources
	src.GeoSite = func() (*geo.Site, error) { return geo.LoadSite(testSite) }
	src.RuleSet = func(RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines([]string{"+.set.test"}), nil }
	servers := func(settings, host string) string {
		p, err := planned(mustParse(t, `rule-providers: {s: {type: http, url: mio://rulesets/s}}
rules: ["MATCH,DIRECT"]
dns:
  enable: true
  nameserver: [1.1.1.1, 1.1.1.2]
  nameserver-policy: {"+.example.com": 2.2.2.1, a.example.com: [2.2.2.2, 2.2.2.3], "rule-set:s": 2.2.2.4, "geosite:cn": 2.2.2.5}
`+settings), nil, src)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		first, after := p.NodeServers(p.Settings.DNS.Servers(nil), host)
		for _, s := range first {
			out = append(out, s.Host)
		}
		for _, s := range after {
			out = append(out, "then", s.Host)
		}
		return strings.Join(out, " ")
	}
	for host, want := range map[string]string{"A.example.com": "2.2.2.2 2.2.2.3", "b.example.com": "2.2.2.1", "x.set.test": "2.2.2.4",
		"www.example.cn": "2.2.2.5", "other.test": "1.1.1.1 1.1.1.2", "192.0.2.1": "1.1.1.1 1.1.1.2"} {
		if got := servers("", host); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	// Those for nodes have the say about all of them.
	if got := servers("  proxy-server-nameserver: [3.3.3.3]\n  fallback: [4.4.4.4]\n", "a.example.com"); got != "3.3.3.3" {
		t.Errorf("for nodes: %s", got)
	}
	// Only what the main ones say is checked.
	for host, want := range map[string]string{"a.example.com": "2.2.2.2 2.2.2.3", "other.test": "1.1.1.1 1.1.1.2 then 4.4.4.4"} {
		if got := servers("  fallback: [4.4.4.4]\n", host); got != want {
			t.Errorf("%s with a fallback: %s, want %s", host, got, want)
		}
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
	for _, tc := range []struct {
		nodes map[string][]node.Summary
		want  []string
	}{
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "B1"}}, "b": {{Name: "B1", Dialer: "DIRECT"}}}, nil},
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "Gone"}, {Name: "A2", Dialer: "Gone"}}, "b": {{Name: "B1", Dialer: "Gone"}}}, []string{"warning: 策略组「Exit」没有成员，经过它的连接会直连",
			"error: 来源「a」的节点「A1」的前置代理「Gone」不存在", "error: 来源「b」的节点「B1」的前置代理「Gone」不存在"}},
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "B1"}}}, []string{
			"warning: 来源「a」的节点「A1」的前置代理「B1」不存在，但来源「b」的节点尚未取得，暂无法确认"}},
		// X is the name of a node of a, so the one of b has a number.
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "B1"}, {Name: "X"}}, "b": {{Name: "B1", Dialer: "X"}, {Name: "X", Dialer: "A1"}}}, []string{
			"warning: 来源「b」有 1 个节点与别的出口重名，在设备上改名为「X (2)」。给这个来源的节点加上名称前缀可以区分", "error: 前置代理循环：A1 → B1 → X (2) → A1"}},
	} {
		if got := messages(c.Place(nodesOf(tc.nodes)).Check()); !slices.Equal(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	// A node's own dialer is one of its source, whatever it is called now.
	placed := c.Place(nodesOf(map[string][]node.Summary{"a": {{Name: "X"}}, "b": {{Name: "X"}, {Name: "Y", Dialer: "X"}, {Name: "Z", Dialer: "Exit"}}}))
	if got := placed.Nodes["b"]; got[1].Via != "X (2)" || got[2].Via != "Exit" {
		t.Errorf("placed: %+v", got)
	}
	// That of the whole provider is the one devices call so.
	c = mustParse(t, "proxy-providers:\n  a: {type: http, url: mio://sources/a}\n  b: {type: http, url: mio://sources/b, dialer-proxy: X}\n")
	placed = c.Place(nodesOf(map[string][]node.Summary{"a": {{Name: "X"}}, "b": {{Name: "X"}, {Name: "Y", Dialer: "X"}}}))
	if got := placed.Nodes["b"]; got[0].As != "X (2)" || got[0].Via != "X" || got[1].Via != "X" {
		t.Errorf("behind a node of another provider: %+v", got)
	}
	for _, d := range placed.Check() {
		if d.Level == "error" {
			t.Error(d.Message)
		}
	}
}

// Neither planning nor writing a file changes what it is made from.
func TestPlanOnlyReads(t *testing.T) {
	const text = "shared: &shared {type: select}\n" + flattenSource + "\nmihomo:\n  tcp-concurrent: true\n"
	c := mustParse(t, text)
	first, err := document(c, flattenNodes, Sources{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := planned(c, flattenNodes, Sources{})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		root := p.Document()
		if p.Section("mihomo") == nil || c.Section("mihomo") == nil || tree.Lookup(root, "mihomo") != nil {
			t.Fatal("the section moved")
		}
		out, err := EncodeYAML(root)
		if err != nil || string(out) != string(first) {
			t.Fatalf("%v: another document:\n%s\nafter\n%s", err, out, first)
		}
	}
}
