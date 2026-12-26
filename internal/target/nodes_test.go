package target

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// nodesInCases are nodes with what they come to: the link dae gets and the
// outbound sing-box gets, or why a client has to go without the node.
//
// A node is called n and has the server a.example.com:443 and UDP, unless it
// says otherwise. Outbounds are shown without that name and server, and the
// Base64 of links as what it says.
var nodesInCases = []struct{ node, dae, singbox string }{
	// Shadowsocks
	{`type: ss, server: "2001:db8::1", port: 8388, cipher: aes-128-gcm, password: "p@ss: w%rd#;中"`,
		`ss://aes-128-gcm:p%40ss%3A%20w%25rd%23;%E4%B8%AD@[2001:db8::1]:8388#n`,
		`{"type":"shadowsocks","tag":"n","server":"2001:db8::1","server_port":8388,"method":"aes-128-gcm","password":"p@ss: w%rd#;中"}`},
	{`type: ss, cipher: 2022-blake3-aes-128-gcm, password: "MDEyMzQ1Njc4OWFiY2RlZg==:ZmVkY2JhOTg3NjU0MzIxMA==", udp-over-tcp: true, udp-over-tcp-version: 2, smux: {enabled: true, protocol: h2mux, max-streams: 8, padding: true}`,
		`ss://2022-blake3-aes-128-gcm:MDEyMzQ1Njc4OWFiY2RlZg==%3AZmVkY2JhOTg3NjU0MzIxMA==@a.example.com:443#n`,
		`{"type":"shadowsocks","method":"2022-blake3-aes-128-gcm","password":"MDEyMzQ1Njc4OWFiY2RlZg==:ZmVkY2JhOTg3NjU0MzIxMA==","udp_over_tcp":{"enabled":true,"version":2},"multiplex":{"enabled":true,"protocol":"h2mux","max_streams":8,"padding":true}}`},
	{`type: ss, cipher: dummy, password: pw, udp: false`,
		`ss://none:pw@a.example.com:443#n`,
		`{"type":"shadowsocks","method":"none","password":"pw","network":"tcp"}`},
	{`type: ss, cipher: aes-128-gcm, password: pw, plugin: obfs, plugin-opts: {mode: http, host: cdn.example.com}`,
		`ss://aes-128-gcm:pw@a.example.com:443?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dcdn.example.com#n`,
		`{"type":"shadowsocks","method":"aes-128-gcm","password":"pw","plugin":"obfs-local","plugin_opts":"obfs=http;obfs-host=cdn.example.com"}`},
	{`type: ss, cipher: aes-128-gcm, password: pw, plugin: v2ray-plugin, plugin-opts: {mode: websocket, host: cdn.example.com, tls: true, mux: true}`,
		`ss://aes-128-gcm:pw@a.example.com:443?plugin=v2ray-plugin%3Btls%3Bhost%3Dcdn.example.com#n`,
		`{"type":"shadowsocks","method":"aes-128-gcm","password":"pw","plugin":"v2ray-plugin","plugin_opts":"mode=websocket;tls;host=cdn.example.com"}`},
	{`type: ss, cipher: aes-128-gcm, password: pw, plugin: v2ray-plugin, plugin-opts: {mode: websocket, host: b.example.com, path: "/a;b=c", mux: false}`,
		`dae 不支持 v2ray-plugin 的路径（path）`,
		`{"type":"shadowsocks","method":"aes-128-gcm","password":"pw","plugin":"v2ray-plugin","plugin_opts":"mode=websocket;host=b.example.com;path=/a\\;b\\=c;mux=0"}`},

	// ShadowTLS, whose versions 1 and 3 cannot look like a browser in dae,
	// and version 1 nowhere.
	{`type: ss, cipher: aes-128-gcm, password: pw, plugin: shadow-tls, plugin-opts: {host: www.example.org, version: 3, password: "s;t"}, client-fingerprint: chrome`,
		`shadowtls://a.example.com:443?inner-cipher=aes-128-gcm&inner-ss-pass=pw&password=s%3Bt&sni=www.example.org&tlsImplementation=tls&version=3#n`,
		`{"type":"shadowsocks","tag":"n","method":"aes-128-gcm","password":"pw","network":"tcp","detour":"n · ShadowTLS"} ` +
			`{"type":"shadowtls","tag":"n · ShadowTLS","server":"a.example.com","server_port":443,"version":3,"password":"s;t","tls":{"enabled":true,"server_name":"www.example.org","utls":{"enabled":true,"fingerprint":"chrome"}}}`},
	{`type: ss, cipher: aes-128-gcm, password: pw, plugin: shadow-tls, plugin-opts: {host: www.example.org, password: st, skip-cert-verify: true}, client-fingerprint: firefox, udp-over-tcp: true`,
		`shadowtls://a.example.com:443?allowInsecure=1&inner-cipher=aes-128-gcm&inner-ss-pass=pw&password=st&sni=www.example.org&tlsImplementation=utls&utlsImitate=firefox&version=2#n`,
		`{"type":"shadowsocks","tag":"n","method":"aes-128-gcm","password":"pw","udp_over_tcp":{"enabled":true,"version":1},"detour":"n · ShadowTLS"} ` +
			`{"type":"shadowtls","tag":"n · ShadowTLS","server":"a.example.com","server_port":443,"version":2,"password":"st","tls":{"enabled":true,"server_name":"www.example.org","insecure":true,"utls":{"enabled":true,"fingerprint":"firefox"}}}`},
	{`type: ss, cipher: none, password: "", plugin: shadow-tls, plugin-opts: {host: www.example.org, version: 1}, client-fingerprint: chrome`,
		`shadowtls://a.example.com:443?inner-cipher=none&inner-ss-pass=none&sni=www.example.org&tlsImplementation=tls&version=1#n`,
		`{"type":"shadowsocks","tag":"n","method":"none","network":"tcp","detour":"n · ShadowTLS"} ` +
			`{"type":"shadowtls","tag":"n · ShadowTLS","server":"a.example.com","server_port":443,"version":1,"tls":{"enabled":true,"server_name":"www.example.org"}}`},

	// ShadowsocksR
	{`type: ssr, server: "2001:db8::1", cipher: aes-256-cfb, password: "p:w", protocol: auth_aes128_md5, protocol-param: "100:abc", obfs: tls1.2_ticket_auth, obfs-param: cdn.example.com`,
		`ssr://2001:db8::1:443:auth_aes128_md5:aes-256-cfb:tls1.2_ticket_auth:cDp3/?obfsparam=Y2RuLmV4YW1wbGUuY29t&protoparam=MTAwOmFiYw&remarks=bg`,
		`sing-box 不支持 ShadowsocksR 节点`},

	// VMess
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto`,
		`vmess://{"add":"a.example.com","aid":"0","id":"UUID","net":"tcp","port":"443","ps":"n","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto"}`},
	// Any text can be the user's ID. In a link of dae its escapes would count.
	{`type: vmess, uuid: "我爱🍉老师1314", alterId: 0, cipher: auto`,
		`vmess://{"add":"a.example.com","aid":"0","id":"5783a3e7-e373-51cd-8642-c83782b807c5","net":"tcp","port":"443","ps":"n","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"我爱🍉老师1314","security":"auto"}`},
	{`type: vless, uuid: "我爱🍉老师1314"`,
		`vless://5783a3e7-e373-51cd-8642-c83782b807c5@a.example.com:443?security=none&type=tcp#n`,
		`{"type":"vless","uuid":"我爱🍉老师1314","packet_encoding":"xudp"}`},
	{`type: vless, uuid: exactly as long as a common user ID`,
		`vless://1f570e48-70d6-5d6a-a957-e6e3b879c709@a.example.com:443?security=none&type=tcp#n`,
		`{"type":"vless","uuid":"exactly as long as a common user ID","packet_encoding":"xudp"}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, tls: true, skip-cert-verify: true, client-fingerprint: chrome, network: ws, ws-opts: {path: "/ws?ed=2048", headers: {Host: cdn.example.com}}`,
		`vmess://{"add":"a.example.com","aid":"0","allowInsecure":true,"host":"cdn.example.com","id":"UUID","net":"ws","path":"/ws","port":"443","ps":"n","sni":"cdn.example.com","tls":"tls","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","tls":{"enabled":true,"server_name":"cdn.example.com","insecure":true,"utls":{"enabled":true,"fingerprint":"chrome"}},"transport":{"type":"ws","path":"/ws","headers":{"Host":"cdn.example.com"},"max_early_data":2048,"early_data_header_name":"Sec-WebSocket-Protocol"}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, udp: false, network: http, http-opts: {method: GET, path: [/p], headers: {Host: [cdn.example.com]}}`,
		`vmess://{"add":"a.example.com","aid":"0","host":"cdn.example.com","id":"UUID","net":"tcp","path":"/p","port":"443","ps":"n","type":"http","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","network":"tcp","transport":{"type":"http","host":["cdn.example.com"],"path":"/p","method":"GET"}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, tls: true, servername: b.example.com, network: h2, h2-opts: {path: /p, host: [cdn.example.com]}`,
		`vmess://{"add":"a.example.com","aid":"0","host":"cdn.example.com","id":"UUID","net":"h2","path":"/p","port":"443","ps":"n","sni":"b.example.com","tls":"tls","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","tls":{"enabled":true,"server_name":"b.example.com"},"transport":{"type":"http","host":["cdn.example.com"],"path":"/p"}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, tls: true, alpn: [h2], network: grpc`,
		`vmess://{"add":"a.example.com","aid":"0","alpn":"h2","id":"UUID","net":"grpc","path":"GunService","port":"443","ps":"n","sni":"a.example.com","tls":"tls","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","tls":{"enabled":true,"alpn":["h2"]},"transport":{"type":"grpc","service_name":"GunService"}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, tls: true, network: grpc, grpc-opts: {grpc-service-name: /name/Tun}`,
		`vmess://{"add":"a.example.com","aid":"0","id":"UUID","net":"grpc","path":"name","port":"443","ps":"n","sni":"a.example.com","tls":"tls","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","tls":{"enabled":true},"transport":{"type":"grpc","service_name":"name"}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, tls: true, network: grpc, grpc-opts: {grpc-service-name: /my/path}`,
		`dae 不支持自定义的 gRPC 路径`,
		`sing-box 不支持自定义的 gRPC 路径`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, network: ws, ws-opts: {path: "/ws?ed=2048&a=b", max-early-data: 1, early-data-header-name: X}`,
		`vmess://{"add":"a.example.com","aid":"0","id":"UUID","net":"ws","path":"/ws?a=b","port":"443","ps":"n","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","transport":{"type":"ws","path":"/ws","max_early_data":2048,"early_data_header_name":"Sec-WebSocket-Protocol"}}`},
	{`type: vmess, uuid: UUID, alterId: 4, cipher: auto, packet-addr: true, global-padding: true, authenticated-length: true, smux: {enabled: true, brutal-opts: {enabled: true, up: 50 Mbps, down: 1 Gbps}}`,
		`dae 不支持 VMess 的旧式认证（alterId 大于 0）`,
		`{"type":"vmess","uuid":"UUID","security":"auto","alter_id":4,"global_padding":true,"authenticated_length":true,"packet_encoding":"packetaddr","multiplex":{"enabled":true,"brutal":{"enabled":true,"up_mbps":50,"down_mbps":1000}}}`},

	// VLESS
	{`type: vless, uuid: UUID, network: tcp, tls: true, servername: www.example.org, client-fingerprint: firefox, flow: xtls-rprx-vision, reality-opts: {public-key: PBK, short-id: 0123abcd}`,
		`vless://UUID@a.example.com:443?flow=xtls-rprx-vision&fp=firefox&pbk=PBK&security=reality&sid=0123abcd&sni=www.example.org&type=tcp#n`,
		`{"type":"vless","uuid":"UUID","flow":"xtls-rprx-vision","packet_encoding":"xudp","tls":{"enabled":true,"server_name":"www.example.org","reality":{"enabled":true,"public_key":"PBK","short_id":"0123abcd"},"utls":{"enabled":true,"fingerprint":"firefox"}}}`},
	{`type: vless, uuid: UUID, tls: true, client-fingerprint: opera, network: ws, ws-opts: {path: "/p?x=1", headers: {Host: cdn.example.com}}`,
		`vless://UUID@a.example.com:443?host=cdn.example.com&path=%2Fp%3Fx%3D1&security=tls&sni=cdn.example.com&type=ws#n`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true,"server_name":"cdn.example.com"},"transport":{"type":"ws","path":"/p","headers":{"Host":"cdn.example.com"}}}`},
	{`type: vless, uuid: UUID, tls: true, network: ws, ws-opts: {path: /up, v2ray-http-upgrade: true}`,
		`vless://UUID@a.example.com:443?path=%2Fup&security=tls&sni=a.example.com&type=httpupgrade#n`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true},"transport":{"type":"httpupgrade","path":"/up"}}`},
	{`type: vless, uuid: UUID, tls: true, client-fingerprint: chrome120, network: grpc, grpc-opts: {grpc-service-name: my svc}`,
		`vless://UUID@a.example.com:443?security=tls&serviceName=my+svc&sni=a.example.com&type=grpc#n`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true,"utls":{"enabled":true,"fingerprint":"chrome"}},"transport":{"type":"grpc","service_name":"my svc"}}`},
	{`type: vless, uuid: UUID, tls: true, alpn: [http/1.1], network: http, http-opts: {path: [/p]}`,
		`vless://UUID@a.example.com:443?alpn=http%2F1.1&headerType=http&path=%2Fp&security=tls&sni=a.example.com&type=tcp#n`,
		`sing-box 不支持 VLESS 的 HTTP/1.1 over TLS 传输`},
	{`type: vless, uuid: UUID, tls: true, skip-cert-verify: true`,
		`dae 不能单独为 VLESS 节点跳过证书验证。需要时可以在 dae 的设置里跳过所有证书验证（allow_insecure）`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true,"insecure":true}}`},

	// Trojan
	{`type: trojan, password: "p@ss: w%rd", sni: b.example.com, alpn: [h2, http/1.1], client-fingerprint: chrome`,
		`trojan://p%40ss%3A%20w%25rd@a.example.com:443?sni=b.example.com#n`,
		`{"type":"trojan","password":"p@ss: w%rd","tls":{"enabled":true,"server_name":"b.example.com","alpn":["h2","http/1.1"],"utls":{"enabled":true,"fingerprint":"chrome"}}}`},
	{`type: trojan, password: pw, skip-cert-verify: true, network: ws, ws-opts: {path: /ws, headers: {Host: cdn.example.com}, max-early-data: 1024, early-data-header-name: Sec-WebSocket-Protocol}`,
		`trojan://pw@a.example.com:443?allowInsecure=1&host=cdn.example.com&path=%2Fws&sni=a.example.com&type=ws#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true,"insecure":true},"transport":{"type":"ws","path":"/ws","headers":{"Host":"cdn.example.com"},"max_early_data":1024,"early_data_header_name":"Sec-WebSocket-Protocol"}}`},
	{`type: trojan, password: pw, sni: b.example.com, network: ws, ws-opts: {path: /ws}`,
		`trojan://pw@a.example.com:443?host=b.example.com&path=%2Fws&sni=b.example.com&type=ws#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true,"server_name":"b.example.com"},"transport":{"type":"ws","path":"/ws"}}`},
	{`type: trojan, password: pw, network: ws, ws-opts: {headers: {host: b.example.com, Host: cdn.example.com}}`,
		`trojan://pw@a.example.com:443?host=cdn.example.com&sni=a.example.com&type=ws#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true},"transport":{"type":"ws","headers":{"Host":"cdn.example.com"}}}`},
	{`type: trojan, password: pw, network: grpc, grpc-opts: {grpc-service-name: svc}, ss-opts: {enabled: false}`,
		`trojan://pw@a.example.com:443?serviceName=svc&sni=a.example.com&type=grpc#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true},"transport":{"type":"grpc","service_name":"svc"}}`},

	{`type: trojan, password: pw, reality-opts: {public-key: PBK}`,
		`dae 不支持 Trojan 的 REALITY`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true,"reality":{"enabled":true,"public_key":"PBK"},"utls":{"enabled":true,"fingerprint":"chrome"}}}`},

	// Over QUIC
	{`type: tuic, uuid: UUID, password: "p:w", sni: b.example.com, skip-cert-verify: true, congestion-controller: bbr, udp-relay-mode: quic, reduce-rtt: true, heartbeat-interval: 10000`,
		`tuic://UUID:p%3Aw@a.example.com:443?allow_insecure=1&alpn=h3&congestion_control=bbr&sni=b.example.com&udp_relay_mode=quic#n`,
		`{"type":"tuic","uuid":"UUID","password":"p:w","congestion_control":"bbr","udp_relay_mode":"quic","zero_rtt_handshake":true,"heartbeat":"10000ms","tls":{"enabled":true,"server_name":"b.example.com","insecure":true,"alpn":["h3"]}}`},
	{`type: tuic, uuid: UUID, password: pw, alpn: [spdy/3.1], disable-sni: true, udp-over-stream: true`,
		`tuic://UUID:pw@a.example.com:443?alpn=spdy%2F3.1&disable_sni=1#n`,
		`{"type":"tuic","uuid":"UUID","password":"pw","udp_over_stream":true,"tls":{"enabled":true,"disable_sni":true,"alpn":["spdy/3.1"]}}`},
	{`type: hysteria2, password: "p:w", sni: b.example.com, ports: "443,5000-6000/7000", hop-interval: 15-30, up: 50 Mbps, down: 1 Gbps, obfs: salamander, obfs-password: "o&bfs"`,
		`hysteria2://p%3Aw@a.example.com:443,5000-6000,7000?downmbps=1000&obfs=salamander&obfs-password=o%26bfs&sni=b.example.com&upmbps=50#n`,
		`{"type":"hysteria2","server_ports":["443:443","5000:6000","7000:7000"],"hop_interval":"15s","hop_interval_max":"30s","up_mbps":50,"down_mbps":1000,"password":"p:w","obfs":{"type":"salamander","password":"o&bfs"},"tls":{"enabled":true,"server_name":"b.example.com"}}`},
	// Nobody else changes ports as often as Mihomo may be told to.
	{`type: hysteria2, password: pw, ports: 1-9, hop-interval: 2`, `hysteria2://pw@a.example.com:1-9#n`,
		`{"type":"hysteria2","server_ports":["1:9"],"hop_interval":"5s","password":"pw","tls":{"enabled":true}}`},
	{`type: hysteria2, password: pw, ports: 1-9, hop-interval: 0-10`, `hysteria2://pw@a.example.com:1-9#n`,
		`{"type":"hysteria2","server_ports":["1:9"],"hop_interval":"30s","password":"pw","tls":{"enabled":true}}`},
	{`type: hysteria2, password: pw, skip-cert-verify: true, alpn: [h3], ech-opts: {enable: true, config: AAf+CgAD////}`,
		`hysteria2://pw@a.example.com:443?ech=AAf%2BCgAD%2F%2F%2F%2F&insecure=1#n`,
		`{"type":"hysteria2","password":"pw","tls":{"enabled":true,"insecure":true,"alpn":["h3"],"ech":{"enabled":true,"config":["-----BEGIN ECH CONFIGS-----","AAf+CgAD////","-----END ECH CONFIGS-----"]}}}`},
	{`type: hysteria2, password: pw, up: 0, down: 100`,
		`hysteria2://pw@a.example.com:443#n`,
		`{"type":"hysteria2","down_mbps":100,"password":"pw","tls":{"enabled":true}}`},
	{`type: hysteria2, password: pw, fingerprint: PIN`,
		`hysteria2://pw@a.example.com:443?pinSHA256=PIN#n`,
		`sing-box 不支持证书指纹（fingerprint）`},
	{`type: hysteria2, password: pw, certificate: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----", private-key: "-----BEGIN PRIVATE KEY-----\nPEMKEY\n-----END PRIVATE KEY-----"`,
		`dae 不支持客户端证书`,
		`{"type":"hysteria2","password":"pw","disable_chrome_parrot":true,"tls":{"enabled":true,"client_certificate":["-----BEGIN CERTIFICATE-----","PEMCRT","-----END CERTIFICATE-----"],` +
			`"client_key":["-----BEGIN PRIVATE KEY-----","PEMKEY","-----END PRIVATE KEY-----"]}}`},
	{`type: trojan, password: pw, certificate: ./client.crt, private-key: ./client.key`,
		`dae 不支持客户端证书`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true,"client_certificate_path":"./client.crt","client_key_path":"./client.key"}}`},
	{`type: hysteria2, password: pw, obfs: gecko, obfs-password: pass, obfs-min-packet-size: 600, obfs-max-packet-size: 1100, bbr-profile: aggressive`,
		`dae 不支持 Hysteria2 混淆方式 gecko`,
		`{"type":"hysteria2","password":"pw","obfs":{"type":"gecko","password":"pass","min_packet_size":600,"max_packet_size":1100},"bbr_profile":"aggressive","tls":{"enabled":true}}`},
	{`type: hysteria, ports: 5000-6000, up: 30 Mbps, down: 200 Mbps, auth: cHc=, auth-str: pw, obfs: ob, alpn: [h3]`,
		`dae 不支持 Hysteria 节点`,
		`{"type":"hysteria","server_ports":["5000:6000"],"up_mbps":30,"down_mbps":200,"obfs":"ob","auth":"cHc=","auth_str":"pw","tls":{"enabled":true,"alpn":["h3"]}}`},

	// The rest
	{`type: anytls, password: "p:w", sni: b.example.com, skip-cert-verify: true, client-fingerprint: chrome, idle-session-check-interval: 30, idle-session-timeout: 60, min-idle-session: 5`,
		`anytls://p%3Aw@a.example.com:443?insecure=1&sni=b.example.com#n`,
		`{"type":"anytls","password":"p:w","idle_session_check_interval":"30s","idle_session_timeout":"60s","min_idle_session":5,"tls":{"enabled":true,"server_name":"b.example.com","insecure":true,"utls":{"enabled":true,"fingerprint":"chrome"}}}`},
	{`type: socks5, username: u@x, password: "p:w", udp: false`,
		`socks5://u%40x:p%3Aw@a.example.com:443#n`,
		`{"type":"socks","username":"u@x","password":"p:w","network":"tcp"}`},
	{`type: http, username: u, password: pw`,
		`http://u:pw@a.example.com:443#n`,
		`{"type":"http","username":"u","password":"pw"}`},
	{`type: http, username: u, password: pw, tls: true, sni: b.example.com, skip-cert-verify: true, headers: {X-A: b}`,
		`https://u:pw@a.example.com:443?allowInsecure=1&sni=b.example.com#n`,
		`{"type":"http","username":"u","password":"pw","headers":{"X-A":"b"},"tls":{"enabled":true,"server_name":"b.example.com","insecure":true}}`},
	{`type: snell, version: 5, psk: psk, obfs-opts: {mode: http, host: cdn.example.com}`,
		`dae 不支持 Snell 节点`,
		`{"type":"snell","version":4,"obfs_mode":"http","obfs_host":"cdn.example.com","psk":"psk"}`},
	{`type: snell, version: 6, psk: twelve bytes, mode: unshaped, userkey: u, reuse: true, udp: false`,
		`dae 不支持 Snell 节点`,
		`{"type":"snell","version":6,"mode":"unshaped","psk":"twelve bytes","userkey":"u","reuse":true,"network":"tcp"}`},
	{`type: ssh, username: root, private-key: ~/.ssh/id_ed25519, private-key-passphrase: pp, host-key: [ssh-ed25519 HOSTKEY]`,
		`dae 不支持 SSH 节点`,
		`{"type":"ssh","user":"root","private_key_path":"~/.ssh/id_ed25519","private_key_passphrase":"pp","host_key":["ssh-ed25519 HOSTKEY"]}`},
	{`type: ssh, username: root, password: pw, private-key: "-----BEGIN PRIVATE KEY-----\nPEMKEY\n-----END PRIVATE KEY-----", host-key-algorithms: [ssh-ed25519]`,
		`dae 不支持 SSH 节点`,
		`{"type":"ssh","user":"root","password":"pw","private_key":["-----BEGIN PRIVATE KEY-----","PEMKEY","-----END PRIVATE KEY-----"],"host_key_algorithms":["ssh-ed25519"]}`},
	{`type: wireguard, ip: 172.16.0.2, ipv6: "fd01::2", private-key: WGKEY, public-key: WGPUB, reserved: [1, 2, 3], mtu: 1280, persistent-keepalive: 25`,
		`dae 不支持 WireGuard 节点`,
		`{"type":"wireguard","tag":"n","address":["172.16.0.2/32","fd01::2/128"],"private_key":"WGKEY","mtu":1280,"peers":[{"address":"a.example.com","port":443,"public_key":"WGPUB","allowed_ips":["0.0.0.0/0","::/0"],"persistent_keepalive_interval":25,"reserved":[1,2,3]}]}`},
	{`type: wireguard, ip: 172.16.0.2/24, private-key: WGKEY, peers: [{server: b.example.com, port: 1, public-key: WGPUB, allowed-ips: [10.0.0.0/8]}, {server: c.example.com, port: 2, public-key: WGPUB, pre-shared-key: WGKEY, allowed-ips: [0.0.0.0/0]}]`,
		`dae 不支持 WireGuard 节点`,
		`{"type":"wireguard","tag":"n","address":["172.16.0.2/24"],"private_key":"WGKEY","peers":[{"address":"b.example.com","port":1,"public_key":"WGPUB","allowed_ips":["10.0.0.0/8"]},{"address":"c.example.com","port":2,"public_key":"WGPUB","pre_shared_key":"WGKEY","allowed_ips":["0.0.0.0/0"]}]}`},
	{`type: naive, username: u@x, password: "p:w"`,
		`naive+https://u%40x:p%3Aw@a.example.com:443#n`,
		`{"type":"naive","username":"u@x","password":"p:w","tls":{"enabled":true}}`},
	{`type: naive, username: u, sni: b.example.com, skip-cert-verify: true, certificate: x, udp-over-tcp: true, udp-over-tcp-version: 2, extra-headers: "X-A: b\r\nX-C:d"`,
		`naive+https://u:@a.example.com:443?allowInsecure=1&sni=b.example.com#n`,
		`{"type":"naive","username":"u","extra_headers":{"X-A":"b","X-C":"d"},"udp_over_tcp":{"enabled":true,"version":2},"tls":{"enabled":true,"server_name":"b.example.com"}}`},
	{`type: naive, protocol: quic, congestion-controller: BBR2, insecure-concurrency: 20, udp: false, udp-over-tcp: true`,
		`dae 不支持 NaiveProxy 的 QUIC 模式`,
		`{"type":"naive","insecure_concurrency":8,"quic":true,"quic_congestion_control":"bbr2","tls":{"enabled":true}}`},
	{`type: naive, username: u, password: pw, congestion-controller: bbr, ech-opts: {enable: true, config: AAf+CgAD////, query-server-name: q.example.com}`,
		`dae 不支持 NaiveProxy 的 ECH`,
		`{"type":"naive","username":"u","password":"pw","tls":{"enabled":true,"ech":{"enabled":true,"query_server_name":"q.example.com","config":["-----BEGIN ECH CONFIGS-----","AAf+CgAD////","-----END ECH CONFIGS-----"]}}}`},
	{`type: naive, username: u, password: pw, ca: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----"`,
		`dae 不支持 NaiveProxy 的 CA 证书（ca）`,
		`{"type":"naive","username":"u","password":"pw","tls":{"enabled":true,"certificate":[CRTLINES]}}`},
	{`type: tailscale, auth-key: ts, hostname: mio, state-dir: ./ts, control-url: "https://b.example.com", ephemeral: true, accept-routes: true, exit-node: 100.64.0.1, exit-node-allow-lan-access: true, advertise-tags: [tag:a, tag:b]`,
		`dae 不支持 Tailscale 节点`,
		`{"type":"tailscale","tag":"n","state_directory":"./ts","auth_key":"ts","control_url":"https://b.example.com","ephemeral":true,"hostname":"mio","accept_routes":true,"exit_node":"100.64.0.1","exit_node_allow_lan_access":true,"advertise_tags":["tag:a","tag:b"]}`},
	{`type: tailscale, accept-routes: false`, `dae 不支持 Tailscale 节点`, `{"type":"tailscale","tag":"n"}`},
	// What OpenVPN clients assume without being told is not the same in all.
	{`type: openvpn, username: u, password: "p:w", ca: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----"`,
		`dae 不支持 OpenVPN 节点`,
		`{"type":"openvpn-client","username":"u","password":"p:w","tls":{"certificate":[CRTLINES]},"data_ciphers":["AES-128-GCM"],"data_ciphers_fallback":"AES-128-GCM","auth":"SHA256"}`},
	{`type: openvpn, proto: tcp-client, cipher: aes-256-cbc, data-ciphers: [aes-256-gcm, aes-cbc, aes-256-gcm], data-ciphers-fallback: aes-cbc, auth: sha512, comp-lzo: adaptive, mtu: 1400, ping: 10, ping-restart: 60, handshake-timeout: 20, ` +
		`ca: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----", cert: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----", key: "-----BEGIN PRIVATE KEY-----\nPEMKEY\n-----END PRIVATE KEY-----", tls-auth: STATICKEY, key-direction: 1`,
		`dae 不支持 OpenVPN 节点`,
		`{"type":"openvpn-client","network":"tcp","tls":{"certificate":[CRTLINES],"client_certificate":["-----BEGIN CERTIFICATE-----","PEMCRT","-----END CERTIFICATE-----"],"client_key":["-----BEGIN PRIVATE KEY-----","PEMKEY","-----END PRIVATE KEY-----"],"control_wrap":{"type":"tls_auth","key":[STATICLINES],"direction":"client"}},` +
			`"data_ciphers":["AES-256-GCM","AES-128-CBC","AES-256-CBC"],"data_ciphers_fallback":"AES-128-CBC","auth":"SHA512","mtu":1400,"compression_lzo":"yes","ping_interval":"10s","ping_restart":"60s","handshake_window":"20s"}`},
	{`type: openvpn, proto: udp, username: u, password: pw, data-ciphers: [AES-256-GCM], auth: sha-1, comp-lzo: "no", ca: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----", tls-crypt: STATICKEY, key-direction: 1`,
		`dae 不支持 OpenVPN 节点`,
		`{"type":"openvpn-client","username":"u","password":"pw","tls":{"certificate":[CRTLINES],"control_wrap":{"type":"tls_crypt","key":[STATICLINES]}},"data_ciphers":["AES-256-GCM"],"auth":"SHA1"}`},
	{`type: openvpn, proto: udp4, username: u, password: pw, cipher: AES-192-CBC, comp-lzo: yes, ca: "-----BEGIN CERTIFICATE-----\nPEMCRT\n-----END CERTIFICATE-----", tls-crypt-v2: WRAPPEDKEY`,
		`dae 不支持 OpenVPN 节点`,
		`{"type":"openvpn-client","network":"udp4","username":"u","password":"pw","tls":{"certificate":[CRTLINES],"control_wrap":{"type":"tls_crypt_v2","key":[WRAPPEDLINES]}},"data_ciphers":["AES-192-CBC"],"data_ciphers_fallback":"AES-192-CBC","auth":"SHA256","compression_lzo":"yes"}`},
	{`type: socks5, ip-version: ipv4-prefer`,
		`socks5://a.example.com:443#n`,
		`{"type":"socks","domain_resolver":{"server":"system","strategy":"prefer_ipv4"}}`},

	// Transports with headers
	{`type: vmess, uuid: UUID, alterId: 0, cipher: auto, network: http, http-opts: {path: [/p], headers: {X-A: [b, c]}}`,
		`vmess://{"add":"a.example.com","aid":"0","id":"UUID","net":"tcp","path":"/p","port":"443","ps":"n","type":"http","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto","transport":{"type":"http","path":"/p","headers":{"X-A":"b"}}}`},
	{`type: trojan, password: pw, network: ws, ws-opts: {v2ray-http-upgrade: true, headers: {Host: cdn.example.com, X-A: b}}`,
		`trojan://pw@a.example.com:443?host=cdn.example.com&sni=a.example.com&type=httpupgrade#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true},"transport":{"type":"httpupgrade","host":"cdn.example.com","headers":{"X-A":"b"}}}`},

	// What Mihomo overlooks, such as settings of other types. A single node
	// that sing-box does not take costs the device the whole file.
	{`type: vless, uuid: UUID, flow: xtls-rprx-vision-udp443, packet-encoding: packetaddr`,
		`vless://UUID@a.example.com:443?flow=xtls-rprx-vision&security=none&type=tcp#n`,
		`{"type":"vless","uuid":"UUID","flow":"xtls-rprx-vision","packet_encoding":"packetaddr"}`},
	{`type: vless, uuid: UUID, flow: none, packet-encoding: none, tls: true, disable-sni: true, ech-opts: {enable: true}, reality-opts: {public-key: PBK}, client-fingerprint: chrome`,
		`vless://UUID@a.example.com:443?fp=chrome&pbk=PBK&security=reality&sid=&sni=a.example.com&type=tcp#n`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true,"reality":{"enabled":true,"public_key":"PBK"},"utls":{"enabled":true,"fingerprint":"chrome"}}}`},
	{`type: vless, uuid: UUID, tls: true, skip-cert-verify: true, name-cert-verify: b.example.com, fingerprint: PIN, reality-opts: {public-key: PBK}`,
		`vless://UUID@a.example.com:443?fp=chrome&pbk=PBK&security=reality&sid=&sni=a.example.com&type=tcp#n`,
		`{"type":"vless","uuid":"UUID","packet_encoding":"xudp","tls":{"enabled":true,"reality":{"enabled":true,"public_key":"PBK"},"utls":{"enabled":true,"fingerprint":"chrome"}}}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: AUTO, packet-encoding: none, flow: xtls-rprx-vision`,
		`vmess://{"add":"a.example.com","aid":"0","id":"UUID","net":"tcp","port":"443","ps":"n","type":"none","v":"2"}`,
		`{"type":"vmess","uuid":"UUID","security":"auto"}`},
	{`type: trojan, password: pw, uuid: UUID, flow: xtls-rprx-direct, packet-encoding: xudp`,
		`trojan://pw@a.example.com:443?sni=a.example.com#n`,
		`{"type":"trojan","password":"pw","tls":{"enabled":true}}`},
	{`type: tuic, uuid: UUID, password: pw, congestion-controller: BBR`,
		`tuic://UUID:pw@a.example.com:443?alpn=h3&congestion_control=bbr#n`,
		`{"type":"tuic","uuid":"UUID","password":"pw","congestion_control":"bbr","tls":{"enabled":true,"alpn":["h3"]}}`},
	{`type: tuic, uuid: UUID, password: pw, congestion-controller: vegas, reality-opts: {public-key: PBK}`,
		`tuic://UUID:pw@a.example.com:443?alpn=h3#n`,
		`{"type":"tuic","uuid":"UUID","password":"pw","tls":{"enabled":true,"alpn":["h3"]}}`},
	{`type: anytls, password: pw, tfo: true`,
		`anytls://pw@a.example.com:443#n`,
		`{"type":"anytls","password":"pw","tls":{"enabled":true}}`},

	// Left out by both
	{`type: ss, cipher: aes-128-ccm, password: pw`, `dae 不支持 Shadowsocks 加密方式 aes-128-ccm`, `sing-box 不支持 Shadowsocks 加密方式 aes-128-ccm`},
	{`type: ss, cipher: none, password: "", plugin: restls, plugin-opts: {host: b.example.com, password: x, version-hint: tls13}`, `dae 不支持 Shadowsocks 插件 restls`, `sing-box 不支持 Shadowsocks 插件 restls`},
	{`type: trojan, password: pw, ss-opts: {enabled: true, password: x}`, `dae 不支持 Trojan-Go 的 Shadowsocks 加密`, `sing-box 不支持 Trojan-Go 的 Shadowsocks 加密`},
	{`type: vless, uuid: UUID, encryption: mlkem768x25519plus.native.0rtt.PBK`, `dae 不支持 VLESS 加密（encryption）`, `sing-box 不支持 VLESS 加密（encryption）`},
	{`type: vless, uuid: UUID, network: xhttp`, `dae 不支持 xhttp 传输`, `sing-box 不支持 xhttp 传输`},
	{`type: vless, uuid: UUID, network: ws, ws-opts: {path: /100%}`, `传输路径不是有效的网址路径`, `传输路径不是有效的网址路径`},
	{`type: hysteria2, password: pw, realm-opts: {enable: true, server-url: "https://b.example.com"}`, `dae 不支持 Hysteria2 的 Realm`, `sing-box 不支持 Hysteria2 的 Realm`},
	{`type: socks5, tls: true`, `dae 不支持使用 TLS 的 SOCKS5`, `sing-box 不支持使用 TLS 的 SOCKS5`},
	{`type: tuic, token: x`, `dae 不支持第 4 版 TUIC`, `sing-box 不支持第 4 版 TUIC`},
	{`type: mieru, transport: TCP, username: u, password: pw`, `dae 不支持 Mieru 节点`, `sing-box 不支持 Mieru 节点`},
	{`type: hysteria, up: 1, down: 1, protocol: faketcp`, `dae 不支持 Hysteria 节点`, `sing-box 不支持 Hysteria 的 faketcp 模式`},
	{`type: snell, version: 3, psk: psk`, `dae 不支持 Snell 节点`, `sing-box 不支持第 3 版 Snell`},
	{`type: snell, version: 4, psk: psk, obfs-opts: {mode: shadow-tls, host: b.example.com, password: x}`, `dae 不支持 Snell 节点`,
		`{"type":"snell","tag":"n","version":4,"psk":"psk","detour":"n · ShadowTLS"} {"type":"shadowtls","tag":"n · ShadowTLS","server":"a.example.com","server_port":443,"version":2,"password":"x","tls":{"enabled":true,"server_name":"b.example.com"}}`},
	{`type: snell, version: 4, psk: psk, obfs-opts: {mode: jls, host: b.example.com, username: x, password: x}`, `dae 不支持 Snell 节点`,
		`sing-box 不支持 Snell 的 jls`},
	{`type: wireguard, ip: 172.16.0.2, private-key: WGKEY, public-key: WGPUB, amnezia-wg-option: {jc: 1}`, `dae 不支持 WireGuard 节点`, `sing-box 不支持 AmneziaWG`},
	{`type: naive, username: u, password: pw, protocol: http`, `dae 不支持不使用 TLS 的 NaiveProxy`, `sing-box 不支持不使用 TLS 的 NaiveProxy`},
	{`type: naive, password: pw`, `dae 不支持只有密码、没有用户名的 NaiveProxy`, `sing-box 不支持只有密码、没有用户名的 NaiveProxy`},
	{`type: tailscale, exit-node: "auto:any"`, `dae 不支持 Tailscale 节点`, `sing-box 不支持由 Tailscale 自动选择出口节点（exit-node: auto）`},
}

