package node

import (
	"crypto/ed25519"
	"encoding/json"
	"encoding/pem"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"
)

// checkInText fills in the keys of the nodes below.
func checkInText(text string) string {
	return strings.NewReplacer("UUID", testUUID, "PBK", realityKey, "SID", realitySID, "WGKEY", wgKey, "PIN", certSHA256).Replace(text)
}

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
	{`type: vless, uuid: UUID, tls: true, reality-opts: {public-key: abc}`, "REALITY 公钥无效"},
	{`type: vless, uuid: UUID, tls: true, reality-opts: {public-key: PBK, short-id: xyz}`, `REALITY 的 short id "xyz" 无效`},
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
	{`type: hysteria, up: fast, down: 100`, `上传速度（up） "fast" 无效`},
	{`type: hysteria2, obfs: salamander`, "缺少混淆密码（obfs-password）"},
	{`type: hysteria2, ports: 1-2, hop-interval: 15s`, `端口跳跃间隔 "15s" 无效`},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY`, "缺少本机地址"},
	{`type: wireguard, private-key: WGKEY, public-key: WGKEY, ip: home`, `本机地址 "home" 无效`},
	{`type: ssh, username: root, host-key: [x]`, `SSH 主机密钥 "x" 无效`},
	{`type: mieru, username: u, password: x, transport: TCP, port-range: 1-2`, "port 和 port-range 只能填写一个"},
	{`type: rematch`, "缺少 target-rematch-name 或 target-sub-rule"},
}

// uselessNodes are nodes that Mihomo starts with, but that never connect.
var uselessNodes = [][2]string{
	{`type: trojan, password: x, server: ""`, "缺少服务器地址"},
	{`type: trojan, password: x, port: 70000`, "端口 70000 无效"},
	{`type: trojan, password: x, port: 12e45`, "端口 12e45 无效"},
	{`type: trojan, password: x, fingerprint: abc`, `证书指纹 "abc" 无效`},
	{`type: trojan, password: x, certificate: "-----BEGIN CERTIFICATE-----"`, "客户端证书或私钥无效"},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: "", password: x}`, "缺少 plugin-opts.host"},
	{`type: wireguard, private-key: WGKEY, public-key: abc, ip: 10.0.0.2`, "WireGuard 的公钥无效"},
}

// acceptedNodes are nodes in the words of others, and what they come to
// without name, type, server and port.
var acceptedNodes = [][2]string{
	{`type: SS, server: "[::1]", port: " 443", cipher: Dummy, password: x, udp: "yes"`, `{"cipher":"none","password":"x","udp":true}`},
	// What YAML takes for numbers and dates is the text it was.
	{`type: trojan, password: 0123`, `{"password":"0123"}`},
	{`type: trojan, password: 1.10, sni: 2024-01-02, alpn: h3`, `{"alpn":["h3"],"password":"1.10","sni":"2024-01-02"}`},
	{`type: vless, uuid: 12345678901234567890123456789012, tls: 1, reality_opts: {PublicKey: x, public_key: PBK, short-id: 12e45678}`,
		`{"client-fingerprint":"chrome","reality-opts":{"PublicKey":"x","public-key":"PBK","short-id":"12e45678"},"tls":true,"uuid":"12345678901234567890123456789012"}`},
	{`type: vless, uuid: UUID, tls: true, client-fingerprint: Safari, reality-opts: {public-key: PBK, short-id: 0123}`,
		`{"client-fingerprint":"safari","reality-opts":{"public-key":"PBK","short-id":"0123"},"tls":true,"uuid":"UUID"}`},
	// Nothing is no setting, and neither is a disguise without its own.
	{`type: vmess, uuid: UUID, tls: false, servername: null, routing-mark: "", reality-opts: {public-key: ""}`, `{"alterId":0,"cipher":"auto","tls":false,"uuid":"UUID"}`},
	{`type: vmess, uuid: UUID, alterId: 0, cipher: chacha20-ietf-poly1305, tls: true, network: WS, alpn: "h2,http/1.1", ws-opts: {path: /, headers: {Host: null, X: 1}}`,
		`{"alpn":["http/1.1"],"alterId":0,"cipher":"chacha20-poly1305","network":"ws","tls":true,"uuid":"UUID","ws-opts":{"headers":{"X":"1"},"path":"/"}}`},
	{`type: trojan, password: x, network: ws, alpn: [h2]`, `{"network":"ws","password":"x"}`},
	{`type: ss, password: x, cipher: aes-128-gcm, plugin: shadow-tls, plugin-opts: {host: "", password: x, skip-cert-verify: yes}`,
		`{"cipher":"aes-128-gcm","password":"x","plugin":"shadow-tls","plugin-opts":{"host":"","password":"x","skip-cert-verify":true}}`},
	// The browser belongs into another setting.
	{`type: anytls, password: x, fingerprint: chrome`, `{"client-fingerprint":"chrome","password":"x"}`},
	{`type: snell, psk: x, udp: true, obfs-opts: {mode: HTTP}`, `{"obfs-opts":{"mode":"http"},"psk":"x","version":1}`},
	{`type: snell, psk: x, udp: true, version: "4"`, `{"psk":"x","udp":true,"version":4}`},
	{`type: hysteria2, ports: "2000-1000/3000", hop-interval: 30-15`, `{"hop-interval":"15-30","ports":"1000-2000,3000"}`},
	{`type: wireguard, private-key: "` + strings.Repeat("07", 32) + `", public-key: WGKEY, ip: 10.0.0.2, reserved: 1/2/3, allowed-ips: "10.0.0.0/8, 1.1.1.1"`,
		`{"allowed-ips":["10.0.0.0/8","1.1.1.1/32"],"ip":"10.0.0.2","private-key":"WGKEY","public-key":"WGKEY","reserved":[1,2,3]}`},
	// The file is on the device.
	{`type: ssh, username: root, private-key: ~/.ssh/id_ed25519`, `{"private-key":"~/.ssh/id_ed25519","username":"root"}`},
	// A newer Mihomo may know more.
	{`type: later, password: x, more: {a: [1, x]}`, `{"more":{"a":[1,"x"]},"password":"x"}`},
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
	check(strings.Repeat(" ", maxKey)+open, "", false)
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

// The tables only name kinds there are.
func TestKindsOfSettings(t *testing.T) {
	check := func(name string, list table) {
		for _, s := range list {
			kind := strings.NewReplacer("[]", "", "{}", "").Replace(s.kind)
			if _, ok := blocks[kind]; !ok && !slices.Contains([]string{"", "host", "port", "int", "bool", "bytes", "object", "list"}, kind) {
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
