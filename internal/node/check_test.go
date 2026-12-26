package node

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"maps"
	"math/big"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"
)

// checkInText fills in the keys of the nodes below.
func checkInText(text string) string {
	return strings.NewReplacer("UUID", testUUID, "PBK", realityKey, "SID", realitySID, "WGKEY", wgKey, "PIN", certSHA256,
		"MASQUEKEY", masqueKey, "MASQUEPUB", masquePublic, "PEMCERT", inJSON(clientCert), "PEMKEY", inJSON(clientKey), "PEM", pemBlock,
		"STATICKEY", strings.Repeat("0f", 256), "STATICTEXT", inJSON(staticText), "RAWKEY", strings.TrimRight(wgKey, "="),
		"IDENTITY", "8056c2e21c:0:"+strings.Repeat("0a", 64)+":"+strings.Repeat("0b", 64)).Replace(text)
}

// masqueKey and masquePublic are a pair of keys as MASQUE has them.
var masqueKey, masquePublic = func() (string, string) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	private, _ := x509.MarshalECPrivateKey(key)
	public, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	return base64.StdEncoding.EncodeToString(private), base64.StdEncoding.EncodeToString(public)
}()

// pemBlock has the form of a certificate, and nothing in it.
const pemBlock = `"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----"`

// staticText is a static key of OpenVPN the way OpenVPN writes it.
var staticText = "-----BEGIN OpenVPN Static key V1-----\n" + strings.Repeat(strings.Repeat("0f", 16)+"\n", 16) +
	"-----END OpenVPN Static key V1-----"

// checkInProxy is a node of the tables below as a list has it. Its server is
// a.example.com:443 unless it says otherwise.
func checkInProxy(text string) string {
	if !strings.Contains(text, "server:") {
		text += ", server: a.example.com"
	}
	if !strings.Contains(text, " port:") {
		text += ", port: 443"
	}
	return "- {name: n, " + checkInText(text) + "}"
}

