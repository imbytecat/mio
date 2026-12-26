package profile

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// Where connections go when Mihomo works with a file.

func TestRoutesInMihomo(t *testing.T) { followRoutes(t, newReader(t)) }

func TestRoutesBySplitSetsInMihomo(t *testing.T) {
	r := newReader(t)
	r.few = 1
	followRoutes(t, r)
}

// followRoutes asks for hosts through Mihomo, by rules that send some of them
// to the first exit, others to the second, and the rest nowhere.
func followRoutes(t *testing.T, r reader) {
	exits := newExits(t)
	for _, c := range []struct {
		name, settings, rules string
		want                  map[string]string
	}{
		{"rules", `
rule-providers:
  names: {type: inline, payload: ["+.plus.test", "*.star.test", ".dot.test", "a.*.mid.test", "full.test"]}
  mixed: {type: inline, payload: ["DOMAIN-SUFFIX,mixed.test", "AND,((DOMAIN,and.mixed2.test),(DST-PORT,81))", "IP-CIDR,198.51.100.0/24,no-resolve"]}
`, `
  - DOMAIN,reject.test,REJECT
  - DOMAIN-SUFFIX,例子.测试,G
  - DOMAIN,exact.test,G
  - DOMAIN-KEYWORD,key,G
  - DOMAIN-WILDCARD,*.w?ld.test,G
  - DOMAIN-REGEX,^Re\d+\.test$,G
  - RULE-SET,names,G
  - RULE-SET,mixed,G
  - AND,((DOMAIN-SUFFIX,and.test),(DST-PORT,81)),G
  - OR,((DOMAIN,or.test),(DST-PORT,82)),G
  - AND,((DOMAIN-SUFFIX,not.test),(NOT,((DOMAIN,a.not.test)))),G
  - NOT,((OR,((DST-PORT,1-1000),(GEOSITE,gfw)))),G
  - GEOSITE,cn,G
  - GEOIP,telegram,G,no-resolve
  - IP-CIDR,192.0.2.0/24,G,no-resolve
  - MATCH,Two
`, map[string]string{
			"One": `a.xn--fsqu00a.xn--0zwm56d xn--fsqu00a.xn--0zwm56d exact.test EXACT.test monkey.test a.wild.test a.b.wold.test re12.test
				plus.test a.b.plus.test a.star.test a.b.dot.test a.x.mid.test full.test a.mixed.test and.mixed2.test:81 198.51.100.7
				x.and.test:81 or.test other.test:82 b.not.test other.test:2000 www.baidu.com a-taobao-b.test cdn12.example.net www.example.org
				91.108.4.5 192.0.2.7`,
			"Two": `other.test a.exact.test wild.test a.re12.test star.test a.b.star.test dot.test x.x.mid.test a.full.test and.mixed2.test 198.51.101.7
				x.and.test a.not.test www.google.com:2000 www.google.com cdn.example.net example.org 91.108.8.5 192.0.3.7`,
			"nowhere": "reject.test",
		}},
		// What has no name is not outside of a category of names, and what
		// has no address not outside of one of addresses. But it is not
		// inside either, which is all that NOT looks at.
		{"all but a category", "", `
  - AND,((DST-PORT,81),(NOT,((GEOSITE,cn)))),G
  - AND,((DST-PORT,82),(NOT,((GEOIP,cn,no-resolve)))),G
  - AND,((DST-PORT,80),(GEOSITE,!cn)),G
  - AND,((DST-PORT,80),(GEOIP,!cn,no-resolve)),G
  - MATCH,Two
`, map[string]string{
			"One": "www.google.com 8.8.8.8 www.google.com:81 1.0.1.5:81 www.baidu.com:82 8.8.8.8:82",
			"Two": "www.baidu.com 1.0.1.5 www.baidu.com:81 1.0.1.5:82",
		}},
		// Where nothing in a list takes a connection, the rules go on. PASS
		// ends the list, PASS-RULE only the rule.
		{"lists of rules", `
sub-rules:
  names:
    - DOMAIN,pass.test,PASS
    - DOMAIN,skip.test,PASS-RULE
    - SUB-RULE,(DST-PORT,81),ports
    - DOMAIN,skip.test,Two
    - DOMAIN-SUFFIX,test,G
  ports:
    - DOMAIN,a.test,REJECT
    - DOMAIN,b.test,Two
    - DOMAIN,skip.test,PASS-RULE
`, `
  - SUB-RULE,(DOMAIN-SUFFIX,test),names
  - DOMAIN,pass.test,Two
  - DST-PORT,81,G
  - MATCH,Two
`, map[string]string{
			"One":     "a.test b.test c.test:81 other.example:81",
			"Two":     "pass.test pass.test:81 skip.test skip.test:81 b.test:81 other.example",
			"nowhere": "a.test:81",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ask := r.start(t, exits, c.settings, "rules:"+c.rules)
			for want, hosts := range c.want {
				for host := range strings.FieldsSeq(hosts) {
					if got := ask(host); got != want {
						t.Errorf("%s goes to %s, want %s", host, got, want)
					}
				}
			}
		})
	}
}

