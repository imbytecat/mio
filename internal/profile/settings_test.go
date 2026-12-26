package profile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// settingsProblems is what Check says about the settings of a config, less
// what it says about its rules.
func settingsProblems(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, d := range mustParse(t, text).Place(nil).Check() {
		misplaced := strings.Contains(d.Message, "不是通用设置") || strings.Contains(d.Message, "不需要 geox-url")
		if (d.Fix == FixAdopt) != misplaced {
			t.Errorf("fix %q for %s", d.Fix, d.Message)
		}
		out = append(out, d.Level+": "+d.Message)
	}
	return out
}

func TestCheckSettings(t *testing.T) {
	const own = " 不是通用设置。Mihomo 的设置请移到 mihomo 部分"
	for _, tc := range []struct {
		text string
		want []string
	}{
		{`mixed-port: 7890
allow-lan: on
mode: Rule
ipv6:
profile: {store-selected: true}
hosts: {a.test: [1.1.1.1, 2.2.2.2], '*.b.test': 1.1.1.1, c.test: a.test}
external-ui: ""
sniffer: {enable: true, sniff: {TLS: {}, HTTP: }}
dns: {enable: true, enhanced-mode: fake-ip, nameserver-policy: {'+.a.test': [1.1.1.1]}, fallback-filter: {geoip: false}}
tun: {stack: gVisor, include-uid: [1, 2]}
mihomo: {tcp-concurrent: true, dns: {cache-algorithm: arc}}
sing-box: {log: {timestamp: true}}
dae: {global: {lan_interface: br0}}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], interval: '300', tolerance: 50, mihomo: {hidden: true}, dae: {policy: fixed(0)}}
`, nil},
		{`tcp-concurrent: true
dns: {cache-algorithm: arc, fallback-filter: {geoip: true, extra: 1}}
sniffer:
  sniff:
    TLS: {ports: [443]}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], hidden: true}
`, []string{
			"error: tcp-concurrent" + own,
			"error: dns.cache-algorithm" + own,
			"error: dns.fallback-filter.extra" + own,
			"error: sniffer.sniff.TLS.ports" + own,
			"error: 策略组「A」的 hidden" + own,
		}},
		{`mixed-port: "7890"
ipv6: maybe
mode: fast
secret: [a]
authentication: a:b
dns: true
hosts: [a.test]
socks-port: 65536
routing-mark: -1
tun: {stack: fast, include-uid: [a], exclude-uid: [1, 4294967296]}
proxy-groups:
  - {name: A, type: load-balance, proxies: [DIRECT], strategy: random, interval: often}
`, []string{
			"error: mixed-port 需要是整数，不加引号",
			"error: ipv6 需要是 true 或 false",
			"error: mode 需要是 rule、global 或 direct",
			"error: secret 需要是单个值",
			"error: authentication 需要是文本列表",
			"error: dns 需要是一组键值",
			"error: hosts 需要是一组键值",
			"error: tun.stack 需要是 system、gvisor、mixed 或 mips",
			"error: tun.include-uid 需要是整数列表",
			"error: tun.exclude-uid 需要是 0 到 4294967294 之间的整数",
			"error: socks-port 需要是 0 到 65535 之间的整数",
			"error: routing-mark 需要是 0 到 4294967295 之间的整数",
			"error: 策略组「A」的 strategy 需要是 consistent-hashing、round-robin 或 sticky-sessions",
			"error: 策略组「A」的 interval 需要是整数，不加引号",
		}},
		// Keys that hold anchors are no settings, as long as they are only
		// there for the rest of the config.
		{`base: &base {type: select}
auto: &auto {<<: *base, interval: 300}
old: &old {a: 1}
older: &older {<<: *old}
listeners: [{users: &users [a]}, {users: *users}]
proxy-groups:
  - {<<: *auto, name: A, proxies: [DIRECT]}
`, []string{
			"warning: old 中的锚点未被引用，不会写入输出",
			"warning: older 中的锚点未被引用，不会写入输出",
			"error: listeners" + own,
		}},
		// Settings of Mihomo are that with an anchor, too.
		{`tcp-concurrent: &on true
sniffer: {enable: *on}
tunnels: &tunnels [tcp,127.0.0.1:1,a.test:1,DIRECT]
experimental: {quic-go-disable-gso: &off true}
geox-url: &geo {geoip: "https://a.test/geoip.dat"}
`, []string{
			"error: tcp-concurrent" + own,
			"error: tunnels" + own,
			"error: experimental" + own,
			"error: GEO 数据库由 Mio 统一下载，地址在规则库中设置，配置中不需要 geox-url",
		}},
		// Clients read names in one case.
		{`hosts: {A.test: 1.1.1.1, a.test: 1.1.1.1, b.test: 1.1.1.1}
dns: {nameserver-policy: {Example.com: 1.1.1.1, "geosite:cn": 1.1.1.1, example.com: 8.8.8.8}}
`, []string{
			"error: dns.nameserver-policy 中的「example.com」与「Example.com」是同一个名称",
			"error: hosts 中的「a.test」与「A.test」是同一个名称",
		}},
		// Merged settings count like any others.
		{`base: &base {cache-algorithm: arc, ipv6: true}
dns: {<<: *base, enable: true}
`, []string{"error: dns.cache-algorithm" + own}},
		// Texts that clients cannot read, or read as something else.
		{`external-controller: 9090.test
authentication: ["me:secret", nobody]
hosts: {a..b: 1.1.1.1, c.test: "", d.test: [1.1.1.1, e.test], f.test: g.test, g.test: f.test}
sniffer: {sniff: {FTP: {}, TLS: 443}}
tun: {auto-redirect: true, auto-route: false, route-address: [1.1.1.1, 1.1.1.1/33], inet4-address: 172.19.0.1/32}
geox-url: {geoip: "https://a.test/geoip.dat"}
dns:
  default-nameserver: [223.5.5.5, dns.test]
  nameserver: []
  respect-rules: true
  fallback: [8.8.8.8, h3://a.test]
  fake-ip-range: 198.18.0.1/30
  enhanced-mode: fake-ip
  fake-ip-filter: ['+.lan', '+.', 'a.test,b.test', 'geosite:cn', 'rule-set:gone', 'DOMAIN,a.test,real-ip']
  nameserver-policy: {'geosite:': 1.1.1.1, 'a.test, +.b.test': {}, 'rule-set:gone,a:b': 'http://1.1.1.1'}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], url: cp.test, tolerance: 65536}
rule-providers: {'a:b': {type: http, url: 'mio://rulesets/a'}}
`, []string{
			"error: external-controller 需要是「IP:端口」或「:端口」",
			"error: authentication 中的「nobody」需要是「用户名:密码」",
			"error: hosts 中的「a..b」需要是域名，例如 www.example.com 或 +.example.com",
			"error: hosts.c.test 需要是 IP 地址或另一个域名",
			"error: hosts.d.test 填写多个值时，都需要是 IP 地址",
			"error: hosts 中的域名互相指向：f.test → g.test → f.test",
			"error: sniffer.sniff 中的「FTP」需要是 HTTP、TLS 或 QUIC",
			"error: sniffer.sniff.TLS 需要是一组键值，例如 {}",
			"error: tun.auto-redirect 需要同时启用 auto-route",
			"error: tun.route-address 中的「1.1.1.1/33」需要是 IP 网段，例如 10.0.0.0/8",
			"error: tun.inet4-address 需要是文本列表",
			"error: GEO 数据库由 Mio 统一下载，地址在规则库中设置，配置中不需要 geox-url",
			"error: dns.default-nameserver 中的「dns.test」需要是用 IP 填写的 DNS 服务器，例如 223.5.5.5",
			"error: dns.nameserver 至少需要一个服务器",
			"error: 启用 dns.respect-rules 时需要填写 proxy-server-nameserver：连接节点之前，要先解析它的域名",
			"error: dns.fallback 中的「h3://a.test」需要是 DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query",
			"error: dns.fake-ip-range 需要是 IPv4 网段，至少包含 8 个地址，例如 198.18.0.1/16",
			"error: dns.fake-ip-filter 中的「+.」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.fake-ip-filter 中的「a.test,b.test」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.fake-ip-filter 使用的规则集「gone」不存在",
			"error: dns.fake-ip-filter 中的「DOMAIN,a.test,real-ip」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.nameserver-policy 中的「geosite:」需要是域名、geosite:分类 或 rule-set:规则集，多个用逗号分隔",
			"error: dns.nameserver-policy.a.test, +.b.test 需要是 DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query",
			"error: dns.nameserver-policy 使用的规则集「gone」不存在",
			"error: 规则集「a:b」的名称包含冒号，不能用在 dns.nameserver-policy 中，请先重命名",
			"error: 策略组「A」的 url 需要是以 http:// 或 https:// 开头的网址",
			"error: 策略组「A」的 tolerance 需要是 0 到 65535 之间的整数",
		}},
		{`dns:
  enhanced-mode: Fake-IP
  fake-ip-filter-mode: Rule
  fake-ip-filter: ['domain-suffix,lan,Real-IP', '+.lan', 'IP-CIDR,1.1.1.1/32,real-ip', 'DOMAIN,a.test,DIRECT', 'RULE-SET,gone,real-ip', 'MATCH,fake-ip']
`, []string{
			"error: dns.fake-ip-filter 中的「+.lan」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 中的「IP-CIDR,1.1.1.1/32,real-ip」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 中的「DOMAIN,a.test,DIRECT」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 使用的规则集「gone」不存在",
		}},
		// Sets the section of Mihomo has are there for the sniffer in it.
		{`mihomo:
  sniffer: {skip-domain: ['rule-set:mine', 'rule-set:gone,given']}
  +rule-providers: {mine: {type: http}}
rule-providers: {given: {type: http, url: 'mio://rulesets/a'}}
`, []string{"error: mihomo.sniffer.skip-domain 使用的规则集「gone」不存在"}},
		{"dns: {fake-ip-filter-mode: rule}", []string{"error: dns.fake-ip-filter-mode 为 rule 时，需要在 fake-ip-filter 中填写规则"}},
		{"tun: {mtu: 1279, device: my tun}\n", []string{"error: tun.mtu 至少为 1280。关闭 ipv6 后可以更小",
			"warning: 网卡名称「my tun」不能在 Linux 上使用：最多 15 个字节，不能包含空格、斜杠和冒号"}},
		{"ipv6: false\ntun: {mtu: 67, device: 名字很长的网卡}\n", []string{"error: tun.mtu 至少为 68",
			"warning: 网卡名称「名字很长的网卡」不能在 Linux 上使用：最多 15 个字节，不能包含空格、斜杠和冒号"}},
		{"ipv6: false\ntun: {mtu: 1000, device: utun9, exclude-uid: [4294967294]}\n", nil},
		{"tun: {mtu: 0, device: ''}\n", nil},
		// Nothing can listen on a port something else has.
		{`mixed-port: 7890
port: 7890
socks-port: 7891
redir-port: 0
tproxy-port: 7891
external-controller: 192.168.1.1:7890
dns: {enable: true, listen: ":7890"}
`, []string{
			"error: port 与 mixed-port 使用了同一个端口 7890",
			"error: tproxy-port 与 socks-port 使用了同一个端口 7891",
			"warning: external-controller 允许其他设备访问，请设置密钥（secret）",
			"error: dns.listen 与 mixed-port 使用了同一个端口 7890",
		}},
		{`mixed-port: 7890
allow-lan: true
external-controller: 127.0.0.1:7890
dns: {listen: ":7890"}
`, []string{"error: external-controller 与 mixed-port 使用了同一个端口 7890"}},
		{`mixed-port: 7890
allow-lan: true
bind-address: "[fd00::1]"
external-controller: "[fd00::1]:7890"
secret: a
`, []string{"error: external-controller 与 mixed-port 使用了同一个端口 7890"}},
		{"mixed-port: 7890\nallow-lan: true\nbind-address: 192.168.1.1\nexternal-controller: localhost:7890\n", nil},
		{"external-controller: :9090\n", []string{"warning: external-controller 允许其他设备访问，请设置密钥（secret）"}},
		// What a group draws its members with, which would be ignored.
		{`proxy-groups:
  - {name: A, type: select, proxies: DIRECT}
  - {name: 2024-01-01, type: select, proxies: [2024-01-02, A], filter: [港, 日], exclude-filter: {a: 1}, empty-fallback: [A], default-selected: [A]}
  - {name: C, type: select, proxies: [2024-01-01], include-all: 'true', filter: 港, exclude-type: }
`, []string{
			"error: 策略组「A」的 proxies 需要是文本列表",
			"error: 策略组「2024-01-01」的 filter 需要是单个值",
			"error: 策略组「2024-01-01」的 exclude-filter 需要是单个值",
			"error: 策略组「2024-01-01」的 empty-fallback 需要是单个值",
			"error: 策略组「2024-01-01」的 default-selected 需要是单个值",
			"error: 策略组「2024-01-01」的成员「2024-01-02」不存在",
			"warning: 配置中没有可用的节点，需要代理的连接会直连",
		}},
		{"mihomo: true\nproxy-groups:\n  - {name: A, type: select, proxies: [DIRECT], dae: [a]}\n", []string{
			"error: mihomo 部分需要是一组键值", "error: dae 部分需要是一组键值"}},
	} {
		got := settingsProblems(t, tc.text)
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s\n got %q\nwant %q", tc.text, got, tc.want)
		}
	}
}