// refusedNodes are nodes Mihomo would refuse the whole config for, and why.
var refusedNodes = [][2]string{
	{`password: x`, "缺少 type"},
	{`type: juicity, uuid: UUID, password: x`, "暂不支持节点类型 juicity"},
	{`type: ss, cipher: aes-128-gcm`, "缺少密码"},
	{`type: ss, password: x`, "缺少加密方式"},
	{`type: ss, password: x, cipher: aes-129-gcm`, "暂不支持加密方式 aes-129-gcm"},
	{`type: ss, password: c2hvcnQ=, cipher: 2022-blake3-aes-128-gcm`, "2022-blake3-aes-128-gcm 的密码需要是 16 字节密钥的 Base64"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: obfs, plugin-opts: {mode: ws}`, "暂不支持 obfs 模式 ws"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: v2ray-plugin`, "缺少 plugin-opts.mode"},
	{`type: ssr, password: x, cipher: aes-256-cfb, obfs: plain, protocol: auth_chain_c`, "暂不支持 ShadowsocksR 的协议 auth_chain_c"},
	{`type: vmess, cipher: auto`, "缺少 UUID"},
	{`type: vmess, uuid: UUID, cipher: rc4`, "暂不支持加密方式 rc4"},
	{`type: vless, uuid: UUID, flow: xtls-rprx-direct`, "暂不支持流控 xtls-rprx-direct"},
	{`type: vless, uuid: UUID, encryption: mlkem768x25519plus.native`, "VLESS 的 encryption 无效"},
	{`type: vless, uuid: UUID, tls: true, reality-opts: {public-key: abc}`, "REALITY 公钥无效，需要是 32 字节的 Base64"},
	{`type: vless, uuid: UUID, tls: true, reality-opts: {public-key: PBK, short-id: xyz}`, `REALITY 的 short id "xyz" 无效，需要是十六进制，偶数位，最多 16 位`},
	{`type: vless, uuid: UUID, reality-opts: {public-key: PBK}`, "REALITY 需要开启 TLS"},
	{`type: vless, uuid: UUID, network: xhttp, xhttp-opts: {mode: fast}`, "暂不支持 XHTTP 的 fast 模式"},
	{`type: trojan, password: x, reality-opts: {public-key: PBK}, shadow-tls-opts: {password: x}`, "REALITY 和 ShadowTLS 不能同时使用"},
	{`type: trojan, password: x, ss-opts: {enabled: true}`, "缺少 ss-opts.password"},
	{`type: trojan, password: x, ech-opts: {enable: true, config: "!"}`, "ECH 配置不是有效的 Base64"},
	{`type: trojan, password: x, smux: {enabled: true, protocol: x}`, "暂不支持多路复用协议 x"},
	{`type: trojan, password: x, port: [1]`, "port 需要是整数"},
	{`type: anytls, password: [x]`, "password 需要是文本"},
	{`type: socks5, udp: perhaps`, "udp 需要是 true 或 false"},
	{`type: http, headers: [x]`, "headers 需要是对象"},
	{`type: snell, psk: x, version: 7`, "暂不支持 Snell v7"},
	{`type: snell, psk: short, version: 6`, "Snell v6 的密码（psk）需要是 12 到 255 个字节"},
	{`type: hysteria, up: fast, down: 100`, `上传速度（up） "fast" 无效，需要是类似 100 Mbps 的写法`},
	{`type: hysteria, up: 100, down: 0 Mbps`, `下载速度（down） "0 Mbps" 无效，需要是类似 100 Mbps 的写法`},
	{`type: hysteria, up-speed: 100`, "缺少下载速度（down）"},
	{`type: hysteria2, obfs: salamander`, "缺少混淆密码（obfs-password）"},
	{`type: hysteria2, ports: 1-2, hop-interval: 15s`, `端口跳跃间隔 "15s" 无效，需要是秒数，例如 30 或 15-30`},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY`, "缺少本机地址"},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: home`, `本机地址 "home" 无效，需要是 IP 地址，例如 10.0.0.2/32`},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: 10.0.0.2, ipv6: 10.0.0.3`, "ip 和 ipv6 需要各是一个 IPv4 和 IPv6 地址"},
	{`type: ssh, username: root, host-key: [x]`, `SSH 主机密钥 "x" 无效`},
	{`type: mieru, username: u, password: x, transport: TCP, port-range: 1-2`, "port 和 port-range 只能填写一个"},
	{`type: rematch`, "缺少 target-rematch-name 或 target-sub-rule"},
	{`type: shadowquic, quic-versions: [v3]`, "暂不支持 QUIC 版本 v3"},
	{`type: sudoku`, "缺少密钥（key）"},
	{`type: sudoku, key: ""`, "缺少密钥（key）"},
	{`type: sudoku, key: k, aead-method: rc4`, "暂不支持加密方式 rc4"},
	{`type: sudoku, key: k, table-type: up_ascii`, "暂不支持 table-type up_ascii"},
	{`type: sudoku, key: k, table-type: up_ascii_down_emoji`, "暂不支持 table-type up_ascii_down_emoji"},
	{`type: sudoku, key: k, padding-rate: 1.5`, "padding-rate 需要在 0 到 1 之间"},
	{`type: sudoku, key: k, padding-rate: "-0.1"`, "padding-rate 需要在 0 到 1 之间"},
	{`type: sudoku, key: k, padding-rate: few`, "padding-rate 需要是数字"},
	{`type: sudoku, key: k, padding-rate: [0.5]`, "padding-rate 需要是数字"},
	{`type: sudoku, key: k, udp-mode: "on"`, "udp-mode 只用于 Sudoku v2，需要同时填写 server-key"},
	{`type: sudoku, key: k, udp-mode: 0`, "udp-mode 只用于 Sudoku v2，需要同时填写 server-key"},
	{`type: sudoku, key: k, conns: 4`, "conns 只用于 Sudoku v2，需要同时填写 server-key"},
	{`type: sudoku, key: k, server-key: WGKEY`, "Sudoku v2 的 key 无效，需要是 32 字节的 Base64"},
	{`type: sudoku, key: RAWKEY, server-key: c2hvcnQ`, "Sudoku v2 的 server-key 无效，需要是 32 字节的 Base64"},
	{`type: sudoku, key: RAWKEY, server-key: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA`, "Sudoku v2 的 server-key 无效"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, padding-rate: 2`, "padding-rate 需要在 0 到 1 之间"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, table-type: up_ascii_down_entropy`, "暂不支持 Sudoku v2 的 table-type up_ascii_down_entropy"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, udp-mode: maybe`, "暂不支持 udp-mode maybe"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, httpmask: {mode: ws}`, "暂不支持 Sudoku v2 的 httpmask.mode"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, httpmask: {host: a.com/x}`, `httpmask.host "a.com/x" 无效，需要是域名`},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, udp-mode: force, httpmask: {}`, "udp-mode 为 force 时，httpmask 需要开启 tls"},
	{`type: sudoku, key: k, custom-table: xxppvvv`, `custom-table "xxppvvv" 无效`},
	{`type: sudoku, key: k, custom-tables: [xpxvvpvv, xxxxxxxx]`, `custom-table "xxxxxxxx" 无效`},
	{`type: sudoku, key: k, http-mask-mode: quic`, "暂不支持 HTTP 伪装模式 quic"},
	{`type: sudoku, key: k, multiplex: maybe`, "暂不支持多路复用 maybe"},
	{`type: sudoku, key: k, httpmask: {path-root: a/b}`, `path-root "a/b" 无效`},
	{`type: masque, private-key: MASQUEKEY, ip: 10.0.0.2`, "缺少公钥"},
	{`type: masque, private-key: abc, public-key: MASQUEPUB, ip: 10.0.0.2`, "MASQUE 的私钥无效，需要是 ECDSA 私钥（DER）的 Base64"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEKEY, ip: 10.0.0.2`, "MASQUE 的公钥无效，需要是 ECDSA 公钥（DER）的 Base64"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB`, "缺少本机地址"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, ip: 10.0.0.2, handshake-timeout: -1`, "handshake-timeout 不能小于 0"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, ip: 10.0.0.2, ip-stack: {mode: lwip}`, "暂不支持 ip-stack.mode lwip"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, ip: "fd00::2", mtu: 1200`, "有 IPv6 地址时，MTU 不能小于 1280"},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, ip: 10.0.0.2, mtu: 50`, "mtu 需要在 68 到 65535 之间"},
	{`type: trusttunnel, alpn: [h3]`, "alpn 需要有 h2"},
	{`type: trusttunnel, quic: true, alpn: [h2]`, "alpn 需要有 h3"},
	{`type: trusttunnel, port: ""`, "缺少端口"},
	{`type: openvpn, username: u`, "缺少 CA 证书（ca）"},
	{`type: openvpn, username: u, ca: abc`, "ca 里没有可用的证书，需要是 PEM 格式的文本"},
	{`type: openvpn, ca: PEMCERT`, "缺少用户名，或者 cert 和 key"},
	{`type: openvpn, ca: PEMCERT, cert: PEMCERT`, "cert 和 key 需要一起填写"},
	{`type: openvpn, ca: PEMCERT, cert: PEMCERT, key: abc`, "客户端证书或私钥无效"},
	{`type: openvpn, ca: PEMCERT, username: u, dev: tap`, "暂不支持 OpenVPN 的 tap 设备"},
	{`type: openvpn, ca: PEMCERT, username: u, proto: sctp`, "暂不支持 OpenVPN 的 proto sctp"},
	{`type: openvpn, ca: PEMCERT, username: u, cipher: BF-CBC`, "暂不支持加密方式 BF-CBC"},
	{`type: openvpn, ca: PEMCERT, username: u, auth: whirlpool`, "暂不支持 OpenVPN 的 auth whirlpool"},
	{`type: openvpn, ca: PEMCERT, username: u, key-direction: 2`, `key-direction "2" 无效`},
	{`type: openvpn, ca: PEMCERT, username: u, tls-auth: abc`, "tls-auth 不是有效的 OpenVPN 静态密钥"},
	{`type: openvpn, ca: PEMCERT, username: u, tls-crypt-v2: PEM`, "tls-crypt-v2 不是有效的 OpenVPN 客户端密钥"},
	{`type: openvpn, ca: PEMCERT, username: u, tls-auth: STATICKEY, tls-crypt: STATICKEY`, "tls-auth 和 tls-crypt 只能填写一个"},
	{`type: openvpn, ca: PEMCERT, username: u, tran-window: -1`, "tran-window 需要在 0 到 2147483647 之间"},
	{`type: openvpn, ca: PEMCERT, username: u, ping: 10000000000`, "ping 需要在 0 到 2147483647 之间"},
	{`type: tailscale, advertise-tags: [server]`, `advertise-tags "server" 无效，需要是类似 tag:proxy 的写法`},
	{`type: tailscale, advertise-tags: "tag:a, tag:1a"`, `advertise-tags "tag:1a" 无效，需要是类似 tag:proxy 的写法`},
	{`type: naive, protocol: socks`, "暂不支持 NaiveProxy 的 protocol socks"},
	{`type: naive, server: 1.2.3.400`, `服务器地址 "1.2.3.400" 无效，需要是域名或 IP 地址`},
	{`type: naive, sni: "a.com:443"`, `sni "a.com:443" 无效，需要是域名或 IP 地址`},
	{`type: naive, sni: "fe80::1%eth0"`, `sni "fe80::1%eth0" 无效，需要是域名或 IP 地址`},
	{`type: naive, sni: a.0x1z.0x1g.0xfffffffff`, `sni "a.0x1z.0x1g.0xfffffffff" 无效，需要是域名或 IP 地址`},
	{`type: naive, sni: a.12`, `sni "a.12" 无效，需要是域名或 IP 地址`},
	{`type: naive, udp-over-tcp-version: 3`, "暂不支持第 3 版 UDP over TCP"},
	{`type: naive, insecure-concurrency: -1`, "insecure-concurrency 需要在 1 到 2147483647 之间"},
	{`type: naive, idle-timeout: 4294967296`, "idle-timeout 需要在 1 到 2147483647 之间"},
	{`type: naive, ca: abc`, "ca 里没有可用的证书，需要是 PEM 格式的文本"},
	{`type: naive, protocol: quic, ca: PEM`, "ca 里没有可用的证书，需要是 PEM 格式的文本"},
	{`type: naive, protocol: http, ech-opts: {enable: true}`, "NaiveProxy 只有在 protocol 是 https 或 quic 时才能使用 ECH"},
	{`type: naive, extra-headers: {X-A: {a: 1}}`, "extra-headers.X-A 需要是文本"},
	{`type: zerotier`, "缺少网络 ID（network）"},
	{`type: zerotier, network: 8056c2e21c`, `ZeroTier 网络 ID "8056c2e21c" 无效，需要是 16 位十六进制`},
	{`type: zerotier, network: "0000000000000001"`, `ZeroTier 网络 ID "0000000000000001" 无效`},
	{`type: zerotier, network: 8056c2e21c000001, mtu: 100`, "mtu 需要在 1280 到 10000 之间"},
	{`type: zerotier, network: 8056c2e21c000001, identity-secret: x`, "ZeroTier 的 identity-secret 无效"},
	{`type: zerotier, network: 8056c2e21c000001, primary-port: 9993, secondary-port: 9993`, "primary-port 和 secondary-port 不能相同"},
	{`type: zerotier, network: 8056c2e21c000001, orbit: [{world: 1, seed: 2}]`, "orbit 的 world 需要是 16 位、seed 需要是 10 位的十六进制 ID"},
	{`type: zerotier, network: 8056c2e21c000001, orbit: [{world: 8056c2e21c000001, seed: 8056c2e21c}, {world: 8056c2e21c000001, seed: 8056c2e21d}]`,
		"orbit 里有两个 world 相同"},
	{`type: zerotier, network: 8056c2e21c000001, tcp-fallback-mode: always`, "暂不支持 tcp-fallback-mode always"},
	{`type: zerotier, network: 8056c2e21c000001, tcp-fallback-relay: relay`, `tcp-fallback-relay "relay" 无效`},
	{`type: zerotier, network: 8056c2e21c000001, remote-trace-target: ff56c2e21c`, `remote-trace-target "ff56c2e21c" 无效`},
	{`type: easytier`, "缺少网络名称（network-name）"},
	{`type: easytier, network-name: home`, "缺少 peers"},
	{`type: easytier, network-name: home, no-listener: true, listeners: [tcp://0.0.0.0:11010]`, "开启 no-listener 时不能填写 listeners"},
	{`type: easytier, network-name: home, peers: ["tcp://a.example.com:11010?x=%zz&%zz=1"]`, `peers "tcp://a.example.com:11010?x=%zz&%zz=1" 无效`},
	{`type: easytier, network-name: home, peers: ["tcp://a.example.com:11010"], local-public-key: x`,
		"填写 local-public-key 时还需要 local-private-key"},
	{`type: easytier, network-name: home, peers: ["tcp://a.example.com:11010?peer_public_key=x"], secure-mode: false`,
		"使用密钥时不能关闭 secure-mode"},
}

