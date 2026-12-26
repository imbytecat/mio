package target

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
)

// These tests make up what someone could write for a client who knows it, and
// makes mistakes. The client has to take whatever Mio takes.

func TestRandomSectionsInMihomo(t *testing.T)  { randomSections(t, Mihomo) }
func TestRandomSectionsInSingBox(t *testing.T) { randomSections(t, SingBox) }
func TestRandomSectionsInDae(t *testing.T)     { randomSections(t, Dae) }

// sectionParts are settings for a section, by the mapping they are in, and
// for a group. "$out" stands for the name of any outbound, "$node", "$group",
// "$set" and "$dns" for those of a kind, "$new" for one the section
// adds, and "%…" for the same without quotes.
var sectionParts = map[*Target]map[string][]string{
	Mihomo: {
		"": {
			`proxies: {$node: {udp: true}, $node: null}`, `proxies: [{name: $new, type: direct}, {name: $node, tfo: true}]`,
			`+proxies: {name: $new, type: socks5, server: 192.0.2.7, port: 1080, dialer-proxy: $out}`, `proxies!: [{name: $new, type: direct}]`,
			`proxies+: [{name: $new, type: ss, server: b.example.com, port: 1, cipher: aes-128-gcm, password: "1"}]`,
			`proxy-groups: {$group: {proxies: [$out, $out], use: null}}`, `proxy-groups: {$group: {+proxies: $out, type: fallback, interval: 60}}`,
			`proxy-groups: {$group: null}`, `proxy-groups+: [{name: $new, type: select, proxies: [$out, $out]}, {name: $group, lazy: false}]`,
			`+proxy-groups: {name: $new, type: url-test, use: [more], url: "https://a.test", interval: 60}`, `proxy-groups: [{name: $new, type: select}]`,
			`proxy-providers: {more: {type: http, url: "https://a.test/x", path: ./more.yaml, interval: 3600, proxy: $out}}`,
			`proxy-providers: {more: {type: inline, payload: [{name: Z, type: socks5, server: 192.0.2.6, port: 1}]}}`,
			`rule-providers: {mine: {type: inline, behavior: domain, payload: ["+.a.test"]}}`, `rule-providers: {$set: null}`, `rule-providers!: {}`,
			`rule-providers: {$set: {type: inline, behavior: classical, payload: ["DST-PORT,9"]}, mine: {type: http, behavior: domain, url: "https://a.test/y", path: ./mine.yaml}}`,
			`+rules: ["DOMAIN,a.test,%out", "RULE-SET,%set,%out", "SUB-RULE,(NETWORK,tcp),sub"]`, `rules+: "DST-PORT,1,%out"`, `rules!: ["RULE-SET,%set,%out", "MATCH,%out"]`,
			`sub-rules: {sub: ["RULE-SET,%set,%out", "MATCH,%out"]}`, `+sub-rules: {sub: []}`,
			`listeners: [{name: in1, type: mixed, port: 10001, listen: 127.0.0.1, proxy: $out}]`, `listeners+: {name: in2, type: socks, port: 10002, rule: sub}`,
			`tunnels: ["tcp,127.0.0.1:10003,a.test:53,%out"]`, `tunnels+: {network: [tcp], address: "127.0.0.1:10004", target: "a.test:1", proxy: $out}`,
			`tun: {route-address-set: $set, +dns-hijack: "tcp://any:53"}`, `tun: {route-exclude-address-set+: [$set, $set]}`, `tun: null`,
			`sniffer: {enable: true, sniff: {HTTP: {ports+: 80}, tls: null}, force-domain+: "rule-set:%set"}`, `+sniffer: {skip-domain: ["+.a.test", "rule-set:%set,%set"]}`,
			`hosts: {a.test: 1.1.1.1, "*.b.test": [1.1.1.1, 1.0.0.1]}`, `+hosts: {a.test: b.test}`, `authentication+: "a:b"`, `unified-delay: true`, `external-controller: null`,
			`ntp: {enable: true, server: time.apple.com, dialer-proxy: $out}`, `geox-url: {mmdb: "https://a.test/z"}`, `mixed-port: 0`, `profile: {store-selected: false}`,
		},
		"dns": {
			`nameserver+: ["https://1.1.1.1/dns-query#%out", "tls://8.8.8.8#%out&h3=true"]`, `nameserver: 1.1.1.1`, `nameserver: null`, `+nameserver: "223.6.6.6"`,
			`nameserver-policy: {"rule-set:%set": 1.1.1.1, "+.a.test": ["1.1.1.1#%out"], "geosite:cn": null}`, `+nameserver-policy: {"+.b.test,c.test": [1.1.1.1]}`, `nameserver-policy!: {}`,
			`fake-ip-filter+: "rule-set:%set"`, `fake-ip-filter: ["*", "+.a.test", "geosite:cn"]`, `fallback: ["tls://1.1.1.1"]`, `fallback-filter: {geoip: false, ipcidr+: 240.0.0.0/4, domain: ["+.a.test"]}`,
			`enhanced-mode: redir-host`, `enable: false`, `proxy-server-nameserver: ["119.29.29.29"]`, `proxy-server-nameserver: null`, `respect-rules: true`, `default-nameserver: [1.1.1.1]`, `use-hosts: false`,
		},
		"group": {
			`proxies: [$out, $out]`, `+proxies: $out`, `proxies+: [$out, $out]`, `proxies: null`, `use: [more]`, `lazy: false`, `type: url-test`, `type: fallback`, `default-selected: $out`,
			`interval: 60`, `timeout: 5000`, `hidden: true`, `empty-fallback: $out`, `include-all: true`, `filter: "A|B"`, `strategy: round-robin`,
		},
	},
	SingBox: {
		"": {
			`log: {timestamp: true}`, `+log: {level: debug, disabled: null}`, `log: null`, `log!: {level: error}`, `ntp: {enabled: true, server: time.apple.com, detour: $out}`,
			`experimental: {cache_file: {enabled: true}, clash_api: {external_ui: ui, external_ui_download_detour: $out}}`, `experimental!: {clash_api: {external_controller: "127.0.0.1:9091"}}`, `experimental: null`,
			`outbounds: {$node: {tcp_fast_open: true}, $node: null}`, `outbounds: {$group: {default: $out, outbounds: [$out, $out]}}`, `outbounds: {$group: {+outbounds: $out}, $node: {detour: $out}}`,
			`outbounds: {$group: {type: urltest}, $node: {connect_timeout: 3s}}`, `outbounds+: {$group: {type: selector, outbounds+: [$out, $out]}}`, `outbounds: {$group: null}`,
			`outbounds: [{type: direct, tag: $new}, {type: selector, tag: $new, outbounds: [$out, $out], default: $out}]`, `+outbounds: {type: socks, tag: $new, server: 192.0.2.7, server_port: 1080, detour: $out}`,
			`outbounds+: [{tag: $node, multiplex: {enabled: true}}, {type: urltest, tag: $new, outbounds: [$out, $out], interval: 1m}]`, `outbounds!: [{type: direct, tag: $new}, {type: selector, tag: $group, outbounds: [$own]}]`,
			`outbounds+: {type: http, server: a.test, server_port: 1}`, `outbounds: [{type: ssh, tag: $new, server: a.test, user: root}, {tag: GLOBAL, default: $out}]`,
			`endpoints: [{type: wireguard, tag: $new, address: [10.0.0.2/32], private_key: "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=", peers: [{address: 192.0.2.5, port: 1, public_key: "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=", allowed_ips: [0.0.0.0/0]}]}]`,
			`inbounds: {tun-in: {mtu: 1400}, mixed-in: null}`, `inbounds: {tun-in: null}`, `inbounds: [{type: mixed, tag: in2, listen: 127.0.0.1, listen_port: 2080}, {tag: tun-in, route_exclude_address_set: [$set, $set]}]`,
			`+inbounds: {type: direct, listen: 127.0.0.1, listen_port: 2081}`, `inbounds!: []`, `inbounds+: [{tag: mixed-in, set_system_proxy: true}]`, `inbounds: {tun-in: {route_address_set+: $set}}`,
			`http_clients: [{tag: web, detour: $out}]`, `services: []`, `certificate: {store: mozilla}`, `$schema: "https://a.test"`,
		},
		"dns": {
			`final: $dns`, `strategy: prefer_ipv4`, `servers+: [{type: udp, tag: mydns, server: 1.1.1.1, detour: $out}, {tag: $dns, detour: $out}]`, `servers: {$dns: {detour: $out}, $dns: null}`,
			`servers!: [{type: local, tag: mydns}]`, `servers: {type: https, tag: mydns, server: 1.1.1.1}`, `+servers: {type: https, tag: mydns, server: 1.1.1.1}`, `servers: null`,
			`+rules: [{domain: [a.test], server: $dns}, {rule_set: $set, action: reject}]`, `rules+: {rule_set: [$set, $set], server: $dns}`, `rules!: []`, `rules: null`,
			`+rules: [{type: logical, mode: or, rules: [{rule_set: $set}, {port: 1}], server: $dns}]`, `cache_capacity: 4096`, `client_subnet: 1.2.3.0/24`, `reverse_mapping: null`,
		},
		"route": {
			`final: $out`, `final: null`, `+rules: [{rule_set: $set, outbound: $out}, {rule_set: [$set, $set], port: 1, outbound: $out}]`, `rules+: {domain: [a.test], outbound: $out}`,
			`rules!: [{type: logical, mode: and, rules: [{rule_set: $set}, {port: 1}], outbound: $out}]`, `rules: [{clash_mode: Global, outbound: $out}]`, `rules: null`,
			`rule_set+: {type: inline, tag: mine, rules: [{port: 2}]}`, `rule_set: [{type: remote, tag: mine, url: "https://a.test/x.srs", download_detour: $out}]`, `rule_set: {$set: null}`, `rule_set!: []`, `rule_set: null`,
			`rule_set+: [{type: remote, tag: [mine, $set], url: "https://a.test/{tag}.srs"}]`, `rule_set: [{type: inline, tag: $set, rules: [{port: 3}]}]`,
			`auto_detect_interface: false`, `default_domain_resolver: $dns`, `default_domain_resolver: {server: $dns, strategy: ipv4_only}`, `default_domain_resolver: null`, `find_process: true`, `default_mark: 255`,
		},
		"group": {
			`default: $out`, `outbounds: [$out, $out]`, `+outbounds: $out`, `outbounds+: [$out]`, `type: urltest`, `type: selector`, `interrupt_exist_connections: true`, `idle_timeout: 1h`, `idle_timeout: 1m`,
			`interval: 1h`, `default: null`, `url: "https://a.test"`, `tolerance: 100`, `outbounds: null`,
		},
	},
	Dae: {
		"": {
			`node: {extra: "socks5://192.0.2.9:1080"}`, `+node: "socks5://192.0.2.8:1080"`, `node+: [{extra: "socks5://192.0.2.9:1080"}, "http://192.0.2.8:80#B"]`, `node!: ["socks5://192.0.2.9:1080#x"]`, `node: null`,
			`subscription: ["https://a.test/s", {mine: "https://b.test/s"}]`, `subscription: {mine: "https://b.test/s"}`, `subscription+: "https://a.test/s"`,
			`group: {own: {policy: fixed(0)}}`, `+group: {own: {filter: "name(extra, 'A')", policy: min}}`, `group: {G: {policy: random}, $group: null}`, `group!: {own: {policy: min}}`, `group: {own: {filter: "subtag(mine)", policy: min_avg10}, G: {check_tolerance: 9ms}}`,
		},
		"global": {
			`lan_interface: br-lan`, `lan_interface: [br-lan, eth1]`, `wan_interface: null`, `log_level: debug`, `check_interval: null`, `tproxy_port: 12345`, `allow_insecure: true`, `tcp_check_url: "http://cp.cloudflare.com,1.1.1.1"`,
			`dial_mode: ip`, `bootstrap_resolver: "223.5.5.5:53"`, `so_mark_from_dae: 0`, `disable_waiting_network: true`,
		},
		"dns": {
			`upstream: {mine: "udp://1.1.1.1:53"}`, `upstream!: {mine: "tcp+udp://dns.google:53"}`, `ipversion_prefer: 4`, `routing: {request: {+rules: "qname(suffix: a.test) -> mine"}}`, `routing: {request: {fallback: mine}}`,
			`routing: {response: {+rules: ["upstream(mine) -> accept", "ip(10.0.0.0/8) && !qname(suffix: a.test) -> reject"], fallback: accept}}`, `routing!: {request: {fallback: asis}}`, `routing: {request: {rules+: ["qtype(aaaa) -> reject"]}}`,
		},
		"routing": {
			`+rules: ["dport(1) -> %out", "domain(full: a.test) -> must_%out # note"]`, `rules+: "pname(x) -> %out(must)"`, `rules!: ["l4proto(udp) && dport(443) -> %out"]`, `fallback: $out`, `fallback: own`, `+rules: "dport(2) -> own"`,
			`rules: ["dip(10.0.0.0/8) -> direct", "!domain(regex: 'a->b') -> %out(mark: 0x10)"]`, `+rules: ["pname(dnsmasq) -> must_rules", "mac('02:42:ac:11:00:02') -> block"]`,
		},
		"group": {
			`policy: random`, `policy: fixed(0)`, `policy: min`, `name: proxy`, `name: video_1`, `tcp_check_url: "http://cp.cloudflare.com,1.1.1.1"`, `filter: "name(A)"`, `check_tolerance: 50ms`, `policy: null`,
		},
	},
}

