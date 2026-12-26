package profile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
)

// settingsProblems is what Check says about the settings of a config, less
// what it says about its rules.
func settingsProblems(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, d := range mustParse(t, text).Place(nil).Check(nothingYet) {
		if (d.Fix == FixAdopt) != strings.Contains(d.Message, "不需要 geox-url") {
			t.Errorf("fix %q for %s", d.Fix, d.Message)
		}
		if d.Message != "未设置 MATCH 规则，未匹配的连接将直连" {
			out = append(out, d.Level+": "+d.Message)
		}
	}
	return out
}

func TestCheckSettings(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{`mixed-port: 7890
allow-lan: on
mode: Rule
ipv6:
unified-delay: true
find-process-mode: Always
profile: {store-selected: true}
hosts: {a.test: [1.1.1.1, 2.2.2.2], '*.b.test': 1.1.1.1, c.test: a.test}
external-ui: ""
external-controller-cors: {allow-origins: ["*"]}
sniffer: {enable: true, sniff: {TLS: {ports: [443, 8000-9000]}, HTTP: }, skip-domain: [Mijia Cloud], skip-src-address: [10.0.0.0/8]}
dns: {enable: true, enhanced-mode: fake-ip, nameserver: [1.1.1.1], nameserver-policy: {'+.a.test': [1.1.1.1]}, fallback-filter: {geoip: false}, cache-algorithm: arc}
tun: {stack: gVisor, include-uid: [1, 2], include-uid-range: ["1000:2000"], include-mac-address: ["00:11:22:33:44:55"]}
ntp: {enable: true, server: time.test}
experimental: {quic-go-disable-gso: true}
listeners: [{name: in, type: mixed, port: 80,443/8000-9000, listen: 127.0.0.1, users: [{username: a, password: b}]}]
tunnels: ["tcp/udp,127.0.0.1:1,a.test:1", {network: [tcp], address: "127.0.0.1:2", target: "a.test:1", proxy: A}]
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], interval: '300', tolerance: 50, hidden: true, expected-status: 200/204}
`, nil},
		// What nobody knows may be new in Mihomo, or mistyped.
		{`mixd-port: 7890
brand-new: {a: 1}
dns: {cache-algoritm: arc, fallback-filter: {geoip: true, extra: 1}}
sniffer: {sniff: {TLS: {port: [443]}}}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], hiden: true, own: 1}
listeners: [{name: in, type: socks, port: 1, whatever: 1}]
`, []string{
			"warning: mixd-port 不是已知的设置，是否应为 mixed-port？",
			"warning: brand-new 不是已知的设置，会原样交给 Mihomo",
			"warning: dns.cache-algoritm 不是已知的设置，是否应为 cache-algorithm？",
			"warning: dns.fallback-filter.extra 不是已知的设置，会原样交给 Mihomo",
			"warning: sniffer.sniff.TLS.port 不是已知的设置，是否应为 ports？",
			"warning: 策略组「A」的 hiden 不是已知的设置，是否应为 hidden？",
			"warning: 策略组「A」的 own 不是已知的设置，会原样交给 Mihomo",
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
  - {name: A, type: load-balance, proxies: [DIRECT], strategy: random, interval: often, lazy: "true"}
`, []string{
			"error: mixed-port 需要是整数，不加引号",
			"error: ipv6 需要是 true 或 false",
			"error: mode 需要是 rule、global 或 direct",
			"error: secret 需要是单个值",
			"error: authentication 需要是文本列表",
			"error: dns 需要是一组键值",
			"error: hosts 需要是一组键值",
			"error: tun.stack 需要是 system、gvisor、mixed 或 mips",
			"error: tun.include-uid 中的「a」需要是整数",
			"error: tun.exclude-uid 中的「4294967296」需要是 0 到 4294967294 之间的整数",
			"error: socks-port 需要是 0 到 65535 之间的整数",
			"error: routing-mark 需要是 0 到 4294967295 之间的整数",
			"error: 策略组「A」的 strategy 需要是 consistent-hashing、round-robin 或 sticky-sessions",
			"error: 策略组「A」的 interval 需要是整数",
			"error: 策略组「A」的 lazy 需要是 true 或 false，不加引号",
		}},
		// Mihomo does without some of what it cannot read.
		{`global-client-fingerprint: chrome
external-doh-server: dns-query
geosite-matcher: fast
geodata-loader: fast
tls: {client-auth-type: maybe}
dns: {cache-algorithm: fifo}
tun: {dns-mode: maybe}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], routing-mark: 1, interface-name: en0, dialer-proxy: B}
`, []string{
			"warning: global-client-fingerprint 不起作用，请在节点上设置 client-fingerprint",
			"warning: external-doh-server 需要是以 / 开头的路径，例如 /dns-query，否则不起作用",
			"warning: geosite-matcher 需要是 succinct、mph 或 hybrid，否则不起作用",
			"error: geodata-loader 需要是 memconservative、memc 或 standard",
			"warning: tls.client-auth-type 需要是 request、require-any、verify-if-given 或 require-and-verify，否则不起作用",
			"warning: dns.cache-algorithm 需要是 lru 或 arc，否则不起作用",
			"warning: tun.dns-mode 需要是 hijack、native 或 disabled，否则不起作用",
			"warning: 策略组「A」的 routing-mark 不起作用，请在节点上设置",
			"warning: 策略组「A」的 interface-name 不起作用，请在节点上设置",
			"warning: 策略组「A」的 dialer-proxy 不起作用，请在节点上设置",
		}},
		// Keys that hold anchors are no settings, as long as they are only
		// there for the rest of the config.
		{`base: &base {type: select}
auto: &auto {<<: *base, interval: 300}
old: &old {a: 1}
older: &older {<<: *old}
proxy-groups:
  - {<<: *auto, name: A, proxies: [DIRECT]}
`, []string{
			"warning: old 中的锚点未被引用，不会写入输出",
			"warning: older 中的锚点未被引用，不会写入输出",
		}},
		// Settings are settings with an anchor, too.
		{`tcp-concurrent: &on true
sniffer: {enable: *on}
tunnels: &tunnels ["tcp,127.0.0.1:1,a.test:1,DIRECT"]
geox-url: &geo {geoip: "https://a.test/geoip.dat"}
`, []string{"error: GEO 数据库由 Mio 统一下载，地址在规则库中设置，配置中不需要 geox-url"}},
		// Mihomo reads names in one case.
		{`hosts: {A.test: 1.1.1.1, a.test: 1.1.1.1, b.test: 1.1.1.1}
dns: {nameserver-policy: {Example.com: 1.1.1.1, "geosite:cn": 1.1.1.1, example.com: 8.8.8.8}}
`, []string{
			"error: dns.nameserver-policy 中的「example.com」与「Example.com」是同一个名称",
			"error: hosts 中的「a.test」与「A.test」是同一个名称",
		}},
		// Merged settings count like any others.
		{`base: &base {cache-algorithm: [arc], ipv6: true}
dns: {<<: *base, enable: true, nameserver: [1.1.1.1]}
`, []string{"error: dns.cache-algorithm 需要是 lru 或 arc"}},
		// Texts that Mihomo cannot read, or reads as something else.
		{`external-controller: 9090.test
external-ui-name: ../ui
authentication: ["me:secret", nobody]
skip-auth-prefixes: [10.0.0.0/33]
hosts: {a..b: 1.1.1.1, c.test: "", d.test: [1.1.1.1, e.test], f.test: g.test, g.test: f.test}
sniffer: {sniff: {FTP: {}, TLS: 443, QUIC: {ports: [https]}}, skip-domain: ["geosite:"], skip-dst-address: [a.test]}
tun: {auto-redirect: true, auto-route: false, route-address: [1.1.1.1, 1.1.1.1/33], inet6-address: fd00::1/126, include-uid-range: ["2:1"], include-mac-address: [a]}
geox-url: {geoip: "https://a.test/geoip.dat"}
dns:
  default-nameserver: [223.5.5.5, dns.test]
  enable: true
  nameserver: []
  respect-rules: true
  fallback: [8.8.8.8, h3://a.test]
  fake-ip-range: 198.18.0.1/30
  enhanced-mode: fake-ip
  fake-ip-filter: ['+.lan', '+.', 'a.test,b.test', 'geosite:cn', 'rule-set:gone', 'DOMAIN,a.test,real-ip']
  nameserver-policy: {'geosite:': 1.1.1.1, 'a.test, +.b.test': {}, 'rule-set:gone,a:b': 'http://1.1.1.1'}
proxy-groups:
  - {name: A, type: select, proxies: [DIRECT], url: cp.test, tolerance: 65536, expected-status: ok}
rule-providers: {'a:b': {type: http, url: 'mio://rulesets/a'}}
`, []string{
			"error: external-controller 需要是「IP:端口」或「:端口」",
			"error: external-ui-name 需要是配置目录里的一个子目录，例如 ui",
			"error: authentication 中的「nobody」需要是「用户名:密码」",
			"error: skip-auth-prefixes 中的「10.0.0.0/33」需要是 IP 网段，例如 10.0.0.0/8",
			"error: hosts 中的「a..b」需要是域名，例如 www.example.com 或 +.example.com",
			"error: hosts.d.test 填写多个值时，都需要是 IP 地址",
			"error: hosts 中的域名互相指向：f.test → g.test → f.test",
			"error: sniffer.sniff 中的「FTP」需要是 HTTP、TLS 或 QUIC",
			"error: sniffer.sniff.TLS 需要是一组键值",
			"error: sniffer.sniff.QUIC.ports 中的「https」需要是端口或端口范围，例如 443 或 8000-9000",
			"error: sniffer.skip-domain 中的「geosite:」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: sniffer.skip-dst-address 中的「a.test」需要是 IP 网段、geoip:分类 或 rule-set:规则集",
			"error: tun.auto-redirect 需要同时启用 auto-route",
			"error: tun.route-address 中的「1.1.1.1/33」需要是 IP 网段，例如 10.0.0.0/8",
			"error: tun.inet6-address 需要是文本列表",
			"error: tun.include-uid-range 中的「2:1」需要是「起始:结束」，例如 1000:2000",
			"error: tun.include-mac-address 中的「a」需要是 MAC 地址，例如 00:11:22:33:44:55",
			"error: GEO 数据库由 Mio 统一下载，地址在规则库中设置，配置中不需要 geox-url",
			"error: dns.default-nameserver 中的「dns.test」需要是用 IP 填写的 DNS 服务器，例如 223.5.5.5",
			"error: dns.nameserver 至少需要一个服务器",
			"error: 启用 dns.respect-rules 时需要填写 proxy-server-nameserver：连接节点之前，要先解析它的域名",
			"error: dns.fallback 中的「h3://a.test」需要是 DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query",
			"error: dns.fake-ip-range 需要是 IPv4 网段，至少包含 8 个地址，例如 198.18.0.1/16",
			"error: dns.fake-ip-filter 中的「+.」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.fake-ip-filter 中的「a.test,b.test」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.fake-ip-filter 第 5 项：规则集「gone」不存在",
			"error: dns.fake-ip-filter 中的「DOMAIN,a.test,real-ip」需要是域名、geosite:分类 或 rule-set:规则集",
			"error: dns.nameserver-policy 中的「geosite:」需要是域名、geosite:分类 或 rule-set:规则集，多个用逗号分隔",
			"error: dns.nameserver-policy.a.test, +.b.test 需要是 DNS 服务器，例如 223.5.5.5、tls://dns.alidns.com 或 https://doh.pub/dns-query",
			"error: dns.nameserver-policy.rule-set:gone,a:b：规则集「gone」不存在",
			"error: 策略组「A」的 url 需要是以 http:// 或 https:// 开头的网址",
			"error: 策略组「A」的 tolerance 需要是 0 到 65535 之间的整数",
			"error: 策略组「A」的 expected-status 需要是状态码，例如 204、200/204 或 200-299",
		}},
		{`dns:
  enable: true
  nameserver: [1.1.1.1]
  enhanced-mode: Fake-IP
  fake-ip-filter-mode: Rule
  fake-ip-filter: ['domain-suffix,lan,Real-IP', '+.lan', 'IP-CIDR,1.1.1.1/32,real-ip', 'DOMAIN,a.test,DIRECT', 'RULE-SET,gone,real-ip', 'MATCH,fake-ip']
`, []string{
			"error: dns.fake-ip-filter 中的「+.lan」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 中的「IP-CIDR,1.1.1.1/32,real-ip」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 中的「DOMAIN,a.test,DIRECT」需要是按域名匹配的规则，例如 DOMAIN-SUFFIX,lan,real-ip",
			"error: dns.fake-ip-filter 第 5 项：规则集「gone」不存在",
		}},
		{"dns: {enable: true, nameserver: [1.1.1.1], fake-ip-filter-mode: rule, fake-ip-range: ''}", nil},
		{"dns: {enable: true, nameserver: [1.1.1.1], enhanced-mode: fake-ip, fake-ip-range: '', fake-ip-range6: 'fd00::1/64'}", nil},
		{"dns: {enable: true, nameserver: [1.1.1.1], enhanced-mode: fake-ip, fake-ip-range: ''}", []string{"error: dns.fake-ip-range 为空时，需要启用 ipv6 并填写 fake-ip-range6"}},
		{"dns: {enable: true, nameserver: [1.1.1.1], enhanced-mode: fake-ip, fake-ip-filter-mode: rule}", []string{"error: dns.fake-ip-filter-mode 为 rule 时，需要在 fake-ip-filter 中填写规则"}},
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
dns: {enable: true, listen: ":7890", nameserver: [1.1.1.1]}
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
		// Listeners and tunnels, all of which Mihomo has to be able to read.
		{`mixed-port: 7890
listeners:
  - {type: socks, port: 1}
  - {name: a, type: socks, port: 7890}
  - {name: a, type: http, port: 2}
  - {name: b, port: 3}
  - {name: c, type: sock, port: 4}
  - {name: d, type: socks, port: many, listen: a.test}
  - {name: e, type: socks, port: 5, rule: gone, proxy: Gone}
  - {name: f, type: hysteria2, port: 6, obfs: {proxy: Gone}, users: {proxy: x}}
  - {name: g, type: tun, route-address-set: [gone]}
  - {type: http, port: 8}
  - [socks]
  - {name: h, type: frob}
tunnels: ["tcp,127.0.0.1:1", "tcp,127.0.0.1:7,a.test:1,Gone", {network: [icmp], address: "127.0.0.1:8", target: "a.test:1", proxy: Gone}, 5]
ntp: {enable: true, server: time.test, dialer-proxy: Gone}
`, []string{
			"error: 监听器「a」的 port 与 mixed-port 使用了同一个端口 7890",
			"error: 监听器「a」的名称重复，每个监听器需要不同的 name",
			"error: 监听器「b」缺少 type",
			"warning: 监听器「c」的类型「sock」不是已知的类型，是否应为 socks？",
			"error: 监听器「d」的 listen 需要是 IP 地址",
			"error: 监听器「d」的 port 需要是端口，例如 7890、80,443 或 8000-9000",
			"error: 监听器「e」的 proxy：出口「Gone」不存在",
			"error: 监听器「e」的 rule：子规则「gone」不存在",
			"error: 监听器「f」的 obfs.proxy：出口「Gone」不存在",
			"error: 监听器「g」的 route-address-set 第 1 项：规则集「gone」不存在",
			"error: listeners 第 10 项的名称重复，每个监听器需要不同的 name",
			"error: listeners 第 11 项需要是一组键值",
			"warning: 监听器「h」的类型「frob」不是已知的类型，会原样交给 Mihomo",
			"error: tunnels 第 1 项需要是「网络,监听地址,目标地址,出口」，例如 tcp/udp,127.0.0.1:6553,8.8.8.8:53,DIRECT",
			"error: tunnels 第 2 项：出口「Gone」不存在",
			"warning: tunnels 第 3 项的 network 中的「icmp」需要是 tcp 或 udp，否则不起作用",
			"error: tunnels 第 3 项的 proxy：出口「Gone」不存在",
			"error: tunnels 第 4 项需要是「网络,监听地址,目标地址,出口」，例如 tcp/udp,127.0.0.1:6553,8.8.8.8:53,DIRECT",
			"error: ntp.dialer-proxy：出口「Gone」不存在",
		}},
		// What a group draws its members with.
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
			"error: 策略组「C」的 include-all 需要是 true 或 false，不加引号",
			"warning: 配置中没有可用的节点，需要代理的连接会直连",
		}},
	} {
		got := settingsProblems(t, tc.text)
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s\n got\n%s\nwant\n%s", tc.text, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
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
	for _, d := range c.Place(nil).Check(nothingYet) {
		got = append(got, fmt.Sprintf("%d %v", d.Line, d.Path))
	}
	if want := []string{"3 [dns nameserver 1]", "7 [dns nameserver-policy a.test 1]", "8 [dns nameserver-policy b..test]"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCheckServerParameters(t *testing.T) {
	c := mustParse(t, `
dns:
  nameserver: ["https://1.1.1.1/dns-query#h3=true&ecs=1.2.3.0/24&disable-qtype-65=true", "https://1.1.1.1/dns-query#H3=true&US=1&DIRECT", 1.1.1.1#skip-cert-verify=false]
`)
	var got []string
	for _, d := range c.Place(nil).Check(nothingYet) {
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
		"error 3 [dns default-nameserver 0] DNS 服务器「1.1.1.1#en0」的出口「en0」不存在。如果这是网卡的名称，请写成 #interface-name=en0",
		"error 4 [dns nameserver 5] DNS 服务器「tls://a.test#Gone」的出口「Gone」不存在。如果这是网卡的名称，请写成 #interface-name=Gone",
		"error 6 [dns nameserver-policy a.test 1] DNS 服务器「1.1.1.1#美 1」的出口「美 1」不存在。如果这是网卡的名称，请写成 #interface-name=美 1",
	}
	check := func(placed *Placed) []string {
		var out []string
		for _, d := range placed.Check(nothingYet) {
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
	for is, texts := range map[*syntax]map[string]string{
		urlText: {"https://a.test/x?y": "https://a.test/x?y", "http://[::1]:80": "http://[::1]:80", "ftp://a.test": "", "https://": "", "https://:1": "", "a.test": ""},
		listenText: {"127.0.0.1:9090": "127.0.0.1:9090", ":53": ":53", "*:53": ":53", "localhost:53": "127.0.0.1:53", "[::]:53": "[::]:53",
			"a.test:53": "", "1.1.1.1": "", "1.1.1.1:0": "", "1.1.1.1:65536": "", "::1": "", "[fe80::1%en0]:53": ""},
		bindText:   {"*": "*", "192.168.1.1": "192.168.1.1", "::": "[::]", "[::1]": "[::1]", "a.test": "", "1.1.1.1:1": ""},
		loginText:  {"a:b": "a:b", "a:": "a:", "a:b:c": "a:b:c", "a": "", ":b": ""},
		originText: {"*": "*", "https://a.test/": "https://a.test", "https://*.a.test": "https://*.a.test", "tauri://localhost": "tauri://localhost", "a.test": "", "https://a.test/x": "", "https://": ""},
		pathText:   {"/dns-query": "/dns-query", "dns-query": ""},
		folderText: {"ui": "ui", "ui/x": "ui/x", "../ui": "", "/ui": ""},
		statusText: {"204": "204", "200/204": "200/204", "200-299/304": "200-299/304", "*": "*", "299-200": "299-200", "ok": "", "200-": "", "70000": ""},
		hijackText: {"any:53": "any:53", "tcp://any:53": "tcp://any:53", "[::]:53": "[::]:53", "any": "", "53": "", "any:0": "", "tls://any:853": "", "a.test:53": ""},
		prefixText: {"10.0.0.0/8": "10.0.0.0/8", "10.0.0.1": "10.0.0.1/32", "::1": "::1/128", "10.0.0.0/33": "", "a": ""},
		card6Text:  {"fd00::1/126": "fd00::1/126", "fd00::1/127": "", "172.19.0.1/30": ""},
		pool4Text:  {"198.18.0.1/29": "198.18.0.1/29", "198.18.0.1/30": ""},
		pool6Text:  {"fd00::1/125": "fd00::1/125", "fd00::1/126": ""},
		macText:    {"00:11:22:33:44:55": "00:11:22:33:44:55", "00-11-22-33-44-55": "00-11-22-33-44-55", "a": ""},

		portsText:     {"443": "443", "8000-9000": "8000-9000", "0": "", "65536": "", "1,2": "", "https": "", "": ""},
		uidRangeText:  {"1:2": "1:2", "2:1": "", "1": "", "1:": "", "1-2": ""},
		portRangeText: {"1:2": "1:2", "1:65536": ""},
		manyPortsText: {"443": "443", "80,443/8000-9000": "80,443/8000-9000", "80, 443": "80, 443", "": "", ",": "", "a": ""},
		snifferText:   {"http": "HTTP", "Quic": "QUIC", "SSH": ""},

		hostText:   {"1.1.1.1": "1.1.1.1", "::1": "::1", "B.Test.": "b.test", "lan": "lan", "localhost": "", "*.b.test": "", "fe80::1%en0": "", "1.1.1.1/8": ""},
		domainText: {"A.Test": "a.test", "+.中文.test": "+.xn--fiq228c.test", "*": "*", "+.*.a": "+.*.a", ".a.test": ".a.test", "PDC._msDCS.*.*": "pdc._msdcs.*.*", "+.": "", "a.": "", "a*.test": "", "a.+.test": "", "https://a.test": "", " a": ""},
		serverText: {" 1.1.1.1 ": "1.1.1.1", "https://a.test/q#A": "https://a.test/q#A", "ts://a": "ts://a", "a b": "",
			"1.1.1.1#&A&&h3=true&": "1.1.1.1#A&h3=true", "1.1.1.1#": "1.1.1.1"},
		bootstrapText: {"1.1.1.1": "1.1.1.1", "1.1.1.1#A&": "1.1.1.1#A", "https://1.1.1.1/q": "https://1.1.1.1/q", "system": "system", "a.test": "", "dhcp://en0": "", "rcode://success": ""},
		tunnelText:    {"tcp/udp,127.0.0.1:1,a.test:1,A": "tcp/udp,127.0.0.1:1,a.test:1,A", "tcp,:1,a.test:1": "tcp,:1,a.test:1", "tcp,:1": "", "icmp,:1,a.test:1": "", "": ""},

		namesText:   {"A.test, +.b.test ,": "a.test,+.b.test", "GeoSite:cn, !us@ads": "geosite:cn,!us@ads", "rule-set:My Set": "rule-set:My Set", "geosite:": "", ",": "", "a b": ""},
		nameText:    {"*.lan": "*.lan", "geosite:cn,us": "geosite:cn,us", "a.test,b.test": "", "DOMAIN,a.test,real-ip": ""},
		sniffedText: {"+.lan": "+.lan", "Mijia Cloud": "Mijia Cloud", "rule-set:a,b": "rule-set:a,b", "geosite:": ""},
		placesText:  {"10.0.0.1": "10.0.0.1/32", "geoip:cn, telegram": "geoip:cn,telegram", "rule-set:a": "rule-set:a", "geosite:cn": "", "a.test": ""},
		fakeRuleText: {"DOMAIN-SUFFIX,中文.test,Fake-IP": "DOMAIN-SUFFIX,xn--fiq228c.test,Fake-IP", "match,real-ip": "match,real-ip", "GEOSITE,cn,real-ip": "GEOSITE,cn,real-ip",
			"GEOSITE,cn,DIRECT": "", "GEOIP,cn,real-ip": "", "AND,((DOMAIN,a.test),(DOMAIN,b.test)),real-ip": "", "a.test": "", "DOMAIN-REGEX,[,real-ip": ""},
		countryText:  {"CN": "CN", "telegram": "telegram", "!cn": "", "CN,US": "", "": ""},
		categoryText: {"gfw": "gfw", "geolocation-!cn": "geolocation-!cn", "!cn": "!cn", "cn@ads": "cn@ads", "cn,gfw": "", "": ""},
	} {
		if is.name == "" {
			t.Errorf("a syntax without a name: %v", texts)
		}
		for text, want := range texts {
			got, ok := is.read(text)
			if ok != (want != "") || ok && got != want {
				t.Errorf("%s %q: %q %v, want %q", is.name, text, got, ok, want)
			}
			// What goes into a file is itself read the same.
			if again, ok := is.read(got); ok && again != got {
				t.Errorf("%s %q: %q turns into %q", is.name, text, got, again)
			}
		}
	}
}

// The DNS server of a network is asked through the node that is in it, and goes
// with the node.
func TestServersOfNetworks(t *testing.T) {
	c := mustParse(t, `proxies:
  - {name: home, type: Tailscale}
  - {name: A, type: ss, server: a.test, port: 1, cipher: none, password: a, udp: true}
  - {name: lost, type: tailscale, dialer-proxy: Gone}
proxy-providers:
  a: {type: http, url: mio://sources/a}
proxy-groups:
  - {name: G, type: select, proxies: [home, A]}
dns:
  enable: true
  nameserver: [ts://home, ts://A, 'et://home#G', ts://G]
  fallback: [ts://Gone]
  nameserver-policy: {+.a.test: ts://Office, +.b.test: [ts://office, 1.1.1.1], +.c.test: ts://Gone, +.d.test: ts://lost}
  direct-nameserver: [ts://home, ts://Gone]
rules: ['MATCH,G']
`)
	check := func(nodes map[string][]node.Summary) []string {
		var got []string
		for _, d := range c.Place(nodesOf(nodes)).Check(nothingYet) {
			got = append(got, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
		}
		return got
	}
	want := []string{
		"error 4 [proxies 2] 节点「lost」的前置代理「Gone」不存在",
		"error 2 [proxies] 3 个节点直接写在配置里，请先导入节点库",
		"error 11 [dns nameserver 1] DNS 服务器「ts://A」需要一个 Tailscale 节点，「A」不是",
		"warning 11 [dns nameserver 2] DNS 服务器「et://home#G」的参数 G 无法识别，不会生效",
		"error 11 [dns nameserver 2] DNS 服务器「et://home#G」需要一个 EasyTier 节点，「home」不是",
		"error 11 [dns nameserver 3] DNS 服务器「ts://G」需要一个 Tailscale 节点，「G」不是",
		"error 12 [dns fallback 0] DNS 服务器「ts://Gone」的节点「Gone」不存在",
		"error 13 [dns nameserver-policy +.b.test 0] DNS 服务器「ts://office」的节点「office」不存在",
		"error 13 [dns nameserver-policy +.c.test] DNS 服务器「ts://Gone」的节点「Gone」不存在",
		"error 14 [dns direct-nameserver 1] DNS 服务器「ts://Gone」的节点「Gone」不存在",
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
	out, err := c.Place(nodesOf(known)).Write(testSources)
	if err != nil {
		t.Fatal(err)
	}
	const dns = `dns:
  enable: true
  nameserver: [ts://home]
  nameserver-policy: {+.a.test: ts://Office, +.b.test: [1.1.1.1]}
  direct-nameserver: [ts://home]
`
	if !strings.Contains(string(out), dns) {
		t.Errorf("no\n%s\nin\n%s", dns, out)
	}
}

// Settings are written the one way Mihomo reads for sure.
func TestTidySettings(t *testing.T) {
	out, err := written(mustParse(t, `mode: Global
secret: ""
ipv6:
bind-address: "::"
external-controller: localhost:9090
hosts: {A.test: 1.1.1.1, a.test: 2.2.2.2, b.test: 中文.test}
sniffer: {sniff: {tls: }}
tun: {stack: gVisor, dns-hijack: [], route-address: [1.1.1.1], device: ""}
listeners: [{name: in, type: socks, port: 16, users: [{username: 0123, password: 1_000}], listen: }]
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
	text, _, _ := strings.Cut(string(out), "geox-url:")
	diff(t, text, `mode: global
secret: ""
bind-address: "[::]"
external-controller: 127.0.0.1:9090
hosts: {a.test: 1.1.1.1, b.test: xn--fiq228c.test}
sniffer: {sniff: {TLS: {}}}
tun: {stack: gvisor, dns-hijack: [], route-address: [1.1.1.1/32], device: ""}
listeners: [{name: in, type: socks, port: 16, users: [{username: 0123, password: 1_000}]}]
dns:
  enhanced-mode: fake-ip
  fake-ip-range: ""
  nameserver: ['1.1.1.1']
  fake-ip-filter: [+.lan, 'geosite:cn,us']
  nameserver-policy: {'+.a.test,b.test': 1.1.1.1}
`)
	_, text, _ = strings.Cut(string(out), "proxy-groups:\n")
	diff(t, text, `  - {name: A, type: load-balance, proxies: [DIRECT], strategy: round-robin, interval: '300'}
rules:
  - MATCH,A
`)
}

// Text that reads like a number or a date stays as it is written.
func TestTextAsWritten(t *testing.T) {
	c := mustParse(t, `
secret: 0123
rules:
  - {name: 2026-12-24, note: 1_000, rules: [{rule: "DOMAIN,a.test,DIRECT", note: 1e3}]}
  - MATCH,DIRECT
`)
	if got := textOf(c.setting("secret")); got != "0123" {
		t.Errorf("secret: %q", got)
	}
	if out := unchecked(t, "secret: 0123\nrules: ['MATCH,DIRECT']\n", geoBase); !strings.HasPrefix(out, "secret: \"0123\"\n") {
		t.Errorf("written:\n%s", out)
	}
	if r := c.Rules[0]; r.Group != "2026-12-24" || r.Note != "1e3" || len(c.Place(nil).Check(nothingYet)) > 0 {
		t.Errorf("rule: %+v, problems %v", r, c.Place(nil).Check(nothingYet))
	}
}

// Where Mio has a setting of its own way, the one of a config goes.
func TestAdoptRemovesGeoAddresses(t *testing.T) {
	out, err := Adopt([]byte(`mode: rule
# 自己的镜像
geox-url:
  geoip: https://a.test/geoip.dat # 每天更新
geo-auto-update: true
`), refuse(t))
	if err != nil {
		t.Fatal(err)
	}
	diff(t, string(out.Text), "mode: rule\ngeo-auto-update: true\n")
	if want := []string{"geox-url"}; !slices.Equal(out.Removed, want) {
		t.Errorf("removed %q", out.Removed)
	}
}
