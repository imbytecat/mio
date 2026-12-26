package node

import (
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Mihomo refuses its whole config for a single node it cannot build, and the
// config of a device has the nodes of all its subscriptions. So whatever reads
// nodes checks them the way Mihomo does when it starts, and a mistake of one
// provider costs no more than the node it is in.

// nodeType is what a type of node is called and has. check fails for values
// Mihomo refuses or no client could connect with, and writes others in the one
// way all targets expect.
type nodeType struct {
	title    string
	settings table
	check    func(Node) error
}

var types = map[string]nodeType{
	"ss": {"Shadowsocks", settings(address + `password!:secret cipher! udp:bool plugin plugin-opts:object udp-over-tcp:bool udp-over-tcp-version:int
		client-fingerprint`), checkSS},
	"ssr": {"ShadowsocksR", settings(address + "password!:secret cipher! obfs! obfs-param protocol! protocol-param:secret udp:bool"),
		checkSSR},
	"socks5": {"SOCKS5", settings(address + certs + "username:secret password:secret tls:bool udp:bool"), checkProxy},
	"http":   {"HTTP", settings(address + certs + "username:secret password:secret tls:bool sni:name headers:headers"), checkProxy},
	"vmess": {"VMess", settings(v2ray + `alterId:int cipher global-padding:bool authenticated-length:bool tlsmirror-opts:opts
		mekya-opts:opts mkcp-opts:opts`), checkVMess},
	"vless":  {"VLESS", settings(v2ray + "flow encryption xhttp-opts:opts ws-headers:headers"), checkVLESS},
	"trojan": {"Trojan", settings(address + certs + hiding + streamed + "password!:secret sni:name ss-opts:opts"), checkTrojan},
	"anytls": {"AnyTLS", settings(address + certs + hiding + `password!:secret alpn:list sni:name ech-opts:opts client-fingerprint udp:bool
		client-metadata idle-session-check-interval:int idle-session-timeout:int min-idle-session:int disable-reuse:bool`),
		checkAnyTLS},
	"naive": {"NaiveProxy", settings(address + `username:secret password:secret protocol quic:bool sni:name ca ech-opts:opts skip-cert-verify:bool
		congestion-controller udp:bool udp-over-tcp:bool udp-over-tcp-version:int insecure-concurrency:int extra-headers:lines
		idle-timeout:int tunnel-timeout:int`), checkNaive},
	"snell": {"Snell", settings(address + `psk!:secret userkey:secret udp:bool version:int reuse:bool mode obfs-opts:object
		client-fingerprint`), checkSnell},
	"hysteria": {"Hysteria", settings(certs + quic + `server!:host port:int ports protocol obfs-protocol up up-speed:int down
		down-speed:int auth:secret auth-str:secret obfs:secret recv-window-conn:int recv-window:int disable-mtu-discovery:bool fast-open:bool
		hop-interval:int`), checkHysteria},
	"hysteria2": {"Hysteria2", settings(certs + quic + `server!:host port:int ports hop-interval up|up-speed down|down-speed
		password|auth:secret obfs obfs-password:secret
		obfs-min-packet-size:int obfs-max-packet-size:int cwnd:int bbr-profile udp-mtu:int handshake-timeout:int realm-opts:opts
		initial-stream-receive-window:int max-stream-receive-window:int initial-connection-receive-window:int
		max-connection-receive-window:int`), checkHysteria2},
	"tuic": {"TUIC", settings(address + certs + quic + `token:secret uuid password:secret ip:name heartbeat-interval:int reduce-rtt:bool
		request-timeout:int udp-relay-mode congestion-controller disable-sni:bool max-udp-relay-packet-size:int fast-open:bool
		max-open-streams:int cwnd:int bbr-profile recv-window-conn:int recv-window:int disable-mtu-discovery:bool
		max-datagram-frame-size:int udp-over-stream:bool udp-over-stream-version:int`), checkTUIC},
	"wireguard": {"WireGuard", settings(peer + tunnel + `ip ipv6 private-key! workers:int persistent-keepalive|keepalive:int amnezia-wg-option:opts
		peers:[]peer refresh-server-ip-interval:int`), checkWireGuard},
	"openvpn": {"OpenVPN", settings(address + tunnel + `proto dev cipher data-ciphers:list data-ciphers-fallback auth comp-lzo ca! cert key
		tls-auth key-direction tls-crypt tls-crypt-v2 username:secret password:secret peer-info:{} ping:int ping-restart:int
		tran-window:int handshake-timeout:int`), checkOpenVPN},
	"tailscale": {"Tailscale", settings(`hostname auth-key:secret control-url state-dir ephemeral:bool advertise-tags:list udp:bool
		accept-routes:bool exit-node exit-node-allow-lan-access:bool`), checkTailscale},
	"ssh": {"SSH", settings(address + `username|user!:secret password:secret private-key private-key-passphrase:secret host-key:[]
		host-key-algorithms:list`), checkSSH},
	"mieru": {"Mieru", settings(`server!:host port:int port-range transport! udp:bool username!:secret password!:secret multiplexing handshake-mode
		traffic-pattern`), checkMieru},
	"rematch": {"Rematch", settings("target-rematch-name target-sub-rule"), checkRematch},
	"direct":  {title: "Direct"},
	"dns":     {title: "DNS"},
	"reject":  {title: "Reject"},
	// Only Mihomo has these.
	"shadowquic": {"ShadowQUIC", settings(address + `username:secret password:secret sni:name alpn:list quic-versions:list udp-over-stream:bool
		zero-rtt:bool keep-alive-interval:int congestion-controller up down cwnd:int bbr-profile recv-window-conn:int
		recv-window:int disable-mtu-discovery:bool max-datagram-frame-size:int max-open-streams:int`), checkShadowQUIC},
	"gost-relay": {"GOST Relay", settings(address + certs + `username:secret password:secret forward:bool udp:bool ws:bool ws-opts:opts tls:bool
		mux:bool sni:name client-fingerprint`), checkProxy},
	"sudoku": {"Sudoku", settings(address + `key!:secret server-key:secret aead-method padding-rate:float table-type enable-pure-downlink:bool
		http-mask:bool http-mask-mode http-mask-tls:bool http-mask-host:name path-root multiplex http-mask-multiplex httpmask:opts
		custom-table custom-tables:list udp-mode conns:int`), checkSudoku},
	"masque": {"MASQUE", settings(address + tunnel + `private-key! public-key! ip ipv6 uri|connect-uri sni:name handshake-timeout:int skip-cert-verify:bool
		name-cert-verify network congestion-controller cwnd:int bbr-profile`), checkMASQUE},
	"trusttunnel": {"TrustTunnel", settings(address + certs + `username:secret password:secret alpn:list sni:name ech-opts:opts client-fingerprint
		udp:bool health-check:bool quic:bool congestion-controller cwnd:int bbr-profile max-connections:int min-streams:int
		max-streams:int`), checkTrustTunnel},
	"zerotier": {"ZeroTier", settings(tunnel + `network! state-dir identity-secret planet physical-mtu:int low-bandwidth:bool
		encrypted-hello:bool primary-port:int secondary-port:int tcp-fallback-mode tcp-fallback-relay orbit:[]orbit
		remote-trace-target remote-trace-level:int`), checkZeroTier},
	"easytier": {"EasyTier", settings(`network-name! network-secret:secret hostname ipv4 dhcp:bool peers:list listeners:list no-listener:bool
		mapped-listeners:list exit-nodes:list proxy-networks:list instance-name state-dir udp:bool accept-dns:bool
		enable-exit-node:bool enable-encryption:bool encryption-algorithm private-mode:bool latency-first:bool
		disable-p2p:bool enable-kcp-proxy:bool disable-kcp-input:bool enable-quic-proxy:bool disable-quic-input:bool
		mtu:int tld-dns-zone secure-mode:bool local-private-key local-public-key`), checkEasyTier},
}

// TypeName is a type of nodes for people.
func TypeName(typ string) string { return cmp.Or(types[strings.ToLower(typ)].title, typ) }

// usable reads a node by the tables and checks it.
func usable(n map[string]any) (Node, error) {
	typ, _ := n["type"].(string)
	if typ == "" {
		return nil, missing("type")
	}
	out, err := common.read(n, "")
	if err != nil {
		return nil, err
	}
	if m, ok := out["smux"].(map[string]any); ok && Bool(m["enabled"]) {
		if protocol := lower(m, "protocol"); protocol != "" && !oneOf("h2mux smux yamux", protocol) {
			return nil, about("smux.protocol", unsupported("多路复用协议 "+protocol))
		}
		if b, ok := m["brutal-opts"].(map[string]any); ok {
			// It is of no use without both, and sing-box would not start.
			if up, down := rated(b, "up"), rated(b, "down"); !up || !down {
				delete(m, "brutal-opts")
			}
		}
	}
	t, known := types[strings.ToLower(typ)]
	if !known {
		return nil, about("type", unsupported("节点类型 "+typ))
	}
	out["type"] = strings.ToLower(typ)
	if out, err = t.settings.read(out, ""); err != nil {
		return nil, err
	}
	// Mihomo passes over what it does not know, sing-box refuses the file.
	if v := lower(out, "bbr-profile"); v != "" && !oneOf("conservative standard aggressive", v) {
		delete(out, "bbr-profile")
	}
	if t.check != nil {
		if err := t.check(out); err != nil {
			return nil, err
		}
	}
	if Str(out["name"]) == "" {
		// One without a name goes by its address.
		server, port := Str(out["server"]), Int(out["port"])
		if server == "" {
			return nil, missing("name")
		}
		if out["name"] = server; port > 0 {
			out["name"] = server + ":" + strconv.Itoa(port)
		}
	}
	return plain(out).(map[string]any), nil
}

// oneOf tells whether a word is in a list of them.
func oneOf(words, s string) bool { return s != "" && slices.Contains(strings.Fields(words), s) }

// lower writes a setting in lower case, as Mihomo knows most values, and
// returns it. One that is not there stays away.
func lower(m map[string]any, key string) string {
	s, ok := m[key].(string)
	if ok {
		s = strings.ToLower(strings.TrimSpace(s))
		m[key] = s
	}
	return s
}

// invalid says what is wrong with a value, and, for one that people type, what
// it needs to be.
func invalid(what, value string, needed ...string) error {
	msg := fmt.Sprintf("%s %q 无效", what, value)
	return errors.New(strings.Join(append([]string{msg}, needed...), "，需要是"))
}

// disguise is what a TLS connection can pretend to be.
type disguise struct {
	key, name string
	// by are the settings one of which switches it on.
	by []string
}

// disguises are all of them, which only VMess has: VLESS and Trojan go
// without the last one, AnyTLS without the first one, too.
var disguises = []disguise{
	{"reality-opts", "REALITY", []string{"public-key"}},
	{"shadow-tls-opts", "ShadowTLS", []string{"password", "version"}},
	{"restls-opts", "Restls", []string{"password", "version-hint", "restls-script"}},
	{"jls-opts", "JLS", []string{"username", "password"}},
	{"tlsmirror-opts", "TLSMirror", []string{"primary-key"}},
}

// checkTLS checks the TLS of a node that has it switched on or not.
func checkTLS(n map[string]any, on bool, has []disguise) error {
	as, err := checkDisguise(n, on, has)
	if err != nil {
		return err
	}
	// JLS does not look at certificates.
	if on && as != "JLS" {
		if err := checkCertificates(n); err != nil {
			return err
		}
	}
	return checkECH(n)
}

// checkDisguise returns the name of the disguise that is on, if there is one,
// and removes those that are off.
func checkDisguise(n map[string]any, tls bool, has []disguise) (string, error) {
	as := ""
	for _, d := range has {
		o, _ := n[d.key].(map[string]any)
		if !slices.ContainsFunc(d.by, func(key string) bool { return o[key] != nil && o[key] != "" && o[key] != 0 }) {
			delete(n, d.key)
			continue
		}
		switch {
		case as != "":
			return "", about(d.key, fmt.Errorf("%s 和 %s 不能同时使用", as, d.name))
		case !tls:
			return "", about("tls", fmt.Errorf("%s 需要开启 TLS", d.name))
		}
		as = d.name
		var err error
		switch as {
		case "REALITY":
			err = checkReality(n, o)
		case "ShadowTLS":
			err = about(d.key, checkShadowTLS(o))
		case "Restls":
			err = about(d.key, checkRestls(o))
		case "JLS":
			err = lacks(o, "jls-opts.", "username", "password")
		}
		if err != nil {
			return "", err
		}
	}
	return as, nil
}

// checkHost fails for text that is no name or address, but has more in it: a
// link, or a port.
func checkHost(key, s string) error {
	if _, err := netip.ParseAddr(s); err != nil && strings.ContainsAny(s, "/\\:?#@[] \t\n") {
		return about(key, invalid("服务器地址", s, "域名或 IP 地址"))
	}
	return nil
}

// lacks fails for the first of the settings that is empty.
func lacks(m map[string]any, path string, keys ...string) error {
	for _, key := range keys {
		if Str(m[key]) == "" {
			return missing(path + key)
		}
	}
	return nil
}

// browsers are the TLS handshakes Mihomo can imitate.
const browsers = `chrome firefox safari ios android edge 360 qq random randomized chrome120 firefox120 safari16 chrome_psk
	chrome_psk_shuffle chrome_padding_psk_shuffle chrome_pq chrome_pq_psk`

func checkReality(n, o map[string]any) error {
	key, ok := decodeBase64(Str(o["public-key"]))
	if !ok || len(key) != 32 {
		return about("reality-opts.public-key", errors.New("REALITY 公钥无效，需要是 32 字节的 Base64"))
	}
	o["public-key"] = base64.RawURLEncoding.EncodeToString(key)
	id := strings.TrimSpace(Str(o["short-id"]))
	if b, err := hex.DecodeString(id); err != nil || len(b) > 8 {
		return about("reality-opts.short-id", invalid("REALITY 的 short id", id, "十六进制，偶数位，最多 16 位"))
	}
	if delete(o, "short-id"); id != "" {
		o["short-id"] = id
	}
	// REALITY hides behind the handshake of a browser, always.
	if !oneOf(browsers, lower(n, "client-fingerprint")) {
		n["client-fingerprint"] = "chrome"
	}
	return nil
}

// checkCertificates checks how a node tells its server from others, and what
// it shows itself.
func checkCertificates(m map[string]any) error {
	pin := strings.TrimSpace(Str(m["fingerprint"]))
	delete(m, "fingerprint")
	switch browser := strings.ToLower(pin); {
	case pin == "":
	case oneOf(browsers, browser):
		// Written where the one of the certificate is meant.
		if Str(m["client-fingerprint"]) == "" {
			m["client-fingerprint"] = browser
		}
	default:
		hash, err := certPin(pin)
		if err != nil {
			return about("fingerprint", err)
		}
		m["fingerprint"] = hash
	}
	// To check for the name that is checked for anyway changes nothing, but
	// clients that cannot check for another one would go without the node.
	if name := Str(m["name-cert-verify"]); name != "" && strings.EqualFold(name, asked(m)) {
		delete(m, "name-cert-verify")
		// It has the certificate checked whatever this says.
		delete(m, "skip-cert-verify")
	}
	certificate, key := Str(m["certificate"]), Str(m["private-key"])
	switch {
	case certificate == "" && key == "":
		return nil
	// Files are on the device, and there Mihomo reads them.
	case certificate != "" && key != "" && !strings.Contains(certificate+key, "-----BEGIN"):
		return nil
	}
	_, err := ownCertificate(certificate, key)
	return about("certificate", err)
}

// ownCertificate reads the certificate a client shows, and the key to it.
func ownCertificate(certificate, key string) (tls.Certificate, error) {
	if len(key) <= maxKey {
		if pair, err := tls.X509KeyPair([]byte(certificate), []byte(key)); err == nil {
			return pair, nil
		}
	}
	return tls.Certificate{}, errors.New("客户端证书或私钥无效")
}

// checkCA has the certificates a node trusts without what else is in the text,
// and those that cannot be read. One without any trusts nobody.
func checkCA(n Node) error {
	kept := ""
	for block, rest := pem.Decode([]byte(Str(n["ca"]))); block != nil; block, rest = pem.Decode(rest) {
		if _, err := x509.ParseCertificate(block.Bytes); block.Type == "CERTIFICATE" && err == nil {
			kept += string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))
		}
	}
	if kept == "" {
		return about("ca", errors.New("ca 里没有可用的证书，需要是 PEM 格式的文本"))
	}
	n["ca"] = strings.TrimSpace(kept)
	return nil
}