// start has Mihomo work with rules for the nodes One and Two, and the
// group G that has chosen the first of them, which only the hosts of the
// profile know. It returns what asks for a host and says which node the
// request went through, or "nowhere".
func (r reader) start(t *testing.T, exits [2]int, settings, rules string) func(host string) string {
	t.Helper()
	port := mihomotest.FreePort(t)
	if !strings.Contains(settings, "\nhosts: {") {
		settings += "\nhosts: {}"
	}
	settings = strings.Replace(settings, "\nhosts: {", `
hosts: {node.example: 127.0.0.1, "*.node.example": node.example, `, 1)
	text := fmt.Sprintf(datFiles+`
mixed-port: %d
tun: {enable: false}
proxies:
  - {name: One, type: http, server: one.node.example, port: %d, dialer-proxy: Straight}
  - {name: Two, type: http, server: 127.0.0.1, port: %d}
  - {name: Straight, type: direct}
proxy-groups: [{name: G, type: select, proxies: [One, Two]}]
%s
%s`, port, exits[0], exits[1], settings, rules)
	out := r.write(t, strings.Replace(text, "\nrules:\n", "\nrules:\n  - DOMAIN,ready.invalid,Two\n", 1))
	proxy := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	ask := func(host string) string {
		res, err := client.Get("http://" + host + "/")
		if err != nil {
			return "nowhere"
		}
		defer res.Body.Close()
		if body, _ := io.ReadAll(res.Body); res.StatusCode == http.StatusOK {
			return string(body)
		}
		return "nowhere"
	}
	mihomotest.Start(t, t.TempDir(), []byte(out), func() bool { return ask("ready.invalid") == "Two" })
	return ask
}

// writing is held by the test that writes a file, for others that run at the
// same time may want other sets taken apart.
var writing sync.Mutex

func (r reader) write(t *testing.T, text string) string {
	t.Helper()
	writing.Lock()
	defer writing.Unlock()
	was := fewRules
	fewRules = r.few
	defer func() { fewRules = was }()
	return write(t, text, r.geoBase)
}

// Without fake addresses, connections come with the real ones devices were
// told. Mihomo remembers the names and leaves it to a node to find them.
func TestRealAddressesInMihomo(t *testing.T) {
	r := newReader(t)
	var seen []string
	var mu sync.Mutex
	exits := newExits(t, func(_, to string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, to)
	})
	listen := fmt.Sprintf("127.0.0.1:%d", mihomotest.FreePort(t))
	ask := r.start(t, exits, fmt.Sprintf("dns: {enable: true, listen: %q, enhanced-mode: redir-host, nameserver: [%s]}",
		listen, nameServer(t, near, func(string) string { return "192.0.2.77" })), "rules:\n  - DOMAIN,a.test,G\n  - MATCH,Two\n")
	if got := lookUp(t, listen, "a.test", 5*time.Second); got != "192.0.2.77" {
		t.Fatal(got)
	}
	if got := ask("192.0.2.77"); got != "One" {
		t.Error("goes to", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := seen[len(seen)-1]; got != "a.test:80" && got != "a.test" {
		t.Errorf("the node gets %s", got)
	}
}

// newExits starts two HTTP proxies that answer every request with their
// name, One and Two, and gives their ports. seen gets to know what they are
// asked to connect to.
func newExits(t *testing.T, seen ...func(exit, to string)) (ports [2]int) {
	t.Helper()
	for i, name := range []string{"One", "Two"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, buffered, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			for _, tell := range seen {
				tell(name, r.Host)
			}
			if r.Method == http.MethodConnect {
				fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n")
				if _, err := http.ReadRequest(buffered.Reader); err != nil {
					return
				}
			}
			fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(name), name)
		}))
		t.Cleanup(server.Close)
		ports[i] = server.Listener.Addr().(*net.TCPAddr).Port
	}
	return ports
}
