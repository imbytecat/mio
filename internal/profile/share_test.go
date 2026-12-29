package profile

import (
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
)

// What the library calls the sources of the profiles here, and its rule sets.
var (
	sharedSources = map[string]string{"mio://sources/abcdefghij": "机场"}
	sharedSets    = map[string]ruleset.Spec{
		"mio://rulesets/ads":  {Name: "广告", Note: "拦截广告和跟踪", Kind: ruleset.Remote, URL: "https://example.com/ads.txt?key=abc", Interval: 43200},
		"mio://rulesets/work": {Name: "公司", Kind: ruleset.Manual, Text: "# 内网\nDOMAIN-SUFFIX,corp.example\n\nIP-CIDR,10.8.0.0/16,no-resolve"},
	}
)

func TestShare(t *testing.T) {
	for _, c := range []struct {
		name, text string
		// nodes are those of its sources.
		nodes                 []string
		want, summary, checks string
	}{
		{name: "all there is", text: `mixed-port: 7890
secret: hunter2
external-controller: 0.0.0.0:9090
authentication:
  - "user:pass"
listeners: []
dns:
  enable: true
  nameserver:
    - https://dns.alidns.com/dns-query
    - https://dns.nextdns.io/abc123
    - quic://abc123.dns.nextdns.io
    - https://1.1.1.1/dns-query#ecs=114.114.114.0/24
sniffer:
  sniff: {TLS: {ports: [443]}}
hosts:
  localhost: 127.0.0.1
  "*.localhost": [127.0.0.1, "::1"]
  nas.home: 192.168.1.10
proxies:
  - {name: 香港01, type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: x}
  - {name: 家里, type: socks5, server: 10.0.0.1, port: 1080}
proxy-providers:
  airport: {type: http, url: "mio://sources/abcdefghij", health-check: {enable: true, interval: 300}}
  # 月付十五
  直连:
    type: http
    url: https://sub.example.com/api?token=SUBTOKEN
    interval: 3600
    path: ./sub.yaml
    filter: 香港
  自建:
    type: inline
    payload:
      - {name: x, type: ss, server: 5.6.7.8, port: 443, cipher: aes-128-gcm, password: y}
  空位: {type: http, url: "mio://sources/"}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港01, 自动选择, DIRECT], use: [airport]}
  - {name: 自动选择, type: url-test, use: [airport, 直连]}
  - {name: 家, type: select, proxies: [家里]}
rule-providers:
  广告: {type: http, url: mio://rulesets/ads} # 常用
  # 我的说明
  work: {type: http, url: mio://rulesets/work} # 内网
  丢了: {type: http, url: mio://rulesets/gone}
rules:
  - name: 工作
    note: 走家里
    rules:
      - RULE-SET,work,家里
      - {rule: "DOMAIN,nas.home,家里", note: 以后再说, disabled: true}
  - RULE-SET,广告,REJECT
  - RULE-SET,丢了,DIRECT
  - MATCH,节点选择
`, want: `mixed-port: 7890
external-controller: 0.0.0.0:9090
dns:
  enable: true
  nameserver:
    - https://dns.alidns.com/dns-query
    - https://dns.nextdns.io/abc123
    - quic://abc123.dns.nextdns.io
    - https://1.1.1.1/dns-query#ecs=114.114.114.0/24
sniffer:
  sniff: {TLS: {ports: [443]}}
hosts:
  localhost: 127.0.0.1
  "*.localhost": [127.0.0.1, "::1"]
  nas.home: 192.168.1.10
proxy-providers:
  airport: {name: 机场, type: http, url: mio://sources/, health-check: {enable: true, interval: 300}}
  # 月付十五
  直连:
    type: http
    url: mio://sources/
    filter: 香港
  自建:
    type: http
    url: mio://sources/
  空位: {type: http, url: "mio://sources/"}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [自动选择, DIRECT], use: [airport]}
  - {name: 自动选择, type: url-test, use: [airport, 直连]}
  - {name: 家, type: select}
rule-providers:
  广告: {note: 拦截广告和跟踪, type: http, url: 'https://example.com/ads.txt?key=abc', interval: 43200} # 常用
  # 我的说明
  work: # 内网
    name: 公司
    type: inline
    payload:
      - DOMAIN-SUFFIX,corp.example
      - IP-CIDR,10.8.0.0/16,no-resolve
  丢了: {type: http, url: mio://rulesets/gone}
rules:
  - name: 工作
    note: 走家里
    rules:
      - RULE-SET,work,家里
      - {rule: "DOMAIN,nas.home,家里", note: 以后再说, disabled: true}
  - RULE-SET,广告,REJECT
  - RULE-SET,丢了,DIRECT
  - MATCH,节点选择
`, summary: `节点来源只保留名称：“机场”“直连”“自建”等 4 个
包含 2 个规则集
已移除直接写在配置里的 2 个节点
已移除 secret（外部控制器的密钥）、authentication（代理的用户名和密码）`,
			checks: `策略组“家”分享后没有成员
规则使用的节点“家里”不会分享：“RULE-SET,work,家里”“DOMAIN,nas.home,家里”
规则集“丢了”不存在，对方需要自己添加
自定义规则集的内容会全部分享，请确认没有内网或私人服务器的地址：“公司”
外部控制器 0.0.0.0:9090 对外开放，密钥已移除，对方需要重新设置
DNS“https://dns.nextdns.io/abc123”可能包含私人 DNS 标识
DNS“quic://abc123.dns.nextdns.io”可能包含私人 DNS 标识
DNS“https://1.1.1.1/dns-query#ecs=114.114.114.0/24”包含 ECS 子网信息，可能泄露大致位置
Hosts 中有 nas.home，请确认没有内网或私人服务器的地址
第 32 行的链接有参数或账号，请确认不是密码或令牌`},

		{name: "nodes of the library, where they are named", text: `proxy-providers:
  airport: {type: http, url: "mio://sources/abcdefghij", dialer-proxy: 家宽}
  landing: {type: http, url: "mio://sources/abcdefghij", dialer-proxy: 节点选择}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [HK-1, DIRECT], use: [airport]}
  - {name: 家, type: select, proxies: [家宽]}
  - {name: 日本, type: select, use: [airport], filter: 日本, empty-fallback: HK-1}
  - {name: 香港, type: select, proxies: [HK-1], use: [airport]}
rules:
  - DOMAIN,example.com,HK-1
  - MATCH,节点选择
`, nodes: []string{"HK-1", "家宽", "JP-1"}, want: `proxy-providers:
  airport: {name: 机场, type: http, url: mio://sources/}
  landing: {name: 机场, type: http, url: mio://sources/, dialer-proxy: 节点选择}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [DIRECT], use: [airport]}
  - {name: 家, type: select}
  - {name: 日本, type: select, use: [airport], filter: 日本}
  - {name: 香港, type: select, use: [airport]}
rules:
  - DOMAIN,example.com,HK-1
  - MATCH,节点选择
`, summary: `节点来源只保留名称：“机场（airport）”“机场（landing）”
已从策略组等设置中移除 2 个节点`, checks: `策略组“家”分享后没有成员
“机场（airport）”的前置代理“家宽”不会分享
规则使用的节点“HK-1”不会分享：“DOMAIN,example.com,HK-1”`},

		{name: "links", text: `proxies:
  - ss://YWVzOmh1bnRlcjI@1.2.3.4:443#%E9%A6%99%E6%B8%AF
  - {name: 日本, type: ss}
proxy-groups:
  - {name: 选择, type: select, proxies: [香港, 日本, DIRECT]}
rules:
  - MATCH,选择
`, want: `proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT]}
rules:
  - MATCH,选择
`, summary: "已移除直接写在配置里的 2 个节点"},

		{name: "nothing private", text: `external-controller: 0.0.0.0:9090
x-auto: &auto {type: url-test, interval: 300}
x-spare: &spare {lazy: true}
proxy-groups:
  - {<<: *auto, name: 4f9d2c7be81a4f6d9c0b, proxies: [DIRECT]}
rules:
  - MATCH,4f9d2c7be81a4f6d9c0b # 全部
`, want: `external-controller: 0.0.0.0:9090
x-auto: &auto {type: url-test, interval: 300}
x-spare: &spare {lazy: true}
proxy-groups:
  - {<<: *auto, name: 4f9d2c7be81a4f6d9c0b, proxies: [DIRECT]}
rules:
  - MATCH,4f9d2c7be81a4f6d9c0b # 全部
`},

		{name: "anchors, which say the same as what is made of them", text: `x-auth: &auth
  Authorization: [Bearer abcdef]
x-airport: &airport
  type: http
  url: https://sub.example.com/link/AbC123dEf456
  interval: 3600
  health-check: {enable: true, interval: 300}
x-spare: &spare
  type: http
  url: https://sub.example.com/link/GhI789jKl012
x-url: &url https://sub.example.com/link/MnO345pQr678
x-ss: &ss {type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm}
x-password: &password hunter2
proxies:
  - {<<: *ss, name: HK, password: *password}
proxy-providers:
  A: {<<: *airport, filter: 香港}
  B: {<<: *airport, filter: 日本}
  C: {type: http, url: *url, header: *auth}
rule-providers:
  ads: {type: http, behavior: domain, url: https://example.com/ads.txt, header: *auth}
rules:
  - RULE-SET,ads,REJECT
`, want: `x-airport: &airport
  type: http
  url: mio://sources/
  health-check: {enable: true, interval: 300}
proxy-providers:
  A: {<<: *airport, filter: 香港}
  B: {<<: *airport, filter: 日本}
  C: {type: http, url: mio://sources/}
rule-providers:
  ads: {type: http, behavior: domain, url: https://example.com/ads.txt}
rules:
  - RULE-SET,ads,REJECT
`, summary: `节点来源只保留名称：“A”“B”“C”
已移除直接写在配置里的 1 个节点
已移除 x-auth、x-spare（订阅地址）、rule-providers 中的 header`},

		{name: "settings that something private was made of", text: `secret: &one hunter2
external-controller: 127.0.0.1:9090
interface-name: &two hunter3
global-ua: &three hunter4
proxies:
  - {name: A, type: socks5, server: a.test, port: 1, username: *two, password: *one}
x-old: {name: B, type: trojan, server: b.test, port: 443, password: *three}
rules:
  - MATCH,DIRECT
`, want: "external-controller: 127.0.0.1:9090\nrules:\n  - MATCH,DIRECT\n", summary: `已移除直接写在配置里的 1 个节点
已移除 secret（外部控制器的密钥）、interface-name、x-old（节点）、global-ua`},

		{name: "what nodes are made of", text: `x-home: &home {server: &nas nas.test, port: 443}
proxies:
  - {<<: *home, name: A, type: vless, uuid: hunter2, network: ws, ws-opts: &ws {path: /hidden}}
  - {<<: *home, name: B, type: wireguard, private-key: hunter3, dns: &dns [1.1.1.1]}
hosts: {nas.home: *nas}
x-ws: *ws
dns: {nameserver: *dns}
`, want: "dns: {nameserver: [1.1.1.1]}\n", summary: `已移除直接写在配置里的 2 个节点
已移除 x-home 中的 server、hosts 中的 nas.home、x-ws`},

		{name: "providers written in odd ways", text: `x-url: &url https://sub.test/link
proxy-providers:
  A: *url
  B: &b {type: inline, payload: [{name: H, type: socks5, server: a.test, port: 1080}]}
  C: {<<: *b, filter: 香港}
external-ui-url: *url
`, want: `proxy-providers:
  A: {type: http, url: mio://sources/}
  B: &b {type: http, url: mio://sources/}
  C: {<<: *b, filter: 香港}
`, summary: `节点来源只保留名称：“A”“B”“C”
已移除 external-ui-url`},

		{name: "what went, used again", text: `proxy-providers:
  users: {type: http, url: &url "https://sub.test/TOKEN", header: &head {X-Device: [nas]}}
  家: {type: inline, payload: [{name: H, type: socks5, server: &home nas.test, port: 1080}]}
x-links: &links [*url, "https://example.com/a.txt"]
hosts:
  router.test: *home
rule-providers:
  a: {type: http, behavior: domain, url: *url, header: *head}
external-ui-url: *url
external-ui-name: links
geox-url: {geoip: *url, geosite: "https://example.com/geosite.dat"}
x-more: *links
experimental:
  users: {alice: hunter2}
  dialer-ip4p-convert: true
rules:
  - MATCH,DIRECT
`, want: `proxy-providers:
  users: {type: http, url: mio://sources/}
  家: {type: http, url: mio://sources/}
x-links: &links ["https://example.com/a.txt"]
rule-providers:
  a: {type: http, behavior: domain}
external-ui-name: links
geox-url: {geosite: "https://example.com/geosite.dat"}
x-more: *links
experimental:
  dialer-ip4p-convert: true
rules:
  - MATCH,DIRECT
`, summary: `节点来源只保留名称：“users”“家”
已移除 x-links、hosts 中的 router.test、rule-providers 中的 url、rule-providers 中的 header、external-ui-url、geox-url 中的 geoip、x-more、experimental 中的 users`},

		{name: "members that groups share", text: `x-members: &members [HK, DIRECT]
x-group: &group {type: select, proxies: *members}
proxies:
  - {name: HK, type: socks5, server: 1.2.3.4, port: 1080}
proxy-groups:
  - {<<: *group, name: 甲}
  - {<<: *group, name: 乙}
  - {name: 丙, type: select, proxies: &all [甲, HK]}
  - {name: 丁, type: select, proxies: *all}
  - {name: 戊, type: select, proxies: &one [HK]}
  - {name: 己, type: select, proxies: *one}
`, want: `x-members: &members [DIRECT]
x-group: &group {type: select, proxies: *members}
proxy-groups:
  - {<<: *group, name: 甲}
  - {<<: *group, name: 乙}
  - {name: 丙, type: select, proxies: &all [甲]}
  - {name: 丁, type: select, proxies: *all}
  - {name: 戊, type: select}
  - {name: 己, type: select}
`, summary: "已移除直接写在配置里的 1 个节点", checks: `策略组“戊”分享后没有成员
策略组“己”分享后没有成员`},

		{name: "nodes and subscriptions that nothing uses", text: `x-nodes:
  - {name: 旧, type: trojan, server: 1.2.3.4, port: 443, password: hunter2}
x-old: {type: http, url: https://sub.example.com/link, interval: 3600}
x-link: ss://YWVzOmh1bnRlcjI@1.2.3.4:443
x-id: 3f2504e0-4f89-41d3-9a0c-0305e82c3301
x-pem: ["-----BEGIN CERTIFICATE-----", "-----BEGIN PRIVATE KEY-----"]
x-key: "-----BEGIN RSA PRIVATE KEY-----"
tuic-server: {enable: true, listen: 127.0.0.1:10443, token: [hunter2]}
ss-config: ""
proxy-groups:
  - {name: G, type: load-balance, proxies: [DIRECT], hash-key: in-user}
`, want: `proxy-groups:
  - {name: G, type: load-balance, proxies: [DIRECT], hash-key: in-user}
`, summary: "已移除 x-nodes（节点）、x-old（订阅地址）、x-link、x-id、x-pem、x-key、tuic-server（入站密码）"},

		{name: "DNS, downloads and rules in other places that go through a node", text: `dns:
  nameserver: ["https://1.1.1.1/dns-query#HK&h3=true", "tls://8.8.8.8#HK", "tls://9.9.9.9#甲"]
rule-providers:
  geo: {type: http, behavior: domain, url: https://example.com/geo.txt, proxy: HK}
sub-rules:
  auth: ["DOMAIN,a.com,HK"]
  more: ["DOMAIN,a.com,HK"]
ntp: {enable: true, dialer-proxy: HK}
tunnels:
  - tcp/udp,127.0.0.1:6553,8.8.8.8:53,HK
  - {network: [udp], address: 127.0.0.1:6554, target: 8.8.8.8:53, proxy: 甲}
`, nodes: []string{"HK"}, want: `dns:
  nameserver: ["https://1.1.1.1/dns-query#h3=true", "tls://8.8.8.8", "tls://9.9.9.9#甲"]
rule-providers:
  geo: {type: http, behavior: domain, url: https://example.com/geo.txt}
sub-rules:
  auth: ["DOMAIN,a.com,HK"]
  more: ["DOMAIN,a.com,HK"]
ntp: {enable: true}
tunnels:
  - tcp/udp,127.0.0.1:6553,8.8.8.8:53
  - {network: [udp], address: 127.0.0.1:6554, target: 8.8.8.8:53, proxy: 甲}
`, summary: "已从策略组等设置中移除 1 个节点", checks: `DNS“https://1.1.1.1/dns-query#HK&h3=true”的出口“HK”不会分享
DNS“tls://8.8.8.8#HK”的出口“HK”不会分享
“geo”的下载出口“HK”不会分享
ntp 的前置代理“HK”不会分享
tunnels 第 1 项的出口“HK”不会分享
规则使用的节点“HK”不会分享：“DOMAIN,a.com,HK”`},

		{name: "the DNS server of a network a node is in", text: `dns:
  nameserver: ["ts://home", "tls://8.8.8.8", "ts://office"]
  nameserver-policy: {+.home.test: ts://home, +.a.test: ["ts://home#disable-ipv6=true", 1.1.1.1]}
`, nodes: []string{"home"}, want: `dns:
  nameserver: ["tls://8.8.8.8", "ts://office"]
  nameserver-policy: {+.a.test: [1.1.1.1]}
`, summary: "已从策略组等设置中移除 1 个节点", checks: `节点“home”所在网络的 DNS“ts://home”不会分享
节点“home”所在网络的 DNS“ts://home#disable-ipv6=true”不会分享`},

		{name: "logins in links, and what may be a token", text: `x-note: 4f9d2c7be81a4f6d9c0b
rule-providers:
  a:
    type: http
    behavior: domain
    url: https://me:hunter2@example.com/a.txt
    header: {User-Agent: [mihomo], X-Access: [letmein], X-Api-Key: [hunter2]}
  # 备用 https://example.com/9f8e7d6c5b4a39281706f5e4/a.txt
  b: {type: http, behavior: domain, url: https://example.com/9f8e7d6c5b4a39281706f5e4/b.txt}
# password: hunter2
rules:
  # {"type":"trojan","password":"hunter4"}
  - MATCH,DIRECT # 密码：hunter3
`, want: `x-note: 4f9d2c7be81a4f6d9c0b
rule-providers:
  a:
    type: http
    behavior: domain
    url: https://example.com/a.txt
    header: {User-Agent: [mihomo], X-Access: [letmein]}
  # 备用 https://example.com/9f8e7d6c5b4a39281706f5e4/a.txt
  b: {type: http, behavior: domain, url: https://example.com/9f8e7d6c5b4a39281706f5e4/b.txt}
# password: hunter2
rules:
  # {"type":"trojan","password":"hunter4"}
  - MATCH,DIRECT # 密码：hunter3
`, summary: "已移除 rule-providers 中的 url（账号和密码）、rule-providers 中的 X-Api-Key", checks: `x-note 可能是令牌或密钥
rule-providers 中的 X-Access 可能是令牌或密钥
第 8、9 行的链接可能包含令牌，请检查
第 10、12、13 行的注释中可能有密码或密钥`},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := Share([]byte(c.text), c.nodes, sharedSources, sharedSets)
			if err != nil {
				t.Fatal(err)
			}
			same := func(what, got, want string) {
				if got != want {
					t.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
				}
			}
			same("text", string(s.Text), c.want)
			same("summary", strings.Join(s.Summary, "\n"), strings.TrimPrefix(c.summary+"\n包含策略组、规则、DNS 设置和注释", "\n"))
			same("checks", strings.Join(s.Checks, "\n"), c.checks)
			again, err := Share(s.Text, c.nodes, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			same("shared again", string(again.Text), c.want)
		})
	}
	if _, err := Share([]byte("proxies: ["), nil, nil, nil); err == nil {
		t.Error("no error for a text that is no YAML")
	}
}
