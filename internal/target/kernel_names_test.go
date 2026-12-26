package target

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/imbytecat/mio/internal/kerneltest"
)

// What names come to when a kernel works with a file: the rules for DNS are
// the part of a sing-box file that is least like the profile.

func TestNamesInMihomo(t *testing.T)  { resolveNames(t, Mihomo) }
func TestNamesInSingBox(t *testing.T) { resolveNames(t, SingBox) }

func resolveNames(t *testing.T, target *Target) {
	r := newReader(t, target)
	// The first label of a name says where the first server has it.
	places := map[string]string{"home": "1.0.1.5", "abroad": "8.8.8.8", "else": "93.184.216.34", "lan": "10.0.0.9", "bogus": "240.0.0.1", "home6": "2001:250::5", "abroad6": "2001:4860:4860::8888", "unknown": "unknown"}
	first := nameServer(t, near, func(name string) string {
		label, _, _ := strings.Cut(name, ".")
		return places[label]
	})
	second := nameServer(t, near, func(string) string { return "203.0.113.9" })
	third := nameServer(t, near, func(string) string { return "10.9.9.9" })
	silent := nameServer(t, near, nil)
	failing := nameServer(t, near/4, func(string) string { return "refused" })

	for _, c := range []struct {
		name string
		// only is set for what is up to a client.
		only *Target
		text string
		want map[string]string
	}{
		{"servers", nil, `
dns:
  enable: true
  listen: LISTEN
  nameserver: [SILENT, FAILING, FIRST]
  nameserver-policy: {"+.office.test": "THIRD#A", "geosite:gfw": [SILENT, FAILING, SECOND], "+.blocked.test": rcode://name_error}
hosts: {one.test: 127.0.0.5, "+.wide.test": 127.0.0.6, "*.star.test": 127.0.0.7}
proxies: [{name: A, type: direct}, {name: B, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: p}]
`, map[string]string{
			"home.example.com": "1.0.1.5", "pc.office.test": "10.9.9.9", "www.google.com": "203.0.113.9", "x.blocked.test": "NameError",
			"one.test": "127.0.0.5", "a.one.test": "nothing", "unknown.test": "NameError", "a.b.wide.test": "127.0.0.6", "a.star.test": "127.0.0.7",
		}},
		{"a fallback", nil, `
dns:
  enable: true
  listen: LISTEN
  nameserver: [FIRST]
  fallback: [SECOND]
  fallback-filter: {geoip: true, geoip-code: CN, ipcidr: [240.0.0.0/4], domain: ["+.foreign.test"]}
`, map[string]string{
			"home.example.com": "1.0.1.5", "abroad.example.com": "203.0.113.9", "lan.example.com": "10.0.0.9", "bogus.example.com": "203.0.113.9",
			"home.foreign.test": "203.0.113.9",
		}},
		{"fake addresses but for some", nil, `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter: ["+.real.test", "*.star.test", exact.test, "geosite:gfw"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{
			"home.example.com": "fake", "home.real.test": "1.0.1.5", "real.test": "nothing", "home.star.test": "1.0.1.5", "home.a.star.test": "fake",
			"exact.test": "nothing", "home.exact.test": "fake", "www.google.com": "nothing",
		}},
		{"fake addresses for some only", nil, `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter-mode: whitelist, fake-ip-filter: ["+.fake.test", "geosite:gfw"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{"home.example.com": "1.0.1.5", "home.fake.test": "fake", "fake.test": "fake", "www.google.com": "fake", "home.test": "1.0.1.5"}},
		{"fake addresses by rules", nil, `
rule-providers:
  some: {type: inline, payload: ["DOMAIN-SUFFIX,set.test", "DOMAIN-KEYWORD,keyword"]}
dns:
  enable: true
  listen: LISTEN
  enhanced-mode: fake-ip
  fake-ip-filter-mode: rule
  fake-ip-filter: ["DOMAIN,home.fake.test,real-ip", "DOMAIN-SUFFIX,fake.test,fake-ip", "GEOSITE,gfw,fake-ip", "RULE-SET,some,fake-ip", "DOMAIN-SUFFIX,later.test,real-ip", "DOMAIN-REGEX,^home\\d\\.,fake-ip", "MATCH,real-ip"]
  nameserver: [FIRST]
rules: ["MATCH,G"]
`, map[string]string{
			"home.example.com": "1.0.1.5", "home.fake.test": "1.0.1.5", "else.fake.test": "fake", "www.google.com": "fake", "home.set.test": "fake",
			"home.a-keyword.test": "fake", "home.later.test": "1.0.1.5", "home6.example.com": "fake", "home6.later.test": "nothing",
		}},
		{"fake addresses by rules, for the rest as well", nil, `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter-mode: rule, fake-ip-filter: ["DOMAIN-SUFFIX,real.test,real-ip"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{"home.example.com": "fake", "home.real.test": "1.0.1.5"}},
		// Only connections the rules on addresses are about need a real one.
		{"fake addresses", SingBox, `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter: ["+.real.test"], nameserver: [SILENT, FAILING, FIRST]}
rules:
  - DOMAIN-SUFFIX,early.test,G
  - IP-CIDR,8.8.8.0/24,G
  - AND,((DOMAIN-SUFFIX,both.test),(NOT,((GEOIP,cn)))),G
  - DOMAIN-SUFFIX,late.test,G
  - GEOIP,cn,DIRECT
  - MATCH,G
`, map[string]string{
			"home.real.test": "1.0.1.5", "else.real.test": "93.184.216.34",
			"abroad.early.test": "fake", "home.early.test": "fake",
			"abroad.example.com": "8.8.8.8", "abroad.late.test": "8.8.8.8",
			"home.both.test": "1.0.1.5", "else.both.test": "93.184.216.34",
			"home.late.test": "fake", "home.example.com": "1.0.1.5", "else.example.com": "fake",
			// Nodes may know what a server here does not.
			"none.example.com": "fake", "none.late.test": "fake", "none.both.test": "fake", "unknown.test": "fake",
		}},
		// An address of one kind must not be real when the other is fake.
		{"fake addresses of both kinds", SingBox, `
ipv6: true
dns: {enable: true, listen: LISTEN, ipv6: true, enhanced-mode: fake-ip, fake-ip-range6: "fdfe:dcba:9876::1/64", nameserver: [SILENT, FAILING, FIRST]}
rules: ["DOMAIN-SUFFIX,early.test,G", "GEOIP,cn,DIRECT", "DOMAIN-SUFFIX,late.test,G", "IP-CIDR,8.8.8.0/24,DIRECT", "MATCH,G"]
`, map[string]string{
			"home.early.test": "fake", "home.early.test AAAA": "fake", "home.example.com": "1.0.1.5", "home.example.com AAAA": "nothing",
			"home.late.test": "1.0.1.5", "home.late.test AAAA": "nothing", "home6.example.com AAAA": "2001:250::5", "abroad6.example.com AAAA": "fake", "else.example.com": "fake",
			"none.example.com": "fake", "none.example.com AAAA": "nothing",
		}},
		{"fake addresses and what is not somewhere", SingBox, `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, nameserver: [FIRST]}
rules: ["DOMAIN-SUFFIX,early.test,G", "NOT,((GEOIP,cn)),G", "DOMAIN-SUFFIX,late.test,G", "MATCH,DIRECT"]
`, map[string]string{"home.early.test": "fake", "home.late.test": "1.0.1.5", "home.example.com": "1.0.1.5", "else.example.com": "93.184.216.34"}},
		// What the first server says of places abroad is not true.
		{"fake addresses and a fallback", SingBox, `
dns:
  enable: true
  listen: LISTEN
  enhanced-mode: fake-ip
  nameserver: [FIRST, SILENT]
  fallback: [SILENT, FAILING, SECOND]
  fallback-filter: {geoip: true, geoip-code: CN, ipcidr: [240.0.0.0/4], domain: ["+.foreign.test"]}
rules:
  - DOMAIN-SUFFIX,passed.test,PASS
  - DOMAIN-SUFFIX,early.test,G
  - IP-CIDR,8.8.8.0/24,DIRECT
  - IP-CIDR,10.0.0.0/8,DIRECT
  - DOMAIN-SUFFIX,late.test,G
  - IP-CIDR,203.0.113.0/24,DIRECT
  - MATCH,G
`, map[string]string{
			"abroad.example.com": "203.0.113.9", "bogus.example.com": "203.0.113.9", "none.example.com": "203.0.113.9", "unknown.test": "203.0.113.9",
			"home.foreign.test": "203.0.113.9", "abroad.passed.test": "203.0.113.9", "lan.example.com": "10.0.0.9", "home.example.com": "fake",
			"abroad.early.test": "fake", "abroad.late.test": "fake", "lan.late.test": "10.0.0.9",
		}},
		{"fake addresses and a fallback that fails", SingBox, `
ipv6: true
dns: {enable: true, listen: LISTEN, ipv6: true, enhanced-mode: fake-ip, fake-ip-range6: "fdfe:dcba:9876::1/64", nameserver: [FIRST],
  fallback: [FAILING], fallback-filter: {domain: ["+.foreign.test"]}}
rules: ["GEOIP,cn,DIRECT", "IP-CIDR,8.8.8.0/24,DIRECT", "MATCH,G"]
`, map[string]string{
			"home.example.com": "1.0.1.5", "home6.example.com AAAA": "2001:250::5", "abroad.example.com": "fake", "abroad.example.com AAAA": "ServerFailure",
			"home.foreign.test": "fake",
		}},
		// Of a rule set, only the names count: the queries of a device come
		// over UDP and from a program as well.
		{"rule sets that are not only about names", nil, `
rule-providers:
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,office.test", "NETWORK,UDP", "SRC-IP-CIDR,127.0.0.0/8", "IP-CIDR,1.0.0.0/8"]}
dns: {enable: true, listen: LISTEN, nameserver: [FIRST], nameserver-policy: {"rule-set:mixed": THIRD}}
rules: ["RULE-SET,mixed,DIRECT", "MATCH,G"]
`, map[string]string{"pc.office.test": "10.9.9.9", "home.example.com": "1.0.1.5"}},
	} {
		if c.only != nil && c.only != target {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			listen := fmt.Sprintf("127.0.0.1:%d", kerneltest.FreePort(t))
			text := strings.NewReplacer("LISTEN", listen, "FIRST", first, "SECOND", second, "THIRD", third, "SILENT", silent, "FAILING", failing).Replace(c.text)
			out, _, err := target.Render(planned(t, completed(withDatFiles("tun: {enable: false}"+text)), r.geoBase))
			if err != nil {
				t.Fatal(err)
			}
			r.kernel.Start(t, t.TempDir(), out, func() bool { return lookUp(t, listen, "home.example.com", 200*time.Millisecond) != "timeout" })
			for name, want := range c.want {
				got := ""
				for try := 0; try < 3 && got != want; try++ {
					got = lookUp(t, listen, name, 3*time.Second)
				}
				if got != want {
					t.Errorf("%s: %s, want %s", name, got, want)
				}
			}
		})
	}
}

// near is how far away the servers are that this file starts. sing-box can
// miss an answer that is there while it still goes through its rules, or that
// comes at the same moment as another one. On a busy machine that happens all
// the same, but not again and again.
const near = 4 * time.Millisecond

// nameServer starts a DNS server that has one address for a name, or says
// that it is unknown, or its answer is refused, and gives its own. Without a
// function it does not answer.
func nameServer(t *testing.T, delay time.Duration, address func(name string) string) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		packet := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(packet)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(packet[:n]) != nil || address == nil {
				continue
			}
			q := m.Questions[0]
			m.Response, m.RecursionAvailable, m.Additionals = true, true, nil
			answer := address(strings.TrimSuffix(strings.ToLower(q.Name.String()), "."))
			switch answer {
			case "refused":
				m.RCode = dnsmessage.RCodeRefused
			case "unknown":
				m.RCode = dnsmessage.RCodeNameError
			}
			ip, _ := netip.ParseAddr(answer)
			head := dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 60}
			switch {
			case q.Type == dnsmessage.TypeA && ip.Is4():
				m.Answers = []dnsmessage.Resource{{Header: head, Body: &dnsmessage.AResource{A: ip.As4()}}}
			case q.Type == dnsmessage.TypeAAAA && ip.Is6():
				m.Answers = []dnsmessage.Resource{{Header: head, Body: &dnsmessage.AAAAResource{AAAA: ip.As16()}}}
			}
			if out, err := m.Pack(); err == nil {
				time.AfterFunc(delay, func() { conn.WriteTo(out, from) })
			}
		}
	}()
	return conn.LocalAddr().String()
}

// lookUp asks a DNS server for the address of a name, of the old kind unless
// AAAA is written behind it.
func lookUp(t *testing.T, server, name string, patience time.Duration) string {
	t.Helper()
	conn, err := net.Dial("udp", server)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	name, six := strings.CutSuffix(name, " AAAA")
	kind := dnsmessage.TypeA
	if six {
		kind = dnsmessage.TypeAAAA
	}
	question := dnsmessage.Message{ID: 1, RecursionDesired: true,
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: kind, Class: dnsmessage.ClassINET}}}
	packet, err := question.Pack()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(patience))
	conn.Write(packet)
	answer := make([]byte, 1500)
	n, err := conn.Read(answer)
	if err != nil {
		// Nothing listens there yet, which is said at once.
		return "timeout"
	}
	var m dnsmessage.Message
	if err := m.Unpack(answer[:n]); err != nil {
		t.Fatal(err)
	}
	if m.RCode != dnsmessage.RCodeSuccess {
		return strings.TrimPrefix(m.RCode.String(), "RCode")
	}
	for _, a := range m.Answers {
		var ip netip.Addr
		switch body := a.Body.(type) {
		case *dnsmessage.AResource:
			ip = netip.AddrFrom4(body.A)
		case *dnsmessage.AAAAResource:
			ip = netip.AddrFrom16(body.AAAA)
		default:
			continue
		}
		if netip.MustParsePrefix("198.18.0.0/15").Contains(ip) || netip.MustParsePrefix("fdfe:dcba:9876::/64").Contains(ip) {
			return "fake"
		}
		return ip.String()
	}
	return "nothing"
}
