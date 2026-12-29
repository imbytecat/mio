package profile

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// These tests make up what someone could write who knows Mihomo, and makes
// mistakes.

// Parts of a profile that go into some, by the mapping they are in. "$out"
// stands for the name of any outbound, "$set" for that of a rule set, and "%…"
// for the same without quotes.
var (
	topParts = []string{
		`listeners: [{name: in1, type: mixed, port: 10001, listen: 127.0.0.1, proxy: $out}, {name: in2, type: socks, port: 10002, rule: inner}]`,
		`listeners: [{name: in3, type: tun, stack: gvisor, route-address-set: [$set, $set]}]`, `listeners: [{name: in4, type: mixed, port: "10005,10006"}]`,
		`tunnels: ["tcp,127.0.0.1:10003,a.test:53,%out"]`, `tunnels: [{network: [tcp], address: "127.0.0.1:10004", target: "a.test:1", proxy: $out}]`,
		`tun: {enable: true, route-address-set: [$set], dns-hijack: ["tcp://any:53"]}`, `tun: {enable: true, route-exclude-address-set: [$set, $set]}`,
		`sniffer: {enable: true, sniff: {HTTP: {ports: [80]}, tls: null}, force-domain: ["rule-set:%set"]}`,
		`sniffer: {enable: true, sniff: {QUIC: {ports: [443, 8443]}}, skip-domain: ["+.a.test", "rule-set:%set,%set"]}`,
		`hosts: {a.test: 1.1.1.1, "*.b.test": [1.1.1.1, 1.0.0.1]}`, `hosts: {a.test: b.test}`, `authentication: ["a:b"]`, `external-controller: 127.0.0.1:9090`,
		`ntp: {enable: true, server: time.apple.com, dialer-proxy: $out}`, `profile: {store-selected: false}`, `mode: global`, `mixed-port: 7890`,
	}
	dnsParts = []string{
		`nameserver: ["https://1.1.1.1/dns-query#%out", "tls://8.8.8.8#%out&h3=true"]`, `nameserver: [1.1.1.1]`, `nameserver: ["https://dns.example.com/dns-query#%out"]`,
		`nameserver-policy: {"rule-set:%set": 1.1.1.1, "+.a.test": ["1.1.1.1#%out"], "geosite:cn": system}`, `nameserver-policy: {"+.b.test,c.test": [1.1.1.1]}`,
		`nameserver-policy: {}`, `fake-ip-filter: ["rule-set:%set", "+.a.test"]`, `fake-ip-filter: ["*", "+.a.test", "geosite:cn"]`, `enhanced-mode: fake-ip`,
		`enhanced-mode: redir-host`, `fallback: ["tls://1.1.1.1#%out"]`, `fallback-filter: {geoip: false, ipcidr: [240.0.0.0/4], domain: ["+.a.test"]}`,
		`proxy-server-nameserver: ["119.29.29.29"]`, `proxy-server-nameserver: ["119.29.29.29#%out"]`, `direct-nameserver: [system]`,
		`respect-rules: true`, `default-nameserver: [1.1.1.1]`, `use-hosts: false`,
	}
	members = []string{
		`proxies: [$out, $out]`, `proxies: [$out]`, `use: [more]`, `use: [more, extra]`, `include-all: true`, `include-all-proxies: true`, `include-all-providers: true`,
	}
	groupParts = []string{
		`filter: "A|B"`, "filter: '(?i)hk`jp'", `exclude-filter: "1$"`, `exclude-type: "Socks5|Trojan"`, `empty-fallback: $out`,
		`lazy: false`, `default-selected: $out`, `interval: 60`, `timeout: 5000`, `hidden: true`, `strategy: round-robin`, `url: "https://a.test"`,
	}
)

// Names that some have trouble with.
var (
	someNodes  = []string{"A", "香港 01", "B(1)", "it's #1", "🇯🇵 JP"}
	someGroups = []string{"G", "🎬 视频", "Auto 2", "direct2"}
	someSets   = []string{"names", "nets", "mixed"}
)

// author writes profiles.
type author struct {
	random
	// slips is how many of the names there are to one that nothing has.
	slips int
}

