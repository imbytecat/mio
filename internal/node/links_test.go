package node

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func b64url(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func sha256Of(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// vmessJSON is a link as v2rayN writes it.
func vmessJSON(fields map[string]any) string {
	m := map[string]any{"v": "2", "ps": "n", "add": "vm.example.com", "port": "443", "id": testUUID, "aid": "0", "net": "tcp", "type": "none"}
	maps.Copy(m, fields)
	b, _ := json.Marshal(m)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

// linkCases are links the way apps write them, and what has to come out.
var linkCases = []struct {
	name, link string
	want       map[string]string
}{
	// Shadowsocks
	{"ss with the user in Base64", "ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#HK%2001",
		map[string]string{"name": "HK 01", "type": "ss", "server": "1.2.3.4", "port": "8388", "cipher": "aes-128-gcm", "password": "pass", "udp": "true"}},
	{"ss in plain text", "ss://2022-blake3-aes-128-gcm:" + strings.ReplaceAll(ss2022Key, "=", "%3D") + "@[2001:db8::1]:8388/?uot=1#a+b",
		map[string]string{"name": "a+b", "server": "2001:db8::1", "cipher": "2022-blake3-aes-128-gcm", "password": ss2022Key, "udp-over-tcp": "true"}},
	{"ss all in Base64", "ss://" + b64("aes-256-gcm:p@ss:w/%41@ss.example.com:8388") + "#old",
		map[string]string{"name": "old", "server": "ss.example.com", "cipher": "aes-256-gcm", "password": "p@ss:w/%41"}},
	{"ss of a panel for Xray", "ss://" + b64url("aes-128-gcm:x") + "@ss.example.com:1?type=tcp&security=none&headerType=none#n",
		map[string]string{"name": "n", "plugin": "<none>", "network": "<none>"}},
	{"ss without a name", "ss://" + b64url("AES-128-GCM:x") + "@ss.example.com:1",
		map[string]string{"name": "ss.example.com:1", "cipher": "aes-128-gcm"}},
	{"ss with obfs", "ss://" + b64url("aes-128-gcm:x") + "@ss.example.com:1/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dcdn.example.com%3Bobfs-uri%3D%2F",
		map[string]string{"plugin": "obfs", "plugin-opts": `{"host":"cdn.example.com","mode":"http"}`}},
	{"ss with v2ray-plugin, unescaped", "ss://" + b64url("aes-128-gcm:x") + "@ss.example.com:1?plugin=v2ray-plugin;tls;host=cdn.example.com;path=/a\\;b;mux=0;what=ever#n",
		map[string]string{"plugin": "v2ray-plugin", "plugin-opts.mode": "websocket", "plugin-opts.tls": "true", "plugin-opts.host": "cdn.example.com", "plugin-opts.path": "/a;b", "plugin-opts.mux": "false"}},
	{"ss of Shadowrocket with ShadowTLS", "ss://" + b64("aes-128-gcm:x@ss.example.com:1") + "?remarks=SR%20TLS&shadow-tls=" +
		b64url(`{"version":"3","host":"www.example.org","password":"pw","address":"st.example.com","port":"443"}`),
		map[string]string{"name": "SR TLS", "server": "st.example.com", "port": "443", "plugin": "shadow-tls", "plugin-opts": `{"host":"www.example.org","password":"pw","version":3}`}},

	{"ss with the certificate of v2ray-plugin", "ss://" + b64url("aes-128-gcm:x") + "@ss.example.com:1?plugin=" + url.QueryEscape(`v2ray-plugin;mode=websocket;host=;path=/a\=b;tls;certRaw=`+strings.ReplaceAll(b64("certificate"), "=", `\=`)+";mux=0"),
		map[string]string{"plugin-opts": `{"fingerprint":"` + sha256Of("certificate") + `","host":"ss.example.com","mode":"websocket","mux":false,"path":"/a=b","tls":true}`}},

	// ShadowsocksR
	{"ssr", "ssr://" + b64url("ssr.example.com:8389:auth_aes128_md5:aes-256-cfb:tls1.2_ticket_auth:"+b64url("p:w")+"/?obfsparam="+b64url("cdn.example.com")+
		"&protoparam="+b64url("100:abc")+"&remarks="+b64("香港 SSR")+"&group="+b64url("g")),
		map[string]string{"name": "香港 SSR", "type": "ssr", "server": "ssr.example.com", "port": "8389", "cipher": "aes-256-cfb", "password": "p:w",
			"protocol": "auth_aes128_md5", "protocol-param": "100:abc", "obfs": "tls1.2_ticket_auth", "obfs-param": "cdn.example.com"}},
	{"ssr with an IPv6 server and no settings", "ssr://" + b64("2001:db8::1:1:origin:aes-256-cfb:plain:"+b64url("x")),
		map[string]string{"name": "2001:db8::1:1", "server": "2001:db8::1", "port": "1", "obfs-param": "<none>"}},

	// VMess
	{"vmess over WebSocket", vmessJSON(map[string]any{"ps": "🇭🇰 HK", "port": 443, "aid": 64, "scy": "chacha20-ietf-poly1305", "net": "ws", "host": "cdn.example.com", "path": "/ws?ed=2048&x=1", "tls": "tls", "alpn": "h2,http/1.1", "fp": "firefox", "allowInsecure": 1}),
		map[string]string{"name": "🇭🇰 HK", "type": "vmess", "server": "vm.example.com", "port": "443", "uuid": testUUID, "alterId": "64", "cipher": "chacha20-poly1305",
			"network": "ws", "ws-opts": `{"early-data-header-name":"Sec-WebSocket-Protocol","headers":{"Host":"cdn.example.com"},"max-early-data":2048,"path":"/ws?x=1"}`,
			"tls": "true", "servername": "cdn.example.com", "alpn": `["http/1.1"]`, "client-fingerprint": "firefox", "skip-cert-verify": "true"}},
	{"vmess behind HTTP camouflage", vmessJSON(map[string]any{"type": "http", "host": "a.example.com,b.example.com", "path": "/p"}),
		map[string]string{"network": "http", "http-opts": `{"headers":{"Host":["a.example.com","b.example.com"]},"path":["/p"]}`, "tls": "<none>", "cipher": "auto"}},
	{"vmess over gRPC", vmessJSON(map[string]any{"net": "grpc", "type": "gun", "path": "svc", "tls": "tls", "sni": "sni.example.com"}),
		map[string]string{"network": "grpc", "grpc-opts": `{"grpc-service-name":"svc"}`, "servername": "sni.example.com", "client-fingerprint": "<none>"}},
	{"vmess over HTTP/2", vmessJSON(map[string]any{"net": "h2", "host": "a.example.com", "tls": "tls"}),
		map[string]string{"network": "h2", "h2-opts": `{"host":["a.example.com"],"path":"/"}`}},
	{"vmess over mKCP", vmessJSON(map[string]any{"net": "kcp", "type": "wechat-video", "path": "se ed"}),
		map[string]string{"network": "mkcp", "mkcp-opts": `{"header":"wechat-video","seed":"se ed"}`}},
	{"vmess over mKCP with little in it", vmessJSON(map[string]any{"net": "kcp"}), map[string]string{"network": "mkcp", "mkcp-opts": "<none>"}},
	{"vmess of Xray over mKCP", "vmess://" + testUUID + "@vm.example.com:443?type=kcp&headerType=dtls&seed=s%2B1&mtu=1200&tti=20#x",
		map[string]string{"network": "mkcp", "mkcp-opts": `{"header":"dtls","mtu":1200,"seed":"s+1","tti":20}`}},
	{"vmess of 3x-ui over mKCP", "vmess://" + testUUID + "@vm.example.com:443?type=kcp&headerType=wechat-video&seed=s&fm=" +
		url.QueryEscape(`{"udp":[{"type":"mkcp-legacy","settings":{"header":"wechat"}},{"type":"mkcp-legacy","settings":{"value":"s"}}]}`),
		map[string]string{"network": "mkcp", "mkcp-opts": `{"header":"wechat","seed":"s"}`}},
	{"vmess over mKCP with nothing but masks", vmessJSON(map[string]any{"net": "kcp", "type": "none", "fm": `{"udp":[{"type":"mkcp-legacy"}]}`}),
		map[string]string{"network": "mkcp", "mkcp-opts": "<none>"}},
	{"vmess named after the JSON", vmessJSON(map[string]any{"ps": ""}) + "#frag", map[string]string{"name": "frag"}},
	{"vmess of Shadowrocket", "vmess://" + b64("auto:"+testUUID+"@vm.example.com:443") + "?remarks=SR&obfs=websocket&obfsParam=%7B%22Host%22%3A%22cdn.example.com%22%2C%22X-A%22%3A%22b%22%7D&path=/ws&tls=1&peer=sni.example.com&alterId=0&tfo=1&allowInsecure=1",
		map[string]string{"name": "SR", "uuid": testUUID, "cipher": "auto", "network": "ws", "ws-opts": `{"headers":{"Host":"cdn.example.com","X-A":"b"},"path":"/ws"}`,
			"tls": "true", "servername": "sni.example.com", "tfo": "true", "skip-cert-verify": "true"}},
	{"vmess of Shadowrocket with HTTP camouflage", "vmess://" + b64url("aes-128-gcm:"+testUUID+"@vm.example.com:80") + "?obfs=http&obfsParam=a.example.com&path=/p",
		map[string]string{"network": "http", "cipher": "aes-128-gcm", "tls": "<none>"}},
	{"vmess of Xray", "vmess://" + testUUID + "@vm.example.com:443?encryption=aes-128-gcm&security=tls&type=httpupgrade&path=%2Fup%3Fed%3D2560&host=cdn.example.com#x",
		map[string]string{"cipher": "aes-128-gcm", "alterId": "0", "network": "ws", "client-fingerprint": "chrome",
			"ws-opts": `{"headers":{"Host":"cdn.example.com"},"path":"/up","v2ray-http-upgrade":true,"v2ray-http-upgrade-fast-open":true}`}},

	// VLESS
	{"vless with REALITY", "vless://" + testUUID + "@vl.example.com:443?encryption=none&flow=xtls-rprx-vision-udp443&security=reality&sni=www.example.org&fp=safari&pbk=" + realityKey + "&sid=" + realitySID + "&spx=%2F&type=tcp&headerType=none#%F0%9F%87%BA%F0%9F%87%B8%20US",
		map[string]string{"name": "🇺🇸 US", "type": "vless", "flow": "xtls-rprx-vision", "encryption": "<none>", "tls": "true", "servername": "www.example.org", "client-fingerprint": "safari",
			"reality-opts": `{"public-key":"` + realityKey + `","short-id":"` + realitySID + `"}`, "network": "<none>", "xudp": "true"}},
	{"vless of Shadowrocket with REALITY", "vless://" + b64("auto:"+testUUID+"@vl.example.com:443") + "?remarks=n&tls=1&peer=www.example.org&xtls=2&pbk=" + realityKey + "&sid=ab",
		map[string]string{"uuid": testUUID, "flow": "xtls-rprx-vision", "servername": "www.example.org", "reality-opts.short-id": "ab", "client-fingerprint": "chrome"}},
	{"vless with a server that signs with ML-DSA-65", "vless://" + testUUID + "@vl.example.com:443?security=reality&pbk=" + realityKey + "&pqv=key&type=xhttp&extra=" +
		`{"downloadSettings":{"address":"d.example.com","port":443,"security":"reality","realitySettings":{"publicKey":"` + realityKey + `","mldsa65Verify":"key"}}}`,
		map[string]string{"reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`, "xhttp-opts.download-settings.reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`}},
	{"vless with Mihomo's own setting", "vless://" + testUUID + "@vl.example.com:443?security=reality&support-x25519mlkem768=true&pbk=" + realityKey,
		map[string]string{"reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`}},
	{"vless that is encrypted itself", "vless://" + testUUID + "@vl.example.com:443?encryption=" + vlessKey + "&security=reality&pbk=" + realityKey + "&type=xhttp&extra=" +
		`{"downloadSettings":{"address":"d.example.com","port":443,"security":"reality","realitySettings":{"publicKey":"` + realityKey + `"}}}`,
		map[string]string{"encryption": vlessKey, "reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`,
			"xhttp-opts.download-settings.reality-opts": `{"public-key":"` + realityKey + `","support-x25519mlkem768":true}`}},
	{"vless of Shadowrocket that is encrypted itself", "vless://" + b64("none:"+testUUID+"@vl.example.com:443") + "?remarks=n&tls=1&peer=www.example.org&udp=1&xtls=2&encryption=" + vlessKey +
		"&pbk=" + realityKey + "&sid=ab&fingerprint=Chrome",
		map[string]string{"uuid": testUUID, "flow": "xtls-rprx-vision", "encryption": vlessKey, "servername": "www.example.org", "client-fingerprint": "chrome",
			"reality-opts": `{"public-key":"` + realityKey + `","short-id":"ab","support-x25519mlkem768":true}`}},
	{"vless that is encrypted itself and goes without", "vless://" + testUUID + "@vl.example.com:443?encryption=" + vlessKey + "&security=reality&support-x25519mlkem768=0&pbk=" + realityKey,
		map[string]string{"encryption": vlessKey, "reality-opts": `{"public-key":"` + realityKey + `"}`}},
	{"vless with only its address in Base64", "vless://" + testUUID + "@" + b64url("vl.example.com:8443") + "?security=none&packetEncoding=none",
		map[string]string{"server": "vl.example.com", "port": "8443", "tls": "<none>", "xudp": "<none>"}},
	{"vless over XHTTP", "vless://" + testUUID + "@vl.example.com:443?security=tls&type=xhttp&mode=packet-up&path=%2Fx&host=cdn.example.com&pcs=" + strings.ToUpper(certSHA256) + "&extra=" +
		`%7B%22xPaddingBytes%22%3A%22100-1000%22%2C%22noGRPCHeader%22%3Atrue%2C%22scMaxEachPostBytes%22%3A%7B%22from%22%3A10%2C%22to%22%3A20%7D%2C%22xmux%22%3A%7B%22maxConcurrency%22%3A16%2C%22hKeepAlivePeriod%22%3A0%7D%2C%22headers%22%3A%7B%22X-A%22%3A%22b%22%7D%7D`,
		map[string]string{"network": "xhttp", "fingerprint": certSHA256, "xhttp-opts": `{"headers":{"X-A":"b"},"host":"cdn.example.com","mode":"packet-up","no-grpc-header":true,"path":"/x","reuse-settings":{"max-concurrency":"16"},"sc-max-each-post-bytes":"10-20","x-padding-bytes":"100-1000"}`}},
	{"vless with another way down", "vless://" + testUUID + "@vl.example.com:443?security=tls&type=splithttp&extra=" +
		`{"downloadSettings":{"address":"d.example.com","port":8443,"network":"xhttp","security":"reality","realitySettings":{"publicKey":"` + realityKey + `","shortId":"ab","serverName":"www.example.org"},"xhttpSettings":{"path":"/d","host":"d.host","extra":{"xmux":{"maxConnections":4}}}}}`,
		map[string]string{"xhttp-opts.download-settings": `{"host":"d.host","path":"/d","port":8443,"reality-opts":{"public-key":"` + realityKey + `","short-id":"ab"},"reuse-settings":{"max-connections":"4"},"server":"d.example.com","servername":"www.example.org","tls":true}`}},
	{"vless that comes back from a CDN", "vless://" + testUUID + "@vl.example.com:443?security=reality&pbk=" + realityKey + "&sid=ab&sni=www.example.org&type=xhttp&path=/x&extra=" +
		`{"downloadSettings":{"address":"cdn.example.com","port":443,"security":"tls","tlsSettings":{"alpn":["h3"]},"xhttpSettings":{"path":"/x"}}}`,
		map[string]string{"alpn": "<none>", "reality-opts.public-key": realityKey,
			"xhttp-opts.download-settings": `{"alpn":["h3"],"path":"/x","port":443,"reality-opts":{"public-key":""},"server":"cdn.example.com","servername":"cdn.example.com","tls":true}`}},
	{"vless with TLS on the way there", "vless://" + testUUID + "@vl.example.com:443?security=tls&sni=a.example.com&alpn=h3&allowInsecure=1&vcn=b.example.com&ech=ech.example.com%2Bhttps%3A%2F%2F1.1.1.1%2Fdns-query&pcs=" + certSHA256 +
		`&type=xhttp&host=c.example.com&extra={"downloadSettings":{"address":"1.2.3.4","port":80}}`,
		map[string]string{"alpn": `["h3"]`, "xhttp-opts.download-settings": `{"alpn":["http/1.1"],"ech-opts":{"enable":false},"fingerprint":"","host":"1.2.3.4","name-cert-verify":"","port":80,"server":"1.2.3.4","servername":"1.2.3.4","skip-cert-verify":false,"tls":false}`}},
	{"vless with TLS on the way back", "vless://" + testUUID + `@vl.example.com:80?type=xhttp&extra={"downloadSettings":{"address":"d.example.com","port":443,"security":"tls"}}`,
		map[string]string{"tls": "<none>", "alpn": `["http/1.1"]`, "xhttp-opts.download-settings": `{"alpn":["h2"],"port":443,"server":"d.example.com","tls":true}`}},
	{"vless with names of its certificate", "vless://" + testUUID + "@vl.example.com:443?security=tls&sni=cdn.example.com&vcn=real.example.com%2Calso.example.com",
		map[string]string{"servername": "cdn.example.com", "name-cert-verify": "real.example.com"}},
	{"vless with noise of its own", "vless://" + testUUID + "@vl.example.com:443?security=tls&fm=" + url.QueryEscape(`{"tcp":[{"type":"fragment","settings":{}}],"udp":null}`),
		map[string]string{"tls": "true", "servername": "<none>"}},
	{"vless with ECH", "vless://" + testUUID + "@vl.example.com:443?security=tls&ech=" + b64url("\x00\x07config!"), map[string]string{"ech-opts": `{"config":"` + b64("\x00\x07config!") + `","enable":true}`}},
	{"vless with ECH from DNS", "vless://" + testUUID + "@vl.example.com:443?security=tls&ech=ech.example.com%2Bhttps%3A%2F%2F1.1.1.1%2Fdns-query", map[string]string{"ech-opts": `{"enable":true,"query-server-name":"ech.example.com"}`}},
	{"vless with spaces as +", "vless://" + testUUID + "@vl.example.com:443?type=xhttp&path=/a+b&extra=%7B%22seqKey%22%3A+%22k%22%7D", map[string]string{"alpn": `["http/1.1"]`, "xhttp-opts": `{"path":"/a b","seq-key":"k"}`}},
	{"vless with one stream both ways", "vless://" + testUUID + "@vl.example.com:80?type=xhttp&mode=stream-one", map[string]string{"alpn": "<none>", "xhttp-opts": `{"mode":"stream-one","path":"/"}`}},
	{"vless with broken escapes", "vless://" + testUUID + "@vl.example.com:443?type=ws&path=/100%&host=a.example.com#50%25 off 100%",
		map[string]string{"name": "50% off 100%", "ws-opts.path": "/100%"}},

	// Trojan
	{"trojan", "trojan://p%40ss%3Aw%23@tj.example.com:443?sni=example.com&allowInsecure=0#US",
		map[string]string{"name": "US", "type": "trojan", "password": "p@ss:w#", "sni": "example.com", "client-fingerprint": "chrome", "skip-cert-verify": "<none>"}},
	{"trojan with a name in other letters", "trojan://pw@例子.中国:443#n", map[string]string{"server": "xn--fsqu00a.xn--fiqs8s", "sni": "<none>"}},
	{"trojan with a colon in the password", "trojan://a:b@tj.example.com:443", map[string]string{"password": "a:b"}},
	{"trojan over WebSocket", "trojan://pw@tj.example.com:443?type=ws&host=cdn.example.com&path=/ws&fp=none&alpn=h2,http/1.1",
		map[string]string{"network": "ws", "ws-opts": `{"headers":{"Host":"cdn.example.com"},"path":"/ws"}`, "sni": "cdn.example.com", "client-fingerprint": "<none>", "alpn": `["http/1.1"]`}},
	{"trojan of Shadowrocket", "trojan://pw@tj.example.com:443?peer=sni.example.com&plugin=obfs-local;obfs=websocket;obfs-host=cdn.example.com;obfs-uri=/ws#SR",
		map[string]string{"sni": "sni.example.com", "network": "ws", "ws-opts": `{"headers":{"Host":"cdn.example.com"},"path":"/ws"}`}},
	{"trojan-go", "trojan-go://pw@tj.example.com/?sni=sni.example.com&type=ws&host=cdn.example.com&path=%2Fgo&encryption=ss%3Baes-256-gcm%3Afb%3Bsecret#go",
		map[string]string{"type": "trojan", "port": "443", "network": "ws", "ss-opts": `{"enabled":true,"method":"aes-256-gcm","password":"fb;secret"}`}},
	{"trojan over gRPC with REALITY", "trojan://pw@tj.example.com:443?security=reality&pbk=" + realityKey + "&type=grpc&serviceName=svc&mode=multi",
		map[string]string{"grpc-opts.grpc-service-name": "svc", "reality-opts.public-key": realityKey}},

	// Hysteria
	{"hysteria", "hysteria://hy.example.com:443?protocol=udp&auth=secret&peer=sni.example.com&insecure=1&upmbps=50&downmbps=100 Mbps&alpn=h3&obfs=xplus&obfsParam=key&mport=20000-30000#H1",
		map[string]string{"type": "hysteria", "auth-str": "secret", "sni": "sni.example.com", "skip-cert-verify": "true", "up": "50 Mbps", "down": "100 Mbps", "alpn": `["h3"]`, "obfs": "key", "protocol": "<none>", "ports": "20000-30000", "udp": "<none>"}},
	{"hysteria2", "hysteria2://user:p%40ss@hy.example.com:443,20000-30000/?obfs=salamander&obfs-password=key&sni=sni.example.com&insecure=1&pinSHA256=" + strings.ToUpper(certSHA256[:2]) + ":" + certSHA256[2:] + "&up=50&down=100#H2",
		map[string]string{"type": "hysteria2", "password": "user:p@ss", "port": "443", "ports": "443,20000-30000", "obfs": "salamander", "obfs-password": "key", "sni": "sni.example.com",
			"skip-cert-verify": "true", "fingerprint": certSHA256, "up": "50 Mbps", "down": "100 Mbps"}},
	{"hy2 with little in it", "hy2://pw@hy.example.com?obfs=none&fp=chrome&mport=5000-6000", map[string]string{"port": "5000", "ports": "5000-6000", "obfs": "<none>", "client-fingerprint": "<none>"}},
	{"hysteria2 with gecko", "hysteria2://pw@hy.example.com:443?obfs=gecko&obfs-password=k&minPacketSize=600&maxPacketSize=1100",
		map[string]string{"obfs": "gecko", "obfs-min-packet-size": "600", "obfs-max-packet-size": "1100"}},
	{"hysteria2 through a realm", "hysteria2+realm://tok%20en@realm.example.com/my%2Fid?auth=pw&stun=a.example.com:3478&stun=b.example.com:3478",
		map[string]string{"password": "pw", "realm-opts": `{"enable":true,"realm-id":"my/id","server-url":"https://realm.example.com:443","stun-servers":["a.example.com:3478","b.example.com:3478"],"token":"tok en"}`}},

	// TUIC, AnyTLS, mieru, WireGuard
	{"tuic", "tuic://" + testUUID + ":p%3Aw@tu.example.com:443?congestion_control=BBR&udp_relay_mode=native&alpn=h3&sni=sni.example.com&disable_sni=0&allow_insecure=1#T",
		map[string]string{"type": "tuic", "uuid": testUUID, "password": "p:w", "token": "<none>", "congestion-controller": "bbr", "udp-relay-mode": "native", "alpn": `["h3"]`, "disable-sni": "<none>", "skip-cert-verify": "true"}},
	{"tuic with an escaped colon", "tuic://" + testUUID + "%3Apw@tu.example.com:443", map[string]string{"uuid": testUUID, "password": "pw"}},
	{"tuic with a token", "tuic://tk@tu.example.com:443", map[string]string{"token": "tk", "uuid": "<none>"}},
	{"anytls", "anytls://p%40ss@at.example.com:8443/?sni=sni.example.com&insecure=1&hpkp=" + base64.StdEncoding.EncodeToString(slices.Repeat([]byte{0xfb}, 32)) + "#A",
		map[string]string{"type": "anytls", "password": "p@ss", "sni": "sni.example.com", "skip-cert-verify": "true", "fingerprint": strings.Repeat("fb", 32), "udp": "true"}},
	{"anytls without a port", "anytls://pw@at.example.com#A", map[string]string{"port": "443", "password": "pw"}},
	{"naive", "naive+https://user:p%40ss@nv.example.com?padding=true&extra-headers=X-Test%3A%20a%0D%0Ax-other%3Ab&insecure-concurrency=2&sni=sni.example.com#N",
		map[string]string{"name": "N", "type": "naive", "server": "nv.example.com", "port": "443", "protocol": "<none>", "username": "user", "password": "p@ss",
			"extra-headers": "X-Other: b\r\nX-Test: a", "insecure-concurrency": "2", "sni": "sni.example.com", "udp": "<none>"}},
	{"naive over QUIC", "naive+quic://user:pw@nv.example.com:8443/?cert=" + url.QueryEscape(clientCert) + "&allowInsecure=1#N",
		map[string]string{"port": "8443", "protocol": "quic", "ca": clientCert, "skip-cert-verify": "true"}},
	{"naive without a password", "naive+https://user@nv.example.com", map[string]string{"name": "nv.example.com:443", "username": "user", "password": "<none>"}},
	{"mieru with one port", "mierus://user:p%40ss@mi.example.com?profile=default&port=6666&protocol=tcp&multiplexing=MULTIPLEXING_HIGH&mtu=1400#M",
		map[string]string{"name": "M", "type": "mieru", "server": "mi.example.com", "port": "6666", "transport": "TCP", "username": "user", "password": "p@ss", "multiplexing": "MULTIPLEXING_HIGH"}},
	{"wireguard", "wireguard://" + strings.NewReplacer("/", "%2F", "=", "%3D", "+", "%2B").Replace(wgKey) + "@wg.example.com:51820/?publickey=" + strings.ReplaceAll(wgPeerKey, "=", "%3D") +
		"&presharedkey=" + wgPSK + "&reserved=1,2,3&address=10.0.0.2/32,fd00::2/128&mtu=1280#W",
		map[string]string{"name": "W", "type": "wireguard", "private-key": wgKey, "public-key": wgPeerKey, "pre-shared-key": wgPSK, "reserved": "[1,2,3]", "ip": "10.0.0.2", "ipv6": "fd00::2", "mtu": "1280", "allowed-ips": "<none>"}},
	{"wireguard of Shadowrocket", "wg://wg.example.com:51820?publicKey=" + wgPeerKey + "&privateKey=" + wgKey + "&ip=10.0.0.2&dns=1.1.1.1&reserved=AQID&udp=1&flag=US#W",
		map[string]string{"private-key": wgKey, "ip": "10.0.0.2", "dns": `["1.1.1.1"]`, "reserved": "[1,2,3]"}},

	// SOCKS and HTTP
	{"socks5", "socks5://user:p%40ss@s5.example.com:1080#S", map[string]string{"type": "socks5", "username": "user", "password": "p@ss", "tls": "<none>", "udp": "<none>"}},
	{"socks with a user in Base64", "socks://" + b64("user:p@ss") + "@s5.example.com:1080", map[string]string{"username": "user", "password": "p@ss"}},
	{"socks5 all in Base64", "socks5://" + b64("user:p@ss@s5.example.com:1080") + "?remarks=S", map[string]string{"name": "S", "server": "s5.example.com", "username": "user", "password": "p@ss"}},
	{"socks5 with just a name", "socks5h://user@s5.example.com:1080", map[string]string{"username": "user", "password": "<none>"}},
	{"http", "http://hp.example.com:8080", map[string]string{"name": "hp.example.com:8080", "type": "http", "username": "<none>", "tls": "<none>"}},
	{"https", "https://user:pw@hp.example.com:443/?peer=sni.example.com&alpn=h2#P", map[string]string{"type": "http", "tls": "true", "sni": "sni.example.com", "skip-cert-verify": "<none>"}},
}

// readLink gives the nodes of a link, or why there are none.
func readLink(link string) ([]Node, string) {
	r, _ := parseLinesPlain(link)
	for _, s := range r.Skipped {
		return nil, s.Reason
	}
	return r.Nodes, ""
}

func TestLinks(t *testing.T) {
	for _, c := range linkCases {
		nodes, reason := readLink(c.link)
		if len(nodes) != 1 {
			t.Errorf("%s: %d nodes, %s\n%s", c.name, len(nodes), reason, c.link)
			continue
		}
		for path, want := range c.want {
			if got := at(nodes[0], path); got != want {
				t.Errorf("%s: %s = %s, want %s", c.name, path, got, want)
			}
		}
	}
}

func TestMieruPorts(t *testing.T) {
	r, err := ParsePasted("mierus://user:pw@mi.example.com?profile=home&port=6666&port=9000-9010&protocol=TCP&protocol=UDP&handshake-mode=HANDSHAKE_NO_WAIT")
	if err != nil || len(r.Nodes) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	nodes := nodesByName(t, r.Nodes)
	expect(t, nodes, "home:6666/TCP", map[string]string{"port": "6666", "transport": "TCP", "port-range": "<none>"})
	expect(t, nodes, "home:9000-9010/UDP", map[string]string{"port": "<none>", "transport": "UDP", "port-range": "9000-9010", "handshake-mode": "HANDSHAKE_NO_WAIT"})
}

// A link that cannot be used says why, and does not make the others go away.
// Mihomo has no parts of a Mbit/s.
func TestSpeeds(t *testing.T) {
	for speed, want := range map[string]string{"50": "50 Mbps", "12.5": "13 Mbps", "0.2": "1 Mbps", "100 Mbps": "100 Mbps", "5 MBps": "5 MBps"} {
		nodes, reason := readLink("hysteria://hy.example.com:443?upmbps=" + url.QueryEscape(speed) + "&downmbps=100#n")
		if len(nodes) != 1 || nodes[0]["up"] != want {
			t.Errorf("%s: %v %s, want %s", speed, nodes, reason, want)
		}
	}
}

func TestLinkReasons(t *testing.T) {
	uuid := testUUID
	for link, want := range map[string]string{
		"foo://bar":                                               "不支持 foo:// 链接",
		"juicity://u:p@a.example.com:443":                         "不支持 juicity:// 链接",
		"https://example.com/sub?token=abc":                       "这是网址，不是节点链接",
		"http://example.com:8080/a.html":                          "这是网址，不是节点链接",
		"vless://" + uuid + "@:443":                               "缺少服务器地址",
		"vless://" + uuid + "@a.example.com":                      "缺少端口",
		"vless://" + uuid + "@a.example.com:99999":                `端口“99999”无效`,
		"vless://a.example.com:443":                               "缺少 UUID",
		"vless://" + uuid + "@a:1?flow=xtls-rprx-direct":          "暂不支持流控 xtls-rprx-direct",
		"vless://" + uuid + "@a:1?encryption=auto":                "VLESS 的 encryption 无效",
		"vless://" + uuid + "@a:1?type=kcp":                       "暂不支持 vless 的 mkcp 传输",
		"vless://" + uuid + "@a:1?security=reality":               "缺少 REALITY 公钥（pbk）",
		"vless://" + uuid + "@a:1?security=reality&pbk=abc":       "REALITY 公钥无效，应为 32 字节的 Base64",
		"vless://" + uuid + "@a:1?pbk=" + realityKey + "&sid=xyz": `REALITY 的 short id“xyz”无效，应为十六进制，偶数位，最多 16 位`,
		"vless://" + uuid + "@a:1?security=tls&pcs=abc":           `证书指纹“abc”无效，应为 SHA-256 的十六进制或 Base64`,
		"vless://" + uuid + "@a:1?type=xhttp&extra=nope":          "XHTTP 的 extra 不是有效的 JSON",
		`vless://` + uuid + `@a:1?type=xhttp&mode=stream-one&extra={"downloadSettings":{"port":1}}`:                    "XHTTP 的 stream-one 模式不能使用 download-settings",
		"vmess://" + b64(`{"add":"a.example.com","port":443}`):                                                         "缺少 UUID",
		"vmess://" + b64(`{"add":"a.example.com",`):                                                                    "链接的内容不是有效的 JSON",
		vmessJSON(map[string]any{"net": "quic"}):                                                                       "暂不支持 vmess 的 quic 传输",
		vmessJSON(map[string]any{"net": "kcp", "type": "dns"}):                                                         "暂不支持 mKCP 的 dns 伪装",
		vmessJSON(map[string]any{"tls": "reality", "sni": "b"}):                                                        "缺少 REALITY 公钥（pbk）",
		`vless://` + uuid + `@a:1?fm={"udp":[{"type":"noise"},{"type":"salamander"}]}`:                                 "暂不支持 FinalMask 的 salamander",
		"vless://" + uuid + "@a:1?fm=x":                                                                                "FinalMask（fm）不是有效的 JSON",
		`vless://` + uuid + `@a:1?fm={"udp":[{"type":"mkcp-legacy"}]}`:                                                 "暂不支持 FinalMask 的 mkcp-legacy",
		vmessJSON(map[string]any{"net": "kcp", "fm": `{"udp":[{"type":"mkcp-legacy","settings":{"header":"srtp"}}]}`}): "暂不支持只有伪装、没有混淆的 mKCP",
		"trojan://pw@a.example.com:443?security=none":                                                                  "暂不支持没有 TLS 的 trojan",
		"trojan://a.example.com:443":                                                                                   "缺少密码",
		"trojan-go://pw@a.example.com:443?encryption=xx":                                                               "暂不支持 encryption=xx",
		"trojan://pw@a.example.com:443?type=http":                                                                      "暂不支持 trojan 的 h2 传输",
		"ss://" + b64("aes-128-gcm:")[:16] + "@a.example.com:1":                                                        "缺少密码",
		"ss://oops@a.example.com:1":                                                                                    "缺少加密方式",
		"ss://" + b64url("aes-128-gcm:x") + "@a.example.com:1?type=ws&path=/a":                                         "暂不支持 ss 的 ws 传输",
		"ss://" + b64url("aes-128-gcm:x") + "@a.example.com:1?type=tcp&headerType=http":                                "暂不支持 ss 的 http 传输",
		"ss://" + b64url("aes-128-gcm:x") + "@a.example.com:1?type=tcp&security=tls&sni=b":                             "暂不支持 ss 的 TLS",
		"ss://" + b64url("aes-128-gcm:x") + "@a.example.com:1?plugin=kcptun;a=b":                                       "暂不支持 Shadowsocks 插件 kcptun",
		"ss://" + b64url("aes-128-gcm:x") + "@a.example.com:1?plugin=obfs-local":                                       "缺少 obfs 模式",
		"ssr://%%%":                                                          "链接的内容不是有效的 Base64",
		"ssr://" + b64("a:1:origin"):                                         "链接的内容不完整",
		"hysteria://a.example.com:443?auth=x":                                "缺少上传速度（up）",
		"hy2://pw@a.example.com:443-1":                                       `端口范围“443-1”无效`,
		"hy2://pw@a.example.com?obfs=salamander":                             "缺少混淆密码（obfs-password）",
		"tuic://a.example.com:443":                                           "缺少 UUID 或令牌",
		"anytls://a.example.com:443":                                         "缺少密码",
		"anytls://x@a.example.com:443?security=none":                         "暂不支持没有 TLS 的 anytls",
		"anytls://x@a.example.com:443?security=reality&pbk=" + realityKey:    "暂不支持 anytls 的 REALITY",
		"naive+https://u:p@a.example.com?cert=abc":                           "ca 中没有可用的证书，应为 PEM 格式的文本",
		"naive+https://u:p@a.example.com?security=reality&pbk=" + realityKey: "暂不支持 naive 的 REALITY",
		"mierus://user@a.example.com?port=1&protocol=TCP":                    "缺少密码",
		"mierus://user:pw@a.example.com?port=1":                              "端口（port）和协议（protocol）需要成对填写",
		"wireguard://a.example.com:1?publickey=" + wgPeerKey:                 "缺少私钥",
	} {
		if nodes, reason := readLink(link); reason != want {
			t.Errorf("%s\n%q, want %q (nodes %v)", link, reason, want, nodes)
		}
	}
	r, err := Parse([]byte("https://example.com/sub\nvless://" + uuid + "@a.example.com#%FF%20x\nss://" + b64url("aes-128-gcm:x") + "@a.example.com:1#ok\n"))
	if err != nil || len(r.Nodes) != 1 || len(r.Skipped) != 2 || r.Skipped[1].Line != 2 || r.Skipped[1].Reason != "缺少端口" {
		t.Fatalf("%+v %v", r, err)
	}
	if r.Skipped[0].Name != "https://…" || r.Skipped[1].Name != "\ufffd x" {
		t.Errorf("names %q %q", r.Skipped[0].Name, r.Skipped[1].Name)
	}
	// The name can be in what is encoded.
	r, _ = Parse([]byte(strings.Join([]string{
		"vmess://" + b64(`{"add": "", "port": 443, "id": "x", "ps": "没有地址"}`),
		"vmess://" + b64(`{"add": "a.example.com", "port": 443, "id": "`+uuid+`", "net": "quic", "ps": "不支持"}`),
		"ssr://" + b64("a.example.com:x:origin:aes-256-cfb:plain:"+b64url("pw")+"/?remarks="+b64url("端口不对")),
	}, "\n")))
	var names []string
	for _, sk := range r.Skipped {
		names = append(names, sk.Name)
	}
	if got := strings.Join(names, " "); got != "没有地址 不支持 端口不对" {
		t.Errorf("names %q", got)
	}
	// Links that cannot be used are still what the text is made of, while an
	// address of the web is not.
	if r, err := Parse([]byte("vless://" + uuid + "@a.example.com\n")); err != nil || r.Format != Links || len(r.Skipped) != 1 {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := Parse([]byte("https://example.com/sub\n")); err == nil {
		t.Error("an address taken for links")
	}
}

// The lines of a text get lost on the way, and people write next to links.
func TestLinksInOneLine(t *testing.T) {
	links := []string{
		"trojan://pw@a.example.com:443?host=b.example.com#香港",
		"SS://" + b64url("aes-128-gcm:x") + "@a.example.com:1#官网 https://example.com",
		"vless://" + testUUID + "@a.example.com:443?type=ws&path=/a%20b#CN 01",
		"http://u:p@a.example.com:8080#H",
		"hy2://pw@a.example.com:443",
	}
	want := `["香港","官网 https://example.com","CN 01","H","a.example.com:443"]`
	for _, text := range []string{
		strings.Join(links, "\n"), strings.Join(links, "\r"), strings.Join(links, " "), strings.Join(links, " | "), strings.Join(links, "，"),
		"节点：" + strings.Join(links, "\t"), "- " + strings.Join(links, "\n- "), b64(strings.Join(links, ",")),
	} {
		r, err := ParsePasted(text)
		var names []string
		for _, n := range r.Nodes {
			names = append(names, Str(n["name"]))
		}
		if got, _ := json.Marshal(names); err != nil || string(got) != want || len(r.Skipped) != 0 {
			t.Errorf("%s\n got %s %+v %v\nwant %s", text, got, r.Skipped, err, want)
		}
	}
	r, err := Parse([]byte("1. " + links[0] + "\n2. " + links[2] + " juicity://u:p@a.example.com:443#J"))
	if err != nil || len(r.Nodes) != 2 || len(r.Skipped) != 1 || r.Skipped[0].Line != 2 || r.Skipped[0].Name != "J" {
		t.Errorf("%+v %v", r, err)
	}
	// A link within one is a part of it, and a word about links is none.
	if r, err := Parse([]byte(links[0][:strings.Index(links[0], "#")] + "&x=ss://y#n")); err != nil || len(r.Nodes) != 1 || r.Nodes[0]["name"] != "n" {
		t.Errorf("%+v %v", r, err)
	}
	vless, ss := "vless://"+testUUID+"@a.example.com:443?type=ws&path=/", "ss://"+b64url("aes-128-gcm:x")+"@b.example.com:1#J"
	for text, want := range map[string]string{
		vless + "wss://up#HK":                  "/wss://up HK",
		vless + "x?url=wss://b.c/d#bypass://":  "/x?url=wss://b.c/d bypass://",
		vless + "#HK" + ss:                     "/ HK J",
		vless + "wss://up#HK" + ss:             "/wss://up HK J",
		vless + "#HK" + "vmess://broken":       "/ HK",
		vless + "wss://user@b.example.com:1/#": "/wss://user@b.example.com:1/ a.example.com:443",
	} {
		r, err := Parse([]byte(text))
		if err != nil || len(r.Nodes) == 0 {
			t.Errorf("%s: %+v %v", text, r, err)
			continue
		}
		got := at(r.Nodes[0], "ws-opts.path")
		for _, n := range r.Nodes {
			got += " " + Str(n["name"])
		}
		if got != want || len(r.Skipped) != strings.Count(text, "broken") {
			t.Errorf("%s: %s, %+v", text, got, r.Skipped)
		}
	}
	if r, err := Parse([]byte("请使用 ss:// 或 vmess:// 链接")); err == nil {
		t.Errorf("%+v", r)
	}
}

func TestSubscriptionInBase64(t *testing.T) {
	text := "trojan://pw@a.example.com:443#one\r\ntrojan://pw@b.example.com:443#two\r\n"
	plain := base64.StdEncoding.EncodeToString([]byte(text))
	for name, body := range map[string]string{
		"padded": plain, "unpadded": strings.TrimRight(plain, "="), "url": base64.URLEncoding.EncodeToString([]byte(text)),
		"in lines": plain[:40] + "\n" + plain[40:80] + "\r\n" + plain[80:] + "\n",
	} {
		if r, err := Parse([]byte(body)); err != nil || len(r.Nodes) != 2 || r.Nodes[1]["name"] != "two" {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
}