// nodesInMore are other reasons of dae to go without a node.
var nodesInMore = [][2]string{
	{`type: ss, cipher: xchacha20-ietf-poly1305, password: pw`, `dae 不支持 Shadowsocks 加密方式 xchacha20-ietf-poly1305`},
	{`type: ss, cipher: none, password: "", plugin: shadow-tls, plugin-opts: {host: b.example.com, version: 3}`, `dae 不支持没有密码的 ShadowTLS`},
	{`type: ss, cipher: none, password: "", plugin: v2ray-plugin, plugin-opts: {mode: websocket, mux: false}`, `dae 不支持关闭了多路复用（mux）的 v2ray-plugin`},
	{`type: ss, cipher: none, password: "", plugin: v2ray-plugin, plugin-opts: {mode: websocket, tls: true, skip-cert-verify: true}`,
		`dae 不能单独为 v2ray-plugin 跳过证书验证。需要时可以在 dae 的设置里跳过所有证书验证（allow_insecure）`},
	{`type: vmess, uuid: UUID, tls: true, reality-opts: {public-key: PBK}`, `dae 不支持 VMess 的 REALITY`},
	{`type: vless, uuid: UUID, tls: true, network: grpc, reality-opts: {public-key: PBK}`, `dae 不支持 REALITY 配合 grpc 传输`},
	{`type: vless, uuid: UUID, network: grpc`, `dae 不支持不使用 TLS 的 grpc 传输`},
	{`type: trojan, password: pw, network: h2`, `dae 不支持 Trojan 的 h2 传输`},
	{`type: anytls, password: pw, ech-opts: {enable: true}`, `dae 不支持 AnyTLS 的 ECH`},
	{`type: hysteria2, password: pw, ech-opts: {enable: true}`, `dae 不支持从 DNS 查询 ECH 配置`},
	{`type: hysteria2, password: pw, obfs: salamander, obfs-password: ob`, `Hysteria2 的混淆密码至少要有 4 个字符`},
}