// uselessNodes are nodes that Mihomo starts with, but that never connect.
var uselessNodes = [][2]string{
	{`type: trojan, password: x, server: ""`, "缺少服务器地址"},
	{`type: trojan, password: x, server: "https://a.com/x"`, `服务器地址 "https://a.com/x" 无效，需要是域名或 IP 地址`},
	{`type: trojan, password: x, server: "a.com:443"`, `服务器地址 "a.com:443" 无效，需要是域名或 IP 地址`},
	{`type: wireguard, private-key: WGKEY, peers: [{server: "a.com:1", port: 1, public-key: WGKEY, allowed-ips: 0.0.0.0/0}], ip: 10.0.0.2`,
		`服务器地址 "a.com:1" 无效，需要是域名或 IP 地址`},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: 10.0.0.2, persistent-keepalive: 70000`, "persistent-keepalive 需要在 0 到 65535 之间"},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ipv6: "fd00::2", mtu: 1200`, "有 IPv6 地址时，MTU 不能小于 1280"},
	{`type: tuic, uuid: UUID, password: x, ip: "1.2.3.4:443"`, `服务器地址 "1.2.3.4:443" 无效，需要是域名或 IP 地址`},
	{`type: trojan, password: x, ech-opts: {enable: true, config: AEX+DQBB}`, "ECH 配置不完整"},
	{`type: hysteria, up: 100, down: 100, ports: 1-9, hop-interval: -5`, "hop-interval 不能小于 0"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: kcptun, plugin-opts: {conn: 65536}`, "conn 需要在 1 到 65535 之间"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: kcptun, plugin-opts: {keepalive: -5}`, "keepalive 需要在 0 到 65535 之间"},
	{`type: openvpn, username: u, ca: PEM`, "ca 里没有可用的证书，需要是 PEM 格式的文本"},
	{`type: openvpn, ca: PEMCERT, cert: PEMCERT, key: PEM`, "客户端证书或私钥无效"},
	{`type: tailscale, auth-key: tskey-client-x`, "auth-key 是 OAuth 客户端密钥时，需要填写 advertise-tags"},
	{`type: sudoku, key: RAWKEY, server-key: RAWKEY, conns: 1000000`, "conns 需要在 1 到 32767 之间"},
	{`type: naive, server: 1.2.3`, `服务器地址 "1.2.3" 无效，需要是域名或 IP 地址`},
	{`type: trojan, password: x, port: 70000`, "端口 70000 无效"},
	{`type: trojan, password: x, port: 12e45`, "端口 12e45 无效"},
	{`type: trojan, password: x, fingerprint: abc`, `证书指纹 "abc" 无效，需要是 SHA-256 的十六进制或 Base64`},
	{`type: trojan, password: x, certificate: "-----BEGIN CERTIFICATE-----"`, "客户端证书或私钥无效"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: "", password: x}`, "缺少 plugin-opts.host"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: a.com, password: x, version: 6}`, "暂不支持第 6 版 ShadowTLS"},
	{`type: snell, psk: x, version: 4, obfs-opts: {mode: shadow-tls, host: a.com, password: x, version: 4}`, "暂不支持第 4 版 ShadowTLS"},
	{`type: wireguard, private-key: WGKEY, public-key: abc, ip: 10.0.0.2`, "WireGuard 的公钥无效，需要是 32 字节的 Base64 或十六进制"},
	{`type: tuic, uuid: home, password: x`, `UUID "home" 无效，需要是形如 123e4567-e89b-12d3-a456-426614174000 的十六进制数`},
	{`type: tuic, uuid: 01234567-89abcdef0123-4567-89abcdef, password: x`, `UUID "01234567-89abcdef0123-4567-89abcdef" 无效，需要是形如 123e4567-e89b-12d3-a456-426614174000 的十六进制数`},
}