// draw picks something for each word a part of a profile leaves open.
func (r author) draw(text string) string {
	return regexp.MustCompile(`([$%])(out|set)\b`).ReplaceAllStringFunc(text, func(word string) string {
		name := r.one(r.one(someNodes...), r.one(someNodes...), r.one(someGroups[:3]...), "DIRECT", "REJECT")
		if word[1:] == "set" {
			name = r.one(someSets...)
		}
		if r.IntN(r.slips) == 0 {
			name = "Nowhere"
		}
		if word[0] == '%' {
			return strings.ReplaceAll(name, `"`, `\"`)
		}
		return strconv.Quote(name)
	})
}

// some puts a few settings together, from least to most, each under a key of
// its own.
func (r author) some(parts []string, least, most int) []string {
	var out []string
	used := map[string]bool{}
	for range least + r.IntN(most-least+1) {
		text := r.draw(r.one(parts...))
		if key, _, _ := strings.Cut(text, ":"); !used[key] {
			used[key] = true
			out = append(out, text)
		}
	}
	return out
}

// draws makes up nodes, and groups that have them as members.
func (r author) draws() string {
	var b strings.Builder
	b.WriteString("proxies:\n")
	for i, name := range someNodes {
		fmt.Fprintf(&b, "  - {name: %q, %s}\n", name, r.one(
			"type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: pw, udp: true",
			"type: ss, server: b.example.com, port: 8388, cipher: aes-128-gcm, password: pw",
			"type: socks5, server: 192.0.2.2, port: 1080",
			fmt.Sprintf("type: trojan, server: c.example.com, port: 443, password: pw, dialer-proxy: %q", someNodes[max(0, i-1)])))
	}
	b.WriteString(`proxy-providers:
  more:
    type: inline
    override: {additional-prefix: "HK ", ip-version: ipv4-prefer, routing-mark: 1, interface-name: lo, up: 10, udp-over-tcp: false}
    payload: [{name: M1, type: socks5, server: 192.0.2.6, port: 1}, {name: M2, type: http, server: d.example.com, port: 1}]
  extra:
    type: inline
    exclude-filter: "9"
    payload: [{name: JP 1, type: socks5, server: 192.0.2.6, port: 1}, {name: JP 9, type: http, server: d.example.com, port: 1}, {name: A3, type: http, server: d.example.com, port: 1}]
proxy-groups:
`)
	for _, name := range someGroups {
		list := []string{fmt.Sprintf("name: %q", name), "type: " + r.one("select", "select", "url-test", "fallback", "load-balance")}
		list = append(append(list, r.some(members, min(1, r.IntN(r.slips)), 2)...), r.some(groupParts, 0, 4)...)
		fmt.Fprintf(&b, "  - {%s}\n", strings.Join(list, ", "))
	}
	return b.String()
}

// writes makes up a profile that is a config of Mihomo as it is.
func (r author) writes() string {
	var b strings.Builder
	b.WriteString(datFiles + r.draws() + `rule-providers:
  names: {type: inline, behavior: domain, payload: ["+.a.test", "*.www.google.com"]}
  nets: {type: inline, behavior: ipcidr, payload: ["1.0.1.0/25"]}
  mixed: {type: inline, behavior: classical, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "DST-PORT,81"]}
sub-rules:
  inner:
    - DOMAIN,x.test,PASS
`)
	rules := []string{"RULE-SET,%set,%out", "RULE-SET,%set,%out,no-resolve", "DOMAIN,x.test,%out", "GEOSITE,cn,%out", "GEOIP,cn,%out", "DST-PORT,22,%out", "AND,((NETWORK,udp),(RULE-SET,%set)),%out"}
	for range r.IntN(3) {
		fmt.Fprintf(&b, "    - %s\n", strconv.Quote(strings.ReplaceAll(r.draw(r.one(rules...)), `\"`, `"`)))
	}
	b.WriteString("rules:\n")
	for range r.IntN(5) {
		fmt.Fprintf(&b, "  - %s\n", strconv.Quote(strings.ReplaceAll(r.draw(r.one(append(rules, "SUB-RULE,(NETWORK,udp),inner")...)), `\"`, `"`)))
	}
	fmt.Fprintf(&b, "  - %q\n", "MATCH,"+r.one("G", "🎬 视频", "Auto 2", "香港 01", "DIRECT"))
	for _, part := range r.some(topParts, 0, 5) {
		b.WriteString(part + "\n")
	}
	if own := append([]string{"enable: true"}, r.some(dnsParts, 0, 5)...); r.IntN(4) > 0 {
		b.WriteString("dns: {" + strings.Join(own, ", ") + "}\n")
	}
	return b.String()
}

