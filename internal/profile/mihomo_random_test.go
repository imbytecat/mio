package profile

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/mihomotest"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// These tests make up rules and DNS settings nobody would write, and compare
// what Mio says about them with what Mihomo does.

// Conditions by what they look at.
var (
	aboutNames = []string{"DOMAIN,n0.a.test", "DOMAIN-SUFFIX,test", "DOMAIN-SUFFIX,a.test", "DOMAIN-SUFFIX,google.com", "DOMAIN-KEYWORD,du.c",
		"DOMAIN-WILDCARD,n?.www.*", "DOMAIN-REGEX,^N[0-3]", "GEOSITE,cn", "GEOSITE,!cn", "GEOSITE,geolocation-!cn", "RULE-SET,names"}
	aboutAddresses = []string{"GEOIP,cn", "GEOIP,!cn", "GEOIP,telegram", "GEOIP,private", "IP-CIDR,1.0.1.0/25", "IP-CIDR,8.8.0.0/16",
		"IP-CIDR,0.0.0.0/0", "RULE-SET,nets", "RULE-SET,mixed"}
	aboutPorts = []string{"DST-PORT,81", "DST-PORT,80/443", "DST-PORT,81-90", "NETWORK,TCP", "NETWORK,UDP", "SRC-IP-CIDR,127.0.0.0/8", "RULE-SET,ports"}
	aboutSets  = []string{"RULE-SET,mixed", "RULE-SET,names", "RULE-SET,nets"}
)

const randomSets = `
rule-providers:
  names: {type: inline, payload: ["+.a.test", "*.www.google.com", ".corp.test", "n1.x.test"]}
  nets: {type: inline, payload: ["1.0.1.0/25", "91.108.4.0/22"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "GEOSITE,gfw"]}
  ports: {type: inline, payload: ["DST-PORT,81", "NETWORK,UDP", "DOMAIN,n2.x.test"]}
`

type random struct{ *rand.Rand }

func (r random) one(list ...string) string { return list[r.IntN(len(list))] }

func (r random) condition(depth int, about ...[]string) string {
	if depth == 0 || r.IntN(2) == 0 {
		return r.one(about[r.IntN(len(about))]...)
	}
	mode, parts := r.one("AND", "OR", "NOT"), 1
	if mode != "NOT" {
		parts = 2 + r.IntN(2)
	}
	list := make([]string, parts)
	for i := range list {
		list[i] = "(" + r.condition(depth-1, about...) + ")"
	}
	return mode + ",(" + strings.Join(list, ",") + ")"
}

// rules makes up `rules`, and lists of them with those that call them.
func (r random) rules(about ...[]string) string {
	var b strings.Builder
	some := func(indent string, most int, lists ...string) {
		for range 1 + r.IntN(most) {
			line := r.condition(2, about...) + "," + r.one("G", "Two", "REJECT", "PASS", "PASS-RULE")
			if len(lists) > 0 && r.IntN(3) == 0 {
				line = "SUB-RULE,(" + r.condition(1, about...) + ")," + r.one(lists...)
			}
			fmt.Fprintf(&b, "%s- %q\n", indent, line)
		}
	}
	b.WriteString("sub-rules:\n  one:\n")
	some("    ", 4, "two")
	b.WriteString("  two:\n")
	some("    ", 3)
	if r.IntN(3) == 0 {
		b.WriteString("    - MATCH," + r.one("G", "Two", "PASS", "PASS-RULE") + "\n")
	}
	b.WriteString("rules:\n")
	some("  ", 6, "one", "two")
	fmt.Fprintf(&b, "  - MATCH,%s\n", r.one("One", "Two"))
	return b.String()
}