// acceptedNodes are nodes in the words of others, and what they come to
// without name, type, server and port.
var acceptedNodes = [][2]string{
	{`type: SS, server: "[::1]", port: " 443", cipher: Dummy, password: x, udp: "yes"`, `{"cipher":"none","password":"x","udp":true}`},
	// What YAML takes for numbers and dates is the text it was.
	{`type: trojan, password: 0123`, `{"password":"0123"}`},
	{`type: trojan, password: 1.10, sni: 2024-01-02, alpn: h3`, `{"alpn":["h3"],"password":"1.10","sni":"2024-01-02"}`},
	// Clients take the name of a host as it is, and DNS and TLS have other letters than people.
	{`type: vless, uuid: UUID, tls: true, servername: b。example.com, network: ws, ws-opts: {headers: {host: 例子.com, X-Name: 例子.com}}`,
		`{"network":"ws","servername":"b.example.com","tls":true,"uuid":"UUID","ws-opts":{"headers":{"Host":"xn--fsqu00a.com","X-Name":"例子.com"}}}`},
	{`type: wireguard, private-key: WGKEY, ip: 10.0.0.2, peers: [{server: 例子.com, port: 1, public-key: WGKEY, allowed-ips: 0.0.0.0/0}]`,
		`{"ip":"10.0.0.2","peers":[{"allowed-ips":["0.0.0.0/0"],"port":1,"public-key":"WGKEY","server":"xn--fsqu00a.com"}],"private-key":"WGKEY"}`},
	// The address to connect to is the server for all clients.
	{`type: tuic, uuid: UUID, ip: "[2001:db8::1]"`, `{"sni":"a.example.com","uuid":"UUID"}`},
	{`type: tuic, uuid: UUID, ip: 192.0.2.1, sni: b.example.com`, `{"sni":"b.example.com","uuid":"UUID"}`},
	{`type: vless, uuid: 12345678901234567890123456789012, tls: 1, reality_opts: {PublicKey: x, public_key: PBK, short-id: 12e45678}`,
		`{"client-fingerprint":"chrome","reality-opts":{"PublicKey":"x","public-key":"PBK","short-id":"12e45678"},"tls":true,"uuid":"12345678901234567890123456789012"}`},
	{`type: vless, uuid: UUID, tls: true, client-fingerprint: Safari, reality-opts: {public-key: PBK, short-id: 0123}`,
		`{"client-fingerprint":"safari","reality-opts":{"public-key":"PBK","short-id":"0123"},"tls":true,"uuid":"UUID"}`},
	{`type: vless, uuid: UUID, tls: true, reality-opts: {public-key: ""}, reality_opts: {public-key: PBK}, Reality-Opts: {public-key: PBK}`, `{"tls":true,"uuid":"UUID"}`},
	// Nothing is no setting, and neither is a disguise without its own.
	{`type: vmess, uuid: UUID, tls: false, servername: null, routing-mark: "", reality-opts: {public-key: ""}`, `{"alterId":0,"cipher":"auto","tls":false,"uuid":"UUID"}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: chacha20-ietf-poly1305, tls: true, network: WS, alpn: "h2,http/1.1", ws-opts: {path: /, headers: {Host: null, X: 1}}`,
		`{"alpn":["http/1.1"],"alterId":0,"cipher":"chacha20-poly1305","network":"ws","tls":true,"uuid":"UUID","ws-opts":{"headers":{"X":"1"},"path":"/"}}`},
	{`type: trojan, password: x, network: ws, alpn: [h2]`, `{"network":"ws","password":"x"}`},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: a.com, password: x, version: 0}`,
		`{"cipher":"aes-128-gcm","password":"x","plugin":"shadow-tls","plugin-opts":{"host":"a.com","password":"x"}}`},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: "", password: x, skip-cert-verify: yes}`,
		`{"cipher":"aes-128-gcm","password":"x","plugin":"shadow-tls","plugin-opts":{"host":"","password":"x","skip-cert-verify":true}}`},
	// The browser belongs into another setting.
	{`type: anytls, password: x, fingerprint: chrome`, `{"client-fingerprint":"chrome","password":"x"}`},
	{`type: snell, psk: x, udp: true, obfs-opts: {mode: HTTP}`, `{"obfs-opts":{"mode":"http"},"psk":"x","version":1}`},
	{`type: snell, psk: x, udp: true, version: "4"`, `{"psk":"x","udp":true,"version":4}`},
	{`type: hysteria2, ports: "2000-1000/3000", hop-interval: 30-15`, `{"hop-interval":"15-30","ports":"1000-2000,3000"}`},
	// Mihomo goes without a speed it cannot read, or gets one it can.
	{`type: hysteria2, up: 0, down: fast`, `{}`},
	{`type: hysteria2, up: 20 mbps, down: 12.5 MB/s`, `{"down":"100 Mbps","up":"20 Mbps"}`},
	{`type: hysteria2, up: 50, down: 5 MBps`, `{"down":"5 MBps","up":"50 Mbps"}`},
	// In the words of Stash, whose own ones come first in Mihomo.
	{`type: hysteria, up-speed: 20, down-speed: 100, down: 50, obfs-protocol: wechat-video`, `{"down":"100 Mbps","protocol":"wechat-video","up":"20 Mbps"}`},
	// Mihomo does not know these.
	{`type: hysteria2, auth: 0123, up-speed: 20, down-speed: 100, server-cert-fingerprint: "` + strings.Repeat("A1:", 31) + `A1"`,
		`{"down":"100 Mbps","fingerprint":"` + strings.Repeat("a1", 32) + `","password":"0123","up":"20 Mbps"}`},
	{`type: ssh, user: root, password: x`, `{"password":"x","username":"root"}`},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, preshared-key: WGKEY, ip: 10.0.0.2, keepalive: 25`,
		`{"ip":"10.0.0.2","persistent-keepalive":25,"pre-shared-key":"WGKEY","private-key":"WGKEY","public-key":"WGKEY"}`},
	// Each address where it belongs. The other stack goes by no least size.
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: "fd00::2/64", ipv6: 10.0.0.2, mtu: 1200, ip-stack: {mode: gVisor}`,
		`{"ip":"10.0.0.2","ip-stack":{"mode":"gvisor"},"ipv6":"fd00::2/64","mtu":1200,"private-key":"WGKEY","public-key":"WGKEY"}`},
	{`type: hysteria2, password: x, bbr-profile: Aggressive`, `{"bbr-profile":"aggressive","password":"x"}`},
	{`type: tuic, uuid: UUID, password: x, bbr-profile: fastest`, `{"password":"x","uuid":"UUID"}`},
	{`type: tuic, uuid: 0123456789abcdef0123456789abcdef, password: x`, `{"password":"x","uuid":"0123456789abcdef0123456789abcdef"}`},
	{`type: tuic, uuid: home, token: x`, `{"token":"x","uuid":"home"}`},
	// A certificate for the name everyone checks for.
	{`type: trojan, password: x, sni: b.example.com, name-cert-verify: B.example.com, skip-cert-verify: true`, `{"password":"x","sni":"b.example.com"}`},
	{`type: vless, uuid: UUID, tls: true, name-cert-verify: a.example.com`, `{"tls":true,"uuid":"UUID"}`},
	{`type: vless, uuid: UUID, tls: true, servername: b.example.com, name-cert-verify: a.example.com`,
		`{"name-cert-verify":"a.example.com","servername":"b.example.com","tls":true,"uuid":"UUID"}`},
	// It asks for the host of the WebSocket.
	{`type: vmess, uuid: UUID, tls: true, network: ws, ws-opts: {headers: {Host: b.example.com}}, name-cert-verify: a.example.com`,
		`{"alterId":0,"cipher":"auto","name-cert-verify":"a.example.com","network":"ws","tls":true,"uuid":"UUID","ws-opts":{"headers":{"Host":"b.example.com"}}}`},
	{`type: trojan, password: x, smux: {enabled: true, brutal-opts: {enabled: true, up: 50}}`, `{"password":"x","smux":{"enabled":true}}`},
	{`type: trojan, password: x, smux: {enabled: true, brutal-opts: {enabled: true, up: 50, down: 1 Gbps}}`,
		`{"password":"x","smux":{"brutal-opts":{"down":"1 Gbps","enabled":true,"up":"50 Mbps"},"enabled":true}}`},
	{`type: wireguard, private-key: "` + strings.Repeat("07", 32) + `", public-key: WGKEY, ip: 10.0.0.2, reserved: 1/2/3, allowed-ips: "10.0.0.0/8, 1.1.1.1"`,
		`{"allowed-ips":["10.0.0.0/8","1.1.1.1/32"],"ip":"10.0.0.2","private-key":"WGKEY","public-key":"WGKEY","reserved":[1,2,3]}`},
	// The file is on the device.
	{`type: ssh, username: root, private-key: ~/.ssh/id_ed25519`, `{"private-key":"~/.ssh/id_ed25519","username":"root"}`},
	// What only Mihomo has.
	{`type: vmess, uuid: UUID, network: ws, ws-opts: {headers: {host: b.example.com, HOST: c.example.com, Host: a.example.com, x-key: 1}}`,
		`{"alterId":0,"cipher":"auto","network":"ws","uuid":"UUID","ws-opts":{"headers":{"Host":"a.example.com","X-Key":"1"}}}`},
	{`type: vmess, uuid: UUID, network: http, http-opts: {headers: {host: [b.example.com], Host: null}}`,
		`{"alterId":0,"cipher":"auto","http-opts":{"headers":{"Host":["b.example.com"]}},"network":"http","uuid":"UUID"}`},
	{`type: gost-relay, password: 0123, tls: 1, ws_opts: {path: /, headers: {Host: a.example.com}}`,
		`{"password":"0123","tls":true,"ws-opts":{"headers":{"Host":"a.example.com"},"path":"/"}}`},
	{`type: shadowquic, username: u, password: 0123, alpn: h3, quic-versions: [v1, RFC_9369]`,
		`{"alpn":["h3"],"password":"0123","quic-versions":["v1","RFC_9369"],"username":"u"}`},
	{`type: sudoku, key: 0123, aead-method: AES-128-GCM, padding-rate: "0.5", table-type: up_ascii_down_entropy, custom-table: XP XVVPVV, httpmask: {mode: ws, multiplex: "off", path-root: /a/}`,
		`{"aead-method":"aes-128-gcm","custom-table":"XP XVVPVV","httpmask":{"mode":"ws","multiplex":"off","path-root":"/a/"},"key":"0123","padding-rate":0.5,"table-type":"up_ascii_down_entropy"}`},
	// A layout of bytes that are text is not asked for one.
	{`type: sudoku, key: k, table-type: prefer_ascii, custom-table: any`, `{"custom-table":"any","key":"k","table-type":"prefer_ascii"}`},
	{`type: sudoku, key: " WGKEY", server-key: "` + strings.Repeat("07", 32) + `", padding-rate: 1, table-type: Prefer_Entropy, udp-mode: Force, conns: 4, httpmask: {tls: true, host: "a.com:443"}`,
		`{"conns":4,"httpmask":{"host":"a.com:443","tls":true},"key":"RAWKEY","padding-rate":1,"server-key":"RAWKEY","table-type":"prefer_entropy","udp-mode":"force"}`},
	{`type: sudoku, key: WGKEY, server-key: WGKEY, httpmask: {disable: true, mode: ws}`,
		`{"httpmask":{"disable":true,"mode":"ws"},"key":"RAWKEY","server-key":"RAWKEY"}`},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, ip: 172.16.0.2, ipv6: fd00::2/128, remote-dns-resolve: true, dns: 1.1.1.1`,
		`{"dns":["1.1.1.1"],"ip":"172.16.0.2","ipv6":"fd00::2/128","private-key":"MASQUEKEY","public-key":"MASQUEPUB","remote-dns-resolve":true}`},
	{`type: masque, private-key: MASQUEKEY, public-key: MASQUEPUB, network: H3-L4proxy`,
		`{"network":"h3-l4proxy","private-key":"MASQUEKEY","public-key":"MASQUEPUB"}`},
	{`type: trusttunnel, username: u, password: x, quic: true, alpn: [h3]`, `{"alpn":["h3"],"password":"x","quic":true,"username":"u"}`},
	{`type: openvpn, ca: PEMCERT, username: u, cipher: aes-256-gcm, proto: TCP4-client, auth: SHA-1, tls-auth: STATICKEY, key-direction: 1, peer-info: {IV_VER: 2.6}`,
		`{"auth":"SHA-1","ca":PEMCERT,"cipher":"aes-256-gcm","key-direction":"1","peer-info":{"IV_VER":"2.6"},"proto":"tcp4-client","tls-auth":STATICTEXT,"username":"u"}`},
	{`type: openvpn, ca: ` + inJSON("Certificate:\n    Data:\n"+clientCert+"\n"+strings.Trim(pemBlock, `"`)+"\n") + `, cert: PEMCERT, key: PEMKEY`,
		`{"ca":PEMCERT,"cert":PEMCERT,"key":PEMKEY}`},
	{`type: tailscale, auth_key: tskey-1, accept-routes: "yes"`, `{"accept-routes":true,"auth-key":"tskey-1"}`},
	{`type: tailscale, auth_key: tskey-client-1, advertise-tags: "tag:proxy, tag:a-1"`, `{"advertise-tags":["tag:proxy","tag:a-1"],"auth-key":"tskey-client-1"}`},
	{`type: naive, username: u, extra-headers: no header`, `{"username":"u"}`},
	{`type: naive, username: u, password: 0123, protocol: QUIC, sni: 例子.com, ca: PEMCERT, udp: true, udp-over-tcp: true, udp-over-tcp-version: 2, extra-headers: "x-b: 2\r\nx-a:1\nX-B: 3\nno header\nbad name: 1"`,
		`{"ca":PEMCERT,"extra-headers":"X-A: 1\r\nX-B: 3","password":"0123","protocol":"quic","sni":"xn--fsqu00a.com","udp":true,"udp-over-tcp":true,"udp-over-tcp-version":2,"username":"u"}`},
	// Stash has a switch for QUIC, and the headers in a mapping. Without TLS
	// nobody looks at certificates.
	{`type: naive, quic: true, extra-headers: {x-a: 1, X-C: "a b"}, server: "2001:db8::1"`, `{"extra-headers":"X-A: 1\r\nX-C: a b","protocol":"quic"}`},
	{`type: naive, quic: true, protocol: http, ca: abc, sni: -a_b-.c., server: a_b.例子.com`, `{"ca":"abc","protocol":"http","sni":"-a_b-.c."}`},
	// The ID is no number, whatever it looks like.
	{`type: zerotier, network: 1234567890123456, primary-port: 9993, secondary-port: -1, orbit: [{world: 80560000000000e1, seed: 1234567890}]`,
		`{"network":"1234567890123456","orbit":[{"seed":"1234567890","world":"80560000000000e1"}],"primary-port":9993,"secondary-port":-1}`},
	{`type: easytier, network-name: 0123, network-secret: x, peers: tcp://a.example.com:11010, no-listener: true`,
		`{"network-name":"0123","network-secret":"x","no-listener":true,"peers":["tcp://a.example.com:11010"]}`},
	{`type: easytier, network-name: home, no-listener: false`, `{"network-name":"home","no-listener":false}`},
	// What the tables do not know is passed on.
	{`type: gost-relay, more: {a: [1, x]}`, `{"more":{"a":[1,"x"]}}`},
}