// nodesInText fills in keys, which nobody uses.
func nodesInText(text string) string {
	const crt = "MIHLMH+gAwIBAgIBATAFBgMrZXAwDzENMAsGA1UEAxMEdGVzdDAgFw03MDAxMDEwMDAwMDBaGA8yMTAwMDEwMTAwMDAwMFowDzENMAsGA1UEAxMEdGVzdDAq" +
		"MAUGAytlcAMhAOpKbGPinFIKvvVQexMuxfmVR3auvr57kkIe6mkURtIsMAUGAytlcANBAFKt5w6UAIAd7rcIEFza6pIMKJXBhYuPD+Q8IEtqHFrU38eLWyvD8Vgn" +
		"gyHY3t1L7G8d31e3F3fVZTaJyoHksgc="
	wrapped := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 300))
	lines := func(kind, body string) string {
		return `"-----BEGIN ` + kind + `-----",` + regexp.MustCompile(`.{1,64}`).ReplaceAllString(body, `"$0",`) + `"-----END ` + kind + `-----"`
	}
	return strings.NewReplacer("CRTLINES", lines("CERTIFICATE", crt), "STATICKEY", strings.Repeat("0f", 256),
		"STATICLINES", `"-----BEGIN OpenVPN Static key V1-----",`+strings.Repeat(`"`+strings.Repeat("0f", 16)+`",`, 16)+`"-----END OpenVPN Static key V1-----"`,
		"WRAPPEDKEY", `"-----BEGIN OpenVPN tls-crypt-v2 client key-----\n`+wrapped+`\n-----END OpenVPN tls-crypt-v2 client key-----"`,
		"WRAPPEDLINES", lines("OpenVPN tls-crypt-v2 client key", wrapped),
		"UUID", "8d3b1f4e-8d0c-4b7e-8c3a-0c5f1c6e1a11", "PBK", "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0",
		"PIN", strings.Repeat("a1", 32), "WGKEY", "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc=", "WGPUB", "CQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQk=",
		"HOSTKEY", "AAAAC3NzaC1lZDI1NTE5AAAAIOpKbGPinFIKvvVQexMuxfmVR3auvr57kkIe6mkURtIs",
		"PEMKEY", "MC4CAQAwBQYDK2VwBCIEIAcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcH",
		"PEMCRT", crt).Replace(text)
}

