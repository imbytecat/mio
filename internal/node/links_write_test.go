package node

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// Apps read these the way they are written here, so that is how they have to be.
func TestLink(t *testing.T) {
	for proxy, want := range map[string]string{
		`{name: "HK 01+", type: ss, server: 1.2.3.4, port: 8388, cipher: aes-128-gcm, password: p/w, udp: true, tfo: true}`: "ss://" + b64url("aes-128-gcm:p/w") + "@1.2.3.4:8388#HK%2001%2B",
		`{name: 香港, type: ss, server: "2001:db8::1", port: 1, cipher: 2022-blake3-aes-128-gcm, password: ` + ss2022Key + `}`: "ss://2022-blake3-aes-128-gcm:" +
			strings.NewReplacer("=", "%3D", "+", "%2B", "/", "%2F").Replace(ss2022Key) + "@[2001:db8::1]:1#%E9%A6%99%E6%B8%AF",
		`{name: n, type: ss, server: a, port: 1, cipher: aes-128-gcm, password: x, plugin: obfs, plugin-opts: {mode: tls, host: b.example.com}}`: "ss://" + b64url("aes-128-gcm:x") +
			"@a:1?plugin=obfs-local%3Bobfs%3Dtls%3Bobfs-host%3Db.example.com#n",
		`{name: n, type: ss, server: a, port: 1, cipher: aes-128-gcm, password: x, plugin: v2ray-plugin, plugin-opts: {mode: websocket, host: b, path: "/a;b", tls: true, mux: true}}`: "ss://" +
			b64url("aes-128-gcm:x") + "@a:1?plugin=v2ray-plugin%3Bmode%3Dwebsocket%3Bhost%3Db%3Bpath%3D%2Fa%5C%3Bb%3Btls%3Bmux%3D1#n",
		`{name: 名, type: ssr, server: a.example.com, port: 1, cipher: aes-256-cfb, password: p, protocol: auth_aes128_md5, protocol-param: "1:x", obfs: http_simple, obfs-param: b}`: "ssr://" +
			b64url("a.example.com:1:auth_aes128_md5:aes-256-cfb:http_simple:"+b64url("p")+"/?remarks="+b64url("名")+"&obfsparam="+b64url("b")+"&protoparam="+b64url("1:x")),
		`{name: n, type: vmess, server: a, port: 443, uuid: ` + testUUID + `, alterId: 0, cipher: auto, tls: true, servername: b, skip-cert-verify: true, network: ws,
			ws-opts: {path: /w, headers: {Host: c}, max-early-data: 2048, early-data-header-name: Sec-WebSocket-Protocol}}`: "vmess://" + b64(`{"v":"2","ps":"n","add":"a","port":"443","id":"`+testUUID+
			`","aid":"0","scy":"auto","net":"ws","type":"none","host":"c","path":"/w?ed=2048","tls":"tls","sni":"b","alpn":"","fp":"","insecure":"1"}`),
		`{name: n, type: vless, server: a, port: 443, uuid: ` + testUUID + `, flow: xtls-rprx-vision, tls: true, servername: b, client-fingerprint: firefox,
			reality-opts: {public-key: ` + realityKey + `, short-id: ab}}`: "vless://" + testUUID + "@a:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=b&fp=firefox&pbk=" + realityKey + "&sid=ab&type=tcp#n",
		`{name: n, type: vless, server: a, port: 443, uuid: ` + testUUID + `, encryption: ` + vlessKey + `, tls: true, reality-opts: {public-key: ` + realityKey + `}}`: "vless://" + testUUID +
			"@a:443?encryption=" + vlessKey + "&security=reality&fp=chrome&pbk=" + realityKey + "&support-x25519mlkem768=0&type=tcp#n",
		`{name: n, type: vless, server: a, port: 80, uuid: ` + testUUID + `, servername: b, network: ws, ws-opts: {path: "/?ed=2560", headers: {Host: c}}}`: "vless://" + testUUID +
			"@a:80?encryption=none&security=none&type=ws&host=c&path=%2F%3Fed%3D2560#n",
		`{name: n, type: vless, server: a, port: 443, uuid: ` + testUUID + `, tls: true, network: xhttp, xhttp-opts: {path: /x, host: c, mode: packet-up, sc-max-each-post-bytes: 1000-2000}}`: "vless://" + testUUID +
			"@a:443?encryption=none&security=tls&sni=a&type=xhttp&host=c&path=%2Fx&mode=packet-up&extra=%7B%22scMaxEachPostBytes%22%3A%221000-2000%22%7D#n",
		`{name: n, type: trojan, server: a, port: 443, password: "p@w:", alpn: [h2, http/1.1], network: grpc, grpc-opts: {grpc-service-name: s, max-streams: 5}}`: "trojan://p%40w%3A@a:443?security=tls&alpn=h2%2Chttp%2F1.1&type=grpc&serviceName=s&mode=gun#n",
		`{name: n, type: hysteria, server: a, port: 443, auth-str: k, up: 50, down: 5 MBps, sni: b, obfs: o, alpn: [h3], ports: 1000-2000}`:                       "hysteria://a:443?peer=b&alpn=h3&auth=k&mport=1000-2000&upmbps=50&downmbps=5%20MBps&obfs=xplus&obfsParam=o#n",
		`{name: n, type: hysteria2, server: a, ports: "1000-2000,3000", password: "u:p", obfs: salamander, obfs-password: o, skip-cert-verify: true, fingerprint: ` + certSHA256 + `}`: "hysteria2://u%3Ap@a:1000?insecure=1&allowInsecure=1&pinSHA256=" +
			certSHA256 + "&obfs=salamander&obfs-password=o&mport=1000-2000%2C3000#n",
		`{name: n, type: tuic, server: a, port: 443, uuid: ` + testUUID + `, password: p, congestion-controller: bbr, udp-relay-mode: quic, alpn: [h3], skip-cert-verify: true}`: "tuic://" + testUUID +
			":p@a:443?alpn=h3&insecure=1&allowInsecure=1&allow_insecure=1&congestion_control=bbr&udp_relay_mode=quic#n",
		`{name: n, type: anytls, server: a, port: 443, password: p, sni: b, idle-session-timeout: 30}`:                   "anytls://p@a:443?sni=b#n",
		`{name: n, type: naive, server: a, port: 443, username: u, password: p, protocol: quic}`:                         "naive+quic://u:p@a:443#n",
		`{name: n, type: socks5, server: a, port: 1080, username: u, password: "p:q"}`:                                   "socks://" + b64url("u:p:q") + "@a:1080#n",
		`{name: n, type: socks5, server: a, port: 1080}`:                                                                 "socks://a:1080#n",
		`{name: n, type: http, server: a, port: 443, username: u, password: p/q, tls: true, sni: b}`:                     "https://u:p%2Fq@a:443?sni=b#n",
		`{name: n, type: mieru, server: "2001:db8::1", port-range: 9000-9010, transport: TCP, username: u, password: p}`: "mierus://u:p@[2001:db8::1]?profile=n&port=9000-9010&protocol=TCP#n",
		`{name: n, type: wireguard, server: a, port: 1, ip: 10.0.0.2, ipv6: "fd00::2", private-key: ` + wgKey + `, public-key: ` + wgPeerKey + `, reserved: [1, 2, 3], mtu: 1280}`: "wireguard://" + escape(wgKey) +
			"@a:1?publickey=" + escape(wgPeerKey) + "&reserved=1%2C2%2C3&address=10.0.0.2%2F32%2Cfd00%3A%3A2%2F128&mtu=1280#n",
	} {
		r, err := ParseList("[" + proxy + "]")
		if err != nil || len(r.Nodes) != 1 {
			t.Errorf("%s: %+v, %v", proxy, r.Skipped, err)
			continue
		}
		if link, ok := Link(r.Nodes[0]); !ok || link != want {
			t.Errorf("%s\n%s, %v, want\n%s", proxy, link, ok, want)
		}
	}
	// No link says these.
	for _, proxy := range []string{
		`{name: n, type: snell, server: a, port: 1, psk: x}`,
		`{name: n, type: ss, server: a, port: 1, cipher: aes-128-gcm, password: x, dialer-proxy: b}`,
		`{name: n, type: ss, server: a, port: 1, cipher: aes-128-gcm, password: x, plugin: kcptun, plugin-opts: {key: b}}`,
		`{name: n, type: vless, server: a, port: 443, uuid: ` + testUUID + `, tls: true, shadow-tls-opts: {password: b, version: 3}}`,
		`{name: n, type: vless, server: a, port: 443, uuid: ` + testUUID + `, network: ws, ws-opts: {headers: {X-Token: b}}}`,
		`{name: n, type: hysteria2, server: a, port: 443, password: p, realm-opts: {enable: true, server-url: "https://b"}}`,
	} {
		r, _ := ParseList("[" + proxy + "]")
		if len(r.Nodes) != 1 {
			t.Errorf("%s: %+v", proxy, r.Skipped)
		} else if link, ok := Link(r.Nodes[0]); ok {
			t.Errorf("%s has a link: %s", proxy, link)
		}
	}
}

