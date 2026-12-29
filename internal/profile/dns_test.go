package profile

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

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

func TestNameRules(t *testing.T) {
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
		if got := said(nameRules(entry)); got != want {
			t.Errorf("%s: %s, want %s", entry, got, want)
		}
	}
}

func TestParseDNSServer(t *testing.T) {
	for raw, want := range map[string]dnsServer{
		"223.5.5.5":                            {Type: "udp", Host: "223.5.5.5", Port: 53},
		" 223.5.5.5 ":                          {Type: "udp", Host: "223.5.5.5", Port: 53},
		"223.5.5.5/24":                         {Type: "udp", Host: "223.5.5.5", Port: 53},
		"2400:3200::1":                         {Type: "udp", Host: "2400:3200::1", Port: 53},
		"[2400:3200::1]:5353":                  {Type: "udp", Host: "2400:3200::1", Port: 5353},
		"8.8.8.8:5353#节点选择":                    {Type: "udp", Host: "8.8.8.8", Port: 5353, Outbound: "节点选择"},
		"tcp://8.8.8.8":                        {Type: "tcp", Host: "8.8.8.8", Port: 53},
		"tls://dns.test#skip-cert-verify=true": {Type: "tls", Host: "dns.test", Port: 853},
		"quic://dns.test:784":                  {Type: "quic", Host: "dns.test", Port: 784},
		"https://dns.test":                     {Type: "https", Host: "dns.test", Port: 443},
		"https://1.1.1.1/q#Proxy&h3=true":      {Type: "h3", Host: "1.1.1.1", Port: 443, Outbound: "Proxy"},
		"https://dns.test/dns-query#RULES":     {Type: "https", Host: "dns.test", Port: 443, Outbound: byRules},
		"https://me:p%40ss@dns.test/q":         {Type: "https", Host: "dns.test", Port: 443},
		"TLS://Dns.Test#ecs=1.1.1.0/24&A&disable-ipv6=true&disable-qtype-65=true&x=1&h3=true": {Type: "tls", Host: "Dns.Test", Port: 853, Outbound: "A", Unknown: "x"},
		"http://1.1.1.1:8053": {Type: "http", Host: "1.1.1.1", Port: 8053},
		"ts://My-Net":         {Type: "tailscale", Host: "My-Net"},
		"tailscale://%E5%AE%B6:1/#A&ecs=1.1.1.0/24&x=1": {Type: "tailscale", Host: "家:1", Unknown: "A、x"},
		"easytier://net":  {Type: "easytier", Host: "net"},
		"system":          {Type: "system"},
		"dhcp://en0":      {Type: "dhcp", Host: "en0"},
		"dhcp://system":   {Type: "system"},
		"rcode://refused": {Type: "rcode", Host: "refused"},
		// The last outbound counts, and an interface only without one.
		"1.1.1.1#A&B": {Type: "udp", Host: "1.1.1.1", Port: 53, Outbound: "B"},
		"1.1.1.1#interface-name=en0&ecs=1.1.1.0/24": {Type: "udp", Host: "1.1.1.1", Port: 53, Interface: "en0"},
		"1.1.1.1#interface-name=en0&A":              {Type: "udp", Host: "1.1.1.1", Port: 53, Outbound: "A", Unknown: "interface-name"},
		"1.1.1.1#interface-name=":                   {Type: "udp", Host: "1.1.1.1", Port: 53, Unknown: "interface-name"},
	} {
		want.Raw = raw
		if got, ok := parseDNSServer(raw); !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"", "ftp://a.test", "https://", "sdns://AgcAAAAAAAAAB", "h3://a.test", "1.1.1.1:99999", "1.1.1.1:0", "a:b", "x y",
		"geosite:cn", "2400:3200::1/64", "fe80::1%eth0", "rcode://nope", "dhcp://", "ts://", "*", "a..b"} {
		if got, ok := parseDNSServer(raw); ok {
			t.Errorf("%s: %+v", raw, got)
		}
	}
}