// Names that some have trouble with.
var (
	someNodes  = []string{"A", "香港 01", "B(1)", "it's #1", "🇯🇵 JP"}
	someGroups = []string{"G", "🎬 视频", "Auto 2", "direct2"}
	ownNames   = []string{"Own", "Far", "Pick"}
	someSets   = []string{"names", "nets", "mixed"}
)

// author writes profiles, and knows what the section at hand has added.
type author struct {
	random
	added int
}

// draw picks something for each word a part of a section leaves open.
func (r *author) draw(text string) string {
	return regexp.MustCompile(`([$%])(out|node|group|new|set|dns)\b`).ReplaceAllStringFunc(text, func(word string) string {
		var name string
		switch kind := word[1:]; {
		case kind == "new":
			name = fmt.Sprint(ownNames[r.added%len(ownNames)], strings.Repeat("+", r.added/len(ownNames)))
			r.added++
		case r.IntN(60) == 0:
			name = "Nowhere"
		case kind == "node":
			name = r.one(someNodes...)
		case kind == "group":
			name = r.one(someGroups[:2]...)
		case kind == "set" && r.IntN(12) > 0:
			name = r.one(someSets...)
		case kind == "set":
			name = "mine"
		case kind == "dns":
			name = r.one("223.5.5.5", "223.5.5.5", "dns.example.com", "system", "mydns")
		case r.added > 0 && r.IntN(4) == 0:
			name = ownNames[r.IntN(min(r.added, len(ownNames)))]
		default:
			name = r.one(r.one(someNodes...), r.one(someNodes...), r.one(someGroups[:3]...), "DIRECT", "REJECT")
		}
		if word[0] == '%' {
			return strings.ReplaceAll(name, `"`, `\"`)
		}
		return strconv.Quote(name)
	})
}

