package target

import (
	"strings"
	"testing"
)

// A client refuses the whole of a file that names something it does not have, or
// that does not fit together.
func TestLacks(t *testing.T) {
	const set = "rule-providers: {ads: {type: inline, payload: [+.ads.test]}}\nrules: ['RULE-SET,ads,REJECT', 'MATCH,G']\n"
	for _, c := range []struct {
		target     *Target
		text, want string
	}{
		{SingBox, "sing-box: {outbounds: {G: null}}", "没有出口「G」，却有 1 处使用它：route.final"},
		{SingBox, "sing-box: {outbounds: {A: null, B: null}}", "没有出口「A」，却有 1 处使用它：outbounds[G].outbounds[0]"},
		{SingBox, "sing-box: {outbounds!: [{type: direct, tag: X, detour: A}]}", "没有出口「A」，却有 1 处使用它：outbounds[X].detour"},
		{SingBox, "sing-box: {route: {+rules: [{port: 1, outbound: X}, {port: 2, outbound: X}], final: X}}", "没有出口「X」，却有 3 处使用它：route.rules[3].outbound、route.rules[4].outbound、route.final"},
		{SingBox, "sing-box: {route: {rules+: [{type: logical, mode: or, rules: [{rule_set: [x]}], outbound: G}]}}", "没有规则集「x」，却有 1 处使用它：route.rules[3].rules[0].rule_set"},
		{SingBox, set + "sing-box: {route: {rule_set: {ads: null}}}", "没有规则集「ads」，却有 1 处使用它：route.rules[3].rule_set"},
		{SingBox, "sing-box: {inbounds: {tun-in: {route_address_set: x}}}", "没有规则集「x」，却有 1 处使用它：inbounds[tun-in].route_address_set"},
		{SingBox, "sing-box: {dns: {+rules: [{server: y}], final: x}}", "没有 DNS 服务器「x」，却有 1 处使用它：dns.final"},
		{SingBox, "sing-box: {endpoints+: [{type: tailscale, tag: X}], dns: {servers+: [{type: tailscale, tag: x, endpoint: X}]}}", ""},
		{SingBox, "sing-box: {dns: {servers+: [{type: tailscale, tag: x, endpoint: X}]}, route: {+rules: [{preferred_by: X, outbound: A}]}}",
			"没有出口「X」，却有 2 处使用它：dns.servers[x].endpoint、route.rules[3].preferred_by"},
		{SingBox, "sing-box: {outbounds: {A: {domain_resolver: {server: x}}}, route: {default_domain_resolver: x}}", "没有 DNS 服务器「x」，却有 2 处使用它：outbounds[A].domain_resolver、route.default_domain_resolver"},
		{SingBox, "sing-box: {route: {rule_set+: [{type: remote, tag: x, url: 'https://a.test/x.srs', http_client: x}]}}", "没有 HTTP 客户端「x」，却有 1 处使用它：route.rule_set[x].http_client"},
		{SingBox, "sing-box: {outbounds: [{type: direct, tag: X}, {type: direct, tag: X}]}", "有两个出口都叫「X」"},
		{SingBox, "sing-box: {outbounds+: [{type: direct, tag: X}], endpoints+: [{type: tailscale, tag: X}]}", "有两个出口都叫「X」"},
		{Mihomo, "mihomo: {proxy-groups: {G: null}}", "没有出口「G」，却有 1 处使用它：rules[0]"},
		{Mihomo, "mihomo: {proxies: {A: null, B: null}}", "没有出口「A」，却有 1 处使用它：proxy-groups[G].proxies[0]"},
		{Mihomo, "mihomo: {proxies+: [{name: X, type: direct, dialer-proxy: Y}]}", "没有出口「Y」，却有 1 处使用它：proxies[X].dialer-proxy"},
		{Mihomo, "mihomo: {tunnels: ['tcp,127.0.0.1:1,a.test:1,X'], listeners: [{name: l, type: socks, port: 1, proxy: Y}]}", "没有出口「X」，却有 1 处使用它：tunnels[0]"},
		{Mihomo, "mihomo: {+rules: ['DOMAIN,a.test,PASS', 'DOMAIN,b.test,GLOBAL', 'DOMAIN,c.test,PASS-RULE']}", ""},
		{Mihomo, "mihomo: {+rules: ['AND,((RULE-SET,x),(NETWORK,udp)),G', 'SUB-RULE,(NETWORK,tcp),inner']}", "没有规则集「x」，却有 1 处使用它：rules[0]"},
		{Mihomo, "mihomo: {+rules: ['SUB-RULE,(NETWORK,tcp),inner']}", "没有子规则「inner」，却有 1 处使用它：rules[0]"},
		{Mihomo, set + "mihomo: {rule-providers: {ads: null}}", "没有规则集「ads」，却有 1 处使用它：rules[0]"},
		{Mihomo, "mihomo: {sniffer: {force-domain: ['rule-set:x']}, dns: {nameserver-policy: {'rule-set:x': 1.1.1.1}}}", "没有规则集「x」，却有 2 处使用它：dns.nameserver-policy、mihomo.sniffer.force-domain[0]"},
		{Mihomo, "mihomo: {tun: {route-address-set: [x]}}", "没有规则集「x」，却有 1 处使用它：mihomo.tun.route-address-set[0]"},
		{Mihomo, "mihomo: {proxy-groups: {G: {use: [p]}}}", "没有代理集合「p」，却有 1 处使用它：proxy-groups[G].use"},
		{Mihomo, "mihomo: {proxy-providers: {p: {type: http, url: 'https://a.test'}}, proxy-groups: {G: {use: [p]}}}", ""},
		{Mihomo, "mihomo: {proxies: [{name: A, type: direct}, {name: X, type: direct}, {name: X, type: direct}]}", "有两个出口都叫「X」"},
		{Mihomo, "mihomo: {proxy-groups: {G: {proxies: null}}}", "策略组「G」没有成员"},
		{Mihomo, "mihomo: {proxy-groups+: {name: H, type: select}}", "策略组「H」没有成员"},
		{Mihomo, "mihomo: {proxy-groups: {G: {proxies: null, include-all: true}}}", ""},
		{SingBox, "sing-box: {outbounds: {G: {outbounds: null}}}", "策略组「G」没有成员"},
		{Dae, "dae: {routing: {+rules: ['pname(sshd) -> nowhere'], fallback: must_nobody}}", "没有出口「nowhere」，却有 1 处使用它：routing.rules[0]"},
		{Dae, "dae: {routing: {fallback: 'must_nobody(mark: 0x1)'}}", "没有出口「nobody」，却有 1 处使用它：routing.fallback"},
		{Dae, `dae: {routing: {+rules: ['pname(a) -> must_rules', "domain(regex: 'a->b') -> direct(must) # -> x", 'pname(b) -> must_G', 'pname(c)->block']}}`, ""},
		{Dae, "dae: {group: {G: null}}", "没有出口「G」，却有 1 处使用它：routing.fallback"},
		{Dae, "dae: {group: {mine: {policy: random}}, routing: {fallback: mine}}", ""},
		{Dae, "dns: {enable: true, nameserver: [223.5.5.5]}\ndae: {dns: {upstream!: {u: 'udp://1.1.1.1:53'}}}", "没有 DNS 服务器「dns_223.5.5.5」，却有 2 处使用它：dns.routing.request.rules[0]、dns.routing.request.fallback"},
		{Dae, "dae: {dns: {routing: {request: {+rules: ['qname(suffix: a.test) -> b', 'qtype(aaaa) -> reject', 'qname(suffix: b.test) -> asis']}}}}",
			"没有 DNS 服务器「b」，却有 1 处使用它：dns.routing.request.rules[0]"},
		{Dae, "dae: {dns: {routing: {response: {rules: ['upstream(a, c) -> accept'], fallback: accept}}}}", "没有 DNS 服务器「a」，却有 1 处使用它：dns.routing.response.rules[0]"},
		{Dae, "dae: {include: [more.dae], routing: {fallback: elsewhere}}", ""},

		{SingBox, "sing-box: {outbounds: {G: {+outbounds: G}}}", "出口循环引用：G → G"},
		{SingBox, "sing-box: {outbounds: {A: {detour: X}}, +outbounds: {type: urltest, tag: X, outbounds: [B, G]}}", "出口循环引用：X → G → A → X"},
		{Mihomo, "mihomo: {proxy-groups: {G: {+proxies: H}}, +proxy-groups: {name: H, type: select, proxies: G}}", "出口循环引用：H → G → H"},
		{Mihomo, "mihomo: {proxies: {A: {dialer-proxy: B}, B: {dialer-proxy: A}}}", "出口循环引用：A → B → A"},
		{Mihomo, "mihomo: {+proxy-groups: {name: H, type: select, proxies: A, empty-fallback: G}}", "策略组「H」的 empty-fallback 是另一个策略组「G」"},
		{Mihomo, "mihomo: {dns: {respect-rules: true}}", "dns 中的 respect-rules 缺少 proxy-server-nameserver"},
		{Mihomo, "mihomo: {dns: {respect-rules: true, proxy-server-nameserver: 1.1.1.1}}", ""},
		{Mihomo, "mihomo: {dns: {proxy-server-nameserver-policy: {a.test: 1.1.1.1}}}", "dns 中的 proxy-server-nameserver-policy 缺少 proxy-server-nameserver"},
		{SingBox, "dns: {enable: true, nameserver: [1.1.1.1], nameserver-policy: {+.a.test: system}}\nsing-box: {route: {default_domain_resolver: null}}",
			"route 缺少 default_domain_resolver，无法确定由哪个服务器解析域名"},
		{SingBox, "dns: {enable: true, nameserver: [1.1.1.1]}\nsing-box: {route: {default_domain_resolver: null}}", ""},
		{SingBox, "sing-box: {dns: {servers+: {type: https, tag: x, server: dns.a.test}}}", "dns.servers[x] 的地址是域名，却没有用 domain_resolver 指定由哪个 DNS 服务器解析它"},
		{SingBox, "sing-box: {dns: {servers+: [{type: https, tag: x, server: dns.a.test, detour: G}, {type: udp, tag: y, server: '2001:db8::1'}]}}", ""},
		{SingBox, "sing-box: {dns: {servers+: {type: udp, tag: x, server: 1.1.1.1, detour: DIRECT}}}", "dns.servers[x].detour 指向了直连的出口「DIRECT」。不写 detour 就是直连，请删除它"},
		{SingBox, "sing-box: {outbounds: [{type: direct, tag: X}, {tag: A, detour: X}]}", "outbounds[A].detour 指向了直连的出口「X」。不写 detour 就是直连，请删除它"},
		{SingBox, "sing-box: {outbounds: [{type: direct, tag: X, bind_interface: eth1}, {tag: A, detour: X}]}", ""},
		{Dae, "dae: {group: {mine: {filter: subtag(a)}}}", "策略组「mine」缺少 policy"},
		{Dae, "proxy-groups: [{name: G, type: select, proxies: [A], dae: {policy: null}}]\n", "策略组「G」缺少 policy"},
		{Dae, "dae: {routing: null}", "配置缺少 routing 部分"},
		{Dae, "dae: {dns: {routing!: {request: {rules: 'qtype(aaaa) -> reject'}}}}", "dns.routing.request 缺少 fallback"},
	} {
		_, _, err := c.target.Render(unchecked(t, completed("tun: {enable: true}\n"+c.text+"\n"), ""))
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", c.text, err)
			}
			continue
		}
		want := c.want
		if strings.HasPrefix(want, "没有") {
			want = "配置里" + want
		}
		if want = c.target.ID + " 部分合并后，" + want + "。" + c.target.Name + " 无法使用这份配置"; err == nil || err.Error() != want {
			t.Errorf("%s\ngot  %v\nwant %s", c.text, err, want)
		}
	}
}