func TestMbps(t *testing.T) {
	for rate, want := range map[string]int{"": 0, "fast": 0, "0": 0, "0.0 Mbps": 0, "-5": 0, "50": 50, " 50 ": 50, "50M": 50, "20 mbps": 20,
		"30 mb": 30, "100 Mbit/s": 100, "1 Gbps": 1000, "2 Tbps": 2000000, "12.5 MB/s": 100, "5 MBps": 40, "1500 Kbps": 2, "1 Kbps": 1,
		"8000000 bps": 8, "8000000 b": 8, "99999999999999999999 Tbps": 2147483647, "5 apples": 0} {
		if got := Mbps(rate); got != want {
			t.Errorf("%q: got %d, want %d", rate, got, want)
		}
	}
}

// The panel has a name for every type, and for nothing else.
func TestPanelNamesEveryType(t *testing.T) {
	src, err := os.ReadFile("../../web/src/components/library/node.ts")
	if err != nil {
		t.Fatal(err)
	}
	table := regexp.MustCompile(`(?s)const TYPES = new Map\(\[(.*?)\n\]\)`).FindSubmatch(src)
	if table == nil {
		t.Fatal("node.ts has no table of types")
	}
	named, known := map[string]string{}, map[string]string{}
	for _, m := range regexp.MustCompile(`\['([\w-]+)', '([^']+)'\]`).FindAllSubmatch(table[1], -1) {
		named[string(m[1])] = string(m[2])
	}
	for typ := range types {
		known[typ] = TypeName(typ)
	}
	if !maps.Equal(named, known) {
		t.Errorf("the panel names\n%v\nand there are\n%v", named, known)
	}
}

