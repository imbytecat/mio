package node

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// Fake credentials: 32 bytes of key material, a REALITY key and short ID.
var (
	wgKey     = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	wgPeerKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	wgPSK     = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
)

const (
	testUUID    = "23ad6b10-8d1a-40f7-8ad0-e3e35cd32291"
	realityKey  = "k4Uxez0sjl8bKaZH2Vgi8-WDFshML51QkxKFLWFIONk"
	realitySID  = "0123456789abcdef"
	vlessKey    = "mlkem768x25519plus.native.0rtt." + realityKey
	ss2022Key   = "BJDBGeLKx/JbEACCSN5rRg=="
	certSHA256  = "b0088370d6c8e02d6e38c443abf81be2aaf1e18f00435aaf0b39852c338f7aaa"
	pubKeySHA25 = "eb5ec6684564fd0d04975903ed75342d1b9fdc2096ea54b4cf8caf4740f4ae25"
)

// clientCert and clientKey are what a client shows to a server, and hostKey is
// the key of an SSH server.
var clientCert, clientKey, hostKey = func() (string, string, string) {
	public, private, _ := ed25519.GenerateKey(nil)
	cert, _ := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1)}, &x509.Certificate{}, public, private)
	key, _ := x509.MarshalPKCS8PrivateKey(private)
	host, _ := ssh.NewPublicKey(public)
	inPEM := func(kind string, b []byte) string {
		return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b})))
	}
	return inPEM("CERTIFICATE", cert), inPEM("PRIVATE KEY", key), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host)))
}()

func inJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// at reads a dotted path of a node as it would be written in YAML.
func at(n Node, path string) string {
	b, _ := json.Marshal(n)
	var cur any
	_ = json.Unmarshal(b, &cur)
	for key := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return "<none>"
		}
		if cur, ok = m[key]; !ok {
			return "<none>"
		}
	}
	switch x := cur.(type) {
	case []any, map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(cur)
}

func nodesByName(t *testing.T, nodes []Node) map[string]Node {
	t.Helper()
	out := map[string]Node{}
	for _, n := range nodes {
		name := Str(n["name"])
		if _, dup := out[name]; dup {
			t.Errorf("duplicate name %q", name)
		}
		out[name] = n
	}
	return out
}

func expect(t *testing.T, nodes map[string]Node, name string, want map[string]string) {
	t.Helper()
	n, ok := nodes[name]
	if !ok {
		t.Errorf("no node %q in %v", name, keys(nodes))
		return
	}
	for path, v := range want {
		if got := at(n, path); got != v {
			t.Errorf("%s: %s = %s, want %s", name, path, got, v)
		}
	}
}

func keys(m map[string]Node) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func reasons(r Result) map[string]string {
	out := map[string]string{}
	for _, s := range r.Skipped {
		out[s.Text] = s.Reason
	}
	return out
}

func wantSkipped(t *testing.T, r Result, text, reason string) {
	t.Helper()
	for _, s := range r.Skipped {
		if strings.Contains(s.Text, text) {
			if !strings.Contains(s.Reason, reason) {
				t.Errorf("%q skipped for %q, want %q", text, s.Reason, reason)
			}
			return
		}
	}
	t.Errorf("%q not reported, skipped: %v", text, reasons(r))
}

var surgeConfig = `#!MANAGED-CONFIG https://example.com/sub?token=abc interval=86400 strict=true
[General]
loglevel = notify
dns-server = 223.5.5.5

[Proxy]
DIRECT = direct
SS Obfs = ss, ss.example.com, 8388, encrypt-method=chacha20-ietf-poly1305, password=pa$$word, obfs=http, obfs-host=cdn.example.com, obfs-uri=/, udp-relay=true, tfo=true, test-url=http://www.gstatic.com/generate_204
SS ShadowTLS = ss, st.example.com, 443, encrypt-method=2022-blake3-aes-128-gcm, password=` + ss2022Key + `, shadow-tls-password=stpass, shadow-tls-sni=www.example.org, shadow-tls-version=3, udp-relay=true
VMess WS = vmess, vm.example.com, 443, username=` + testUUID + `, ws=true, ws-path=/vm, ws-headers=Host:cdn.example.com|User-Agent:Mozilla/5.0, tls=true, sni=cdn.example.com, skip-cert-verify=false, vmess-aead=true, underlying-proxy=SS Obfs
Trojan = trojan, tj.example.com, 443, password=trojanpass, sni=tj.example.com, skip-cert-verify=true, ws=true, ws-path=/tj, server-cert-fingerprint-sha256=` + certSHA256 + `
HTTPS = https, hp.example.com, 8443, user, pass, sni=hp.example.com
SOCKS5 TLS = socks5-tls, s5.example.com, 1081, user, "pa,ss", skip-cert-verify=true, sni=s5.example.com, udp-relay=true
Snell = snell, sn.example.com, 6160, psk=snellpsk, version=4, reuse=true, obfs=http, obfs-host=cdn.example.com
Snell ShadowTLS = snell, sn.example.com, 443, psk=snellpsk, version=5, shadow-tls-password=stpass, shadow-tls-sni=www.example.org, shadow-tls-version=3
Odd Snell = snell, sn.example.com, 443, psk=snellpsk, version=4, obfs=http, shadow-tls-password=stpass
Odd Trojan = trojan, tj.example.com, 443, password=x, shadow-tls-password=stpass
TUIC = tuic-v5, tu.example.com, 443, uuid=` + testUUID + `, password=tuicpass, alpn=h3, sni=tu.example.com
Hy2 = hysteria2, hy.example.com, 443, password=hy2pass, download-bandwidth=200, sni=hy.example.com, port-hopping=20000-30000;40000, port-hopping-interval=30, salamander-password=obfspw
AnyTLS = anytls, at.example.com, 443, password=anypass, sni=at.example.com, reuse=false
WG = wireguard, section-name=wg1
Jump = ssh, ssh.example.com, 22, username=root, private-key=key
Bad VMess = vmess, vm.example.com, 443
Odd SS = ss, odd.example.com, 1000, encrypt-method=aes-128-gcm, password=x, udp-port=1234
Odd VMess = vmess, vm.example.com, 443, username=` + testUUID + `, client-cert=cert

[WireGuard wg1]
private-key = ` + wgKey + `
self-ip = 10.0.0.2
self-ip-v6 = fd00::2
dns-server = 1.1.1.1, 8.8.8.8
mtu = 1280
peer = (public-key = ` + wgPeerKey + `, allowed-ips = "0.0.0.0/0, ::/0", endpoint = wg.example.com:51820, preshared-key = ` + wgPSK + `, client-id = 1/2/3, keepalive = 25)

[Proxy Group]
Auto = select, SS Obfs, VMess WS

[Rule]
FINAL, Auto
`

func TestSurge(t *testing.T) {
	r, err := Parse([]byte(surgeConfig))
	if err != nil || r.Format != Surge {
		t.Fatalf("%v %v", r.Format, err)
	}
	nodes := nodesByName(t, r.Nodes)
	if len(r.Nodes) != 12 {
		t.Errorf("%d nodes: %v", len(r.Nodes), keys(nodes))
	}
	expect(t, nodes, "SS Obfs", map[string]string{"type": "ss", "server": "ss.example.com", "port": "8388",
		"cipher": "chacha20-ietf-poly1305", "password": "pa$$word", "plugin": "obfs", "plugin-opts.mode": "http",
		"plugin-opts.host": "cdn.example.com", "udp": "true", "tfo": "true"})
	expect(t, nodes, "SS ShadowTLS", map[string]string{"plugin": "shadow-tls", "plugin-opts.host": "www.example.org",
		"plugin-opts.password": "stpass", "plugin-opts.version": "3", "cipher": "2022-blake3-aes-128-gcm"})
	expect(t, nodes, "VMess WS", map[string]string{"type": "vmess", "uuid": testUUID, "tls": "true", "servername": "cdn.example.com",
		"network": "ws", "ws-opts.path": "/vm", "ws-opts.headers.Host": "cdn.example.com", "ws-opts.headers.User-Agent": "Mozilla/5.0",
		"dialer-proxy": "SS Obfs", "alterId": "0", "cipher": "aes-128-gcm", "skip-cert-verify": "<none>"})
	expect(t, nodes, "Trojan", map[string]string{"type": "trojan", "password": "trojanpass", "sni": "tj.example.com",
		"skip-cert-verify": "true", "network": "ws", "ws-opts.path": "/tj", "fingerprint": certSHA256})
	expect(t, nodes, "HTTPS", map[string]string{"type": "http", "tls": "true", "username": "user", "password": "pass", "sni": "hp.example.com", "port": "8443"})
	expect(t, nodes, "SOCKS5 TLS", map[string]string{"type": "socks5", "tls": "true", "password": "pa,ss", "udp": "true", "skip-cert-verify": "true"})
	expect(t, nodes, "Snell", map[string]string{"type": "snell", "psk": "snellpsk", "version": "4", "reuse": "true",
		"obfs-opts.mode": "http", "obfs-opts.host": "cdn.example.com"})
	expect(t, nodes, "Snell ShadowTLS", map[string]string{"version": "5",
		"obfs-opts": `{"host":"www.example.org","mode":"shadow-tls","password":"stpass","version":3}`})
	expect(t, nodes, "TUIC", map[string]string{"type": "tuic", "uuid": testUUID, "password": "tuicpass", "alpn": `["h3"]`, "sni": "tu.example.com"})
	expect(t, nodes, "Hy2", map[string]string{"type": "hysteria2", "password": "hy2pass", "down": "200 Mbps", "ports": "20000-30000,40000",
		"hop-interval": "30", "obfs": "salamander", "obfs-password": "obfspw", "sni": "hy.example.com"})
	expect(t, nodes, "AnyTLS", map[string]string{"type": "anytls", "password": "anypass", "sni": "at.example.com", "disable-reuse": "true"})
	expect(t, nodes, "WG", map[string]string{"type": "wireguard", "server": "wg.example.com", "port": "51820", "ip": "10.0.0.2",
		"ipv6": "fd00::2", "public-key": wgPeerKey, "pre-shared-key": wgPSK, "reserved": "[1,2,3]", "allowed-ips": `["0.0.0.0/0","::/0"]`,
		"dns": `["1.1.1.1","8.8.8.8"]`, "persistent-keepalive": "25", "mtu": "1280"})
	wantSkipped(t, r, "Jump", "暂不支持 ssh")
	wantSkipped(t, r, "Bad VMess", "缺少 UUID")
	wantSkipped(t, r, "Odd SS", "暂不支持 udp-port")
	wantSkipped(t, r, "Odd Snell", "暂不支持同时使用 obfs 和 shadow-tls")
	wantSkipped(t, r, "Odd Trojan", "暂不支持 shadow-tls-password")
	wantSkipped(t, r, "Odd VMess", "暂不支持 client-cert")
	if r.Skipped[0].Line == 0 {
		t.Error("line number lost")
	}
	for _, s := range r.Skipped {
		if s.Text == "DIRECT = direct" {
			t.Error("built-in policy reported")
		}
	}
}

