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
	aboutPorts = []string{"DST-PORT,81", "DST-PORT,80/443", "DST-PORT,81-90", "NETWORK,TCP", "NETWORK,UDP", "SRC-IP-CIDR,127.0.0.0/8"}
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
// address of its own, or none.
func agree(t *testing.T, condition func(random) string, check func(t *testing.T, settings, rules string, addresses, want map[string]string)) {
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
	for i := range 20 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			r := random{rand.New(rand.NewPCG(20, uint64(i)))}
			var list strings.Builder
			for range 1 + r.IntN(6) {
				fmt.Fprintf(&list, "  - %q\n", condition(r)+","+r.one("G", "Two", "REJECT"))
			}
			fmt.Fprintf(&list, "  - MATCH,%s\n", r.one("One", "Two"))
			settings := fmt.Sprintf(`
dns:
  enable: true
  listen: 127.0.0.1:%d
  enhanced-mode: fake-ip
  fake-ip-filter: ["+.corp.test"]
  nameserver: [%s]
  nameserver-policy: {%q: %s}
rule-providers:
  names: {type: inline, behavior: domain, payload: ["+.a.test", "*.www.google.com", ".corp.test", "n1.x.test"]}
  nets: {type: inline, behavior: ipcidr, payload: ["1.0.1.0/25", "91.108.4.0/22"]}
  mixed: {type: inline, behavior: classical, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "GEOSITE,gfw"]}
`, kerneltest.FreePort(t), r.one(one, one+", "+other), r.one("+.a.test", "geosite:cn", "+.none.test"), other)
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

// With fake addresses, sing-box has to tell from the answers of DNS servers
// which names the rules on addresses are about.
func TestRandomRulesInSingBox(t *testing.T) {
	singbox, exits := newReader(t, SingBox), newExits(t)
	agree(t, func(r random) string {
		// It does not resolve names for rules that look at ports as well.
		return r.condition(2, aboutNames, [][]string{aboutAddresses, aboutAddresses, aboutPorts}[r.IntN(3)])
	}, func(t *testing.T, settings, rules string, addresses, want map[string]string) {
		ask := singbox.start(t, exits, settings, rules)
		_, listen, _ := strings.Cut(settings, "listen: ")
		listen, _, _ = strings.Cut(listen, "\n")
		for _, host := range slices.Sorted(maps.Keys(want)) {
			to := host
			if name, port, _ := strings.Cut(host, ":"); addresses[host] != "" && addresses[host] != name {
				// A device connects to what it is told.
				if ip := lookUp(t, listen, name, 3*time.Second); ip != "fake" {
					to = strings.TrimSuffix(ip+":"+port, ":")
				}
			}
			if got := ask(to); got != want[host] {
				t.Errorf("%s (%s) goes to %s, but in Mihomo to %s", host, to, got, want[host])
			}
		}
	})
}

// dae has nothing to try rules with, so this goes through the lines the way
// dae does.
func TestRandomRulesForDaeInMihomo(t *testing.T) {
	agree(t, func(r random) string { return r.condition(2, aboutNames, aboutAddresses, aboutPorts) },
		func(t *testing.T, settings, rules string, addresses, want map[string]string) {
			plan := planned(t, completed(settings+"rules:\n"+strings.ReplaceAll(strings.ReplaceAll(rules, "One", "A"), "Two", "B")), geoBase)
			d := newDae(plan, nil)
			for host, address := range addresses {
				if address == "" {
					continue
				}
				got := ""
				for _, r := range plan.Rules {
					c, err := d.condition(r.Rule, false)
					if r.Type != rule.Match && errors.As(err, new(errUnable)) {
						t.Skip(err)
					}
					if r.Type == rule.Match || c.holds(host, netip.MustParseAddr(address)) {
						got = map[string]string{"A": "One", "G": "One", "B": "Two", "REJECT": "nowhere"}[r.Outbound]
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