// agree has Mihomo work with made-up rules, and check compare where it sends
// some hosts with what else is made of the profile. Every name has an address
// of its own, or none.
func agree(t *testing.T, about [][]string, check func(t *testing.T, settings, rules string, addresses, want map[string]string)) {
	mihomo, exits := newReader(t), newExits(t)
	hosts := map[string]string{"1.0.1.250": "1.0.1.250", "8.8.8.250:81": "8.8.8.250", "10.0.0.250": "10.0.0.250", "93.184.216.250": "93.184.216.250"}
	for i, name := range []string{"a.test", "b.a.test", "x.test:81", "www.google.com", "www.baidu.com", "www.example.org", "x.corp.test"} {
		for k, place := range []string{"1.0.1.%d", "1.0.1.1%02d", "91.108.4.%d", "8.8.8.%d", "10.0.0.%d", "93.184.216.%d"} {
			hosts[fmt.Sprintf("n%d.%s", k, name)] = fmt.Sprintf(place, 1+i)
		}
		hosts["none."+name] = ""
	}
	server := nameServer(t, near, func(name string) string { return hosts[name] + hosts[name+":81"] })
	for i := range 30 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r := random{rand.New(rand.NewPCG(20, uint64(i)))}
			settings := "\ndns: {enable: true, enhanced-mode: fake-ip, fake-ip-filter: [+.corp.test], nameserver: [" + server + "]}" + randomSets
			rules, want := r.rules(about...), map[string]string{}
			t.Run("Mihomo", func(t *testing.T) {
				ask := mihomo.start(t, exits, settings, rules)
				for host := range hosts {
					want[host] = ask(host)
				}
			})
			check(t, settings, rules, hosts, want)
			if t.Failed() {
				t.Log(rules)
			}
		})
	}
}

// ofExits is a profile with made-up rules, whose nodes are called A and B.
func ofExits(settings, rules string) string {
	return completed(settings + strings.NewReplacer("One", "A", "Two", "B").Replace(rules))
}

// exitOf is the exit an outbound of such a profile leads to.
var exitOf = map[string]string{"A": "One", "G": "One", "B": "Two", "REJECT": "nowhere", "PASS-RULE": "nowhere"}

// Where the panel says a connection goes is where Mihomo sends it. When that
// depends on what only the device knows, the rule it is for is among those
// that may be.
func TestRandomRulesInMihomo(t *testing.T) {
	agree(t, [][]string{aboutNames, aboutAddresses, aboutPorts}, func(t *testing.T, settings, rules string, addresses, want map[string]string) {
		all := mustParse(t, ofExits(settings, rules)).Place(nil)
		for host, address := range addresses {
			name, port, _ := strings.Cut(host, ":")
			q := rule.Query{Host: name, Port: 80, Network: "tcp"}
			if port != "" {
				q.Port = 81
			}
			ask := func(q rule.Query) {
				res := all.Resolve(q, sources(geoBase))
				var ways []string
				for _, m := range res.Unknown {
					ways = append(ways, exitOf[m.Outbound])
				}
				if res.Match != nil {
					ways = append(ways, exitOf[res.Match.Outbound])
				}
				if !slices.Contains(ways, want[host]) {
					t.Errorf("%+v goes to one of %q, but in Mihomo to %s", q, ways, want[host])
				}
				if q.IP.IsValid() && len(res.Unknown) > 0 && !strings.Contains(rules, "SRC-IP-CIDR") {
					t.Errorf("%+v: unknown %+v", q, res.Unknown)
				}
			}
			if address != name {
				ask(q)
			}
			if ip, err := netip.ParseAddr(address); err == nil {
				if q.IP = ip; address == name {
					q.Host = ""
				}
				ask(q)
			}
		}
	})
}

// Rule sets match the same in one piece and in several.
func TestRandomRulesOnSplitSetsInMihomo(t *testing.T) {
	mihomo, exits := newReader(t), newExits(t)
	mihomo.few = 1
	agree(t, [][]string{aboutSets, aboutNames, aboutPorts}, func(t *testing.T, settings, rules string, _, want map[string]string) {
		ask := mihomo.start(t, exits, settings, rules)
		for host, want := range want {
			if got := ask(host); got != want {
				t.Errorf("%s goes to %s, but with sets in one piece to %s", host, got, want)
			}
		}
	})
}