// asked is the name a node asks its server for, as far as that is certain.
func asked(m map[string]any) string {
	key := "sni"
	if typ := Str(m["type"]); typ == "vmess" || typ == "vless" {
		key = "servername"
	}
	name := Str(m[key])
	if name == "" && lower(m, "network") != "ws" {
		name = Str(m["server"])
	}
	return name
}

// maxKey is longer than any private key in use, in bytes. How long it takes to
// read one grows with the square of that.
const maxKey = 32 << 10

// certPin reads the SHA-256 of a certificate, in hex with or without colons,
// or in Base64.
func certPin(s string) (string, error) {
	b, ok := key32(strings.NewReplacer(":", "", " ", "").Replace(s))
	if !ok {
		return "", invalid("证书指纹", s, " SHA-256 的十六进制或 Base64")
	}
	return hex.EncodeToString(b), nil
}

// key32 reads 32 bytes in hex or in Base64.
func key32(s string) ([]byte, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		b, _ = decodeBase64(s)
	}
	return b, len(b) == 32
}

// recode writes the Base64 in a setting, if it is there, in the alphabet and
// with the padding all clients read.
func recode(m map[string]any, key, name string) error {
	s := Str(m[key])
	if s == "" {
		return nil
	}
	b, ok := decodeBase64(s)
	if !ok {
		return about(key, errors.New(name+"不是有效的 Base64"))
	}
	m[key] = base64.StdEncoding.EncodeToString(b)
	return nil
}