// What Mihomo gets of a server, and what messages call it.
func TestServerTexts(t *testing.T) {
	for raw, want := range map[string][3]string{
		"1.1.1.1":                    {"1.1.1.1", "1.1.1.1", "1.1.1.1"},
		"https://a.test/q#A&h3=true": {"https://a.test/q#A&h3=true", "https://a.test/q#RULES&h3=true", "https://a.test/q"},
		"tls://a.test#interface-name=en0&ecs=1.0.0.0/8": {"tls://a.test#en0&ecs=1.0.0.0/8", "tls://a.test#interface-name=en0&ecs=1.0.0.0/8", "tls://a.test"},
		"https://me:secret@a.test/q":                    {"https://me:secret@a.test/q", "https://me:secret@a.test/q", "https://a.test/q"},
		"system":                                        {"system", "system", "系统 DNS"},
	} {
		srv, ok := parseDNSServer(raw)
		if got := [3]string{onInterface(raw), throughRules(raw), srv.named()}; !ok || got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	out := write(t, "rules: ['MATCH,DIRECT']\ndns: {enable: true, nameserver: ['1.1.1.1#interface-name=en0'], nameserver-policy: {a.test: 'tls://1.1.1.1#ecs=1.1.1.0/24&interface-name=en1'}}\n", geoBase)
	if want := "nameserver: ['1.1.1.1#en0'], nameserver-policy: {a.test: 'tls://1.1.1.1#ecs=1.1.1.0/24&en1'}"; !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
}

func listed(list []dnsServer) string {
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
	read := func(text string) (main, bootstraps, fallback string, d *device) {
		d = deviceOf(t, mustParse(t, "proxy-groups: [{name: Proxy, type: select, proxies: [DIRECT]}]\ndns:\n"+text), nil, testSources)
		dns := tree.Lookup(d.root, "dns")
		return listed(d.mainServers(dns)), listed(d.servers(tree.Lookup(dns, "default-nameserver"), false, usualBootstraps...)), listed(d.servers(tree.Lookup(dns, "fallback"), true)), d
	}
	main, bootstraps, fallback, d := read(`  enable: true
  respect-rules: true
  nameserver: [https://a.test/q, 'tls://b.test#Proxy', http://c.test, 'tls://d.test#interface-name=en0', system]
  default-nameserver: [1.1.1.1, system]
  fallback: [8.8.8.8]
  nameserver-policy:
    '+.test': 1.0.0.1
    'geosite:cn,gfw': 2.0.0.1
    'b.example.com': [4.0.0.1, 'ts://x']
`)
	// Rules have a say about all of these but the first ones.
	for _, tc := range []struct{ what, got, want string }{
		{"main", main, "https:a.test#RULES tls:b.test#Proxy http:c.test#RULES tls:d.test system"},
		{"bootstraps", bootstraps, "udp:1.1.1.1 system"},
		{"fallback", fallback, "udp:8.8.8.8#RULES"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %s, want %s", tc.what, tc.got, tc.want)
		}
	}
	var policy []string
	for _, p := range d.policy(tree.Lookup(tree.Lookup(d.root, "dns"), "nameserver-policy"), true) {
		policy = append(policy, said(p.names)+" → "+listed(p.servers))
	}
	if want := []string{
		"DOMAIN-SUFFIX,test → udp:1.0.0.1#RULES",
		"GEOSITE,cn GEOSITE,gfw → udp:2.0.0.1#RULES",
		"DOMAIN,b.example.com → udp:4.0.0.1#RULES",
	}; !slices.Equal(policy, want) {
		t.Errorf("policy: %q", policy)
	}
	// Without settings, what Mihomo would use.
	if main, bootstraps, fallback, _ := read("  enable: true\n"); main != "https:doh.pub tls:223.5.5.5" || bootstraps != "udp:114.114.114.114 udp:223.5.5.5 udp:8.8.8.8 udp:1.0.0.1" || fallback != "" {
		t.Errorf("defaults: %s, %s, %s", main, bootstraps, fallback)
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
		out := unchecked(t, "rules: ['MATCH,DIRECT']\ndns: {enable: true, nameserver-policy: "+strings.ReplaceAll(text, ": ", ": 1.1.1.")+"}\n", geoBase)
		var got []string
		for key, value := range tree.Pairs(tree.Lookup(tree.Lookup(parsed(t, out), "dns"), "nameserver-policy")) {
			got = append(got, key.Value+": "+strings.TrimPrefix(value.Value, "1.1.1."))
		}
		if got := strings.Join(got, " "); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
}

// Servers may be reached as the rules say.
func TestRoute(t *testing.T) {
	src := testSources
	src.GeoSite = func() (*geo.Site, error) { return geo.LoadSite(testSite) }
	src.GeoIP = func() (*geo.IP, error) { return geo.LoadIP(testIP) }
	src.RuleSet = func(RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines([]string{"+.set.test"}), nil }
	d := deviceOf(t, mustParse(t, `hosts: {'*.known.test': alias.test, alias.test: 1.0.1.1}
rule-providers:
  s: {type: http, url: mio://rulesets/s}
rules:
  - {rule: "MATCH,DIRECT", disabled: true}
  - DOMAIN-SUFFIX,test,PASS
  - SUB-RULE,(DOMAIN-SUFFIX,sub.test),x
  - DST-PORT,853,REJECT
  - AND,((NETWORK,udp),(DST-PORT,53)),D
  - RULE-SET,s,A
  - GEOSITE,cn,B
  - GEOIP,lan,DIRECT,no-resolve
  - GEOIP,cn,C,no-resolve
  - IP-CIDR,10.0.0.0/8,D
  - PROCESS-NAME,x,E
  - MATCH,F
sub-rules: {x: ["NETWORK,udp,A", "DST-PORT,443,D"]}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT]}
  - {name: B, type: select, proxies: [DIRECT]}
  - {name: C, type: select, proxies: [DIRECT]}
  - {name: D, type: select, proxies: [DIRECT]}
  - {name: E, type: select, proxies: [DIRECT]}
  - {name: F, type: select, proxies: [DIRECT]}
`), nil, src)
	for host, want := range map[string]string{"a.set.test": "A", "www.example.cn": "B", "1.0.1.1": "C", "10.1.1.1": "DIRECT", "9.9.9.9": "F",
		"a.known.test": "C", "other.test": "F", "x.sub.test": "D"} {
		if got := d.route(dnsServer{Type: "https", Host: host, Port: 443}); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
	for typ, want := range map[string]string{"tls": "REJECT", "quic": "REJECT", "udp": "D", "tcp": "F"} {
		port := map[bool]int{true: 853, false: 53}[want == "REJECT"]
		if got := d.route(dnsServer{Type: typ, Host: "other.test", Port: port}); got != want {
			t.Errorf("%s: %s, want %s", typ, got, want)
		}
	}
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
		{"GEOIP,cn,DIRECT;MATCH,G", "G"},
		{"NOT,((GEOIP,cn)),G;MATCH,DIRECT", "G"},
		{"GEOIP,!cn,G;DST-PORT,53,REJECT;MATCH,DIRECT", "G"},
		{"NOT,((GEOIP,cn)),G", "G"},
		{"NOT,((GEOIP,cn)),G;IP-CIDR,1.0.1.0/24,H;DOMAIN,b.test,DIRECT;MATCH,H",
			"G"},
		{"IP-CIDR,8.8.8.8/32,G", "DIRECT"},
		{"IP-CIDR,0.0.0.0/0,G", "G"},
		// None of the addresses networks use for themselves.
		{"GEOIP,private,DIRECT;IP-CIDR,192.168.1.0/24,DIRECT;MATCH,G", "G"},
		{"NOT,((GEOIP,private)),G;MATCH,DIRECT", "G"},
		{"GEOIP,!lan,G;MATCH,DIRECT", "G"},
		// Other conditions may decide whatever the address is.
		{"AND,((GEOIP,cn),(DST-PORT,53)),DIRECT;MATCH,G", "G"},
		{"AND,((GEOIP,cn),(DST-PORT,443)),DIRECT;MATCH,G", "G"},
		{"AND,((NOT,((GEOIP,cn))),(PROCESS-NAME,x)),G;MATCH,DIRECT", "DIRECT"},
		{"OR,((GEOIP,cn),(DOMAIN,b.test)),DIRECT;MATCH,G", "DIRECT"},
		{"OR,((GEOIP,cn),(DOMAIN,c.test)),DIRECT;MATCH,G", "G"},
		{"OR,((NOT,((GEOIP,cn))),(DOMAIN,b.test)),G;MATCH,DIRECT", "G"},
		{"OR,((NOT,((GEOIP,cn))),(PROCESS-NAME,x)),G;MATCH,DIRECT", "G"},
		{"RULE-SET,s,G;MATCH,DIRECT", "G"},
		// Mihomo's own connections come from nowhere.
		{"NOT,((SRC-IP-CIDR,192.168.1.0/24)),G;MATCH,DIRECT", "G"},
		{"AND,((NOT,((PROCESS-NAME,x))),(NOT,((IN-USER,x)))),G;MATCH,DIRECT", "G"},
	} {
		d := deviceOf(t, mustParse(t, `rule-providers:
  s: {type: http, url: mio://rulesets/s}
proxy-groups:
  - {name: G, type: select, proxies: [DIRECT]}
  - {name: H, type: select, proxies: [DIRECT]}
rules:
  - "`+strings.ReplaceAll(tc.rules, ";", "\"\n  - \"")+`"
`), nil, src)
		if got := d.route(dnsServer{Type: "https", Host: "b.test", Port: 443}); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.rules, got, tc.want)
		}
	}
}