// reads makes sure that whoever reads the link of a node gets that very node.
func reads(t *testing.T, what string, n Node, link string) {
	t.Helper()
	r, err := Parse([]byte(link + "\n"))
	switch {
	case err != nil || len(r.Nodes) != 1 || len(r.Skipped) > 0:
		t.Errorf("%s: %d nodes, %+v, %v\n%s", what, len(r.Nodes), r.Skipped, err, link)
	case !reflect.DeepEqual(essence(n), essence(r.Nodes[0])):
		t.Errorf("%s\n%v\nbecomes\n%v\nby %s", what, inJSON(n), inJSON(r.Nodes[0]), link)
	case Str(n["name"]) != Str(r.Nodes[0]["name"]):
		t.Errorf("%s: %q becomes %q", what, n["name"], r.Nodes[0]["name"])
	}
}

// What Mio reads from a link it can write as one.
func TestLinksOfLinks(t *testing.T) {
	var without []string
	for _, c := range linkCases {
		nodes, _ := readLink(c.link)
		if link, ok := Link(nodes[0]); ok {
			reads(t, c.name, nodes[0], link)
		} else {
			without = append(without, c.name)
		}
	}
	// They have headers or a way back of their own, pin the certificate of a plugin,
	// ask the DNS for ECH, or go through a realm.
	want := []string{"ss with the certificate of v2ray-plugin", "vmess of Shadowrocket", "vless with a server that signs with ML-DSA-65",
		"vless that is encrypted itself", "vless with another way down", "vless that comes back from a CDN", "vless with TLS on the way there", "vless with TLS on the way back",
		"vless with ECH from DNS", "hysteria2 through a realm"}
	if !slices.Equal(without, want) {
		t.Errorf("no link for\n%q, want\n%q", without, want)
	}
}