var loonLines = `[General]
skip-proxy = 192.168.0.0/16
[Proxy]
SS = Shadowsocks,ss.example.com,8388,aes-128-gcm,"pw==",obfs-name=tls,obfs-host=cdn.example.com,fast-open=false,udp=true,tls-profile=global
SS STLS = Shadowsocks,st.example.com,443,aes-256-gcm,"pw",shadow-tls-password=stpass,shadow-tls-sni=www.example.org,shadow-tls-version=3,skip-cert-verify=true,udp=true,tls-profile=chrome147
SSR = ShadowsocksR,ssr.example.com,8389,aes-256-cfb,"pw",protocol=auth_aes128_md5,protocol-param=100:abc,obfs=tls1.2_ticket_auth,obfs-param=cdn.example.com
VMess = vmess,vm.example.com,443,auto,"` + testUUID + `",transport=ws,path=/ws,host=cdn.example.com,over-tls=true,tls-name=cdn.example.com,skip-cert-verify=false,alterId=0,udp=true
VMess HTTP = vmess,vh.example.com,80,aes-128-gcm,"` + testUUID + `",transport=http,path=/p,host=a.example.com,alterId=0
VLESS Reality = VLESS,vl.example.com,443,"` + testUUID + `",transport=tcp,flow=xtls-rprx-vision,over-tls=true,sni=www.example.org,public-key="` + realityKey + `",short-id=` + realitySID + `,udp=true,tls-profile=safari-ios18
VLESS Reality PQ = VLESS,vq.example.com,443,"` + testUUID + `",transport=tcp,over-tls=true,sni=www.example.org,public-key="` + realityKey + `",tls-profile=chrome147
VLESS gRPC = VLESS,vg.example.com,443,"` + testUUID + `",transport=grpc,service-name=gsvc,over-tls=true,sni=vg.example.com
Trojan = Trojan,tj.example.com,443,"trojanpass",transport=ws,path=/tj,host=cdn.example.com,sni=tj.example.com,skip-cert-verify=true,udp=true,tls-cert-sha256=` + certSHA256 + `
Hysteria2 = Hysteria2,hy.example.com,443,"hy2pass",sni=hy.example.com,skip-cert-verify=true,salamander-password=obfspw,server-ports="20000:20100",hop-interval=30,download-bandwidth=100,fast-open=true,tls-profile=default
HTTP = http,hp.example.com,8080,user,"pass"
HTTPS = https,hps.example.com,443,user,"pass",tls-name=hps.example.com,skip-cert-verify=true
SOCKS5 = socks5,s5.example.com,1080,user,"pass",over-tls=true,sni=s5.example.com,udp=true
AnyTLS = AnyTLS,at.example.com,443,"anypass",sni=at.example.com,idle-session-timeout=60,max-stream-count=4,udp=true,tls-profile=chrome
WG = WireGuard,interface-ip=10.0.0.2,interface-ipv6=fd00::2,private-key="` + wgKey + `",mtu=1280,keepalive=25,peers=[{public-key="` + wgPeerKey + `",preshared-key="` + wgPSK + `",allowed-ips="0.0.0.0/0,::/0",endpoint=wg.example.com:51820,reserved=[1,2,3]}]
VLESS WS Pinned = VLESS,vp.example.com,443,"` + testUUID + `",transport=ws,over-tls=true,tls-pubkey-sha256=abcd
Odd = Trojan,tj.example.com,443,"pw",transport=xhttp
Gone = Shadowsocks,ss.example.com,8388,aes-128-gcm,""
[Rule]
FINAL,SS
`