// nodesInPlan reads nodes the way they come out of a source.
func nodesInPlan(t *testing.T, texts ...string) *profile.Plan {
	t.Helper()
	p := &profile.Plan{}
	for _, text := range texts {
		text = nodesInText(text)
		var has map[string]any
		if err := yaml.Unmarshal([]byte("{"+text+"}"), &has); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		for _, d := range [][2]string{{"name", "n"}, {"server", "a.example.com"}, {"port", "443"}, {"udp", "true"}} {
			if _, ok := has[d[0]]; !ok {
				text += ", " + d[0] + ": " + d[1]
			}
		}
		r, err := node.ParseList("- {" + text + "}")
		if err != nil || len(r.Nodes) != 1 {
			t.Fatalf("%s: %v %v", text, r.Skipped, err)
		}
		p.Nodes = append(p.Nodes, r.Nodes[0])
	}
	return p
}

// nodesInDae gives what dae gets for nodes. The settings are those the
// profile has for dae itself.
func nodesInDae(t *testing.T, plan *profile.Plan, settings string) *dae {
	t.Helper()
	d := newDae(Dae, plan, parsed(t, "global: {"+settings+"}"))
	d.nodes()
	return d
}

// nodesInSingBox gives what sing-box gets for nodes.
func nodesInSingBox(plan *profile.Plan) *singbox {
	s := newSingbox(SingBox, plan)
	for _, g := range plan.Groups {
		s.tags.Take(g.Name)
	}
	s.nodes()
	return s
}

