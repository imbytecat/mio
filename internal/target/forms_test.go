package target

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/profile"
)

// What clients refuse is found where it is written, whatever way that is.
func TestCheck(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`mihomo:
  unified-delay: "true"
  keep-alive-idle: "30"
  lan-allowed-ips: [192.168.0.1, 10.0.0.0/8, abc]
  skip-auth-prefixes: 127.0.0.1/8
  external-ui-name: ../ui
  tcp-concurrent: null
  sniffer:
    sniff: {HTTP: {ports: [80, 8080-8880, 80/90]}, TLS: 5}
    skip-domain: [Mijia Cloud, +.apple.com, "a*b.com", "geosite:cn", "rule-set:"]
  find-process-mode: Strict
  geodata-loader: quick
  geosite-matcher: hybrid
`, `error [mihomo unified-delay] 2: mihomo.unified-delay 需要是 true 或 false，不加引号
error [mihomo keep-alive-idle] 3: mihomo.keep-alive-idle 需要是整数，不加引号
error [mihomo lan-allowed-ips 0] 4: mihomo.lan-allowed-ips 中的「192.168.0.1」需要是 IP 网段，例如 192.168.0.0/16
error [mihomo lan-allowed-ips 2] 4: mihomo.lan-allowed-ips 中的「abc」需要是 IP 网段，例如 192.168.0.0/16
error [mihomo external-ui-name] 6: mihomo.external-ui-name 需要是配置目录里的一个子目录，例如 ui
error [mihomo sniffer sniff TLS] 9: mihomo.sniffer.sniff.TLS 需要是一组键值
error [mihomo sniffer sniff HTTP ports 2] 9: mihomo.sniffer.sniff.HTTP.ports 中的「80/90」需要是端口或端口范围，例如 443 或 8000-9000
error [mihomo sniffer skip-domain 2] 10: mihomo.sniffer.skip-domain 中的「a*b.com」需要是域名、geosite:分类 或 rule-set:规则集
error [mihomo sniffer skip-domain 4] 10: mihomo.sniffer.skip-domain 中的「rule-set:」需要是域名、geosite:分类 或 rule-set:规则集
warning [mihomo geodata-loader] 12: mihomo.geodata-loader 的值「quick」不是已知的选项，会原样交给 Mihomo
`},
		// Entries of lists go by their names, and signs change nothing. What is
		// said about several settings at once is said once.
		{`sing-box:
  +inbounds: [{tag: tun-in, udp_timeout: 5 minutes, interface_name: 5}]
  inbounds!: [{type: tun, tag: tun-in, udp_timeout: 300}]
  dns: 5
  route: {default_mark: "0x10", find_process: yes}
  experimental: {cache_file: {store_dns: 1}, clash_api: null}
  ntp: {server: 1.5}
`, `error [sing-box inbounds tun-in interface_name] 2: sing-box.inbounds.tun-in.interface_name 需要是文本，数字需要加引号
error [sing-box inbounds tun-in udp_timeout] 2: sing-box.inbounds.tun-in.udp_timeout 需要是带单位的时长，例如 5m
error [sing-box dns] 4: sing-box.dns 需要是一组键值
error [sing-box route find_process] 5: sing-box.route.find_process 需要是 true 或 false，不加引号
error [sing-box experimental cache_file store_dns] 6: sing-box.experimental.cache_file.store_dns 需要是 true 或 false，不加引号
error [sing-box ntp server] 7: sing-box.ntp.server 需要是文本，数字需要加引号
`},
		{`dae:
  global:
    wan_interface: [eth0, eth1]
    auto_config_kernel_parameter: "yes"
    allow_insecure: maybe
    check_interval: 0s
    sniffing_timeout: 1d
    tcp_check_url: http://a.com,1.1.1.1,b
    udp_check_dns: dns.google
    utls_imitate: chrome_120
    dial_mode: domains
    bootstrap_resolver: 223.5.5.5
  dns: {ipversion_prefer: IPv4}
`, `error [dae global allow_insecure] 5: dae.global.allow_insecure 需要是 true 或 false
error [dae global check_interval] 6: dae.global.check_interval 需要是大于 0、带单位的时长，例如 30s
error [dae global sniffing_timeout] 7: dae.global.sniffing_timeout 需要是带单位的时长，例如 50ms
error [dae global tcp_check_url] 8: dae.global.tcp_check_url 需要是网址，后面可以用逗号加上它的 IP，例如 http://cp.cloudflare.com,1.1.1.1
error [dae global udp_check_dns] 9: dae.global.udp_check_dns 需要是地址和端口，后面可以用逗号加上它的 IP，例如 dns.google:53,8.8.8.8
warning [dae global dial_mode] 11: dae.global.dial_mode 的值「domains」不是已知的选项，会原样交给 dae
error [dae global bootstrap_resolver] 12: dae.global.bootstrap_resolver 需要是 IP 和端口，例如 223.5.5.5:53
error [dae dns ipversion_prefer] 13: dae.dns.ipversion_prefer 需要是 4 或 6
`},
		// Groups have settings of their own. Those they have no use for are left
		// out of the file, unless the section says what the group is.
		{`proxy-groups:
  - {name: A, type: select, mihomo: {timeout: "5000", max-failed-times: many, lazy: "true", expected-status: 200-, icon: true}}
  - {name: B, type: url-test, mihomo: {max-failed-times: many, expected-status: 200/204, lazy: 1}, dae: {name: 自动, policy: fixed(0)}}
  - {name: C, type: select, sing-box: {type: urltest, idle_timeout: 30}, dae: {policy: ""}}
  - {name: D, type: load-balance, strategy: Consistent-Hashing, mihomo: {hash-key: [in-user]}}
  - {name: E, type: load-balance, strategy: round-robin, mihomo: {hash-key: [in-user]}}
`, `error [proxy-groups 0 mihomo expected-status] 2: 策略组「A」的 mihomo.expected-status 需要是状态码，例如 204、200/204 或 200-299
error [proxy-groups 0 mihomo lazy] 2: 策略组「A」的 mihomo.lazy 需要是 true 或 false，不加引号
error [proxy-groups 0 mihomo icon] 2: 策略组「A」的 mihomo.icon 需要是文本
error [proxy-groups 1 mihomo max-failed-times] 3: 策略组「B」的 mihomo.max-failed-times 需要是整数
error [proxy-groups 3 mihomo hash-key] 5: 策略组「D」的 mihomo.hash-key 需要是文本
error [proxy-groups 2 sing-box idle_timeout] 4: 策略组「C」的 sing-box.idle_timeout 需要是带单位的时长，例如 30m
error [proxy-groups 1 dae name] 3: 策略组「B」的 dae.name 需要是以字母或下划线开头，只包含英文、数字和 - _ . 的名称
error [proxy-groups 2 dae policy] 4: 策略组「C」的 dae.policy 需要是选择节点的方式，例如 min_moving_avg
`},
		// Where a list belongs, and where a mapping. A list may have a mapping in
		// its place that says what to change in its entries.
		{`sing-box:
  outbond: [{type: direct, tag: X}]
  dns: [a]
  +log: {timestamp: true}
  route: {rules: {port: 53}, +rules: {port: 53, outbound: A}, rules+: [a, {port: 1}], rule_set: [{url: "https://a.test"}, {type: remote, tag: [a, b]}]}
  inbounds: {tun-in: 5, mixed-in: null}
  outbounds: [{type: direct}, {domain_resolver: x}, a]
  endpoints!: {W: {mtu: 1400}}
  services: {derp: {type: derp}}
  +certificate_providers: [{tag: x}]
  http_clients: [{engine: go}]
  experimental: {clash: {}, cache_file: true}
`, `warning [sing-box outbond] 2: sing-box.outbond 不是已知的设置，会原样交给 sing-box。名称写错时，它会拒绝整份配置
error [sing-box dns] 3: sing-box.dns 需要是一组键值
error [sing-box route rules 0] 5: sing-box.route.rules 中的第 1 项需要是一组键值
error [sing-box route rule_set 0] 5: sing-box.route.rule_set 中的第 1 项没有写 tag
error [sing-box inbounds tun-in] 6: sing-box.inbounds.tun-in 需要是一组键值
error [sing-box outbounds 1] 7: sing-box.outbounds 中的第 2 项没有写 tag
error [sing-box outbounds 2] 7: sing-box.outbounds 中的第 3 项需要是一组键值
error [sing-box endpoints] 8: sing-box.endpoints 需要是列表
error [sing-box services] 9: sing-box.services 需要是列表
error [sing-box certificate_providers 0] 10: sing-box.certificate_providers 中的第 1 项没有写 type
error [sing-box http_clients 0] 11: sing-box.http_clients 中的第 1 项没有写 tag
warning [sing-box experimental clash] 12: sing-box.experimental.clash 不是已知的设置，会原样交给 sing-box。名称写错时，它会拒绝整份配置
error [sing-box experimental cache_file] 12: sing-box.experimental.cache_file 需要是一组键值
`},
		{`mihomo:
  rules: MATCH,DIRECT
  +rules: "DOMAIN,a.test,DIRECT"
  rules+: ["DOMAIN,b.test,DIRECT", {DOMAIN: c.test}, [d]]
  sub-rules: {a: [x], b: x}
  rule-providers: {ads: {interval: 60}, x: 5}
  proxies+: [{type: direct}]
  tunnels: {a: 1}
  +tunnels: "tcp,127.0.0.1:1,a.test:1"
  proxy-providers: {more: {interval: 60}, none: null, url: "https://a.test"}
  listeners: [{type: socks, port: 1}]
proxy-groups:
  - {name: A, type: select, mihomo: {proxies: DIRECT, use: [[a]]}, sing-box: {outbounds: DIRECT, +outbounds: A}}
`, `error [mihomo rules 1] 4: mihomo.rules 中的第 2 项需要是文本
error [mihomo rules 2] 4: mihomo.rules 中的第 3 项需要是文本
error [mihomo rule-providers x] 6: mihomo.rule-providers.x 需要是一组键值
error [mihomo proxies 0] 7: mihomo.proxies 中的第 1 项没有写 name
error [mihomo proxy-providers more] 10: mihomo.proxy-providers.more 没有写 type
error [mihomo proxy-providers url] 10: mihomo.proxy-providers.url 需要是一组键值
error [mihomo listeners 0] 11: mihomo.listeners 中的第 1 项没有写 name
error [proxy-groups 0 mihomo use 0] 13: 策略组「A」的 mihomo.use 中的第 1 项需要是文本
`},
		{`dae:
  global: [a]
  node: "ss://a"
  +node: "ss://b"
  subscription: {mine: "https://a.test"}
  include: [a.dae]
  group: {A: x}
  dns: {routing: {request: {rules: text, fallback: a}, response: [a]}}
  routing: {rules: {a: b}, rules+: [[a]], fallback: [a]}
  log: {}
`, `error [dae global] 2: dae.global 需要是一组键值
error [dae group A] 7: dae.group.A 需要是一组键值
error [dae dns routing response] 8: dae.dns.routing.response 需要是一组键值
error [dae routing rules] 9: dae.routing.rules 需要是列表
error [dae routing rules 0] 9: dae.routing.rules 中的第 1 项需要是文本
error [dae routing fallback] 9: dae.routing.fallback 需要是文本
warning [dae log] 10: dae.log 不是已知的设置，会原样交给 dae。名称写错时，它会拒绝整份配置
`},
		// One entry needs no list around it, but may not look like changes to
		// others by their names.
		{`sing-box:
  +outbounds: {type: ssh, tag: Tunnel, server: a.test}
  outbounds+: {type: ssh, server: a.test}
  outbounds: {type: ssh, tag: Tunnel, server: a.test}
  inbounds+: {type: mixed, listen_port: 1}
  +inbounds: {listen_port: 1}
  dns: {servers+: {type: udp, tag: own, server: 1.1.1.1}, +servers: {tag: own}}
  endpoints!: {type: tailscale, tag: mesh}
mihomo:
  listeners+: {name: in, type: socks, port: 1}
  +listeners: {type: socks, port: 1}
  +proxies: {name: A}
  proxy-groups: {name: A, type: select}
dae:
  +node: {name: "ss://a"}
  subscription+: {type: "https://a.test"}
`, `error [mihomo listeners] 11: mihomo.listeners 没有写 name
error [sing-box inbounds listen_port] 6: sing-box.inbounds.listen_port 需要是一组键值
`},
	} {
		config, err := profile.Parse([]byte(c.text))
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for _, target := range All {
			for _, d := range target.Check(config) {
				fmt.Fprintf(&got, "%s %v %d: %s\n", d.Level, d.Path, d.Line, d.Message)
			}
		}
		if got.String() != c.want {
			t.Errorf("%s\nsays\n%s\nwant\n%s", c.text, got.String(), c.want)
		}
	}
}

func TestDurationOf(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"30s": 30 * time.Second, "1d": 24 * time.Hour, "1.5d12h": 48 * time.Hour, "0s": 0,
		"": -1, "30": -1, "d": -1, "-1h": -1, "1 d": -1, "abc": -1,
	} {
		if got := durationOf(text); got != want {
			t.Errorf("%s: %v, want %v", text, got, want)
		}
	}
}