// Which server is asked for a name is what Mihomo does, whatever the names of
// the settings look like, and in whatever order they are written. Mihomo does
// the same with the file of Mio as with the settings themselves, but for names
// written twice: there it goes by the order, or in hosts by chance.
func TestRandomNamesInMihomo(t *testing.T) {
	mihomo := newReader(t)
	var servers []string
	for i := range 5 {
		servers = append(servers, nameServer(t, near, func(string) string { return fmt.Sprintf("10.7.0.%d", i) }))
	}
	names := []string{"test", "a.test", "b.a.test", "c.b.a.test", "x.test", "y.x.test", "b.x.test", "corp.test", "pc.corp.test", "a.pc.corp.test",
		"google.com", "www.google.com", "a.www.google.com", "www.baidu.com", "www.example.org", "org"}
	plain := []string{"a.test", "+.a.test", ".a.test", "*.a.test", "b.a.test", "*.b.a.test", "b.*.test", "*.*.test", "+.test", ".test", "*.test",
		"+.google.com", "www.google.com", "*.google.com", "www.*.com", "+.com", "+.corp.test", "pc.corp.test", "*.pc.corp.test", "+.org"}
	lists := []string{"geosite:cn", "geosite:gfw", "geosite:cn,gfw", "geosite:geolocation-!cn", "rule-set:names", "rule-set:mixed", "rule-set:names,mixed"}
	for i := range 40 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r := random{rand.New(rand.NewPCG(37, uint64(i)))}
			var written []string
			key := func(several bool) string {
				key := r.one(plain...)
				switch n := r.IntN(6); {
				case n == 0:
					return r.one(lists...)
				case n == 1 && several:
					key += "," + r.one(plain...)
				}
				written = append(written, strings.Split(key, ",")...)
				return key
			}
			// some are lines for different keys.
			some := func(most int, several bool, line func(key string) string) string {
				seen := map[string]bool{}
				var out strings.Builder
				for range r.IntN(most + 1) {
					if k := key(several); !seen[k] {
						seen[k] = true
						out.WriteString(line(k))
					}
				}
				return out.String()
			}
			policy := some(8, true, func(key string) string { return fmt.Sprintf("    %q: %s\n", key, r.one(servers...)) })
			filter := some(4, false, func(key string) string { return fmt.Sprintf("    - %q\n", key) })
			hosts := ""
			for range r.IntN(5) {
				if k := r.one(plain...); !strings.Contains(hosts, strconv.Quote(k)) {
					written = append(written, k)
					hosts += fmt.Sprintf("  %q: 127.0.0.%d\n", k, 1+r.IntN(200))
				}
			}
			listen := fmt.Sprintf("127.0.0.1:%d", mihomotest.FreePort(t))
			text := completed(fmt.Sprintf(datFiles+`dns:
  enable: true
  listen: %s
  enhanced-mode: %s
  nameserver: [%s]
  nameserver-policy:
%s  fake-ip-filter-mode: %s
  fake-ip-filter:
%shosts:
%srule-providers:
  names: {type: inline, behavior: domain, payload: ["+.a.test", "*.www.google.com", ".corp.test", "y.x.test"]}
  mixed: {type: inline, behavior: classical, payload: ["DOMAIN-SUFFIX,baidu.com", "DOMAIN-KEYWORD,rp.t", "IP-CIDR,8.8.8.0/24"]}
`, listen, r.one("redir-host", "redir-host", "fake-ip"), servers[0], policy, r.one("blacklist", "whitelist"), filter, hosts))
			answers := func(what, file string) map[string]string {
				got := map[string]string{}
				t.Run(what, func(t *testing.T) {
					mihomotest.Start(t, t.TempDir(), []byte(file), func() bool { return lookUp(t, listen, "ready.example.net", 200*time.Millisecond) != "timeout" })
					for _, name := range names {
						got[name] = lookUp(t, listen, name, 3*time.Second)
					}
				})
				return got
			}
			got := answers("the file", write(t, text, mihomo.geoBase))
			itself := answers("the settings", fmt.Sprintf("geox-url: {geoip: %[1]s/geoip, geosite: %[1]s/geosite}\n%[2]s", mihomo.geoBase, text))
			// twice reports whether a name is in "+.a.test" and in another entry
			// that is closer.
			twice := func(name string) bool {
				for at := name; at != ""; _, at, _ = strings.Cut(at, ".") {
					if slices.Contains(written, "+."+at) && (at == name && slices.Contains(written, at) || slices.Contains(written, "."+at)) {
						return true
					}
				}
				return false
			}
			d := deviceOf(t, mustParse(t, text), nil, sources(geoBase))
			f := d.finders(tree.Lookup(d.root, "dns"))
			for _, name := range names {
				if itself[name] != got[name] && !twice(name) {
					t.Errorf("%s: %s, but without Mio %s", name, got[name], itself[name])
				}
				ip, err := netip.ParseAddr(got[name])
				if err != nil || ip.IsLoopback() {
					continue
				}
				// Nodes are found by the same servers.
				if asked, _ := d.asked(f, name); len(asked) != 1 || servers[ip.As4()[3]] != fmt.Sprintf("%s:%d", asked[0].Host, asked[0].Port) {
					t.Errorf("%s: %+v, but in Mihomo %s", name, asked, got[name])
				}
			}
			if t.Failed() {
				t.Log(text)
			}
		})
	}
}