// nodesInReason is the first thing a target notes, without the names.
func nodesInReason(list []Note) string {
	reason, _, _ := strings.Cut(strings.Join(nodesInNotes(list), "\n"), "，已去掉")
	return reason
}

func nodesInNotes(list []Note) []string {
	var out []string
	for _, n := range list {
		out = append(out, n.Message)
	}
	return out
}

// nodesInLink shows the Base64 of a link as what it says, and VMess's JSON
// without what is empty.
func nodesInLink(t *testing.T, link string) string {
	t.Helper()
	scheme, rest, _ := strings.Cut(link, "://")
	switch scheme {
	case "ssr":
		b, err := base64.RawURLEncoding.DecodeString(rest)
		if err != nil {
			t.Fatal(link, err)
		}
		return "ssr://" + string(b)
	case "vmess":
		b, err := base64.StdEncoding.DecodeString(rest)
		m := map[string]any{}
		if err != nil || json.Unmarshal(b, &m) != nil {
			t.Fatal(link, err)
		}
		maps.DeleteFunc(m, func(_ string, v any) bool { return v == "" })
		b, _ = json.Marshal(m)
		return "vmess://" + string(b)
	}
	return link
}

func nodesInJSON(t *testing.T, n *yaml.Node) string {
	t.Helper()
	var out bytes.Buffer
	b, err := encodeJSON(n)
	if err == nil {
		err = json.Compact(&out, b)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestNodesInDae(t *testing.T) {
	cases := slices.Clone(nodesInMore)
	for _, c := range nodesInCases {
		cases = append(cases, [2]string{c.node, c.dae})
	}
	for _, c := range cases {
		d := nodesInDae(t, nodesInPlan(t, c[0]), "")
		got := nodesInReason(d.list)
		if len(d.links) > 0 {
			got = nodesInLink(t, d.links[0])
		}
		if want := nodesInText(c[1]); got != want {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, want)
		}
	}
}

func TestNodesInSingBox(t *testing.T) {
	for _, c := range nodesInCases {
		s := nodesInSingBox(nodesInPlan(t, c.node))
		var out []string
		for _, o := range append(s.outbounds, s.endpoints...) {
			out = append(out, strings.ReplaceAll(nodesInJSON(t, o), `"tag":"n","server":"a.example.com","server_port":443,`, ""))
		}
		got := strings.Join(out, " ")
		if got == "" {
			got = nodesInReason(s.list)
		}
		if want := nodesInText(c.singbox); got != want {
			t.Errorf("%s\n got %s\nwant %s", c.node, got, want)
		}
	}
}

// One node that sing-box does not take costs the device the whole file.
func TestNodesReadInSingBox(t *testing.T) {
	r := newReader(t, SingBox)
	for _, c := range nodesInCases {
		if strings.Contains(c.node, "./client") || strings.Contains(c.node, "~/.ssh") {
			continue // there are no such files
		}
		// There has to be a node even when this one is left out.
		nodes, err := yaml.Marshal(map[string]any{"proxies": nodesInPlan(t, c.node, "name: other, type: http").Nodes})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.check(t, string(nodes)+"proxy-groups: [{name: G, type: select, proxies: [n, other]}]\nrules: ['MATCH,G']\n"); err != nil {
			t.Errorf("%s: %v", c.node, err)
		}
	}
}

// Some mistakes only show when sing-box starts, and then nothing works. None of
// the nodes gets anywhere, on this machine or outside.
func TestNodesStartInSingBox(t *testing.T) {
	r := newReader(t, SingBox)
	var nodes, names []string
	for i, c := range nodesInCases {
		if !strings.HasPrefix(c.singbox, "{") || strings.Contains(c.node, "./client") || strings.Contains(c.node, "~/.ssh") {
			continue
		}
		text := strings.NewReplacer("https://b.example.com", "http://127.0.0.1:9", "./ts", t.TempDir()).Replace(nodesInText(c.node))
		if strings.HasPrefix(c.node, "type: tailscale") && !strings.Contains(text, "control-url") {
			continue
		}
		for _, d := range [][2]string{{"server", "127.0.0.1"}, {"port", "9"}, {"udp", "true"}} {
			if !regexp.MustCompile(`(^|[,{] *)` + d[0] + ":").MatchString(text) {
				text += ", " + d[0] + ": " + d[1]
			}
		}
		names = append(names, fmt.Sprintf("n%d", i))
		nodes = append(nodes, fmt.Sprintf("  - {name: n%d, %s}\n", i, text))
	}
	if len(nodes) < 60 {
		t.Fatal("only", len(nodes), "nodes")
	}
	proxy := kerneltest.FreePort(t)
	out, _, err := SingBox.Render(planned(t, fmt.Sprintf("mixed-port: %d\ntun: {enable: false}\ndns: {enable: true, nameserver: [%s]}\nproxies:\n%s"+
		"proxy-groups: [{name: G, type: select, proxies: [%s]}]\nrules: ['MATCH,G']\n",
		proxy, nameServer(t, 0, func(string) string { return "unknown" }), strings.Join(nodes, ""), strings.Join(names, ", ")), r.geoBase))
	if err != nil {
		t.Fatal(err)
	}
	// It has to be there still when everything had its turn.
	since := time.Now()
	r.kernel.Start(t, t.TempDir(), out, func() bool {
		if conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", proxy)); err != nil {
			since = time.Now()
		} else {
			conn.Close()
		}
		return time.Since(since) > time.Second
	})
}