var partKey = regexp.MustCompile(`^("[^"]*"|[^:]*):`)

// some puts a few settings together, each under a key of its own.
func (r *author) some(parts []string, most int) []string {
	if len(parts) == 0 {
		return nil
	}
	var out []string
	used := map[string]bool{}
	for range r.IntN(most + 1) {
		text := r.draw(r.one(parts...))
		if key := partKey.FindString(text); !used[key] && !repeats(text) {
			used[key] = true
			out = append(out, text)
		}
	}
	return out
}

// repeats tells a mapping with a key twice, which is no YAML.
func repeats(text string) bool {
	seen := map[string]bool{}
	for _, key := range regexp.MustCompile(`: \{("[^"]*"|\w+): \{[^{}]*\}, ("[^"]*"|\w+): `).FindAllStringSubmatch(text, -1) {
		if strings.Trim(key[1], `"`) == strings.Trim(key[2], `"`) {
			return true
		}
	}
	for _, key := range regexp.MustCompile(`[{,] *("[^"]*"): `).FindAllStringSubmatch(text, -1) {
		if seen[key[1]] {
			return true
		}
		seen[key[1]] = true
	}
	return false
}

// profileWith is some profile with a section for the target.
func (r *author) profileWith(target *Target) string {
	parts := sectionParts[target]
	var b strings.Builder
	fmt.Fprintf(&b, "mixed-port: %d\n", 7890*r.IntN(2))
	b.WriteString(r.one("", "tun: {enable: true}\n", "tun: {enable: true, route-exclude-address-set: [nets]}\n", "tun: {enable: false}\n"))
	b.WriteString(r.one("", "external-controller: 127.0.0.1:9090\n"))
	b.WriteString(r.one("", "sniffer: {enable: true, sniff: {TLS: {ports: [443]}, QUIC: {}}}\n"))
	b.WriteString(r.one("", "dns: {enable: true, nameserver: [223.5.5.5]}\n", "dns: {enable: true, nameserver: [223.5.5.5], enhanced-mode: fake-ip}\n",
		"dns: {enable: true, nameserver: [\"https://dns.example.com/dns-query#G\"], default-nameserver: [223.5.5.5], nameserver-policy: {\"rule-set:names\": system}}\n"))
	b.WriteString("proxy-providers: {lib: {type: http, url: \"mio://sources/lib\"}}\nproxies:\n")
	for i, name := range someNodes {
		fmt.Fprintf(&b, "  - {name: %q, type: ss, server: %s, port: 8388, cipher: aes-128-gcm, password: pw%s}\n", name, r.one("192.0.2.1", "b.example.com"),
			map[bool]string{true: fmt.Sprintf(", dialer-proxy: %q", someNodes[max(0, i-1)])}[i > 0 && r.IntN(6) == 0])
	}
	b.WriteString("proxy-groups:\n")
	for i, name := range someGroups {
		members := []string{strconv.Quote(r.one(someNodes...))}
		for range r.IntN(3) {
			members = append(members, strconv.Quote(r.one(append(append([]string{"DIRECT", "REJECT"}, someNodes...), someGroups[:i]...)...)))
		}
		fmt.Fprintf(&b, "  - {name: %q, type: %s, proxies: [%s]%s", name, r.one("select", "select", "url-test", "fallback", "load-balance"), strings.Join(members, ", "),
			r.one("", "", ", use: [lib]", ", interval: 3600", fmt.Sprintf(", default-selected: %s", members[len(members)-1])))
		if own := r.some(parts["group"], 2); len(own) > 0 && r.IntN(2) == 0 {
			fmt.Fprintf(&b, ", %s: {%s}", target.ID, strings.Join(own, ", "))
		}
		b.WriteString("}\n")
	}
	b.WriteString(`rule-providers:
  names: {type: inline, payload: ["+.a.test", "*.www.google.com"]}
  nets: {type: inline, payload: ["1.0.1.0/25"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "DST-PORT,81"]}
rules:
`)
	for range r.IntN(5) {
		fmt.Fprintf(&b, "  - %q\n", r.one("RULE-SET,names", "RULE-SET,nets", "RULE-SET,mixed", "DOMAIN,x.test", "GEOSITE,cn", "GEOIP,cn", "DST-PORT,22")+","+r.one(append(append([]string{"DIRECT", "REJECT"}, someGroups...), someNodes[:3]...)...))
	}
	fmt.Fprintf(&b, "  - %q\n%s:\n", "MATCH,"+r.one("G", "🎬 视频", "Auto 2", "香港 01", "DIRECT"), target.ID)
	list := r.some(parts[""], 4)
	for _, place := range []string{"global", "dns", "route", "routing"} {
		if own := r.some(parts[place], 3); len(own) > 0 {
			list = append(list, place+": {"+strings.Join(own, ", ")+"}")
		}
	}
	for _, part := range list {
		b.WriteString("  " + part + "\n")
	}
	return b.String()
}