// Problems say where they are.
func TestSettingPlaces(t *testing.T) {
	c := mustParse(t, `servers: &servers
  - 223.5.5.5
  - h3://a.test
dns:
  nameserver: *servers
  nameserver-policy:
    a.test: [1.1.1.1, x y]
    b..test: 1.1.1.1
`)
	var got []string
	for _, d := range c.Place(nil).Check() {
		got = append(got, fmt.Sprintf("%d %v", d.Line, d.Path))
	}
	if want := []string{"3 [dns nameserver 1]", "8 [dns nameserver-policy b..test]", "7 [dns nameserver-policy a.test 1]"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCheckServerParameters(t *testing.T) {
	c := mustParse(t, `
dns:
  nameserver: ["https://1.1.1.1/dns-query#h3=true&ecs=1.2.3.0/24&disable-qtype-65=true", "https://1.1.1.1/dns-query#H3=true&US=1&DIRECT", 1.1.1.1#skip-cert-verify=false]
`)
	var got []string
	for _, d := range c.Place(nil).Check() {
		got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
	}
	want := []string{"warning 3 [dns nameserver 1] DNS 服务器「https://1.1.1.1/dns-query#H3=true&US=1&DIRECT」的参数 H3、US 无法识别，不会生效"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// What a DNS server is reached through can be a node, which then has a use.
func TestCheckExits(t *testing.T) {
	c := mustParse(t, `
dns:
  default-nameserver: [1.1.1.1#en0]
  nameserver: ["1.1.1.1#港 1&h3=true", 1.1.1.1#DIRECT, 1.1.1.1#GLOBAL, 1.1.1.1#RULES, 8.8.8.8, tls://a.test#Gone]
  nameserver-policy:
    a.test: [1.1.1.1#Proxy, 1.1.1.1#美 1]
proxy-providers:
  sub: {type: http, url: "mio://sources/s1"}
proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rules:
  - MATCH,Proxy
`)
	want := []string{
		"error 3 [dns default-nameserver 0] DNS 服务器「1.1.1.1#en0」的出口「en0」不存在。网卡名称请写在 mihomo 部分的 dns 中",
		"error 4 [dns nameserver 5] DNS 服务器「tls://a.test#Gone」的出口「Gone」不存在。网卡名称请写在 mihomo 部分的 dns 中",
		"error 6 [dns nameserver-policy a.test 1] DNS 服务器「1.1.1.1#美 1」的出口「美 1」不存在。网卡名称请写在 mihomo 部分的 dns 中",
	}
	check := func(placed *Placed) []string {
		var out []string
		for _, d := range placed.Check() {
			out = append(out, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
		}
		return out
	}
	if got := check(placedNodes(c, map[string][]string{"sub": {"港 1"}})); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// The name may be one of a node Mio does not know yet.
	for _, d := range check(c.Place(nil)) {
		if !strings.HasPrefix(d, "warning") || !strings.HasSuffix(d, "不存在，但来源「sub」的节点尚未取得，暂无法确认") {
			t.Errorf("pending: %s", d)
		}
	}
}

func TestSyntaxes(t *testing.T) {
	// What each reads, and how it goes into the file; "" for what is none.
	for name, texts := range map[string]map[string]string{
		"url": {"https://a.test/x?y": "https://a.test/x?y", "http://[::1]:80": "http://[::1]:80", "ftp://a.test": "", "https://": "", "https://:1": "", "a.test": ""},
		"listen": {"127.0.0.1:9090": "127.0.0.1:9090", ":53": ":53", "*:53": ":53", "localhost:53": "127.0.0.1:53", "[::]:53": "[::]:53",
			"a.test:53": "", "1.1.1.1": "", "1.1.1.1:0": "", "1.1.1.1:65536": "", "::1": "", "[fe80::1%en0]:53": ""},
		"bind":   {"*": "*", "192.168.1.1": "192.168.1.1", "::": "[::]", "[::1]": "[::1]", "a.test": "", "1.1.1.1:1": ""},
		"user":   {"a:b": "a:b", "a:": "a:", "a:b:c": "a:b:c", "a": "", ":b": ""},
		"origin": {"*": "*", "https://a.test/": "https://a.test", "https://*.a.test": "https://*.a.test", "tauri://localhost": "tauri://localhost", "a.test": "", "https://a.test/x": "", "https://": ""},
		"hijack": {"any:53": "any:53", "tcp://any:53": "tcp://any:53", "[::]:53": "[::]:53", "any": "", "53": "", "any:0": "", "tls://any:853": "", "a.test:53": ""},
		"prefix": {"10.0.0.0/8": "10.0.0.0/8", "10.0.0.1": "10.0.0.1/32", "::1": "::1/128", "10.0.0.0/33": "", "a": ""},
		"tun4":   {"172.19.0.1/30": "172.19.0.1/30", "172.19.0.1/31": "", "172.19.0.1": "", "fd00::1/64": ""},
		"tun6":   {"fd00::1/126": "fd00::1/126", "fd00::1/127": "", "172.19.0.1/30": ""},
		"pool4":  {"198.18.0.1/29": "198.18.0.1/29", "198.18.0.1/30": ""},
		"pool6":  {"fd00::1/125": "fd00::1/125", "fd00::1/126": ""},
		"server": {" 1.1.1.1 ": "1.1.1.1", "https://a.test/q#A": "https://a.test/q#A", "ts://a": "ts://a", "a b": "",
			"1.1.1.1#&A&&h3=true&": "1.1.1.1#A&h3=true", "1.1.1.1#": "1.1.1.1"},
		"bootstrap": {"1.1.1.1": "1.1.1.1", "1.1.1.1#A&": "1.1.1.1#A", "https://1.1.1.1/q": "https://1.1.1.1/q", "system": "system", "a.test": "", "dhcp://en0": "", "rcode://success": ""},
		"domain":    {"A.Test": "a.test", "+.中文.test": "+.xn--fiq228c.test", "*": "*", "+.*.a": "+.*.a", ".a.test": ".a.test", "PDC._msDCS.*.*": "pdc._msdcs.*.*", "+.": "", "a.": "", "a*.test": "", "a.+.test": "", "https://a.test": "", " a": ""},
		"names":     {"A.test, +.b.test ,": "a.test,+.b.test", "GeoSite:cn, !us@ads": "geosite:cn,!us@ads", "rule-set:My Set": "rule-set:My Set", "geosite:": "", ",": "", "a b": ""},
		"filter":    {"*.lan": "*.lan", "geosite:cn,us": "geosite:cn,us", "a.test,b.test": "", "DOMAIN,a.test,real-ip": ""},
		"fake rule": {"DOMAIN-SUFFIX,中文.test,Fake-IP": "DOMAIN-SUFFIX,xn--fiq228c.test,Fake-IP", "match,real-ip": "match,real-ip", "GEOSITE,cn,real-ip": "GEOSITE,cn,real-ip",
			"GEOSITE,cn,DIRECT": "", "GEOIP,cn,real-ip": "", "AND,((DOMAIN,a.test),(DOMAIN,b.test)),real-ip": "", "a.test": "", "DOMAIN-REGEX,[,real-ip": ""},
		"host":    {"1.1.1.1": "1.1.1.1", "::1": "::1", "B.Test.": "b.test", "lan": "lan", "localhost": "", "*.b.test": "", "fe80::1%en0": "", "1.1.1.1/8": ""},
		"country": {"CN": "CN", "telegram": "telegram", "!cn": "", "CN,US": "", "": ""},
		"sniffer": {"http": "HTTP", "Quic": "QUIC", "SSH": ""},
	} {
		for text, want := range texts {
			got, ok := syntaxes[name].read(text)
			if ok != (want != "") || ok && got != want {
				t.Errorf("%s %q: %q %v, want %q", name, text, got, ok, want)
			}
			// What goes into a file is itself read the same.
			if again, ok := syntaxes[name].read(got); ok && again != got {
				t.Errorf("%s %q: %q turns into %q", name, text, got, again)
			}
		}
	}
	for name := range syntaxes {
		if syntaxes[name].name == "" {
			t.Errorf("%s has no name", name)
		}
	}
}

// The DNS server of a network is asked through the node that is in it, and goes
// with the node.
func TestServersOfNetworks(t *testing.T) {
	c := mustParse(t, `proxies:
  - {name: home, type: Tailscale}
  - {name: A, type: ss, server: a.test, port: 1, cipher: none, password: a}
  - {name: lost, type: tailscale, dialer-proxy: Gone}
proxy-providers:
  a: {type: http, url: mio://sources/a}
proxy-groups:
  - {name: G, type: select, proxies: [home, A]}
dns:
  nameserver: [ts://home, ts://A, 'et://home#G', ts://G]
  fallback: [ts://Gone]
  nameserver-policy: {+.a.test: ts://Office, +.b.test: [ts://office, 1.1.1.1], +.c.test: ts://Gone, +.d.test: ts://lost}
rules: ['MATCH,G']
mihomo:
  dns: {direct-nameserver: [ts://home, ts://Gone]}
`)
	check := func(nodes map[string][]node.Summary) []string {
		var got []string
		for _, d := range c.Place(nodesOf(nodes)).Check() {
			got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
		}
		return got
	}
	want := []string{
		"error 4 [proxies 2] 节点「lost」的前置代理「Gone」不存在",
		"error 2 [proxies] 3 个节点直接写在配置里，请先导入节点库",
		"error 10 [dns nameserver 1] DNS 服务器「ts://A」需要一个 Tailscale 节点，「A」不是",
		"warning 10 [dns nameserver 2] DNS 服务器「et://home#G」的参数 G 无法识别，不会生效",
		"error 10 [dns nameserver 2] DNS 服务器「et://home#G」需要一个 EasyTier 节点，「home」不是",
		"error 10 [dns nameserver 3] DNS 服务器「ts://G」需要一个 Tailscale 节点，「G」不是",
		"error 11 [dns fallback 0] DNS 服务器「ts://Gone」的节点「Gone」不存在",
		"error 12 [dns nameserver-policy +.b.test 0] DNS 服务器「ts://office」的节点「office」不存在",
		"error 12 [dns nameserver-policy +.c.test] DNS 服务器「ts://Gone」的节点「Gone」不存在",
		"warning 15 [mihomo dns direct-nameserver 1] mihomo 部分使用的出口「Gone」不存在",
	}
	known := map[string][]node.Summary{"a": {{Name: "Office", Type: "tailscale"}}}
	if got := check(known); !slices.Equal(got, want) {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	for _, m := range check(nil) {
		if strings.Contains(m, "不存在") && !strings.HasSuffix(m, "，但来源「a」的节点尚未取得，暂无法确认") {
			t.Errorf("while the nodes are not known: %s", m)
		}
	}
	// The others go on answering.
	p, err := c.Place(nodesOf(known)).Plan(testSources)
	if err != nil {
		t.Fatal(err)
	}
	dns, err := EncodeYAML(tree.Lookup(p.Document(), "dns"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "nameserver: [ts://home]\nnameserver-policy: {+.a.test: ts://Office, +.b.test: [1.1.1.1]}\n"; string(dns) != want {
		t.Errorf("got\n%s", dns)
	}
}

// A plan has the settings the way all clients read them.
func TestTidySettings(t *testing.T) {
	p, err := planned(mustParse(t, `mode: Global
secret: ""
ipv6:
bind-address: "::"
external-controller: localhost:9090
hosts: {A.test: 1.1.1.1, a.test: 2.2.2.2, b.test: 中文.test}
sniffer: {sniff: {tls: }}
tun: {stack: gVisor, dns-hijack: [], route-address: [1.1.1.1], device: ""}
dns:
  enhanced-mode: Fake-IP
  fake-ip-range: ""
  nameserver: [' 1.1.1.1 ']
  fake-ip-filter: [+.LAN, 'geosite:cn, us']
  nameserver-policy: {'+.A.test, b.test': 1.1.1.1}
proxy-groups:
  - {name: A, type: load-balance, proxies: [DIRECT], strategy: Round-Robin, url: "", interval: '300'}
rules: ['MATCH,A']
`), nil, testSources)
	if err != nil {
		t.Fatal(err)
	}
	s := p.Settings
	if s.Mode != "global" || s.DNS.FakeIPRange != "198.18.0.1/16" || p.Groups[0].Strategy != "round-robin" || s.Tun.DNSHijack == nil || s.DNS.Default != nil {
		t.Errorf("settings: %+v, group %+v", s, p.Groups[0])
	}
	out, err := EncodeYAML(p.Document())
	if err != nil {
		t.Fatal(err)
	}
	text, _, _ := strings.Cut(string(out), "geox-url:")
	diff(t, text, `mode: global
bind-address: "[::]"
external-controller: 127.0.0.1:9090
hosts: {a.test: 1.1.1.1, b.test: xn--fiq228c.test}
sniffer: {sniff: {TLS: null}}
tun: {stack: gvisor, dns-hijack: [], route-address: [1.1.1.1/32]}
dns:
  enhanced-mode: fake-ip
  nameserver: ['1.1.1.1']
  fake-ip-filter: [+.lan, 'geosite:cn,us']
  nameserver-policy: {'+.a.test,b.test': 1.1.1.1}
proxy-groups:
  - {name: A, type: load-balance, proxies: [DIRECT], strategy: round-robin, interval: '300'}
rules:
  - MATCH,A
`)
}

func TestReadSettings(t *testing.T) {
	s := readSettings(mustParse(t, `mixed-port: 7890
allow-lan: yes
secret: 123
profile: {store-selected: false}
hosts:
  '*.a.test': 1.1.1.1
  www.a.test: [2.2.2.2, '::2']
  +.test: 3.3.3.3
tun: {enable: false, include-uid: [1, 2]}
dns:
  enable: true
  nameserver-policy: {'geosite:cn': 223.5.5.5, b.test: [1.1.1.1, tls://8.8.8.8]}
sniffer: {sniff: {QUIC: {}, TLS: {ports: [443]}}}
`).root)
	if s.MixedPort != 7890 || !s.AllowLAN || s.Secret != "123" || s.IPv6 != nil || On(s.Cache.Selected, true) || On(s.Tun.Enable, true) || !On(s.DNS.UseHosts, true) {
		t.Errorf("settings: %+v", s)
	}
	// The closest names first.
	if want := []Entry{{"www.a.test", []string{"2.2.2.2", "::2"}}, {"*.a.test", []string{"1.1.1.1"}}, {"+.test", []string{"3.3.3.3"}}}; !reflect.DeepEqual(s.Hosts, want) {
		t.Errorf("hosts: %+v", s.Hosts)
	}
	if want := []Entry{{"geosite:cn", []string{"223.5.5.5"}}, {"b.test", []string{"1.1.1.1", "tls://8.8.8.8"}}}; !reflect.DeepEqual(s.DNS.Policy, want) {
		t.Errorf("policy: %+v", s.DNS.Policy)
	}
	if want := []Entry{{Key: "QUIC"}, {Key: "TLS"}}; !reflect.DeepEqual(s.Sniffer.Sniff, want) || !slices.Equal(s.Tun.IncludeUID, []int{1, 2}) {
		t.Errorf("sniff: %+v, uid %v", s.Sniffer.Sniff, s.Tun.IncludeUID)
	}
	if s.DNS.FakeIPRange != "198.18.0.1/16" || s.DNS.Filter.GeoIPCode != "CN" {
		t.Errorf("defaults: %q %q", s.DNS.FakeIPRange, s.DNS.Filter.GeoIPCode)
	}
}

// Text that reads like a number or a date stays as it is written.
func TestTextAsWritten(t *testing.T) {
	c := mustParse(t, `
secret: 0123
rules:
  - {name: 2026-12-24, note: 1_000, rules: [{rule: "DOMAIN,a.test,DIRECT", note: 1e3}]}
  - MATCH,DIRECT
`)
	if got := readSettings(c.root).Secret; got != "0123" {
		t.Errorf("secret: %q", got)
	}
	if r := c.Rules[0]; r.Group != "2026-12-24" || r.Note != "1e3" || len(c.Place(nil).Check()) > 0 {
		t.Errorf("rule: %+v, problems %v", r, c.Place(nil).Check())
	}
}

func TestAdoptSettings(t *testing.T) {
	out := adoptText(t, &library{}, `# 我的配置

mixed-port: 7890
# 统一延迟
unified-delay: true
tcp-concurrent: true # 并发
ipv6: false

find-process-mode: strict

# 数据库，Mio 自己下载
geox-url:
  geosite: "https://a.test/geosite.dat"

# 嗅探
sniffer: # 域名
  enable: true
  sniff:
    HTTP: {ports: [80, 8080], override-destination: true}
    TLS:
      ports: [443]
    QUIC: {}
  # 跳过
  skip-domain:
    - "Mijia Cloud"

dns: {enable: true, cache-algorithm: arc, nameserver: [223.5.5.5]}

# 锚点
pr: &pr {type: select, proxies: [DIRECT], hidden: true}

ntp:
  enable: true
  server: ntp.test

auto: &auto
  type: url-test
  # 闲置
  lazy: false
  include-all: true

proxy-groups:
  - {name: A, <<: *pr}
  # 自动
  - {name: B, <<: *auto, filter: "港"} # 港
  - name: C
    <<: *auto
    icon: https://a.test/c.png

    filter: "日"
  # 尾
  - {name: D, type: select, proxies: [A, B, C]}

rules:
  - MATCH,A
`)
	diff(t, out, `# 我的配置

mixed-port: 7890
ipv6: false

# 嗅探
sniffer: # 域名
  enable: true
  sniff:
    HTTP: {}
    TLS: {}
    QUIC: {}

dns: {enable: true, nameserver: [223.5.5.5]}

# 锚点
pr: &pr {type: select, proxies: [DIRECT], mihomo: {hidden: true}}

auto: &auto
  type: url-test
  include-all: true
  mihomo:
    # 闲置
    lazy: false

proxy-groups:
  - {name: A, <<: *pr}
  # 自动
  - {name: B, <<: *auto, filter: "港"} # 港
  - name: C
    <<: *auto

    filter: "日"
    mihomo:
      lazy: false
      icon: https://a.test/c.png
  # 尾
  - {name: D, type: select, proxies: [A, B, C]}

rules:
  - MATCH,A

mihomo:
  # 统一延迟
  unified-delay: true
  tcp-concurrent: true # 并发
  find-process-mode: strict
  sniffer:
    sniff:
      HTTP: {ports: [80, 8080], override-destination: true}
      TLS:
        ports: [443]
    # 跳过
    skip-domain:
      - "Mijia Cloud"
  dns: {cache-algorithm: arc}
  ntp:
    enable: true
    server: ntp.test
`)
}

// Settings that go leave the comment behind their key in its place.
func TestAdoptSettingsBelowComments(t *testing.T) {
	out := adoptText(t, &library{}, `# 参考官方示例
sniffer:
  enable: true
  sniff: # 协议
    QUIC: # 视频
      ports: [443]
    HTTP: # 网页
      ports: [80, 8080-8880]
      override-destination: true
`)
	diff(t, out, `# 参考官方示例
sniffer:
  enable: true
  sniff: # 协议
    QUIC: {} # 视频
    HTTP: {} # 网页
mihomo:
  sniffer:
    sniff:
      QUIC:
        ports: [443]
      HTTP:
        ports: [80, 8080-8880]
        override-destination: true
`)
}

// A setting of Mihomo that lends its value to others is one all the same.
func TestAdoptSettingsWithAnchors(t *testing.T) {
	out := adoptText(t, &library{}, `# 并发
tcp-concurrent: &on true
sniffer: {enable: *on}
keep-alive-interval: &often 30
geox-url: &geo {geoip: "https://a.test/geoip.dat"}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: *often}
`)
	diff(t, out, `sniffer: {enable: true}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: 30}
mihomo:
  # 并发
  tcp-concurrent: true
  keep-alive-interval: 30
`)
	if d := mustParse(t, out).Place(nil).Check(); Errors(d) > 0 {
		t.Errorf("after adopting: %+v", d)
	}
}

func TestAdoptNamesSettings(t *testing.T) {
	out, err := Adopt([]byte(`tcp-concurrent: true
dns: {cache-algorithm: arc, fallback-filter: {geoip: true, extra: 1}}
sniffer: {sniff: {TLS: {ports: [443]}}}
base: &base {type: select, hidden: true}
proxy-groups:
  - {name: A, <<: *base, icon: a}
  - {name: B, <<: *base}
`), refuse(t))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"tcp-concurrent", "dns.cache-algorithm", "dns.fallback-filter.extra", "sniffer.sniff.TLS.ports", "策略组的 hidden", "策略组的 icon"}; !slices.Equal(out.Settings, want) {
		t.Errorf("moved: %q, want %q", out.Settings, want)
	}
}

func TestAdoptSettingsIntoSections(t *testing.T) {
	// What a section says already stays.
	out := adoptText(t, &library{}, `mihomo:
  # 自己的
  dns: {cache-algorithm: lru}
  unified-delay: false
unified-delay: true
geodata-mode: true
dns: {cache-algorithm: arc, use-hosts: true, listen-routing-mark: 1}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], hidden: true, icon: a, mihomo: {hidden: false}}
`)
	diff(t, out, `mihomo:
  # 自己的
  dns: {cache-algorithm: lru, listen-routing-mark: 1}
  unified-delay: false
  geodata-mode: true
dns: {use-hosts: true}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], mihomo: {hidden: false, icon: a}}
`)

	// Merged settings are written out where they have to move, and nothing
	// else is.
	out = adoptText(t, &library{}, `base: &base {type: select, hidden: true}
other: &other {ipv6: true, cache-algorithm: arc}
dns: {<<: *other, enable: true}

list: &list [DIRECT]
proxy-groups: [{name: A, <<: [*base, {lazy: true}], proxies: [DIRECT]}, {name: B, type: select, proxies: *list}]
`)
	diff(t, out, `dns: {ipv6: true, enable: true}

list: &list [DIRECT]
proxy-groups: [{name: A, type: select, proxies: [DIRECT], mihomo: {hidden: true, lazy: true}}, {name: B, type: select, proxies: *list}]

mihomo:
  dns: {cache-algorithm: arc}
`)

	// What an anchor names stays named, whatever goes from around it.
	out = adoptText(t, &library{}, `# 全部
dns: {nameserver: &servers [223.5.5.5], x: 1, <<: {y: 2}}
# 组
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], sing-box: {servers: *servers}}
`)
	diff(t, out, `# 全部
dns: {nameserver: &servers [223.5.5.5]}
# 组
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], sing-box: {servers: *servers}}
mihomo:
  dns: {x: 1, y: 2}
`)
}
