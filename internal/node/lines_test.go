package node

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// single parses a text that must hold exactly one usable node.
func single(t *testing.T, text string) Node {
	t.Helper()
	r, err := ParsePasted(text)
	if err != nil || len(r.Nodes) != 1 {
		t.Errorf("%s\n%d nodes, skipped %v, %v", text, len(r.Nodes), reasons(r), err)
		return Node{}
	}
	nodesByName(t, r.Nodes)
	return r.Nodes[0]
}

func TestVMessCipherNames(t *testing.T) {
	for _, line := range []string{
		"n = vmess, vm.example.com, 443, username=" + testUUID + ", encrypt-method=chacha20-ietf-poly1305",
		`n = vmess,vm.example.com,443,ChaCha20-IETF-Poly1305,"` + testUUID + `",transport=tcp`,
		"vmess=vm.example.com:443, method=chacha20-ietf-poly1305, password=" + testUUID + ", tag=n",
	} {
		if n := single(t, line); n["cipher"] != "chacha20-poly1305" {
			t.Errorf("%s: cipher %v", line, n["cipher"])
		}
	}
	// Shadowsocks does call it that.
	if n := single(t, "n = ss, ss.example.com, 443, encrypt-method=chacha20-ietf-poly1305, password=x"); n["cipher"] != "chacha20-ietf-poly1305" {
		t.Errorf("ss cipher %v", n["cipher"])
	}
}

// Surge does not care about the order of settings, so the secret may come
// after others.
func TestSurgeSettingOrder(t *testing.T) {
	for line, want := range map[string]map[string]string{
		"n = vmess, vm.example.com, 443, tls=true, ws=true, username=" + testUUID: {"uuid": testUUID, "tls": "true", "network": "ws"},
		"n = trojan, tj.example.com, 443, sni=a.example.com, password=pw":         {"password": "pw", "sni": "a.example.com"},
		"n = hysteria2, hy.example.com, 443, skip-cert-verify=true, password=pw":  {"password": "pw", "skip-cert-verify": "true"},
		"n = anytls, at.example.com, 443, udp-relay=true, password=pw":            {"password": "pw", "udp": "true"},
		"n = tuic, tu.example.com, 443, alpn=h3, token=tk":                        {"token": "tk", "type": "tuic"},
	} {
		r, err := ParsePasted(line)
		if err != nil || r.Format != Surge || len(r.Nodes) != 1 {
			t.Errorf("%s: %v %d nodes, skipped %v, %v", line, r.Format, len(r.Nodes), reasons(r), err)
			continue
		}
		expect(t, nodesByName(t, r.Nodes), "n", want)
	}
	// Loon's secret in place may look like a setting too.
	r, err := ParsePasted("n = Trojan,tj.example.com,443,cGFzcw==,transport=tcp")
	if err != nil || r.Format != Loon || len(r.Nodes) != 1 || r.Nodes[0]["password"] != "cGFzcw==" {
		t.Errorf("loon: %+v %v", r, err)
	}
}

func TestWireGuardSectionNames(t *testing.T) {
	r, err := Parse([]byte("[Proxy]\nHK = wireguard, section-name=HomeWG\n\n[WireGuard HomeWG]\nprivate-key = " + wgKey +
		"\nself-ip = 10.0.0.2\npeer = (public-key = " + wgPeerKey + ", allowed-ips = 0.0.0.0/0, endpoint = wg.example.com:51820)\n"))
	if err != nil || len(r.Nodes) != 1 {
		t.Fatalf("%d nodes, skipped %v, %v", len(r.Nodes), reasons(r), err)
	}
	expect(t, nodesByName(t, r.Nodes), "HK", map[string]string{"server": "wg.example.com", "private-key": wgKey})
}

func TestQuantumultXTag(t *testing.T) {
	for line, want := range map[string]string{
		// Lower case of these takes more bytes than the text itself.
		"password=" + strings.Repeat("\xff", 40) + ", tag=a": "a",
		"password=" + strings.Repeat("İ", 40) + ", TAG=b":    "b",
		"password=x, tag=" + strings.Repeat("İ", 40):         strings.Repeat("İ", 40),
		"password=x, tag=HK, tag=1":                          "1",
		"password=tag=x, tag=c, d":                           "c, d",
		"password=stag=x":                                    "",
	} {
		if _, tag := quanxTag(line); tag != want {
			t.Errorf("%q: tag %q, want %q", line, tag, want)
		}
	}
}

