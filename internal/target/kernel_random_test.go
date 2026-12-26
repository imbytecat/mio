package target

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

// These tests make up rules nobody would write, and have the clients agree
// with Mihomo on where they send names and addresses.

// Conditions by what they look at.
var (
	aboutNames = []string{"DOMAIN,n0.a.test", "DOMAIN-SUFFIX,test", "DOMAIN-SUFFIX,a.test", "DOMAIN-SUFFIX,google.com", "DOMAIN-KEYWORD,du.c",
		"DOMAIN-WILDCARD,n?.www.*", "DOMAIN-REGEX,^N[0-3]", "GEOSITE,cn", "GEOSITE,!cn", "GEOSITE,geolocation-!cn", "RULE-SET,names"}
	aboutAddresses = []string{"GEOIP,cn", "GEOIP,!cn", "GEOIP,telegram", "GEOIP,private", "IP-CIDR,1.0.1.0/25", "IP-CIDR,8.8.0.0/16",
		"IP-CIDR,0.0.0.0/0", "RULE-SET,nets", "RULE-SET,mixed"}
	aboutPorts = []string{"DST-PORT,81", "DST-PORT,80/443", "DST-PORT,81-90", "NETWORK,TCP", "NETWORK,UDP", "SRC-IP-CIDR,127.0.0.0/8", "RULE-SET,ports"}
)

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

// agree has Mihomo work with made-up rules, and check compare where it sends
// some hosts with what else is made of the profile. Every name has an
// address of its own, or none. With a fallback, some have another one when
// the first server is not to be trusted.
func agree(t *testing.T, fallback bool, condition func(random) string, check func(t *testing.T, settings, rules string, addresses, want map[string]string)) {
	mihomo, exits := newReader(t, Mihomo), newExits(t)
	hosts := map[string]string{"1.0.1.250": "1.0.1.250", "8.8.8.250:81": "8.8.8.250", "10.0.0.250": "10.0.0.250", "93.184.216.250": "93.184.216.250"}
	for i, name := range []string{"a.test", "b.a.test", "x.test:81", "www.google.com", "www.baidu.com", "www.example.org", "x.corp.test"} {
		for k, place := range []string{"1.0.1.%d", "1.0.1.1%02d", "91.108.4.%d", "8.8.8.%d", "10.0.0.%d", "93.184.216.%d"} {
			hosts[fmt.Sprintf("n%d.%s", k, name)] = fmt.Sprintf(place, 1+i)
		}
		hosts["none."+name] = ""
	}
	address := func(name string) string { return hosts[name] + hosts[name+":81"] }
	one, other := nameServer(t, near/2, address), nameServer(t, near, address)
	truth := nameServer(t, near, func(name string) string {
		places := []string{"1.0.1.201", "91.108.4.201", "8.8.8.201", "10.0.0.201", "93.184.216.201", ""}
		return places[(len(name)+int(name[1]))%len(places)]
	})
	for i := range 20 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			r := random{rand.New(rand.NewPCG(20, uint64(i)))}
			var list strings.Builder
			for range 1 + r.IntN(6) {
				fmt.Fprintf(&list, "  - %q\n", condition(r)+","+r.one("G", "Two", "REJECT", "PASS"))
			}
			fmt.Fprintf(&list, "  - MATCH,%s\n", r.one("One", "Two"))
			settings := fmt.Sprintf(`
dns:
  enable: true
  listen: 127.0.0.1:%d
  enhanced-mode: fake-ip
  fake-ip-filter: ["+.corp.test"]
  nameserver: [%s]
  nameserver-policy: {%q: %s}%s
rule-providers:
  names: {type: inline, payload: ["+.a.test", "*.www.google.com", ".corp.test", "n1.x.test"]}
  nets: {type: inline, payload: ["1.0.1.0/25", "91.108.4.0/22"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "GEOSITE,gfw"]}
  ports: {type: inline, payload: ["DST-PORT,81", "NETWORK,UDP", "DOMAIN,n2.x.test"]}
`, kerneltest.FreePort(t), r.one(one, one+", "+other), r.one("+.a.test", "geosite:cn", "+.none.test", "rule-set:ports"), other,
				map[bool]string{true: fmt.Sprintf("\n  fallback: [%s]\n  fallback-filter: {geoip: %s, ipcidr: [%s], domain: [%q]}", truth,
					r.one("true", "true", "false"), r.one("1.0.1.0/25", "8.8.8.0/24"), r.one("+.google.com", "+.x.test"))}[fallback])
			want := map[string]string{}
			t.Run("Mihomo", func(t *testing.T) {
				ask := mihomo.start(t, exits, settings, list.String())
				for host := range hosts {
					want[host] = ask(host)
				}
			})
			check(t, settings, list.String(), hosts, want)
			if t.Failed() {
				t.Logf("rules:\n%s%s", list.String(), settings)
			}
		})
	}
}

// ofExits is a profile with made-up rules, whose nodes are called A and B.
func ofExits(settings, rules string) string {
	return completed(settings + "rules:\n" + strings.NewReplacer("One", "A", "Two", "B").Replace(rules))
}

// exitOf is the exit an outbound of such a profile leads to.
var exitOf = map[string]string{"A": "One", "G": "One", "B": "Two", "REJECT": "nowhere"}