// onlyAtWork are the names Mihomo only looks for when it is at work, so it has
// nothing against one that nothing has.
var onlyAtWork = regexp.MustCompile(`^(ntp\.dialer-proxy|监听器“.*”的 (proxy|route-address-set .*)|tun\.route-(exclude-)?address-set .*|DNS 服务器“.*”的策略)(：.*|“.*”)不存在`)

// enough fails a test that has nothing to compare any more.
func enough(t *testing.T, what string, n *atomic.Int64, least int64) {
	t.Cleanup(func() {
		if n.Load() < least {
			t.Errorf("only %d %s", n.Load(), what)
		}
	})
}

// Mihomo takes what Mio makes of a profile it has nothing against, and refuses
// the ones Mio refuses.
func TestRandomProfilesInMihomo(t *testing.T) {
	r := newReader(t)
	r.few = 2
	var good, bad atomic.Int64
	enough(t, "profiles are taken", &good, 30)
	enough(t, "profiles are refused", &bad, 20)
	for i := range 100 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			text := author{random{rand.New(rand.NewPCG(50, uint64(i)))}, 60}.writes()
			asItIs := []byte(fmt.Sprintf("geox-url: {geoip: %[1]s/geoip, geosite: %[1]s/geosite}\n%[2]s", r.geoBase, text))
			all, src := settled(t, text)
			src.GeoBase = r.geoBase
			var mistakes []string
			for _, d := range all.Check(src) {
				if d.Level == "error" {
					mistakes = append(mistakes, d.Message)
				}
			}
			dir := t.TempDir()
			if err := mihomotest.Check(t, dir, asItIs); err == nil && mistakes != nil && !slices.ContainsFunc(mistakes, onlyAtWork.MatchString) {
				t.Errorf("Mihomo takes it, Mio does not: %v\n%s", mistakes, text)
			}
			if mistakes != nil {
				bad.Add(1)
				return
			}
			good.Add(1)
			writing.Lock()
			was := fewRules
			fewRules = r.few
			out, err := all.Write(src)
			fewRules = was
			writing.Unlock()
			if err == nil {
				err = mihomotest.Check(t, dir, out)
			}
			if err != nil {
				t.Errorf("%v\n%s\n%s", err, text, out)
			}
		})
	}
}

// Groups have the members they have without Mio. Those that list some are not
// for this: Mihomo filters and orders them along with the nodes they draw. It
// has COMPATIBLE as the member of a group without any, which Mio leaves out.
func TestRandomGroupsInMihomo(t *testing.T) {
	mihomotest.Program(t)
	var compared atomic.Int64
	enough(t, "groups are compared", &compared, 60)
	for i := range 60 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			text := author{random{rand.New(rand.NewPCG(51, uint64(i)))}, 1000}.draws() + "rules: ['MATCH,DIRECT']\n"
			all, src := settled(t, text)
			for _, d := range all.Check(src) {
				if d.Level == "error" {
					return
				}
			}
			// It has to read the other group before the one it is a fallback for.
			if mihomotest.Check(t, t.TempDir(), []byte(text)) != nil {
				return
			}
			out, err := all.Write(src)
			if err != nil {
				t.Fatal(err)
			}
			got, want := mihomotest.Groups(t, out), mihomotest.Groups(t, []byte(text))
			for _, g := range all.Groups {
				members := want[g.Name]
				if g.Proxies != nil {
					continue
				}
				compared.Add(1)
				if slices.Sort(members); slices.Equal(members, []string{"COMPATIBLE"}) {
					members = nil
				}
				if slices.Sort(got[g.Name]); !slices.Equal(got[g.Name], members) {
					t.Errorf("%s has %q, want %q\n%s\n%s", g.Name, got[g.Name], members, text, out)
				}
			}
		})
	}
}