func TestCheck(t *testing.T) {
	for _, c := range append(refusedNodes, uselessNodes...) {
		r, err := ParseList(checkInProxy(c[0]))
		if err != nil || len(r.Nodes) != 0 || len(r.Skipped) != 1 || r.Skipped[0].Reason != c[1] || r.Skipped[0].Text != "n" || r.Skipped[0].Line != 1 {
			t.Errorf("%s\n got %+v, %v\nwant %q", c[0], r, err, c[1])
		}
	}
	for _, c := range acceptedNodes {
		r, err := ParseList(checkInProxy(c[0]))
		if err != nil || len(r.Nodes) != 1 {
			t.Errorf("%s: %+v %v", c[0], r.Skipped, err)
			continue
		}
		n := r.Nodes[0]
		if _, err := usable(n); err != nil {
			t.Errorf("%s: %v the second time", c[0], err)
		}
		for _, key := range []string{"name", "type", "server", "port"} {
			delete(n, key)
		}
		if got, _ := json.Marshal(n); string(got) != checkInText(c[1]) {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, checkInText(c[1]))
		}
	}
}

// Whoever writes a node by hand is told which setting is wrong.
func TestFlaws(t *testing.T) {
	for text, want := range map[string]string{
		`type: juicity`:                                                              "type",
		`type: trojan`:                                                               "password",
		`type: trojan, password: x, port: 70000`:                                     "port",
		`type: trojan, password: x, server: ""`:                                      "server",
		`type: trojan, password: x, udp: perhaps`:                                    "udp",
		`type: trojan, password: x, smux: {enabled: true, protocol: x}`:              "smux.protocol",
		`type: trojan, password: x, ech-opts: {enable: true, config: "!"}`:           "ech-opts.config",
		`type: trojan, password: x, reality-opts: {public-key: abc}`:                 "reality-opts.public-key",
		`type: trojan, password: x, reality-opts: {public-key: PBK, short-id: xyz}`:  "reality-opts.short-id",
		`type: trojan, password: x, restls-opts: {password: x, version-hint: tls11}`: "restls-opts.version-hint",
		`type: ss, password: c2hvcnQ=, cipher: 2022-blake3-aes-128-gcm`:              "password",
		`type: ss, password: x, cipher: aes-128-gcm, plugin: restls, plugin-opts: {host: a.com, password: x, version-hint: tls11}`:  "plugin-opts.version-hint",
		`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: a.com, password: x, fingerprint: abc}`: "plugin-opts.fingerprint",
		`type: vless, uuid: UUID, flow: xtls-rprx-direct`:                                                                                 "flow",
		`type: vless, uuid: UUID, reality-opts: {public-key: PBK}`:                                                                        "tls",
		`type: vless, uuid: UUID, network: xhttp, xhttp-opts: {reuse-settings: {max-connections: x}}`:                                     "xhttp-opts.reuse-settings.max-connections",
		`type: vless, uuid: UUID, network: xhttp, xhttp-opts: {download-settings: {tls: true, reality-opts: {public-key: abc}}}`:          "xhttp-opts.download-settings.reality-opts.public-key",
		`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: 10.0.0.2, pre-shared-key: abc`:                                       "pre-shared-key",
		`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: 10.0.0.2, reserved: 1`:                                               "reserved",
		`type: wireguard, private-key: WGKEY, ip: 10.0.0.2, peers: [{server: a.com, port: 1, public-key: abc, allowed-ips: [0.0.0.0/0]}]`: "peers.public-key",
		`type: sudoku`: "key",
		`type: sudoku, key: RAWKEY, server-key: RAWKEY, httpmask: {mode: ws}`: "httpmask.mode",
		`type: naive, ca: abc`:                 "ca",
		`type: naive, extra-headers: {a: [1]}`: "extra-headers.a",
	} {
		r, err := ParseList(checkInProxy(text))
		if err != nil || len(r.Skipped) != 1 || r.Skipped[0].Key != want {
			t.Errorf("%s\n got %+v, %v\nwant %q", text, r.Skipped, err, want)
		}
	}
}