// Connections to a DNS server take the way the rules have for it. While its
// address is not known, it is taken for one that no rule names.
func TestRandomWaysToServersInMihomo(t *testing.T) {
	mihomo := newReader(t)
	places := []string{"1.0.1.7", "1.0.1.170", "91.108.4.7", "8.8.8.7", "93.184.216.7"}
	local := nameServer(t, near, func(name string) string {
		if label, _, _ := strings.Cut(name, "."); label[0] == 'n' {
			return places[label[1]-'0']
		}
		return "192.0.2.1"
	})
	for i := range 30 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r := random{rand.New(rand.NewPCG(42, uint64(i)))}
			var policy strings.Builder
			servers := []string{"10.0.0.7"}
			for i, ip := range places {
				servers = append(servers, ip)
				for _, zone := range []string{"a.test", "x.test", "www.google.com", "www.baidu.com"} {
					servers = append(servers, fmt.Sprintf("n%d.%s", i, zone))
				}
			}
			for i, server := range servers {
				servers[i] = server + ":" + r.one("53", "80", "81", "443")
				fmt.Fprintf(&policy, "    +.s%d.probe: %q\n", i, "tcp://"+servers[i])
			}
			listen := fmt.Sprintf("127.0.0.1:%d", mihomotest.FreePort(t))
			settings := fmt.Sprintf(`
hosts: {n1.x.test: 10.0.0.8, "+.www.baidu.com": 8.8.8.8}
dns:
  enable: true
  listen: %s
  respect-rules: true
  default-nameserver: [%[2]s]
  proxy-server-nameserver: [%[2]s]
  nameserver: [%[2]s]
  nameserver-policy:
%s`, listen, local, policy.String()) + strings.TrimPrefix(randomSets, "\n")
			rules := r.rules(aboutNames, aboutAddresses, aboutPorts)
			var exitTo sync.Map
			mihomo.start(t, newExits(t, func(exit, to string) { exitTo.Store(to, exit) }), settings, rules)
			var asked sync.WaitGroup
			for i := range servers {
				asked.Go(func() { lookUp(t, listen, fmt.Sprintf("x.s%d.probe", i), time.Second) })
			}
			asked.Wait()
			d := deviceOf(t, mustParse(t, ofExits(settings, rules)), nil, sources(geoBase))
			for i, p := range d.policy(tree.Lookup(tree.Lookup(d.root, "dns"), "nameserver-policy"), true) {
				got, ok := exitTo.Load(servers[i])
				if !ok {
					got = "nowhere"
				}
				address := isAddress(p.servers[0].Host) || strings.HasPrefix(servers[i], "n1.x.") || strings.Contains(servers[i], "baidu")
				if way := exitOf[d.route(p.servers[0])]; way != got && (address || strings.HasPrefix(servers[i], "n4.")) {
					t.Errorf("%s: %s, but in Mihomo %s", servers[i], way, got)
				}
			}
			if t.Failed() {
				t.Log(rules)
			}
		})
	}
}
