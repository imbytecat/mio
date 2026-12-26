package target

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

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/profile"
)

// Which server is asked for a name, and which names have an address of their
// own or a made-up one, is the same in the clients: whatever the names of the
// settings look like, and in whatever order they are written.
func TestRandomNamesInSingBox(t *testing.T) {
	mihomo, singbox := newReader(t, Mihomo), newReader(t, SingBox)
	var servers []string
	for i := range 5 {
		servers = append(servers, nameServer(t, near, func(string) string { return fmt.Sprintf("10.7.0.%d", i) }))
	}
	names := []string{"test", "a.test", "b.a.test", "c.b.a.test", "x.test", "y.x.test", "b.x.test", "corp.test", "pc.corp.test", "a.pc.corp.test",
		"google.com", "www.google.com", "a.www.google.com", "www.baidu.com", "www.example.org", "org"}
	plain := []string{"a.test", "+.a.test", ".a.test", "*.a.test", "b.a.test", "*.b.a.test", "b.*.test", "*.*.test", "+.test", ".test", "*.test",
		"+.google.com", "www.google.com", "*.google.com", "www.*.com", "+.com", "+.corp.test", "pc.corp.test", "*.pc.corp.test", "+.org"}
	lists := []string{"geosite:cn", "geosite:gfw", "geosite:cn,gfw", "geosite:geolocation-!cn", "rule-set:names", "rule-set:mixed", "rule-set:names,mixed"}
	for i := range 20 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			r := random{rand.New(rand.NewPCG(37, uint64(i)))}
			key := func(several bool) string {
				switch r.IntN(6) {
				case 0:
					return r.one(lists...)
				case 1:
					if several {
						return r.one(plain...) + "," + r.one(plain...)
					}
				}
				return r.one(plain...)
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
					hosts += fmt.Sprintf("  %q: 127.0.0.%d\n", k, 1+r.IntN(200))
				}
			}
			listen := fmt.Sprintf("127.0.0.1:%d", kerneltest.FreePort(t))
			text := fmt.Sprintf(`
tun: {enable: false}
dns:
  enable: true
  listen: %s
  enhanced-mode: %s
  nameserver: [%s]
  nameserver-policy:
%s  fake-ip-filter-mode: %s
  fake-ip-filter:
%shosts:
%srule-providers:
  names: {type: inline, payload: ["+.a.test", "*.www.google.com", ".corp.test", "y.x.test"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,baidu.com", "DOMAIN-KEYWORD,rp.t", "IP-CIDR,8.8.8.0/24"]}
`, listen, r.one("redir-host", "redir-host", "fake-ip"), servers[0], policy, r.one("blacklist", "whitelist"), filter, hosts)
			plan := planned(t, completed(withDatFiles(text)), mihomo.geoBase)
			answers := func(r reader) map[string]string {
				out, _, err := r.target.Render(plan)
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]string{}
				t.Run(r.target.Name, func(t *testing.T) {
					r.kernel.Start(t, t.TempDir(), out, func() bool { return lookUp(t, listen, "ready.example.net", 200*time.Millisecond) != "timeout" })
					for _, name := range names {
						got[name] = lookUp(t, listen, name, 3*time.Second)
					}
				})
				return got
			}
			want, got := answers(mihomo), answers(singbox)
			for _, name := range names {
				if got[name] != want[name] {
					t.Errorf("%s: %s, but in Mihomo %s", name, got[name], want[name])
				}
			}
			// Nodes are found by the same servers, and dae, which has nothing
			// to try it with, asks them as well.
			from, d := plan.Settings.DNS.Servers(profile.DNSServer.OnlyMihomo), newDae(Dae, plan, nil)
			for _, name := range names {
				ip, err := netip.ParseAddr(want[name])
				if err != nil || ip.IsLoopback() {
					continue
				}
				found, _ := plan.NodeServers(from, name)
				inDae := from.Main
				for _, p := range from.Policy {
					if c, _, err := d.anyOf(p.Names, nil); err != nil {
						t.Fatal(err)
					} else if c.holds(name, netip.IPv4Unspecified()) {
						inDae = p.Servers
						break
					}
				}
				for who, asked := range map[string][]profile.DNSServer{"a node": found, "dae": inDae} {
					if len(asked) != 1 || servers[ip.As4()[3]] != fmt.Sprintf("%s:%d", asked[0].Host, asked[0].Port) {
						t.Errorf("%s: %+v for %s, but in Mihomo %s", name, asked, who, want[name])
					}
				}
			}
			if t.Failed() {
				t.Log(text)
			}
		})
	}
}

// Connections to a DNS server take the way the rules have for it. Where that
// depends on an address nobody knows here, all ways are told, and the first
// one is that of an address no rule names.
func TestRandomWaysToServersInMihomo(t *testing.T) {
	mihomo := newReader(t, Mihomo)
	places := []string{"1.0.1.7", "1.0.1.170", "91.108.4.7", "8.8.8.7", "93.184.216.7"}
	local := nameServer(t, near, func(name string) string {
		if label, _, _ := strings.Cut(name, "."); label[0] == 'n' {
			return places[label[1]-'0']
		}
		return "192.0.2.1"
	})
	for i := range 20 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			r := random{rand.New(rand.NewPCG(42, uint64(i)))}
			var rules, policy strings.Builder
			for range 1 + r.IntN(6) {
				fmt.Fprintf(&rules, "  - %q\n", r.condition(2, aboutNames, aboutAddresses, aboutPorts)+","+r.one("G", "Two", "REJECT", "PASS"))
			}
			fmt.Fprintf(&rules, "  - MATCH,%s\n", r.one("One", "Two"))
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
			listen := fmt.Sprintf("127.0.0.1:%d", kerneltest.FreePort(t))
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
%srule-providers:
  names: {type: inline, payload: ["+.a.test", "*.www.google.com", ".corp.test", "n1.x.test"]}
  nets: {type: inline, payload: ["1.0.1.0/25", "91.108.4.0/22"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,baidu.com", "IP-CIDR,8.8.8.0/24", "GEOSITE,gfw"]}
  ports: {type: inline, payload: ["DST-PORT,81", "NETWORK,UDP", "DOMAIN,n2.x.test"]}
`, listen, local, policy.String())
			var exitTo sync.Map
			mihomo.start(t, newExits(t, func(exit, to string) { exitTo.Store(to, exit) }), settings, rules.String())
			var asked sync.WaitGroup
			for i := range servers {
				asked.Go(func() { lookUp(t, listen, fmt.Sprintf("x.s%d.probe", i), time.Second) })
			}
			asked.Wait()
			plan := planned(t, ofExits(settings, rules.String()), mihomo.geoBase)
			for i, p := range plan.Settings.DNS.Servers(nil).Policy {
				out, turns := plan.Route(p.Servers[0])
				ways := []string{exitOf[out]}
				for _, turn := range turns {
					ways = append(ways, exitOf[turn.Outbound])
				}
				got, ok := exitTo.Load(servers[i])
				if !ok {
					got = "nowhere"
				}
				known := p.Servers[0].IsAddress() || strings.HasPrefix(servers[i], "n1.x.") || strings.Contains(servers[i], "baidu")
				if known && len(ways) > 1 || !slices.Contains(ways, got.(string)) || strings.HasPrefix(servers[i], "n4.") && got != ways[0] {
					t.Errorf("%s: %q, but in Mihomo %s", servers[i], ways, got)
				}
			}
			if t.Failed() {
				t.Logf("rules:\n%s", rules.String())
			}
		})
	}
}