func TestLoon(t *testing.T) {
	r, err := ParsePasted(loonLines)
	if err != nil || r.Format != Loon {
		t.Fatalf("%v %v", r.Format, err)
	}
	nodes := nodesByName(t, r.Nodes)
	if len(r.Nodes) != 15 {
		t.Errorf("%d nodes: %v", len(r.Nodes), keys(nodes))
	}
	expect(t, nodes, "SS", map[string]string{"type": "ss", "cipher": "aes-128-gcm", "password": "pw==", "plugin": "obfs",
		"plugin-opts.mode": "tls", "plugin-opts.host": "cdn.example.com", "udp": "true", "tfo": "<none>", "client-fingerprint": "<none>"})
	expect(t, nodes, "SS STLS", map[string]string{"plugin": "shadow-tls", "plugin-opts.version": "3", "plugin-opts.host": "www.example.org",
		"plugin-opts.skip-cert-verify": "true", "client-fingerprint": "chrome"})
	expect(t, nodes, "SSR", map[string]string{"type": "ssr", "cipher": "aes-256-cfb", "protocol": "auth_aes128_md5", "protocol-param": "100:abc",
		"obfs": "tls1.2_ticket_auth", "obfs-param": "cdn.example.com"})
	expect(t, nodes, "VMess", map[string]string{"type": "vmess", "uuid": testUUID, "cipher": "auto", "network": "ws", "ws-opts.path": "/ws",
		"ws-opts.headers.Host": "cdn.example.com", "tls": "true", "servername": "cdn.example.com", "udp": "true"})
	expect(t, nodes, "VMess HTTP", map[string]string{"network": "http", "http-opts.path": `["/p"]`, "http-opts.headers.Host": `["a.example.com"]`, "tls": "<none>"})
	expect(t, nodes, "VLESS Reality", map[string]string{"type": "vless", "flow": "xtls-rprx-vision", "tls": "true", "servername": "www.example.org",
		"reality-opts": `{"public-key":"` + realityKey + `","short-id":"` + realitySID + `"}`, "udp": "true", "client-fingerprint": "safari"})
	expect(t, nodes, "VLESS Reality PQ", map[string]string{"reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`, "client-fingerprint": "chrome"})
	expect(t, nodes, "VLESS gRPC", map[string]string{"network": "grpc", "grpc-opts.grpc-service-name": "gsvc"})
	expect(t, nodes, "Trojan", map[string]string{"type": "trojan", "password": "trojanpass", "network": "ws", "ws-opts.headers.Host": "cdn.example.com",
		"sni": "tj.example.com", "skip-cert-verify": "true", "fingerprint": certSHA256, "udp": "true"})
	expect(t, nodes, "Hysteria2", map[string]string{"type": "hysteria2", "password": "hy2pass", "obfs": "salamander", "obfs-password": "obfspw",
		"ports": "20000-20100", "hop-interval": "30", "down": "100 Mbps", "skip-cert-verify": "true", "tfo": "true"})
	expect(t, nodes, "HTTP", map[string]string{"type": "http", "username": "user", "password": "pass", "tls": "<none>"})
	expect(t, nodes, "HTTPS", map[string]string{"type": "http", "tls": "true", "sni": "hps.example.com", "skip-cert-verify": "true"})
	expect(t, nodes, "SOCKS5", map[string]string{"type": "socks5", "tls": "true", "udp": "true", "username": "user"})
	expect(t, nodes, "AnyTLS", map[string]string{"type": "anytls", "password": "anypass", "idle-session-timeout": "60", "udp": "true",
		"client-fingerprint": "chrome"})
	expect(t, nodes, "WG", map[string]string{"type": "wireguard", "ip": "10.0.0.2", "ipv6": "fd00::2", "private-key": wgKey, "public-key": wgPeerKey,
		"pre-shared-key": wgPSK, "reserved": "[1,2,3]", "server": "wg.example.com", "persistent-keepalive": "25"})
	wantSkipped(t, r, "VLESS WS Pinned", "暂不支持 tls-pubkey-sha256")
	wantSkipped(t, r, "Odd", "暂不支持 trojan 的 xhttp")
	wantSkipped(t, r, "Gone", "缺少密码")
}

var quanxLines = `[server_local]
shadowsocks=ss.example.com:8388, method=chacha20-ietf-poly1305, password=pw, obfs=http, obfs-host=cdn.example.com, obfs-uri=/res, fast-open=false, udp-relay=true, server_check_url=http://www.apple.com/generate_204, tag=QX SS Obfs
shadowsocks=ss.example.com:443, method=aes-128-gcm, password=pw, obfs=wss, obfs-host=cdn.example.com, obfs-uri=/ws, tls-verification=true, tls13=true, tag=QX SS WSS
shadowsocks=ssr.example.com:443, method=aes-256-cfb, password=pw, ssr-protocol=auth_chain_b, ssr-protocol-param=def, obfs=tls1.2_ticket_fastauth, obfs-host=apple.com, tag=QX SSR
shadowsocks=uot.example.com:80, method=2022-blake3-aes-128-gcm, password=` + ss2022Key + `, udp-relay=true, udp-over-tcp=sp.v2, tag=QX SS UoT
shadowsocks=old.example.com:80, method=chacha20-ietf, password=pw, udp-relay=true, udp-over-tcp=true, tag=QX SS Old UoT
shadowsocks=old.example.com:81, method=chacha20-ietf, password=pw, ssr-protocol=origin, udp-relay=true, udp-over-tcp=true, tag=QX SSR UoT
vmess=vm.example.com:443, method=chacha20-poly1305, password=` + testUUID + `, obfs=wss, obfs-host=cdn.example.com, obfs-uri=/ws, tls-verification=true, aead=false, fast-open=true, tag=🇭🇰 QX VMess, WSS
vmess=vm2.example.com:443, method=none, password=` + testUUID + `, obfs=over-tls, obfs-host=vm2.example.com, tls-verification=false, tag=QX VMess TLS
vmess=vm3.example.com:80, method=none, password=` + testUUID + `, obfs=http, obfs-host=a.example.com, obfs-uri=/p, tag=QX VMess HTTP
vless=vl.example.com:443, method=none, password=` + testUUID + `, obfs=over-tls, obfs-host=apple.com, reality-base64-pubkey=` + realityKey + `, reality-hex-shortid=` + realitySID + `, vless-flow=xtls-rprx-vision, tag=QX VLESS Reality
trojan=tj.example.com:443, password=pw, over-tls=true, tls-host=tj.example.com, tls-verification=true, tls-cert-sha256=` + certSHA256 + `, tls-alpn=02683208687474702f312e31, tag=QX Trojan
trojan=tj2.example.com:443, password=pw, obfs=wss, obfs-host=cdn.example.com, obfs-uri=/path, udp-relay=true, tag=QX Trojan WSS
http=hp.example.com:443, username=name, password=pwd, over-tls=true, tls-host=hp.example.com, tls-verification=true, tag=QX HTTPS
socks5=s5.example.com:1080, username=name, password=pwd, udp-relay=true, tag=QX SOCKS5
anytls=at.example.com:443, password=pw, over-tls=true, tls-host=at.example.com, tls-verification=at.example.com, tag=QX AnyTLS
trojan=tj3.example.com:443, password=pw, over-tls=true, tls-host=front.example.com, tls-verification=back.example.com, tag=QX Trojan Fronted
hysteria2=hy.example.com:443, password=pw, tls-host=hy.example.com, tls-verification=true, download-bandwidth=100, salamander-password=obfs, port-hopping=20000-30000, port-hopping-interval=30, tag=QX Hy2
hysteria2=hy.example.com:443, password=pw, port-hopping = 443, 20000-30000,40000, udp-relay=true, tag=QX Hy2, Ports
shadowsocks=bad.example.com:443, method=aes-128-gcm, password=pw, obfs=over-tls, tag=QX SS TLS
shadowsocks=pin.example.com:443, method=aes-128-gcm, password=pw, obfs=wss, tls-pubkey-sha256=` + pubKeySHA25 + `, tag=QX SS Pin
hysteria2=gk.example.com:443, password=pw, gecko-password=k, tag=QX Gecko
mieru=mi.example.com:443, username=name, password=pwd, udp-relay=true, udp-over-tcp=true, tag=QX Mieru
mieru=mi.example.com:443, username=name, password=pwd, over-tls=true, tls-host=mi.example.com, tag=QX Mieru TLS
[filter_local]
final, proxy
`

func TestQuantumultX(t *testing.T) {
	r, err := Parse([]byte(quanxLines))
	if err != nil || r.Format != QuanX {
		t.Fatalf("%v %v", r.Format, err)
	}
	nodes := nodesByName(t, r.Nodes)
	if len(r.Nodes) != 20 {
		t.Errorf("%d nodes: %v", len(r.Nodes), keys(nodes))
	}
	expect(t, nodes, "QX SS Obfs", map[string]string{"type": "ss", "server": "ss.example.com", "port": "8388", "plugin": "obfs",
		"plugin-opts.mode": "http", "plugin-opts.host": "cdn.example.com", "udp": "true", "tfo": "<none>"})
	expect(t, nodes, "QX SS WSS", map[string]string{"plugin": "v2ray-plugin", "plugin-opts.mode": "websocket", "plugin-opts.tls": "true",
		"plugin-opts.host": "cdn.example.com", "plugin-opts.path": "/ws", "plugin-opts.mux": "false", "plugin-opts.skip-cert-verify": "<none>"})
	expect(t, nodes, "QX SSR", map[string]string{"type": "ssr", "protocol": "auth_chain_b", "protocol-param": "def",
		"obfs": "tls1.2_ticket_fastauth", "obfs-param": "apple.com"})
	expect(t, nodes, "QX SS UoT", map[string]string{"udp-over-tcp": "true", "udp-over-tcp-version": "2", "udp": "true"})
	expect(t, nodes, "QX SS Old UoT", map[string]string{"type": "ss", "udp-over-tcp": "<none>", "udp": "true"})
	expect(t, nodes, "QX SSR UoT", map[string]string{"type": "ssr", "udp-over-tcp": "<none>", "udp": "true"})
	expect(t, nodes, "🇭🇰 QX VMess, WSS", map[string]string{"type": "vmess", "uuid": testUUID, "cipher": "chacha20-poly1305", "tls": "true",
		"servername": "cdn.example.com", "network": "ws", "ws-opts.path": "/ws", "ws-opts.headers.Host": "cdn.example.com", "tfo": "true",
		"skip-cert-verify": "<none>"})
	expect(t, nodes, "QX VMess TLS", map[string]string{"tls": "true", "servername": "vm2.example.com", "skip-cert-verify": "true", "network": "<none>"})
	expect(t, nodes, "QX VMess HTTP", map[string]string{"network": "http", "http-opts.path": `["/p"]`, "http-opts.headers.Host": `["a.example.com"]`})
	expect(t, nodes, "QX VLESS Reality", map[string]string{"type": "vless", "flow": "xtls-rprx-vision", "reality-opts.public-key": realityKey,
		"reality-opts.short-id": realitySID, "servername": "apple.com", "tls": "true"})
	expect(t, nodes, "QX Trojan", map[string]string{"type": "trojan", "sni": "tj.example.com", "fingerprint": certSHA256, "alpn": `["h2","http/1.1"]`})
	expect(t, nodes, "QX Trojan WSS", map[string]string{"network": "ws", "ws-opts.path": "/path", "ws-opts.headers.Host": "cdn.example.com",
		"sni": "cdn.example.com", "skip-cert-verify": "true", "udp": "true"})
	expect(t, nodes, "QX HTTPS", map[string]string{"type": "http", "tls": "true", "sni": "hp.example.com", "username": "name"})
	expect(t, nodes, "QX SOCKS5", map[string]string{"type": "socks5", "udp": "true", "password": "pwd"})
	expect(t, nodes, "QX AnyTLS", map[string]string{"type": "anytls", "sni": "at.example.com", "password": "pw",
		"skip-cert-verify": "<none>", "name-cert-verify": "<none>"})
	expect(t, nodes, "QX Trojan Fronted", map[string]string{"sni": "front.example.com", "name-cert-verify": "back.example.com",
		"skip-cert-verify": "<none>"})
	expect(t, nodes, "QX Hy2", map[string]string{"type": "hysteria2", "down": "100 Mbps", "obfs": "salamander", "obfs-password": "obfs",
		"ports": "20000-30000", "hop-interval": "30", "sni": "hy.example.com"})
	expect(t, nodes, "QX Hy2, Ports", map[string]string{"port": "443", "ports": "443,20000-30000,40000"})
	expect(t, nodes, "QX Gecko", map[string]string{"obfs": "gecko", "obfs-password": "k"})
	wantSkipped(t, r, "QX SS TLS", "暂不支持 obfs 模式 over-tls")
	wantSkipped(t, r, "QX SS Pin", "暂不支持 tls-pubkey-sha256")
	expect(t, nodes, "QX Mieru", map[string]string{"type": "mieru", "transport": "TCP", "username": "name", "password": "pwd", "udp": "true"})
	wantSkipped(t, r, "QX Mieru TLS", "暂不支持 TLS 上的 mieru")
}

var singboxConfig = `{
  "log": {"level": "info"},
  "outbounds": [
    {"type": "selector", "tag": "proxy", "outbounds": ["sb-ss"]},
    {"type": "urltest", "tag": "auto", "outbounds": ["sb-ss"]},
    {"type": "direct", "tag": "direct"},
    {"type": "block", "tag": "block"},
    {"type": "dns", "tag": "dns-out"},
    {"type": "shadowsocks", "tag": "sb-ss", "server": "ss.example.com", "server_port": 8388, "method": "chacha20-ietf-poly1305",
     "password": "pw", "plugin": "obfs-local", "plugin_opts": "obfs=http;obfs-host=cdn.example.com", "tcp_fast_open": true,
     "udp_over_tcp": {"enabled": true, "version": 2}},
    {"type": "shadowsocks", "tag": "sb-ss-stls", "method": "2022-blake3-aes-128-gcm", "password": "` + ss2022Key + `", "detour": "stls"},
    {"type": "shadowtls", "tag": "stls", "server": "st.example.com", "server_port": 443, "version": 3, "password": "stpass",
     "tls": {"enabled": true, "server_name": "www.example.org", "utls": {"enabled": true, "fingerprint": "chrome"}}},
    {"type": "shadowsocks", "tag": "sb-ss-stls-1", "method": "aes-128-gcm", "password": "x", "detour": "stls-1", "bind_interface": "eth9",
     "udp_over_tcp": true},
    {"type": "shadowtls", "tag": "stls-1", "server": "st1.example.com", "server_port": 443, "detour": "sb-ss", "tcp_fast_open": true,
     "tls": {"enabled": true}},
    {"type": "shadowtls", "tag": "lonely-stls", "server": "x.example.com", "server_port": 443, "version": 3, "password": "p",
     "tls": {"enabled": true, "server_name": "www.example.org"}},
    {"type": "vmess", "tag": "sb-vmess", "server": "vm.example.com", "server_port": 443, "uuid": "` + testUUID + `", "security": "auto",
     "alter_id": 0, "packet_encoding": "xudp", "detour": "sb-ss",
     "tls": {"enabled": true, "server_name": "cdn.example.com", "insecure": false, "alpn": ["h2", "http/1.1"], "min_version": "1.2"},
     "transport": {"type": "ws", "path": "/ws", "headers": {"Host": "cdn.example.com"}, "max_early_data": 2048,
                   "early_data_header_name": "Sec-WebSocket-Protocol"},
     "multiplex": {"enabled": true, "protocol": "smux", "max_connections": 4, "padding": true,
                   "brutal": {"enabled": true, "up_mbps": 50, "down_mbps": 100}}},
    {"type": "vless", "tag": "sb-vless", "server": "vl.example.com", "server_port": 443, "uuid": "` + testUUID + `", "flow": "xtls-rprx-vision",
     "tls": {"enabled": true, "server_name": "www.example.org", "utls": {"enabled": true, "fingerprint": "chrome"},
             "reality": {"enabled": true, "public_key": "` + realityKey + `", "short_id": "` + realitySID + `"}}},
    {"type": "vless", "tag": "sb-vless-h2", "server": "vh.example.com", "server_port": 443, "uuid": "` + testUUID + `",
     "network": "tcp", "multiplex": {"enabled": false, "protocol": "smux"},
     "tls": {"enabled": true, "server_name": "vh.example.com", "utls": {"enabled": false, "fingerprint": "chrome"},
             "reality": {"enabled": false, "public_key": "x"}},
     "transport": {"type": "http", "host": ["a.example.com"], "path": "/h2", "method": "GET"}},
    {"type": "vless", "tag": "sb-vless-grpc", "server": "vg.example.com", "server_port": 443, "uuid": "` + testUUID + `",
     "tls": {"enabled": true}, "transport": {"type": "grpc", "service_name": "gsvc"}},
    {"type": "trojan", "tag": "sb-trojan", "server": "tj.example.com", "server_port": 443, "password": "trojanpass",
     "tls": {"enabled": true, "server_name": "tj.example.com"}, "transport": {"type": "httpupgrade", "host": "cdn.example.com", "path": "/up"}},
    {"type": "http", "tag": "sb-http", "server": "hp.example.com", "server_port": 8443, "username": "user", "password": "pass",
     "tls": {"enabled": true, "server_name": "hp.example.com", "insecure": true}},
    {"type": "socks", "tag": "sb-socks", "server": "s5.example.com", "server_port": 1080, "version": "5", "username": "u", "password": "p",
     "udp_over_tcp": false},
    {"type": "hysteria", "tag": "sb-hy", "server": "hy.example.com", "server_port": 443, "up_mbps": 50, "down_mbps": 100,
     "auth_str": "secret", "obfs": "obfskey", "tls": {"enabled": true, "server_name": "hy.example.com", "alpn": ["h3"]}},
    {"type": "hysteria2", "tag": "sb-hy2", "server": "h2.example.com", "server_port": 443, "up_mbps": 50, "down_mbps": 100,
     "password": "hy2pass", "obfs": {"type": "salamander", "password": "obfspw"}, "server_ports": ["20000:30000"], "hop_interval": "30s",
     "tls": {"enabled": true, "server_name": "h2.example.com", "alpn": ["h3"]}},
    {"type": "tuic", "tag": "sb-tuic", "server": "tu.example.com", "server_port": 443, "uuid": "` + testUUID + `", "password": "tuicpass",
     "congestion_control": "bbr", "udp_relay_mode": "native", "zero_rtt_handshake": true, "heartbeat": "10s",
     "tls": {"enabled": true, "server_name": "tu.example.com", "alpn": ["h3"], "disable_sni": true,
             "client_certificate": ` + inJSON(strings.Split(clientCert, "\n")) + `, "client_key": ` + inJSON(clientKey) + `}},
    {"type": "anytls", "tag": "sb-anytls", "server": "at.example.com", "server_port": 443, "password": "anypass",
     "idle_session_check_interval": "30s", "idle_session_timeout": "1m", "min_idle_session": 2,
     "domain_resolver": {"server": "dns", "strategy": "prefer_ipv4"},
     "tls": {"enabled": true, "server_name": "at.example.com"}},
    {"type": "naive", "tag": "sb-naive", "server": "nv.example.com", "server_port": 443, "username": "user", "password": "pass",
     "insecure_concurrency": 2, "extra_headers": {"x-b": "2", "X-A": ["1"]}, "udp_over_tcp": true, "quic": true,
     "quic_congestion_control": "bbr2", "quic_session_receive_window": "8MB", "stream_receive_window": 1024,
     "tls": {"enabled": true, "server_name": "sni.example.com", "certificate": ` + inJSON(strings.Split(clientCert, "\n")) + `,
             "ech": {"enabled": true, "query_server_name": "ech.example.com"}}},
    {"type": "naive", "tag": "sb-naive-tcp", "server": "nv.example.com", "server_port": 443, "tls": {"enabled": true}},
    {"type": "shadowsocksr", "tag": "sb-ssr", "server": "ssr.example.com", "server_port": 8389, "method": "aes-256-cfb", "password": "pw",
     "obfs": "tls1.2_ticket_auth", "obfs_param": "cdn.example.com", "protocol": "auth_aes128_md5", "protocol_param": "100:abc"},
    {"type": "wireguard", "tag": "sb-wg-old", "server": "wg.example.com", "server_port": 51820, "local_address": ["10.0.0.2/32", "fd00::2/128"],
     "private_key": "` + wgKey + `", "peer_public_key": "` + wgPeerKey + `", "pre_shared_key": "` + wgPSK + `", "reserved": [1, 2, 3], "mtu": 1280},
    {"type": "hysteria2", "tag": "sb-gecko", "server": "h2.example.com", "server_ports": ["1000:2000", "3000:3000"], "hop_interval": "15s",
     "hop_interval_max": "30s", "obfs": {"type": "gecko", "password": "obfspw", "min_packet_size": 600, "max_packet_size": 1100},
     "bbr_profile": "aggressive", "disable_chrome_parrot": true, "tls": {"enabled": true}},
    {"type": "snell", "tag": "sb-snell", "server": "sn.example.com", "server_port": 443, "version": 4, "psk": "psk", "obfs_mode": "http",
     "obfs_host": "cdn.example.com", "reuse": true, "network": "tcp"},
    {"type": "snell", "tag": "sb-snell-6", "server": "sn.example.com", "server_port": 443, "version": 6, "psk": "twelve bytes", "userkey": "u",
     "mode": "unshaped", "domain_resolver": "dns"},
    {"type": "snell", "tag": "sb-snell-stls", "version": 4, "psk": "psk", "detour": "stls-2"},
    {"type": "shadowtls", "tag": "stls-2", "server": "st.example.com", "server_port": 443, "version": 3, "password": "stpass",
     "tls": {"enabled": true, "server_name": "www.example.org"}},
    {"type": "snell", "tag": "sb-snell-both", "version": 4, "psk": "psk", "obfs_mode": "http", "detour": "stls-2"},
    {"type": "ssh", "tag": "sb-ssh", "server": "ssh.example.com", "private_key": ` + inJSON(strings.Split(clientKey, "\n")) + `,
     "host_key": ` + inJSON(hostKey) + `, "host_key_algorithms": ["ssh-ed25519"], "client_version": "SSH-2.0-OpenSSH_9.9"},
    {"type": "vmess", "tag": "sb-quic", "server": "q.example.com", "server_port": 443, "uuid": "` + testUUID + `",
     "tls": {"enabled": true}, "transport": {"type": "quic"}},
    {"type": "vless", "tag": "sb-fragment", "server": "f.example.com", "server_port": 443, "uuid": "` + testUUID + `",
     "tls": {"enabled": true, "fragment": true, "record_fragment": true, "fragment_fallback_delay": "500ms"}},
    {"type": "vless", "tag": "sb-key-pin", "server": "f.example.com", "server_port": 443, "uuid": "` + testUUID + `",
     "tls": {"enabled": true, "certificate_public_key_sha256": ["` + pubKeySHA25 + `"]}},
    {"type": "trojan", "tag": "sb-notls", "server": "n.example.com", "server_port": 443, "password": "p"},
    {"type": "vmess", "tag": "sb-lost-detour", "server": "d.example.com", "server_port": 443, "uuid": "` + testUUID + `", "detour": "nowhere"}
  ],
  "endpoints": [
    {"type": "wireguard", "tag": "sb-wg", "address": ["10.0.0.2/32"], "private_key": "` + wgKey + `", "mtu": 1408,
     "peers": [{"address": "wg1.example.com", "port": 51820, "public_key": "` + wgPeerKey + `", "allowed_ips": ["0.0.0.0/0"], "reserved": [4, 5, 6]},
               {"address": "wg2.example.com", "port": 51821, "public_key": "` + wgPeerKey + `", "allowed_ips": ["10.1.0.0/16"], "persistent_keepalive_interval": 25}]},
    {"type": "tailscale", "tag": "sb-tailscale", "state_directory": "ts", "auth_key": "tskey-auth-x", "control_url": "https://head.example.com",
     "ephemeral": true, "hostname": "mio", "exit_node": "exit", "exit_node_allow_lan_access": true, "advertise_tags": ["tag:a"], "udp_timeout": "5m"},
    {"type": "tailscale", "tag": "sb-tailscale-routes", "accept_routes": true, "advertise_routes": ["10.0.0.0/8"]},
    {"type": "openvpn-client", "tag": "sb-openvpn", "server": "ov.example.com", "server_port": 1194, "network": "tcp", "username": "user",
     "password": "pass", "data_ciphers": ["AES-128-GCM"], "auth": "SHA256", "mtu": 1400, "compression_lzo": "yes", "ping_interval": "10s", "ping_restart": "1m",
     "topology": "subnet", "tls": {"certificate": ` + inJSON(strings.Split(clientCert, "\n")) + `, "client_certificate": ` + inJSON(strings.Split(clientCert, "\n")) + `,
             "client_key": ` + inJSON(clientKey) + `, "version_min": "1.2",
             "control_wrap": {"type": "tls_auth", "key": ` + inJSON(strings.Split(strings.TrimSpace(staticText), "\n")) + `, "direction": "client"}}},
    {"type": "openvpn-client", "tag": "sb-openvpn-little", "servers": [{"server": "ov.example.com", "server_port": 1195}], "username": "user",
     "data_ciphers_fallback": "AES-256-CBC", "tls": {"certificate": ` + inJSON(clientCert) + `}},
    {"type": "openvpn-client", "tag": "sb-openvpn-many", "servers": [{"server": "a.example.com"}, {"server": "b.example.com"}],
     "tls": {"certificate": ` + inJSON(clientCert) + `}},
    {"type": "openvpn-client", "tag": "sb-openvpn-static", "server": "a.example.com", "server_port": 1194, "mode": "static_key"},
    {"type": "openconnect", "tag": "sb-openconnect", "server": "a.example.com"}
  ]
}`

func TestSingBox(t *testing.T) {
	r, err := ParsePasted(singboxConfig)
	if err != nil || r.Format != SingBox {
		t.Fatalf("%v %v", r.Format, err)
	}
	nodes := nodesByName(t, r.Nodes)
	if len(r.Nodes) != 28 {
		t.Errorf("%d nodes: %v", len(r.Nodes), keys(nodes))
	}
	expect(t, nodes, "sb-ss", map[string]string{"type": "ss", "plugin": "obfs", "plugin-opts.mode": "http", "plugin-opts.host": "cdn.example.com",
		"tfo": "true", "udp": "true", "udp-over-tcp": "true", "udp-over-tcp-version": "2"})
	expect(t, nodes, "sb-ss-stls", map[string]string{"server": "st.example.com", "port": "443", "plugin": "shadow-tls", "plugin-opts.version": "3",
		"plugin-opts.host": "www.example.org", "plugin-opts.password": "stpass", "client-fingerprint": "chrome", "cipher": "2022-blake3-aes-128-gcm",
		"udp": "<none>"})
	expect(t, nodes, "sb-ss-stls-1", map[string]string{"udp": "true", "udp-over-tcp": "true", "server": "st1.example.com", "plugin-opts": `{"host":"st1.example.com","version":1}`,
		"dialer-proxy": "sb-ss", "tfo": "true", "interface-name": "<none>"})
	expect(t, nodes, "sb-vmess", map[string]string{"type": "vmess", "tls": "true", "servername": "cdn.example.com", "alpn": `["http/1.1"]`,
		"network": "ws", "ws-opts.path": "/ws", "ws-opts.headers.Host": "cdn.example.com", "ws-opts.max-early-data": "2048",
		"ws-opts.early-data-header-name": "Sec-WebSocket-Protocol", "smux.enabled": "true", "smux.protocol": "smux", "smux.padding": "true",
		"smux.max-connections": "4", "smux.brutal-opts.up": "50 Mbps", "xudp": "true", "dialer-proxy": "sb-ss", "udp": "true"})
	expect(t, nodes, "sb-vless", map[string]string{"flow": "xtls-rprx-vision", "client-fingerprint": "chrome", "reality-opts.public-key": realityKey,
		"reality-opts.short-id": realitySID, "servername": "www.example.org"})
	expect(t, nodes, "sb-vless-h2", map[string]string{"network": "h2", "h2-opts.host": `["a.example.com"]`, "h2-opts.path": "/h2", "udp": "<none>",
		"smux": "<none>", "client-fingerprint": "<none>", "reality-opts": "<none>"})
	expect(t, nodes, "sb-vless-grpc", map[string]string{"network": "grpc", "grpc-opts.grpc-service-name": "gsvc"})
	expect(t, nodes, "sb-trojan", map[string]string{"network": "ws", "ws-opts.v2ray-http-upgrade": "true", "ws-opts.path": "/up",
		"ws-opts.headers.Host": "cdn.example.com", "sni": "tj.example.com"})
	expect(t, nodes, "sb-http", map[string]string{"type": "http", "tls": "true", "skip-cert-verify": "true", "username": "user"})
	expect(t, nodes, "sb-socks", map[string]string{"type": "socks5", "username": "u", "udp": "true"})
	expect(t, nodes, "sb-hy", map[string]string{"type": "hysteria", "up": "50 Mbps", "down": "100 Mbps", "auth-str": "secret", "obfs": "obfskey",
		"sni": "hy.example.com", "alpn": `["h3"]`})
	expect(t, nodes, "sb-hy2", map[string]string{"type": "hysteria2", "up": "50 Mbps", "down": "100 Mbps", "obfs": "salamander",
		"obfs-password": "obfspw", "ports": "20000-30000", "hop-interval": "30", "password": "hy2pass"})
	expect(t, nodes, "sb-tuic", map[string]string{"type": "tuic", "uuid": testUUID, "congestion-controller": "bbr", "udp-relay-mode": "native",
		"reduce-rtt": "true", "heartbeat-interval": "10000", "alpn": `["h3"]`, "disable-sni": "true", "certificate": clientCert, "private-key": clientKey})
	expect(t, nodes, "sb-anytls", map[string]string{"type": "anytls", "idle-session-check-interval": "30", "idle-session-timeout": "60", "min-idle-session": "2",
		"ip-version": "ipv4-prefer"})
	expect(t, nodes, "sb-naive", map[string]string{"type": "naive", "protocol": "quic", "username": "user", "password": "pass", "sni": "sni.example.com",
		"insecure-concurrency": "2", "extra-headers": "X-A: 1\r\nX-B: 2", "udp": "true", "udp-over-tcp": "true", "udp-over-tcp-version": "2",
		"ca": clientCert, "ech-opts": `{"enable":true,"query-server-name":"ech.example.com"}`})
	expect(t, nodes, "sb-naive-tcp", map[string]string{"protocol": "<none>", "username": "<none>", "udp": "<none>", "udp-over-tcp": "<none>"})
	expect(t, nodes, "sb-gecko", map[string]string{"port": "<none>", "ports": "1000-2000,3000", "hop-interval": "15-30", "obfs": "gecko",
		"obfs-min-packet-size": "600", "obfs-max-packet-size": "1100", "bbr-profile": "aggressive"})
	expect(t, nodes, "sb-snell", map[string]string{"type": "snell", "version": "4", "psk": "psk", "obfs-opts": `{"host":"cdn.example.com","mode":"http"}`,
		"reuse": "true", "udp": "<none>"})
	expect(t, nodes, "sb-snell-6", map[string]string{"version": "6", "userkey": "u", "mode": "unshaped", "udp": "true", "ip-version": "<none>"})
	expect(t, nodes, "sb-snell-stls", map[string]string{"server": "st.example.com", "port": "443", "dialer-proxy": "<none>",
		"obfs-opts": `{"host":"www.example.org","mode":"shadow-tls","password":"stpass","version":3}`})
	expect(t, nodes, "sb-ssh", map[string]string{"type": "ssh", "port": "22", "username": "root", "private-key": clientKey,
		"host-key": inJSON([]string{hostKey}), "host-key-algorithms": `["ssh-ed25519"]`})
	expect(t, nodes, "sb-ssr", map[string]string{"type": "ssr", "protocol": "auth_aes128_md5", "obfs-param": "cdn.example.com"})
	expect(t, nodes, "sb-wg-old", map[string]string{"type": "wireguard", "ip": "10.0.0.2", "ipv6": "fd00::2", "public-key": wgPeerKey,
		"reserved": "[1,2,3]", "server": "wg.example.com"})
	expect(t, nodes, "sb-wg", map[string]string{"type": "wireguard", "ip": "10.0.0.2", "server": "wg1.example.com", "persistent-keepalive": "25",
		"peers": `[{"allowed-ips":["0.0.0.0/0"],"port":51820,"public-key":"` + wgPeerKey + `","reserved":[4,5,6],"server":"wg1.example.com"},` +
			`{"allowed-ips":["10.1.0.0/16"],"port":51821,"public-key":"` + wgPeerKey + `","server":"wg2.example.com"}]`})
	expect(t, nodes, "sb-tailscale", map[string]string{"type": "tailscale", "state-dir": "ts", "auth-key": "tskey-auth-x", "hostname": "mio",
		"control-url": "https://head.example.com", "ephemeral": "true", "accept-routes": "false", "exit-node": "exit",
		"exit-node-allow-lan-access": "true", "advertise-tags": `["tag:a"]`, "udp": "true", "server": "<none>"})
	expect(t, nodes, "sb-openvpn", map[string]string{"type": "openvpn", "server": "ov.example.com", "port": "1194", "proto": "tcp", "username": "user",
		"password": "pass", "data-ciphers": `["AES-128-GCM"]`, "auth": "SHA256", "mtu": "1400", "comp-lzo": "adaptive", "ping": "10", "ping-restart": "60",
		"cert": clientCert, "key": clientKey, "tls-auth": staticText, "key-direction": "1"})
	expect(t, nodes, "sb-openvpn-little", map[string]string{"port": "1195", "data-ciphers": `["AES-256-GCM","AES-128-GCM","CHACHA20-POLY1305"]`,
		"cipher": "AES-256-CBC", "auth": "SHA1", "comp-lzo": "<none>", "cert": "<none>"})
	wantSkipped(t, r, "sb-tailscale-routes", "暂不支持 advertise_routes")
	wantSkipped(t, r, "sb-openvpn-many", "暂不支持一个 OpenVPN 节点有多个服务器")
	wantSkipped(t, r, "sb-openvpn-static", "暂不支持 OpenVPN 的 static_key 模式")
	wantSkipped(t, r, "sb-openconnect", "openconnect")
	wantSkipped(t, r, "sb-quic", "暂不支持 vmess 的 quic 传输")
	expect(t, nodes, "sb-fragment", map[string]string{"type": "vless", "tls": "true"})
	wantSkipped(t, r, "sb-key-pin", "暂不支持 tls.certificate_public_key_sha256")
	wantSkipped(t, r, "sb-notls", "暂不支持没有 TLS 的 trojan")
	wantSkipped(t, r, "sb-lost-detour", "detour 指向的出站“nowhere”不存在")
	wantSkipped(t, r, "lonely-stls", "未找到使用它的节点")
	wantSkipped(t, r, "sb-snell-both", "暂不支持同时使用插件和 ShadowTLS")
	// What a config is made of besides nodes is no loss.
	if len(r.Skipped) != 10 {
		t.Errorf("skipped %v", reasons(r))
	}
}

// Nodes cannot connect through what is not there. What is a group in the text
// may be one of the profile as well.
func TestLostDialers(t *testing.T) {
	names := func(r Result) []string {
		out := []string{}
		for _, n := range r.Nodes {
			out = append(out, Str(n["name"])+" "+Str(n["dialer-proxy"]))
		}
		return out
	}
	r, err := Parse([]byte(`{"outbounds": [
		{"type": "selector", "tag": "pick", "outbounds": ["a"]}, {"type": "direct", "tag": "out"}, {"type": "block", "tag": "none"}, {"type": "naive", "tag": "odd"},
		{"type": "socks", "tag": "a", "server": "a.example.com", "server_port": 1080, "detour": "pick"},
		{"type": "socks", "tag": "b", "server": "b.example.com", "server_port": 1080, "detour": "out"},
		{"type": "socks", "tag": "second", "server": "c.example.com", "server_port": 1080, "detour": "first"},
		{"type": "socks", "tag": "first", "server": "d.example.com", "server_port": 1080, "detour": "odd"},
		{"type": "socks", "tag": "nowhere", "server": "e.example.com", "server_port": 1080, "detour": "none"}]}`))
	if want := []string{"a pick", "b "}; err != nil || !slices.Equal(names(r), want) || len(r.Skipped) != 4 {
		t.Errorf("%q, want %q, skipped %v, %v", names(r), want, reasons(r), err)
	}
	wantSkipped(t, r, "second", "前置代理“first”不可用")
	wantSkipped(t, r, "first", "前置代理“odd”不可用")
	wantSkipped(t, r, "nowhere", "detour 指向的出站“none”不是代理")

	const socks = "type: socks5, server: a.example.com, port: 1080"
	r, err = Parse([]byte("proxy-groups:\n  - {name: pick, type: select, proxies: [a]}\nproxies:\n" +
		"  - {name: a, " + socks + ", dialer-proxy: pick}\n  - {name: b, type: ss, server: b.example.com, port: 1, cipher: odd, password: x}\n" +
		"  - {name: c, " + socks + ", dialer-proxy: b}\n  - {name: d, " + socks + ", dialer-proxy: e}\n" +
		"  - {name: e, type: ss}\n  - {name: e, " + socks + "}\n"))
	if want := []string{"a pick", "d e", "e "}; err != nil || !slices.Equal(names(r), want) || len(r.Skipped) != 3 {
		t.Errorf("%q, want %q, skipped %v, %v", names(r), want, reasons(r), err)
	}
	// Pasting only such nodes is pasting nothing.
	if _, err := ParsePasted("[{name: c, " + socks + ", dialer-proxy: b}, {name: b, type: ss}]"); err == nil || !strings.HasPrefix(err.Error(), "没有可用的节点") {
		t.Errorf("pasted: %v", err)
	}
}

func TestSingBoxPasted(t *testing.T) {
	// A single outbound, a list of them, and a config without proxies.
	r, err := ParsePasted(`{"type": "trojan", "tag": "one", "server": "tj.example.com", "server_port": 443, "password": "pw", "tls": {"enabled": true}}`)
	if err != nil || r.Format != SingBox || len(r.Nodes) != 1 {
		t.Fatalf("single: %+v %v", r, err)
	}
	nodesByName(t, r.Nodes)
	r, err = ParsePasted(`[{"type": "socks", "tag": "a", "server": "1.2.3.4", "server_port": 1080}, {"type": "direct", "tag": "d"}]`)
	if err != nil || len(r.Nodes) != 1 || len(r.Skipped) != 0 {
		t.Errorf("list: %+v %v", r, err)
	}
	noProxy := `{"outbounds": [{"type": "selector", "tag": "s", "outbounds": []}, {"type": "direct", "tag": "d"}]}`
	if _, err := ParsePasted(noProxy); err == nil {
		t.Error("config without nodes accepted as paste")
	}
	if r, err := Parse([]byte(noProxy)); err != nil || r.Format != SingBox || len(r.Nodes) != 0 {
		t.Errorf("config without nodes: %+v %v", r, err)
	}
	// Comments and a comma too many are fine in sing-box.
	r, err = ParsePasted(`// mine
{ /* two
of them */ "outbounds": [ # here
  {"type": "socks", "tag": "a // \"b\", ]", "server": "1.2.3.4", "server_port": 1080,}, // the last one
], }`)
	if err != nil || r.Format != SingBox || len(r.Nodes) != 1 || r.Nodes[0]["name"] != `a // "b", ]` {
		t.Errorf("with comments: %+v %v", r, err)
	}
	// Clash written as JSON is still Clash.
	if r, err := Parse([]byte(`{"proxies": [{"name": "a", "type": "direct"}]}`)); err != nil || r.Format != Clash || len(r.Nodes) != 1 {
		t.Errorf("clash json: %+v %v", r, err)
	}
	if r, err := ParsePasted(`{"name": "a", "type": "socks5", "server": "1.1.1.1", "port": 1080}`); err != nil || r.Format != Clash {
		t.Errorf("clash single json: %+v %v", r, err)
	}
	// PHP escapes what YAML cannot read back.
	const escaped = `{"name": "\ud83c\udded\ud83c\uddf0 a\/b", "type": "socks5", "server": "1.1.1.1", "port": 1080, "username": 1.10, "password": "\u0001<&>"}`
	for _, text := range []string{`{"proxies": [` + escaped + `]}`, `[` + escaped + `]`, escaped} {
		r, err := ParsePasted(text)
		if err != nil || r.Format != Clash || len(r.Nodes) != 1 {
			t.Errorf("%s: %+v %v", text, r, err)
			continue
		}
		if n := r.Nodes[0]; n["name"] != "🇭🇰 a/b" || n["port"] != 1080 || n["username"] != "1.10" || n["password"] != "\x01<&>" {
			t.Errorf("%s: %v", text, n)
		}
	}
}

var sip008Servers = `{
  "version": 1,
  "servers": [
    {"id": "1", "remarks": "HK 1", "server": "hk.example.com", "server_port": 8388, "password": "pw", "method": "chacha20-ietf-poly1305"},
    {"id": "2", "remarks": "Obfs", "server": "ob.example.com", "server_port": "8389", "password": "pw", "method": "aes-256-gcm",
     "plugin": "obfs-local", "plugin_opts": "obfs=tls;obfs-host=cdn.example.com"},
    {"id": "3", "remarks": "V2ray", "server": "v2.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm",
     "plugin": "v2ray-plugin", "plugin_opts": "tls;host=cdn.example.com;path=/a\\;b;mux=0"},
    {"id": "4", "remarks": "STLS", "server": "st.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm",
     "plugin": "shadow-tls", "plugin_opts": "host=www.example.org;password=stpass;version=3"},
    {"id": "5", "remarks": "Embedded", "server": "em.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm",
     "plugin": "v2ray-plugin;host=em.example.org"},
    {"id": "6", "remarks": "Kcp", "server": "k.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm", "plugin": "kcptun"},
    {"id": "7", "remarks": "Quic", "server": "q.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm",
     "plugin": "v2ray-plugin", "plugin_opts": "mode=quic"},
    {"id": "8", "remarks": "No password", "server": "n.example.com", "server_port": 443, "method": "aes-128-gcm"},
    {"id": "9", "server": "anon.example.com", "server_port": 443, "password": "pw", "method": "aes-128-gcm"}
  ],
  "bytes_used": 0, "bytes_remaining": 1000000
}`

// What people copy out of a longer list has the comma behind it, and there can be several.
func TestPastedOneAfterAnother(t *testing.T) {
	const (
		clash = `{"name": "a", "type": "socks5", "server": "1.1.1.1", "port": 1080}`
		yaml  = `{name: b, type: http, server: 2.2.2.2, port: 80}`
		box   = "{\n  \"type\": \"shadowsocks\", // HK\n  \"tag\": \"c\",\n  \"server\": \"3.3.3.3\",\n  \"server_port\": 443,\n" +
			"  \"method\": \"aes-128-gcm\",\n  \"password\": \"x\"\n}"
	)
	for text, want := range map[string]string{
		clash + ",":               "a",
		clash + ",\n" + yaml:      "a b",
		clash + "\n" + yaml + ",": "a b",
		clash + "\n\n" + clash:    "a a (2)",
		box + ",":                 "c",
		box + ",\n" + box:         "c c (2)",
		box + "\n" + box + ",\n":  "c c (2)",
	} {
		r, err := ParsePasted(text)
		var names []string
		for _, n := range r.Nodes {
			names = append(names, Str(n["name"]))
		}
		if got := strings.Join(names, " "); err != nil || got != want || len(r.Skipped) > 0 {
			t.Errorf("%s\n got %q, %+v, %v\nwant %q", text, got, r.Skipped, err, want)
		}
	}
	// This only starts like a list.
	r, err := ParsePasted("[1] HK = ss, 1.2.3.4, 443, encrypt-method=aes-128-gcm, password=x")
	if err != nil || r.Format != Surge || len(r.Nodes) != 1 || r.Nodes[0]["name"] != "[1] HK" {
		t.Errorf("a name in brackets: %+v %v", r, err)
	}
}

func TestSIP008(t *testing.T) {
	for name, parse := range map[string]func() (Result, error){
		"parse":  func() (Result, error) { return Parse([]byte(sip008Servers)) },
		"pasted": func() (Result, error) { return ParsePasted(sip008Servers) },
	} {
		r, err := parse()
		if err != nil || r.Format != SIP008 {
			t.Fatalf("%s: %v %v", name, r.Format, err)
		}
		nodes := nodesByName(t, r.Nodes)
		if len(r.Nodes) != 6 {
			t.Errorf("%s: %d nodes: %v", name, len(r.Nodes), keys(nodes))
		}
		expect(t, nodes, "HK 1", map[string]string{"type": "ss", "server": "hk.example.com", "port": "8388", "cipher": "chacha20-ietf-poly1305", "password": "pw", "udp": "true"})
		expect(t, nodes, "Obfs", map[string]string{"port": "8389", "plugin": "obfs", "plugin-opts.mode": "tls", "plugin-opts.host": "cdn.example.com"})
		expect(t, nodes, "V2ray", map[string]string{"plugin": "v2ray-plugin", "plugin-opts.mode": "websocket", "plugin-opts.tls": "true",
			"plugin-opts.host": "cdn.example.com", "plugin-opts.path": "/a;b", "plugin-opts.mux": "false"})
		expect(t, nodes, "STLS", map[string]string{"plugin": "shadow-tls", "plugin-opts.host": "www.example.org", "plugin-opts.password": "stpass",
			"plugin-opts.version": "3"})
		expect(t, nodes, "Embedded", map[string]string{"plugin": "v2ray-plugin", "plugin-opts.host": "em.example.org"})
		expect(t, nodes, "anon.example.com:443", map[string]string{"type": "ss"})
		wantSkipped(t, r, "Kcp", "暂不支持 Shadowsocks 插件 kcptun")
		wantSkipped(t, r, "Quic", "暂不支持 v2ray-plugin 的 quic 模式")
		wantSkipped(t, r, "No password", "缺少密码")
	}
	// One server of ss-local's own config.
	r, err := ParsePasted(`{"server": "1.2.3.4", "server_port": 8388, "password": "pw", "method": "aes-128-gcm"}`)
	if err != nil || r.Format != SIP008 || len(r.Nodes) != 1 {
		t.Errorf("single: %+v %v", r, err)
	}
}

func TestMixedText(t *testing.T) {
	text := strings.Join([]string{
		"# my nodes",
		"ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#HK%2001",
		"Surge SS = ss, ss.example.com, 8388, encrypt-method=aes-128-gcm, password=pw, udp-relay=true",
		`Loon VMess = vmess,vm.example.com,443,auto,"` + testUUID + `",transport=ws,path=/ws,over-tls=true,sni=vm.example.com`,
		"trojan=tj.example.com:443, password=pw, over-tls=true, tls-verification=true, tag=QX Trojan",
		"DIRECT = direct",
		"Loon Odd = Trojan,tj.example.com,443,\"pw\",transport=xhttp",
		"hello there",
		"foo = bar, 1, 2",
		"foo://bar",
	}, "\n")
	r, err := ParsePasted(text)
	if err != nil || len(r.Nodes) != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	nodes := nodesByName(t, r.Nodes)
	expect(t, nodes, "HK 01", map[string]string{"type": "ss"})
	expect(t, nodes, "Surge SS", map[string]string{"type": "ss", "udp": "true"})
	expect(t, nodes, "Loon VMess", map[string]string{"type": "vmess", "network": "ws"})
	expect(t, nodes, "QX Trojan", map[string]string{"type": "trojan"})
	got := map[int]string{}
	for _, s := range r.Skipped {
		got[s.Line] = s.Reason
	}
	for line, want := range map[int]string{7: "暂不支持 trojan 的 xhttp 传输", 8: "不是节点链接", 9: "无法识别的节点类型 bar", 10: "不支持 foo:// 链接"} {
		if !strings.Contains(got[line], want) {
			t.Errorf("line %d: %q, want %q (all: %v)", line, got[line], want, got)
		}
	}
	if len(r.Skipped) != 4 {
		t.Errorf("skipped %v", r.Skipped)
	}
	// Subscriptions can be a Base64 of any of these.
	r, err = Parse([]byte(base64.StdEncoding.EncodeToString([]byte(text))))
	if err != nil || len(r.Nodes) != 4 {
		t.Errorf("base64: %+v %v", r, err)
	}
	// Names that repeat are numbered, not lost.
	r, _ = ParsePasted("a = ss, 1.1.1.1, 1, encrypt-method=aes-128-gcm, password=x\na = ss, 2.2.2.2, 1, encrypt-method=aes-128-gcm, password=x")
	if len(r.Nodes) != 2 || r.Nodes[1]["name"] != "a (2)" {
		t.Errorf("duplicates: %+v", r.Nodes)
	}
	r, _ = Parse([]byte("proxies:\n  - &a {name: a, type: dns}\n  - {name: a, type: dns}\n  - *a\n"))
	if got := fmt.Sprint(r.Nodes); got != "[map[name:a type:dns] map[name:a (2) type:dns] map[name:a (3) type:dns]]" {
		t.Errorf("duplicates in YAML: %s", got)
	}
	var again []Node
	for _, name := range []string{"a", "a", "a (2)", "a", "b", "a (2)", "a (5)", "a"} {
		again = append(again, Node{"name": name})
	}
	uniqueNames(again)
	var names []string
	for _, n := range again {
		names = append(names, Str(n["name"]))
	}
	if want := []string{"a", "a (3)", "a (2)", "a (4)", "b", "a (2) (2)", "a (5)", "a (6)"}; !slices.Equal(names, want) {
		t.Errorf("duplicates with numbers: %q", names)
	}
	// Nothing recognizable still fails, and says what is supported.
	if _, err := Parse([]byte("hello world")); err == nil || err.Error() != "无法识别订阅的格式" {
		t.Errorf("unknown: %v", err)
	}
	if _, err := ParsePasted("hello world"); err == nil || err.Error() != "未识别到节点，请检查内容" {
		t.Errorf("unknown paste: %v", err)
	}
}

func TestLineDetails(t *testing.T) {
	// An ss tag may be written with colons; YAML would read it as a mapping.
	r, err := ParsePasted("shadowsocks=1.2.3.4:8388, method=aes-128-gcm, password=pw, tag=HK: 01")
	if err != nil || len(r.Nodes) != 1 || r.Nodes[0]["name"] != "HK: 01" {
		t.Errorf("tag with colon: %+v %v", r, err)
	}
	// A line without a tag is named after its address.
	r, _ = ParsePasted("http=1.2.3.4:8080")
	if len(r.Nodes) != 1 || r.Nodes[0]["name"] != "1.2.3.4:8080" {
		t.Errorf("no tag: %+v", r)
	}
	// IPv6 servers.
	r, _ = ParsePasted("v6 = ss, 2001:db8::1, 443, encrypt-method=aes-128-gcm, password=x\nshadowsocks=[2001:db8::2]:443, method=aes-128-gcm, password=x, tag=v6b")
	if len(r.Nodes) != 2 || r.Nodes[0]["server"] != "2001:db8::1" || r.Nodes[1]["server"] != "2001:db8::2" {
		t.Errorf("ipv6: %+v %v", r.Nodes, r.Skipped)
	}
	// A Surge node without its WireGuard section is reported, not lost.
	r, _ = ParsePasted("wg = wireguard, section-name=nowhere")
	if len(r.Nodes) != 0 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "[WireGuard nowhere]") {
		t.Errorf("missing section: %+v", r)
	}
}

// Two configs of WireGuard's own apps.
var wireguardConfigs = `# Home
[Interface]
PrivateKey = ` + wgKey + ` # mine
Address = 10.0.0.2/32, fd00::2/128
DNS = 10.0.0.1, corp.example
DNS = 1.1.1.1
MTU = 1380
PostUp = iptables -A FORWARD -i %i -j ACCEPT; echo "[Peer]"

[Peer]
PublicKey = ` + wgPeerKey + `
PresharedKey = ` + wgKey + `
AllowedIPs = 0.0.0.0/0
AllowedIPs = ::/0
Endpoint = [2001:db8::1]:51820
PersistentKeepalive = 25

[interface]
privatekey=` + wgKey + `
address=10.8.0.2/24
Jc = 4
Jmin = 40
Jmax = 70
H1 = 1148540135
I1 = <b 0xc0>

[peer]
publickey=` + wgPeerKey + `
allowedips=10.0.0.0/8
endpoint=a.example.com:51820
[peer]
publickey=` + wgPeerKey + `
allowedips=192.168.0.0/16
endpoint=b.example.com:51821
`

func TestWireGuardConfigs(t *testing.T) {
	r, err := Parse([]byte(wireguardConfigs))
	if err != nil || r.Format != WireGuard || len(r.Nodes) != 2 || len(r.Skipped) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	nodes := map[string]Node{"home": r.Nodes[0], "work": r.Nodes[1]}
	expect(t, nodes, "home", map[string]string{"type": "wireguard", "server": "2001:db8::1", "port": "51820", "private-key": wgKey,
		"public-key": wgPeerKey, "pre-shared-key": wgKey, "ip": "10.0.0.2", "ipv6": "fd00::2", "mtu": "1380", "persistent-keepalive": "25",
		"udp": "true", "remote-dns-resolve": "true", "dns": `["10.0.0.1","1.1.1.1"]`, "allowed-ips": `["0.0.0.0/0","::/0"]`})
	expect(t, nodes, "work", map[string]string{"name": "a.example.com:51820", "server": "a.example.com", "ip": "10.8.0.2/24",
		"amnezia-wg-option.jc": "4", "amnezia-wg-option.h1": "1148540135", "amnezia-wg-option.i1": "<b 0xc0>"})
	if o := r.Nodes[1]["amnezia-wg-option"].(map[string]any); o["version"] != nil {
		t.Errorf("version %v", o["version"])
	}
	three := "[Interface]\nPrivateKey = " + wgKey + "\nAddress = 10.0.0.2\nS1 = 12\nHeaderProtectionKey = " + wgPSK + `
ContentPaddingAddition = 0-32
RekeyAfterTime = 100-120
RekeyTimeout = 5
RejectAfterTime = 180
KeepaliveTimeout = 10
MaxHandshakeAttempts = 18
RandomTrailers = on
DisableCookies = true
[Peer]
PublicKey = ` + wgPeerKey + "\nEndpoint = a.example.com:51820\nPersistentKeepalive = 22-30\n"
	if r, _ := ParsePasted(three); len(r.Nodes) != 1 {
		t.Errorf("version 3: %+v", r)
	} else {
		expect(t, map[string]Node{"three": r.Nodes[0]}, "three", map[string]string{"persistent-keepalive": "22",
			"amnezia-wg-option": `{"content-padding-addition":"0-32","disable-cookies":true,"header-protection-key":"` + wgPSK +
				`","keepalive-timeout":"10","max-handshake-attempts":"18","random-trailers":true,"reject-after-time":"180","rekey-after-time":"100-120","rekey-timeout":"5","s1":12,"version":3}`})
	}
	if peers, _ := r.Nodes[1]["peers"].([]any); len(peers) != 2 || Str(peers[1].(map[string]any)["server"]) != "b.example.com" {
		t.Errorf("peers %v", r.Nodes[1]["peers"])
	}
	for text, want := range map[string]string{
		"[Interface]\nPrivateKey = " + wgKey + "\nAddress = 10.0.0.2\n":                                            "缺少对端（peer）",
		"[Interface]\nPrivateKey = " + wgKey + "\nAddress = 10.0.0.2\n[Peer]\nPublicKey = " + wgPeerKey + "\n":     "WireGuard 对端缺少 Endpoint",
		"[Interface]\nAddress = 10.0.0.2\n[Peer]\nPublicKey = " + wgPeerKey + "\nEndpoint = a.example.com:51820\n": "缺少私钥",
	} {
		if r, _ := ParsePasted(text); len(r.Skipped) != 1 || r.Skipped[0].Reason != want || r.Skipped[0].Line != 1 {
			t.Errorf("%s\n%+v, want %s", text, r, want)
		}
	}
}

func TestFormatLabels(t *testing.T) {
	for f, want := range map[Format]string{Clash: "Mihomo", WireGuard: "WireGuard", Surge: "Surge", SingBox: "sing-box", Loon: "Loon", QuanX: "Quantumult X", SIP008: "SIP008"} {
		if got := f.Label(); got != want {
			t.Errorf("%s: label %q, want %q", f, got, want)
		}
	}
}

// What the readers here write must be nodes Mihomo can start, and they must not
// turn away nodes that it takes.
func TestNodesLoadInMihomo(t *testing.T) {
	mihomotest.Program(t)
	for _, c := range refusedNodes {
		if mihomotest.Check(t, t.TempDir(), []byte("proxies:\n"+checkInProxy(c[0])+"\nrules: ['MATCH,DIRECT']\n")) == nil {
			t.Errorf("Mihomo takes %s", c[0])
		}
	}
	for typ := range types {
		err := mihomotest.Check(t, t.TempDir(), []byte("proxies: [{name: n, type: "+typ+"}]\nrules: ['MATCH,DIRECT']\n"))
		if err != nil && strings.Contains(err.Error(), "unsupport proxy type") {
			t.Errorf("Mihomo has no nodes of type %s", typ)
		}
	}
	var all []Node
	for _, text := range []string{surgeConfig, loonLines, quanxLines, singboxConfig, sip008Servers, wireguardConfigs} {
		r, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, r.Nodes...)
	}
	for _, c := range linkCases {
		nodes, _ := readLink(c.link)
		all = append(all, nodes...)
	}
	for _, c := range acceptedNodes {
		r, _ := ParseList(checkInProxy(c[0]))
		// The file is on no device.
		if !strings.Contains(c[0], "~/.ssh") {
			all = append(all, r.Nodes...)
		}
	}
	uniqueNames(all)
	config, err := yaml.Marshal(map[string]any{"proxies": all, "rules": []string{"MATCH,DIRECT"}})
	if err != nil {
		t.Fatal(err)
	}
	mihomotest.Accepts(t, fmt.Sprintf("%d nodes", len(all)), config)
}