// onlyAtWork is what a client has nothing against when it reads a config, but
// what keeps it from working later, and names that nothing has, which Mio is
// strict about wherever they are.
var onlyAtWork = regexp.MustCompile(`没有规则集|使用的出口「.+」不存在|：(ntp|(dns\.servers|http_clients)\[.+\])\.detour|download_detour|指向了直连的出口|「dns_.+dns\.routing\.request\.rules`)

func randomSections(t *testing.T, target *Target) {
	r := newReader(t, target)
	splitAt(t, 2)
	library := map[string][]node.Node{"lib": {
		{"name": "Own", "type": "ss", "server": "192.0.2.3", "port": 1, "cipher": "aes-128-gcm", "password": "pw"},
		{"name": "A", "type": "trojan", "server": "c.example.com", "port": 443, "password": "pw"},
	}}
	for i := range 60 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			text := (&author{random: random{rand.New(rand.NewPCG(uint64(len(target.ID)), uint64(i)))}}).profileWith(target)
			if target == Mihomo {
				text = withDatFiles(text)
			}
			config, err := profile.Parse([]byte(text))
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			placed := config.Place(library)
			var refused error
			for _, d := range append(placed.Check(), target.Check(config)...) {
				if d.Level == "error" && d.Fix != profile.FixAdopt && refused == nil {
					refused = errors.New(d.Message)
				}
			}
			payload := map[string][]string{"names": {"+.a.test", "*.www.google.com"}, "nets": {"1.0.1.0/25"}, "mixed": {"DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "DST-PORT,81"}}
			plan, err := placed.Plan(profile.Sources{
				RuleSet: func(p profile.RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines(payload[p.Name]), nil },
				GeoSite: func() (*geo.Site, error) { return geo.LoadSite(geoSite) },
				GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(geoIP) },
				GeoBase: r.geoBase,
			})
			if err != nil {
				t.Skipf("no plan: %v", err)
			}
			root, _, err := target.generate(target, plan)
			if root == nil {
				t.Skipf("not generated: %v", err)
			}
			refused = cmp.Or(refused, err)
			out, err := target.encode(root)
			if err != nil {
				t.Skipf("not written: %v", err)
			}
			switch err := r.kernel.Check(t, r.dir, out); {
			case err != nil && refused == nil:
				t.Errorf("%v\n%s\n%s", err, text, out)
			case err == nil && refused != nil && !onlyAtWork.MatchString(refused.Error()):
				t.Errorf("%s takes it, Mio does not: %v\n%s\n%s", target.Name, refused, text, out)
			case refused != nil:
				t.Skipf("refused: %v", refused)
			}
		})
	}
}