// Mio reads what it writes for a client as a node that comes to the same
// again, so nothing on the way got lost or means something else.
func TestNodesComeBack(t *testing.T) {
	for client, write := range map[string]func(*profile.Plan) string{
		"dae": func(p *profile.Plan) string { return strings.Join(nodesInDae(t, p, "").links, "\n") },
		"sing-box": func(p *profile.Plan) string {
			s := nodesInSingBox(p)
			return nodesInJSON(t, obj("outbounds", s.outbounds, "endpoints", s.endpoints))
		},
	} {
		for _, c := range nodesInCases {
			was := write(nodesInPlan(t, c.node))
			if was == "" || was == "{}" || strings.HasPrefix(was, "shadowtls://") {
				continue
			}
			r, err := node.Parse([]byte(was))
			if err != nil {
				t.Errorf("%s: %s: %v", client, was, err)
				continue
			}
			if is := write(&profile.Plan{Nodes: r.Nodes}); is != was {
				t.Errorf("%s: %s\nwas %s\n is %s %v", client, c.node, was, is, r.Skipped)
			}
		}
	}
}

// Nodes for others to go through.
var nodesInHops = []string{
	`name: ss, type: ss, server: 192.0.2.1, cipher: none, password: x`,
	`name: http, type: http, server: 192.0.2.2`,
	`name: https, type: http, server: 192.0.2.3, tls: true`,
	`name: vision, type: vless, server: 192.0.2.4, uuid: UUID, tls: true, flow: xtls-rprx-vision`,
	`name: anytls, type: anytls, server: 192.0.2.5, password: pw`,
	`name: hy2, type: hysteria2, server: 192.0.2.6, ports: 1-9, password: pw`,
	`name: ssh, type: ssh, server: 192.0.2.7, username: root`,
	`name: far, type: socks5, server: 192.0.2.8, dialer-proxy: http`,
	`name: naive, type: naive, server: 192.0.2.10, username: u, password: pw`,
	`name: loop, type: socks5, server: 192.0.2.9, dialer-proxy: loop`,
}