func TestRandomNodesAsLinks(t *testing.T) {
	links, all := map[string]int{}, map[string]int{}
	for _, n := range randomNodes(t, 3, 300) {
		typ := Str(n["type"])
		all[typ]++
		if link, ok := Link(n); ok {
			links[typ]++
			reads(t, typ, n, link)
		}
	}
	for typ := range types {
		if (linkWriters[typ] != nil) != (links[typ]*5 > all[typ]) {
			t.Errorf("%d of %d %s nodes have a link", links[typ], all[typ], typ)
		}
	}
}

// Mihomo reads links as many apps do.
func TestLinksInMihomo(t *testing.T) {
	mihomotest.Program(t)
	schemes := regexp.MustCompile(`^(hysteria2?|tuic|trojan|vless|vmess|ssr?|socks|https?|anytls|mierus)://`)
	var nodes []Node
	for _, c := range linkCases {
		read, _ := readLink(c.link)
		nodes = append(nodes, read...)
	}
	nodes = append(nodes, randomNodes(t, 4, 100)...)
	uniqueNames(nodes)
	var links, want []string
	for _, n := range nodes {
		link, ok := Link(n)
		if !ok || !schemes.MatchString(link) || strings.Contains(Str(n["server"]), "%") {
			continue
		}
		name := Str(n["name"])
		switch n["type"] {
		case "ssr":
			// It splits these at every colon.
			if strings.Contains(Str(n["server"]), ":") {
				continue
			}
		case "mieru":
			name += fmt.Sprintf(":%v/%v", n["port"], n["transport"])
		}
		links, want = append(links, link), append(want, name)
	}
	// It takes all links of a subscription or none, so each is one of its own.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i, _ := strconv.Atoi(r.URL.Path[1:])
		io.WriteString(w, b64(links[i]+"\n"))
	}))
	defer srv.Close()
	config := "proxy-providers:\n"
	for i := range links {
		config += fmt.Sprintf("  '%d': {type: http, url: '%s/%d', path: './%d.txt'}\n", i, srv.URL, i, i)
	}
	api := fmt.Sprintf("127.0.0.1:%d", mihomotest.FreePort(t))
	config += "proxy-groups: [{name: all, type: select, include-all: true}]\nrules: ['MATCH,DIRECT']\nexternal-controller: " + api + "\n"
	var got struct{ All []string }
	enough := time.Now().Add(15 * time.Second)
	mihomotest.Start(t, t.TempDir(), []byte(config), func() bool {
		// It downloads them after it has started.
		if res, err := http.Get("http://" + api + "/proxies/all"); err == nil {
			_ = json.NewDecoder(res.Body).Decode(&got)
			res.Body.Close()
		}
		return len(got.All) >= len(want) || time.Now().After(enough)
	})
	for i, name := range want {
		if !slices.Contains(got.All, name) {
			t.Errorf("Mihomo does not read %s", links[i])
		}
	}
	if len(want) < 100 {
		t.Errorf("only %d links", len(want))
	}
}