// The servers that are asked where a node is.
func TestFinders(t *testing.T) {
	src := testSources
	src.GeoSite = func() (*geo.Site, error) { return geo.LoadSite(testSite) }
	src.RuleSet = func(RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines([]string{"+.set.test"}), nil }
	servers := func(settings, host string) string {
		d := deviceOf(t, mustParse(t, `rule-providers: {s: {type: http, url: mio://rulesets/s}}
rules: ["MATCH,DIRECT"]
dns:
  enable: true
  nameserver: [1.1.1.1, 1.1.1.2]
  nameserver-policy: {"+.example.com": 2.2.2.1, a.example.com: [2.2.2.2, 2.2.2.3], "rule-set:s": 2.2.2.4, "geosite:cn": 2.2.2.5}
`+settings), nil, src)
		var out []string
		first, after := d.asked(d.finders(tree.Lookup(d.root, "dns")), host)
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
	const own = "  proxy-server-nameserver: [3.3.3.3]\n  proxy-server-nameserver-policy: {'+.example.com': 5.5.5.5}\n"
	if got := servers(own, "a.example.com") + ", " + servers(own, "a.test"); got != "5.5.5.5, 3.3.3.3" {
		t.Errorf("for some nodes: %s", got)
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
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "Gone"}, {Name: "A2", Dialer: "Gone"}}, "b": {{Name: "B1", Dialer: "Gone"}}}, []string{"warning: 策略组“Exit”没有成员，经过该策略组的连接将直连",
			"error: 来源“a”的节点“A1”的前置代理“Gone”不存在", "error: 来源“b”的节点“B1”的前置代理“Gone”不存在"}},
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "B1"}}}, []string{
			"warning: 来源“a”的节点“A1”的前置代理“B1”不存在，但来源“b”的节点尚未获取，暂时无法确认"}},
		// X is the name of a node of a, so the one of b has a number.
		{map[string][]node.Summary{"a": {{Name: "A1", Dialer: "B1"}, {Name: "X"}}, "b": {{Name: "B1", Dialer: "X"}, {Name: "X", Dialer: "A1"}}}, []string{
			"warning: 来源“b”有 1 个节点与其他节点或策略组重名，在设备上将重命名为“X (2)”。可为该来源的节点添加名称前缀", "error: 前置代理循环：A1 → B1 → X (2) → A1"}},
	} {
		if got := messages(c.Place(nodesOf(tc.nodes)).Check(nothingYet)); !slices.Equal(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	// A node's own dialer is one of its source, whatever it is called now.
	all := c.Place(nodesOf(map[string][]node.Summary{"a": {{Name: "X"}}, "b": {{Name: "X"}, {Name: "Y", Dialer: "X"}, {Name: "Z", Dialer: "Exit"}}}))
	if got := all.Nodes["b"]; got[1].Via != "X (2)" || got[2].Via != "Exit" {
		t.Errorf("placed: %+v", got)
	}
	// That of the whole provider is the one devices call so.
	c = mustParse(t, "proxy-providers:\n  a: {type: http, url: mio://sources/a}\n  b: {type: http, url: mio://sources/b, dialer-proxy: X}\n")
	all = c.Place(nodesOf(map[string][]node.Summary{"a": {{Name: "X"}}, "b": {{Name: "X"}, {Name: "Y", Dialer: "X"}}}))
	if got := all.Nodes["b"]; got[0].As != "X (2)" || got[0].Via != "X" || got[1].Via != "X" {
		t.Errorf("behind a node of another provider: %+v", got)
	}
	for _, d := range all.Check(nothingYet) {
		if d.Level == "error" {
			t.Error(d.Message)
		}
	}
}

// Writing a file changes nothing of what it is made from.
func TestWriteOnlyReads(t *testing.T) {
	c := mustParse(t, "shared: &shared {type: select}\n"+flattenSource+"\ntcp-concurrent: true\ndns: {enable: true, nameserver: ['1.1.1.1#Auto', 1.1.1.2]}\nsub-rules: {a: ['DOMAIN,a.test,Gone']}\n")
	p, err := placed(c, flattenNodes)
	if err != nil {
		t.Fatal(err)
	}
	before, err := yaml.Marshal(c.doc)
	if err != nil {
		t.Fatal(err)
	}
	var first string
	for i := range 3 {
		out, err := p.Write(nothingYet)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && string(out) != first {
			t.Fatalf("another file:\n%s\nafter\n%s", out, first)
		}
		first = string(out)
		p.Check(nothingYet)
	}
	if after, err := yaml.Marshal(c.doc); err != nil || string(after) != string(before) {
		t.Errorf("%v: another config:\n%s\nafter\n%s", err, after, before)
	}
}