// A single name that is not UTF-8 would fail every answer it is part of.
func TestBytesThatAreNotUTF8(t *testing.T) {
	const cut = "\xf0\x9f\x87 01"
	for _, body := range []string{
		"shadowsocks=1.2.3.4:8388, method=aes-128-gcm, password=pw, tag=" + cut,
		cut + " = ss, 1.2.3.4, 8388, encrypt-method=aes-128-gcm, password=pw",
		"proxies:\n  - {name: " + cut + ", type: ss, server: 1.2.3.4, port: 8388, cipher: aes-128-gcm, password: pw}\n",
		"ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#%F0%9F%87%2001",
	} {
		r, err := Parse([]byte(body))
		if err != nil || len(r.Nodes) != 1 || r.Nodes[0]["name"] != "\ufffd 01" {
			t.Errorf("%q: %+v %v", body, r, err)
		}
	}
	// A password with something in place of its bytes would only fail later.
	for body, want := range map[string]string{
		"trojan://%ff@a.example.com:443#x":   "password 需要是文本",
		"trojan://pw@%ff.example.com:443#x":  "server 需要是文本",
		"socks5://u:%fe@a.example.com:443#x": "password 需要是文本",
		"proxies: [{name: x, type: trojan, server: a.example.com, port: 443, password: !!binary gIGC}]": "格式有误，或有重复的设置",
	} {
		if r, _ := Parse([]byte(body)); len(r.Nodes) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != want {
			t.Errorf("%s: %+v, want %q", body, r, want)
		}
	}
}

func TestSurgeQuotedHeaders(t *testing.T) {
	n := single(t, `n = trojan, tj.example.com, 443, password=x, ws=true, ws-headers=Host:"cdn.example.com"|X-Key:"a b"`)
	opts, _ := n["ws-opts"].(Node)
	if headers, _ := opts["headers"].(Node); headers["Host"] != "cdn.example.com" || headers["X-Key"] != "a b" {
		t.Errorf("headers: %v", opts)
	}
}

// Without its UUID a line of Surge is no node, rather than one of Loon with
// settings for a UUID.
func TestSurgeVMessWithoutUser(t *testing.T) {
	r, _ := Parse([]byte("n = vmess, vm.example.com, 443, tls=true, sni=a.example.com\n"))
	if len(r.Nodes) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != "缺少 UUID" {
		t.Errorf("%+v", r)
	}
}

func TestSplitArgs(t *testing.T) {
	for line, want := range map[string][]string{
		`user, "pa,ss", sni=a`:                     {"user", `"pa,ss"`, "sni=a"},
		`k = "a, b" , c='d,e'`:                     {`k = "a, b"`, `c='d,e'`},
		`(a = 1, b = "2, 3"), (c = [4, 5])`:        {`(a = 1, b = "2, 3")`, `(c = [4, 5])`},
		`peers=[{a="1,2",b=[3,4]},{c=5}],mtu=1280`: {`peers=[{a="1,2",b=[3,4]},{c=5}]`, "mtu=1280"},
		`[2001:db8::1]:443, a=b`:                   {"[2001:db8::1]:443", "a=b"},
		`endpoint=[2001:db8::1]:1,reserved=[1,2]`:  {"endpoint=[2001:db8::1]:1", "reserved=[1,2]"},
		// Inside a value, and never closed, they are text.
		`password=a"b, sni=x`:       {`password=a"b`, "sni=x"},
		`password=it's, sni=x`:      {"password=it's", "sni=x"},
		`password=a(b[c{d, sni=x`:   {"password=a(b[c{d", "sni=x"},
		`password=a)b]c}d, sni=x`:   {"password=a)b]c}d", "sni=x"},
		`password="ab, sni=x`:       {`password="ab`, "sni=x"},
		`password=(ab, sni=x`:       {"password=(ab", "sni=x"},
		`password=[ab, peers=[1,2]`: {"password=[ab", "peers=[1", "2]"},
		`password=a="b, sni=x`:      {`password=a="b`, "sni=x"},
		`1.1.1.1,443,a"b,sni=x`:     {"1.1.1.1", "443", `a"b`, "sni=x"},
		// What browsers call themselves has a comma of its own.
		`ws-headers=User-Agent:Mozilla/5.0 (X11; Linux) (KHTML, like Gecko) Chrome/140, tls=true`: {
			"ws-headers=User-Agent:Mozilla/5.0 (X11; Linux) (KHTML, like Gecko) Chrome/140", "tls=true"},
		``: {""},
	} {
		if got := splitArgs(line); !slices.Equal(got, want) {
			t.Errorf("%s\n%q, want\n%q", line, got, want)
		}
	}
}