func TestChainsInDae(t *testing.T) {
	const (
		pw2022 = "cipher: 2022-blake3-aes-128-gcm, password: MDEyMzQ1Njc4OWFiY2RlZg=="
		ss2022 = "ss://2022-blake3-aes-128-gcm:MDEyMzQ1Njc4OWFiY2RlZg==@a.example.com:443#n"
	)
	for _, c := range [][3]string{
		{`type: trojan, password: pw`, "ss", "trojan://pw@a.example.com:443?sni=a.example.com#n -> ss://none:x@192.0.2.1:443"},
		{`type: trojan, password: pw`, "far", "trojan://pw@a.example.com:443?sni=a.example.com#n -> socks5://192.0.2.8:443 -> http://192.0.2.2:443"},
		{`type: trojan, password: pw`, "DIRECT", "trojan://pw@a.example.com:443?sni=a.example.com#n"},
		// The first member of a group, of a group, but not the node itself.
		{`type: socks5`, "Groups", "socks5://a.example.com:443#n -> ss://none:x@192.0.2.1:443"},
		{`type: socks5`, "Self", "socks5://a.example.com:443#n -> http://192.0.2.2:443"},
		{`type: socks5`, "Empty", "前置代理在 dae 里不可用"},
		// The first member that works, of one that does not.
		{`type: socks5`, "Some", "socks5://a.example.com:443#n -> socks5://192.0.2.8:443 -> http://192.0.2.2:443"},
		{`type: hysteria2, password: pw`, "Some", "hysteria2://pw@a.example.com:443#n -> socks5://192.0.2.8:443 -> http://192.0.2.2:443"},
		{`type: anytls, password: pw`, "Group", "dae 不支持经过 Shadowsocks 节点连接 AnyTLS"},
		{`type: socks5`, "None", "前置代理在 dae 里不可用"},
		{`type: socks5`, "Circle", "前置代理互相引用"},
		{`type: socks5`, "ssh", "前置代理在 dae 里不可用"},
		{`type: socks5`, "gone", "前置代理在 dae 里不可用"},
		{`type: socks5`, "loop", "前置代理互相引用"},
		// Only a node dae connects to by itself hops between ports.
		{`type: hysteria2, password: pw, ports: 5000-6000`, "ss", "hysteria2://pw@a.example.com:443#n -> ss://none:x@192.0.2.1:443"},
		{`type: hysteria2, password: pw, ports: 5000-6000, port: 0`, "ss", "hysteria2://pw@a.example.com:5000#n -> ss://none:x@192.0.2.1:443"},
		{`type: socks5`, "hy2", "socks5://a.example.com:443#n -> hysteria2://pw@192.0.2.6:1-9"},
		// What dae cannot stack.
		{`type: anytls, password: pw`, "ss", "dae 不支持经过 Shadowsocks 节点连接 AnyTLS"},
		{`type: anytls, password: pw`, "far", "anytls://pw@a.example.com:443#n -> socks5://192.0.2.8:443 -> http://192.0.2.2:443"},
		{`type: ss, ` + pw2022, "hy2", "dae 不支持经过 Hysteria2 节点连接 Shadowsocks 2022"},
		{`type: ss, ` + pw2022, "http", ss2022 + " -> http://192.0.2.2:443"},
		{`type: ss, ` + pw2022, "vision", ss2022 + nodesInText(" -> vless://UUID@192.0.2.4:443?flow=xtls-rprx-vision&security=tls&sni=192.0.2.4&type=tcp")},
		{`type: hysteria2, password: pw`, "anytls", "dae 不支持经过 AnyTLS 节点连接 Hysteria2"},
		{`type: vless, uuid: UUID, network: ws`, "http", "dae 不支持经过 HTTP 节点连接不使用 TLS 的 WebSocket 等传输"},
		{`type: trojan, password: pw`, "naive", "trojan://pw@a.example.com:443?sni=a.example.com#n -> naive+https://u:pw@192.0.2.10:443"},
		{`type: naive, username: u, password: pw`, "naive", "naive+https://u:pw@a.example.com:443#n -> naive+https://u:pw@192.0.2.10:443"},
		{`type: ss, ` + pw2022, "naive", ss2022 + " -> naive+https://u:pw@192.0.2.10:443"},
		{`type: vless, uuid: UUID, network: ws`, "naive", nodesInText("vless://UUID@a.example.com:443?security=none&type=ws#n -> naive+https://u:pw@192.0.2.10:443")},
		{`type: tuic, uuid: UUID, password: pw`, "naive", "dae 不支持经过 NaiveProxy 节点连接 TUIC"},
		{`type: anytls, password: pw`, "naive", "dae 不支持经过 NaiveProxy 节点连接 AnyTLS"},
		{`type: vless, uuid: UUID, network: ws`, "https", nodesInText("vless://UUID@a.example.com:443?security=none&type=ws#n -> https://192.0.2.3:443?sni=192.0.2.3")},
	} {
		plan := nodesInPlan(t, append([]string{c[0] + ", dialer-proxy: " + c[1]}, nodesInHops...)...)
		plan.Groups = []profile.PlannedGroup{{Name: "Groups", Members: []string{"Group"}}, {Name: "Group", Members: []string{"ss", "http"}},
			{Name: "Self", Members: []string{"n", "http"}}, {Name: "Empty"},
			{Name: "Some", Members: []string{"None", "n", "loop", "far", "ss"}}, {Name: "None", Members: []string{"ssh", "gone", "REJECT"}},
			{Name: "Circle", Members: []string{"Circle", "loop"}}}
		d := nodesInDae(t, plan, "")
		got := ""
		if d.labels["n"] != "" {
			got = d.links[0]
		}
		for _, n := range d.list {
			if reason, _, _ := strings.Cut(n.Message, "，已去掉"); got == "" && strings.Contains(n.Message, "个节点：n") {
				got = reason
			}
		}
		if got != c[2] {
			t.Errorf("%s through %s\n got %s\nwant %s", c[0], c[1], got, c[2])
		}
	}
}