// checkECH checks the config of Encrypted Client Hello.
func checkECH(m map[string]any) error {
	o, _ := m["ech-opts"].(map[string]any)
	if !Bool(o["enable"]) {
		return nil
	}
	if err := recode(o, "config", "ECH 配置"); err != nil {
		return about("ech-opts", err)
	}
	// It starts with how long the rest is.
	if b, _ := decodeBase64(Str(o["config"])); len(b) == 1 || len(b) > 1 && int(binary.BigEndian.Uint16(b)) != len(b)-2 {
		return about("ech-opts.config", errors.New("ECH 配置不完整"))
	}
	return nil
}

// checkStream checks the TLS of the types that have transports, and the
// transport.
func checkStream(n Node, tls bool, has []disguise) error {
	if err := checkTLS(n, tls, has); err != nil {
		return err
	}
	if lower(n, "network") != "ws" {
		return nil
	}
	// WebSocket starts with HTTP/1.1, which a server that is offered newer
	// versions does not choose.
	if list, ok := n["alpn"].([]any); ok {
		kept := slices.DeleteFunc(slices.Clone(list), func(v any) bool { return v == "h2" || v == "h3" })
		if n["alpn"] = kept; len(kept) == 0 {
			delete(n, "alpn")
		}
	}
	return nil
}

// limit is the range a number needs to be in, if there is one.
type limit struct {
	key       string
	low, high int
}

// within fails for the first of the numbers that is out of its range.
func within(n Node, limits ...limit) error {
	for _, l := range limits {
		if v := Int(n[l.key]); v != 0 && (v < l.low || v > l.high) {
			return about(l.key, fmt.Errorf("%s 需要在 %d 到 %d 之间", l.key, l.low, l.high))
		}
	}
	return nil
}

// notNegative fails for the first of the numbers that is below zero.
func notNegative(n Node, keys ...string) error {
	for _, key := range keys {
		if Int(n[key]) < 0 {
			return about(key, errors.New(key+" 不能小于 0"))
		}
	}
	return nil
}