func TestSSHKeys(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(nil)
	block, _ := ssh.MarshalPrivateKey(private, "")
	open := string(pem.EncodeToMemory(block))
	block, _ = ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("pw"))
	locked := string(pem.EncodeToMemory(block))
	check := func(key, passphrase string, want bool) {
		t.Helper()
		_, err := usable(Node{"name": "n", "type": "ssh", "server": "a.example.com", "port": 22, "username": "root",
			"private-key": key, "private-key-passphrase": passphrase})
		if (err == nil) != want {
			t.Errorf("%q: %v", passphrase, err)
		}
	}
	check(open, "", true)
	check(open, "pw", false)
	check(open+strings.Repeat("x", maxKey), "", false)
	for range 2 {
		check(locked, "", false)
		check(locked, "pw", true)
		check(locked, "wrong", false)
	}
	// Passphrases are only tried for so long.
	took := tried.took
	tried.took = time.Hour
	defer func() { tried.took = took }()
	check(locked, "wrong", false)
	check(locked, "unknown", true)
}

// A certificate that sing-box does not start with is one no server takes.
func TestWeakCertificates(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1)}, &x509.Certificate{}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	check := func(der []byte) error {
		_, err := usable(Node{"name": "n", "type": "openvpn", "server": "a.example.com", "port": 1194, "ca": clientCert,
			"cert": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), "key": private})
		return err
	}
	if err := check(der); err != nil {
		t.Error(err)
	}
	// The same one, signed with MD5 as it says.
	sha256, md5 := []byte("\x2a\x86\x48\x86\xf7\x0d\x01\x01\x0b"), []byte("\x2a\x86\x48\x86\xf7\x0d\x01\x01\x04")
	if err := check(bytes.ReplaceAll(der, sha256, md5)); err == nil || !strings.Contains(err.Error(), "太弱") {
		t.Errorf("signed with MD5: %v", err)
	}
}