// sing-box names what a node goes through, which ShadowTLS then does.
func TestChainsInSingBox(t *testing.T) {
	plan := nodesInPlan(t, append([]string{
		`name: a, type: socks5, dialer-proxy: far`,
		`name: b, type: ss, cipher: none, password: "", plugin: shadow-tls, plugin-opts: {host: b.example.com, version: 1}, dialer-proxy: ss`,
		`name: c, type: socks5, dialer-proxy: old`,
		`name: d, type: socks5, dialer-proxy: c`,
		`name: e, type: socks5, dialer-proxy: Groups`,
		`name: f, type: socks5, dialer-proxy: Groups`,
		`name: old, type: ssr, cipher: rc4-md5, password: pw, protocol: origin, obfs: plain`,
	}, nodesInHops[:len(nodesInHops)-1]...)...)
	plan.Groups = []profile.PlannedGroup{{Name: "Groups", Members: []string{"Group"}}, {Name: "Group", Members: []string{"ss", "f"}}}
	s := nodesInSingBox(plan)
	s.groups()
	detours, members := map[string]string{}, ""
	for _, o := range s.outbounds {
		if d := tree.Lookup(o, "detour"); d != nil {
			detours[tree.Lookup(o, "tag").Value] = d.Value
		}
		if tree.Lookup(o, "tag").Value == "Group" {
			members = nodesInJSON(t, tree.Lookup(o, "outbounds"))
		}
	}
	// What goes through a group cannot be in it.
	if members != `["ss"]` {
		t.Error("members", members)
	}
	if want := (map[string]string{"a": "far", "b": "b · ShadowTLS", "b · ShadowTLS": "ss", "e": "Groups", "f": "Groups", "far": "http"}); !maps.Equal(detours, want) {
		t.Errorf("got %v, want %v", detours, want)
	}
	want := []string{
		"一些 sing-box 程序不带 NaiveProxy，例如部分 Linux 版，它们会拒绝整份配置。sing-box version 列出的 Tags 里要有 with_naive_outbound",
		"sing-box 不支持 ShadowsocksR 节点，已去掉 1 个节点：old",
		"前置代理在 sing-box 里不可用，已去掉 2 个节点：c、d",
		"以策略组为前置代理的节点不能又在这个组里，否则 sing-box 无法启动，已从组里去掉",
	}
	if got := nodesInNotes(s.list); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Settings a node works without are left out with a note.
func TestNotesOnNodes(t *testing.T) {
	plan := nodesInPlan(t,
		`name: a, type: ss, cipher: none, password: "", udp-over-tcp: true, smux: {enabled: true}, plugin: v2ray-plugin, plugin-opts: {mode: websocket, headers: {X-A: b}}`,
		`name: b, type: http, tls: true, headers: {X-A: b}, interface-name: eth0, routing-mark: 1, ip-version: ipv4-prefer, tfo: true, mptcp: true`,
		`name: c, type: vless, uuid: UUID, tls: true, client-fingerprint: chrome, network: ws, ws-opts: {path: "/p?x=1", headers: {X-A: b}}, dialer-proxy: Group`,
		`name: d, type: hysteria2, password: pw, ports: 1-9, dialer-proxy: a`,
		`name: e, type: hysteria2, password: pw, ports: 1-9, hop-interval: 3-30`,
		`name: f, type: naive, username: u, password: pw, udp-over-tcp: true, extra-headers: "X-A: b"`,
		`name: g, type: naive, username: u, password: pw, udp: false, udp-over-tcp: true`)
	plan.Groups = []profile.PlannedGroup{{Name: "Group", Members: []string{"b"}}}
	d := nodesInDae(t, plan, "")
	want := []string{
		"dae 的链式代理只能经过固定的节点：前置代理是策略组的节点，会固定经过它的默认成员，默认成员不能用时经过组里下一个能用的",
		"dae 没有这些节点设置，已忽略：多路复用（smux）、UDP over TCP、WebSocket 请求头、出口网卡（interface-name）、路由标记（routing-mark）、IP 版本（ip-version）、" +
			"TCP Fast Open（tfo）、HTTP 代理的请求头、传输层的请求头、WebSocket 和 gRPC 等节点的浏览器指纹（client-fingerprint）、经过前置代理的端口跳跃（ports）、" +
			"NaiveProxy 的请求头（extra-headers）、NaiveProxy 的 UDP（udp-over-tcp）",
	}
	if got := nodesInNotes(d.list); !slices.Equal(got, want) {
		t.Errorf("dae\n got %q\nwant %q", got, want)
	}
	global := d.global()
	if got := nodesInJSON(t, obj("mptcp", tree.Lookup(global, "mptcp"), "udphop_interval", tree.Lookup(global, "udphop_interval"))); got != `{"mptcp":true,"udphop_interval":"5s"}` {
		t.Error("dae", got)
	}

	s := nodesInSingBox(nodesInPlan(t,
		`type: http, headers: {X-A: b}, interface-name: eth0, routing-mark: 1, ip-version: ipv4-prefer, tfo: true, mptcp: true`,
		`name: other, type: vless, uuid: UUID, network: ws, ws-opts: {path: "/p?x=1"}`))
	want = []string{
		"节点的路由标记（routing-mark）只能在 Linux 上使用，其他系统的 sing-box 会拒绝启动，因此没有写入",
		"sing-box 的传输路径不能带参数，已去掉 ? 后面的部分",
	}
	if got := nodesInNotes(s.list); !slices.Equal(got, want) {
		t.Errorf("sing-box\n got %q\nwant %q", got, want)
	}
	if got, want := nodesInJSON(t, s.outbounds[0]), `{"type":"http","tag":"n","server":"a.example.com","server_port":443,"headers":{"X-A":"b"},`+
		`"bind_interface":"eth0","tcp_fast_open":true,"tcp_multi_path":true,"domain_resolver":{"server":"system","strategy":"prefer_ipv4"}}`; got != want {
		t.Errorf("sing-box\n got %s\nwant %s", got, want)
	}
}

// dae imitates one browser for all nodes that let it.
func TestBrowsersInDae(t *testing.T) {
	const h2 = `type: vless, uuid: UUID, tls: true, network: h2, name: h2`
	nodes := []string{
		`type: trojan, password: pw, client-fingerprint: chrome`,
		`type: vless, uuid: UUID, tls: true, client-fingerprint: safari16`,
		`type: vless, uuid: UUID, tls: true, client-fingerprint: safari`,
		// REALITY and ShadowTLS have their own, and WebSocket none.
		`type: vless, uuid: UUID, tls: true, client-fingerprint: edge, reality-opts: {public-key: PBK}`,
		`type: vless, uuid: UUID, tls: true, client-fingerprint: edge, network: ws`,
		`type: ss, cipher: none, password: "", client-fingerprint: edge`,
		`type: tuic, uuid: UUID, client-fingerprint: edge`,
	}
	for _, c := range []struct {
		nodes          []string
		settings, want string
		usable         int
		// against are the nodes that keep dae from it.
		against string
	}{
		{nodes, "", `{"tls_implementation":"utls","utls_imitate":"safari"}`, 7, ""},
		// Not reliable in dae.
		{[]string{`type: trojan, password: pw, client-fingerprint: random`}, "", `{"tls_implementation":"utls","utls_imitate":"chrome"}`, 1, ""},
		{[]string{`type: trojan, password: pw`, h2}, "", `{}`, 2, ""},
		{append([]string{h2}, nodes...), "", `{}`, 8, "1 个节点：h2"},
		{append([]string{`type: trojan, password: pw, network: ws`}, nodes...), "", `{}`, 8, "1 个节点：n"},
		{append([]string{`type: ss, cipher: none, password: "", plugin: v2ray-plugin, plugin-opts: {mode: websocket, tls: true}`}, nodes...), "", `{}`, 8, "1 个节点：n"},
		// Told to, it does so anyway, and has no HTTP/2 then.
		{append([]string{h2}, nodes...), "tls_implementation: utls", `{"tls_implementation":"utls","utls_imitate":"safari"}`, 7, ""},
	} {
		d := nodesInDae(t, nodesInPlan(t, c.nodes...), c.settings)
		global := d.global()
		got := nodesInJSON(t, obj("tls_implementation", tree.Lookup(global, "tls_implementation"), "utls_imitate", tree.Lookup(global, "utls_imitate")))
		_, against, _ := strings.Cut(strings.Join(nodesInNotes(d.list), "\n"), "会连不上的有 ")
		against, _, _ = strings.Cut(against, "\n")
		if got != c.want || len(d.links) != c.usable || against != c.against {
			t.Errorf("%s with %q: %s, %d links, against it %q\nwant %s, %d links, against it %q",
				strings.Join(c.nodes, "\n"), c.settings, got, len(d.links), against, c.want, c.usable, c.against)
		}
	}
}