// Where the panel says a connection goes is where Mihomo sends it. When that
// depends on what only the device knows, the rule it is for is among those
// that may be.
func TestRandomRulesInMihomo(t *testing.T) {
	agree(t, false, func(r random) string { return r.condition(2, aboutNames, aboutAddresses, aboutPorts) },
		func(t *testing.T, settings, rules string, addresses, want map[string]string) {
			c, err := profile.Parse([]byte(ofExits(settings, rules)))
			if err != nil {
				t.Fatal(err)
			}
			placed := c.Place(nil)
			for host, address := range addresses {
				name, port, _ := strings.Cut(host, ":")
				q := rule.Query{Host: name, Port: 80, Network: "tcp"}
				if port != "" {
					q.Port = 81
				}
				ask := func(q rule.Query) {
					res := placed.Resolve(q, sources(geoBase))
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

// With fake addresses, sing-box has to tell from the answers of DNS servers
// which names the rules on addresses are about.
func TestRandomRulesInSingBox(t *testing.T)             { randomInSingBox(t, false) }
func TestRandomRulesWithFallbackInSingBox(t *testing.T) { randomInSingBox(t, true) }

func randomInSingBox(t *testing.T, fallback bool) {
	singbox, exits := newReader(t, SingBox), newExits(t)
	agree(t, fallback, func(r random) string {
		// It does not resolve names for rules that look at ports as well.
		return r.condition(2, aboutNames, [][]string{aboutAddresses, aboutAddresses, aboutPorts}[r.IntN(3)])
	}, func(t *testing.T, settings, rules string, addresses, want map[string]string) {
		ask := singbox.start(t, exits, settings, rules)
		_, listen, _ := strings.Cut(settings, "listen: ")
		listen, _, _ = strings.Cut(listen, "\n")
		for _, host := range slices.Sorted(maps.Keys(want)) {
			to := host
			if name, port, _ := strings.Cut(host, ":"); addresses[host] != name {
				// A device connects to what it is told.
				if ip, err := netip.ParseAddr(lookUp(t, listen, name, 3*time.Second)); err == nil {
					to = strings.TrimSuffix(ip.String()+":"+port, ":")
				}
			}
			if got := ask(to); got != want[host] {
				t.Errorf("%s (%s) goes to %s, but in Mihomo to %s", host, to, got, want[host])
			}
		}
	})
}

// Rule sets match the same in one piece and in several.
func TestRandomRulesOnSplitSetsInMihomo(t *testing.T) {
	mihomo, exits := newReader(t, Mihomo), newExits(t)
	agree(t, true, func(r random) string {
		return r.condition(2, []string{"RULE-SET,mixed", "RULE-SET,names", "RULE-SET,nets"}, aboutNames, aboutPorts)
	}, func(t *testing.T, settings, rules string, _, want map[string]string) {
		splitAt(t, 1)
		ask := mihomo.start(t, exits, settings, rules)
		for host, want := range want {
			if got := ask(host); got != want {
				t.Errorf("%s goes to %s, but with sets in one piece to %s", host, got, want)
			}
		}
	})
}

// dae has nothing to try rules with, so this goes through the lines the way
// dae does.
func TestRandomRulesForDaeInMihomo(t *testing.T) {
	agree(t, false, func(r random) string { return r.condition(2, aboutNames, aboutAddresses, aboutPorts) },
		func(t *testing.T, settings, rules string, addresses, want map[string]string) {
			plan := planned(t, ofExits(settings, rules), geoBase)
			d := newDae(Dae, plan, nil)
			for host, address := range addresses {
				if address == "" {
					continue
				}
				got := ""
				for _, r := range plan.Rules {
					if r.Outbound == pass {
						continue
					}
					c, err := d.condition(r.Rule, false)
					if r.Type != rule.Match && errors.As(err, new(errUnable)) {
						t.Skip(err)
					}
					if r.Type == rule.Match || c.holds(host, netip.MustParseAddr(address)) {
						got = exitOf[r.Outbound]
						break
					}
				}
				if got != want[host] {
					t.Errorf("%s (%s) goes to %s, but in Mihomo to %s", host, address, got, want[host])
				}
			}
		})
}

// holds reports whether dae finds a condition to be true of a connection.
func (c condition) holds(host string, address netip.Addr) bool {
	name, port, _ := strings.Cut(host, ":")
	if port == "" {
		port = "80"
	}
	if name == address.String() {
		name = ""
	}
	within := func(prefix string, ip netip.Addr) bool { return netip.MustParsePrefix(prefix).Contains(ip) }
	return slices.ContainsFunc(c, func(terms []term) bool {
		return !slices.ContainsFunc(terms, func(t term) bool {
			return t.not == slices.ContainsFunc(t.params, func(p param) bool {
				switch t.fn + " " + p.key {
				case "domain full":
					return name == p.value
				case "domain suffix":
					return name == p.value || strings.HasSuffix(name, "."+strings.TrimPrefix(p.value, "."))
				case "domain keyword":
					return strings.Contains(name, p.value)
				case "domain regex":
					return name != "" && regexp.MustCompile(p.value).MatchString(name)
				case "dip ":
					return within(p.value, address)
				case "sip ":
					return within(p.value, netip.MustParseAddr("127.0.0.1"))
				case "dport ":
					from, to, _ := strings.Cut(p.value, "-")
					return port == from || to != "" && from <= port && port <= to
				case "l4proto ":
					return p.value == "tcp"
				}
				panic(t.fn + " " + p.key)
			})
		})
	})
}