// Text stays the text it was on the way to a device.
func TestTextInYAML(t *testing.T) {
	for _, text := range []string{"0123", "12e45", "12e45678", "1_000", "0x1F", "1.10", "2024-01-02", "yes", "true", "null", "~x", "123456789012345678901"} {
		r, err := ParseList("- {name: " + text + ", type: trojan, server: a.example.com, port: 443, password: " + text + "}")
		if text == "null" {
			if len(r.Nodes) != 1 || r.Nodes[0]["name"] != "a.example.com:443" || r.Nodes[0]["password"] != "" {
				t.Errorf("%s: %+v %v", text, r, err)
			}
			continue
		}
		if err != nil || len(r.Nodes) != 1 {
			t.Fatalf("%s: %+v %v", text, r, err)
		}
		out, err := yaml.Marshal(r.Nodes)
		if err != nil {
			t.Fatal(err)
		}
		var back []Node
		if err := yaml.Unmarshal(out, &back); err != nil || back[0]["name"] != text || back[0]["password"] != text {
			t.Errorf("%s comes back as %v %v", text, back, err)
		}
	}
}

// Spaces around text are nobody's intention, except in a secret.
func TestSpaces(t *testing.T) {
	r, err := ParseList(`- {name: " a ", type: trojan, server: " a.example.com ", port: 443, password: " p w ", sni: " b.example.com ", dialer-proxy: "x "}`)
	if err != nil || len(r.Nodes) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	expect(t, nodesByName(t, r.Nodes), "a", map[string]string{"server": "a.example.com", "password": " p w ", "sni": "b.example.com", "dialer-proxy": "x"})
	r, err = Parse([]byte(`{"outbounds": [{"type": "shadowsocks", "tag": " b ", "server": "b.example.com", "server_port": 1, "method": "aes-128-gcm ", "password": " p w "},
		{"type": "tuic", "tag": "c", "server": "c.example.com", "server_port": 1, "uuid": "` + testUUID + ` ", "password": " p w ", "tls": {"enabled": true}}]}`))
	if err != nil || len(r.Nodes) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	expect(t, nodesByName(t, r.Nodes), "b", map[string]string{"cipher": "aes-128-gcm", "password": " p w "})
	expect(t, nodesByName(t, r.Nodes), "c", map[string]string{"uuid": testUUID, "password": " p w "})
}

// The tables only name kinds there are.
func TestKindsOfSettings(t *testing.T) {
	check := func(name string, list table) {
		for _, s := range list {
			kind := strings.NewReplacer("[]", "", "{}", "", "headers", "").Replace(s.kind)
			if _, ok := blocks[kind]; !ok && !slices.Contains([]string{"", "secret", "name", "host", "port", "int", "float", "bool", "bytes", "lines", "object", "list"}, kind) {
				t.Errorf("%s: %s has the kind %q", name, s.key, s.kind)
			}
		}
	}
	check("common", common)
	for name, typ := range types {
		check(name, typ.settings)
	}
	for name, block := range blocks {
		check(name, block)
	}
}

func TestAddressOfTUIC(t *testing.T) {
	for ip, server := range map[string]string{"[2001:db8::1]": "2001:db8::1", "中文。com": "xn--fiq228c.com"} {
		n, err := usable(Node{"name": "n", "type": "tuic", "server": "a.example.com", "port": 1, "uuid": testUUID, "password": "x", "ip": ip})
		if err != nil || n["server"] != server || n["sni"] != "a.example.com" {
			t.Errorf("%s: %v %v", ip, n, err)
		}
	}
}
