package profile

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// What names come to when Mihomo works with a file.
func TestNamesInMihomo(t *testing.T) {
	r := newReader(t)
	// The first label of a name says where the first server has it.
	places := map[string]string{"home": "1.0.1.5", "abroad": "8.8.8.8", "else": "93.184.216.34", "lan": "10.0.0.9", "bogus": "240.0.0.1", "home6": "2001:250::5", "abroad6": "2001:4860:4860::8888", "unknown": "unknown"}
	first := nameServer(t, near, func(name string) string {
		label, _, _ := strings.Cut(name, ".")
		return places[label]
	})
	second := nameServer(t, near, func(string) string { return "203.0.113.9" })
	third := nameServer(t, near, func(string) string { return "10.9.9.9" })
	silent := nameServer(t, near, nil)
	// This one is faster than the others.
	failing := nameServer(t, 0, func(string) string { return "refused" })

	for _, c := range []struct {
		name, text string
		want       map[string]string
	}{
		{"servers", `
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
		{"a fallback", `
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
		{"fake addresses but for some", `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter: ["+.real.test", "*.star.test", exact.test, "geosite:gfw"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{
			"home.example.com": "fake", "home.real.test": "1.0.1.5", "real.test": "nothing", "home.star.test": "1.0.1.5", "home.a.star.test": "fake",
			"exact.test": "nothing", "home.exact.test": "fake", "www.google.com": "nothing",
		}},
		{"fake addresses for some only", `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter-mode: whitelist, fake-ip-filter: ["+.fake.test", "geosite:gfw"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{"home.example.com": "1.0.1.5", "home.fake.test": "fake", "fake.test": "fake", "www.google.com": "fake", "home.test": "1.0.1.5"}},
		{"fake addresses by rules", `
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
		{"fake addresses by rules, for the rest as well", `
dns: {enable: true, listen: LISTEN, enhanced-mode: fake-ip, fake-ip-filter-mode: rule, fake-ip-filter: ["DOMAIN-SUFFIX,real.test,real-ip"], nameserver: [FIRST]}
rules: ["MATCH,G"]
`, map[string]string{"home.example.com": "fake", "home.real.test": "1.0.1.5"}},
		// Of a rule set, only the names count: the queries of a device come
		// over UDP and from a program as well.
		{"rule sets that are not only about names", `
rule-providers:
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,office.test", "NETWORK,UDP", "SRC-IP-CIDR,127.0.0.0/8", "IP-CIDR,1.0.0.0/8"]}
dns: {enable: true, listen: LISTEN, nameserver: [FIRST], nameserver-policy: {"rule-set:mixed": THIRD}}
rules: ["RULE-SET,mixed,DIRECT", "MATCH,G"]
`, map[string]string{"pc.office.test": "10.9.9.9", "home.example.com": "1.0.1.5"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			listen := fmt.Sprintf("127.0.0.1:%d", mihomotest.FreePort(t))
			text := strings.NewReplacer("LISTEN", listen, "FIRST", first, "SECOND", second, "THIRD", third, "SILENT", silent, "FAILING", failing).Replace(c.text)
			out := write(t, completed(datFiles+strings.TrimPrefix(text, "\n")), r.geoBase)
			mihomotest.Start(t, t.TempDir(), []byte(out), func() bool { return lookUp(t, listen, "home.example.com", 200*time.Millisecond) != "timeout" })
			for name, want := range c.want {
				if got := lookUp(t, listen, name, 3*time.Second); got != want {
					t.Errorf("%s: %s, want %s", name, got, want)
				}
			}
		})
	}
}

// near is how far away the servers are that this file starts.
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
			if q.Type == dnsmessage.TypeA && ip.Is4() {
				head := dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 60}
				m.Answers = []dnsmessage.Resource{{Header: head, Body: &dnsmessage.AResource{A: ip.As4()}}}
			}
			if out, err := m.Pack(); err == nil {
				time.AfterFunc(delay, func() { conn.WriteTo(out, from) })
			}
		}
	}()
	return conn.LocalAddr().String()
}

// lookUp asks a DNS server for the address of a name.
func lookUp(t *testing.T, server, name string, patience time.Duration) string {
	t.Helper()
	conn, err := net.Dial("udp", server)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	question := dnsmessage.Message{ID: 1, RecursionDesired: true,
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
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
		if body, ok := a.Body.(*dnsmessage.AResource); ok {
			ip := netip.AddrFrom4(body.A)
			if netip.MustParsePrefix("198.18.0.0/15").Contains(ip) {
				return "fake"
			}
			return ip.String()
		}
	}
	return "nothing"
}