// Secrets are taken as they are, whatever punctuation they have.
func TestPunctuationInSecrets(t *testing.T) {
	for _, secret := range []string{`a"b`, `it's`, `a(b`, `a)b`, `a[b`, `a]b`, `a{b`, `a}b`, `(ab`, `[ab`, `{ab`, `"ab`, `ab"`, `a=b"c`} {
		for _, line := range []string{
			"n = trojan, tj.example.com, 443, password=" + secret + ", sni=a.example.com",
			"n = trojan, tj.example.com, 443, sni=a.example.com, password=" + secret,
			`n = Trojan,tj.example.com,443,"` + secret + `",sni=a.example.com`,
			"trojan=tj.example.com:443, password=" + secret + ", over-tls=true, tls-host=a.example.com, tag=n",
		} {
			n := single(t, line)
			if n["password"] != secret || n["sni"] != "a.example.com" {
				t.Errorf("%s: password %v, sni %v", line, n["password"], n["sni"])
			}
		}
	}
}

func TestAliasedNodes(t *testing.T) {
	const text = "shared: &hk {name: hk, type: direct}\nmore: &all\n  - *hk\n  - {name: us, type: direct}\nproxies: "
	for _, list := range []string{"[*hk, {name: us, type: direct}]\n", "*all\n"} {
		r, err := Parse([]byte(text + list))
		if err != nil || len(r.Nodes) != 2 || r.Nodes[0]["name"] != "hk" || len(r.Skipped) != 0 {
			t.Errorf("%s: %+v %v", list, r, err)
		}
	}
	r, err := Parse([]byte("x: &x just text\nproxies:\n  - *x\n  - {name: a, type: direct}\n"))
	if err != nil || len(r.Nodes) != 1 || len(r.Skipped) != 1 || r.Skipped[0].Line != 3 {
		t.Errorf("alias of text: %+v %v", r, err)
	}
	r, err = Parse([]byte("all: &all {type: http, server: a.example.com, port: 443, password: 0123}\nproxies:\n  - {<<: *all, name: a, port: 80}\n"))
	want := Node{"name": "a", "type": "http", "server": "a.example.com", "port": 80, "password": "0123"}
	if err != nil || len(r.Nodes) != 1 || !reflect.DeepEqual(r.Nodes[0], want) {
		t.Errorf("merged: %+v %v", r, err)
	}
	r, err = Parse([]byte("proxies:\n  - &a {name: a, type: direct, x: *a}\n  - {name: b, type: direct}\n"))
	if err != nil || len(r.Nodes) != 1 || len(r.Skipped) != 1 {
		t.Errorf("in itself: %+v %v", r, err)
	}
	// A few of these lines would take minutes to read.
	many := "x: &x [" + strings.Repeat("0,", nodeValues/4) + "]\nproxies:\n"
	r, err = Parse([]byte(many + "  - {name: a, type: direct, x: [*x, *x, *x, *x]}\n" + strings.Repeat("  - {name: b, type: direct, x: *x}\n", 200)))
	if err != nil || len(r.Nodes) == 0 || len(r.Nodes) > listValues/(nodeValues/4) || r.Skipped[0].Line != 3 || r.Skipped[0].Reason != "内容过多" {
		t.Errorf("too much: %d nodes, %d left out, %v", len(r.Nodes), len(r.Skipped), err)
	}
}

// YAML reads a name such as 123 or 2024-01-01 as something else than text.
func TestNamesThatAreNotText(t *testing.T) {
	r, err := Parse([]byte("n: &n 7\nproxies:\n  - {name: 123, type: dns}\n  - {name: 1.10, type: dns}\n  - {name: 2024-01-01, type: dns}\n" +
		"  - {name: true, type: dns}\n  - {name: *n, type: dns}\n  - {name: 007, type: dns}\n  - {type: dns}\n  - {name: null, type: dns}\n"))
	if err != nil || len(r.Nodes) != 6 || len(r.Skipped) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	want := []string{"123", "1.10", "2024-01-01", "true", "7", "007"}
	for _, rules := range []Rules{{}, {ExcludeFilter: "nothing"}, {Filter: "."}} {
		all, err := Process(r.Nodes, rules)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range all {
			got = append(got, o.Name)
			if o.Node == nil || o.Node["name"] != o.Name {
				t.Errorf("%+v: %+v", rules, o)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%+v: %q, want %q", rules, got, want)
		}
	}
	// Dropped nodes are listed as well.
	all, _ := Process([]Node{{"name": 123, "type": "ss"}, {"name": 456, "type": "ss"}}, Rules{Filter: "1"})
	if len(all) != 2 || all[1].Name != "456" || all[1].Dropped != "filter" {
		t.Errorf("%+v", all)
	}
}
