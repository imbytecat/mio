package node

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Mihomo refuses its whole config for a single node it cannot build, and the
// config of a device has the nodes of all its subscriptions. So whatever reads
// nodes checks them the way Mihomo does when it starts, and a mistake of one
// provider costs no more than the node it is in.

// nodeType is what a type of node has. check fails for values Mihomo refuses
// or no client could connect with, and writes others in the one way all
// targets expect.
type nodeType struct {
	settings table
	check    func(Node) error
}

var types = map[string]nodeType{
	"ss": {settings(address + `password! cipher! udp:bool plugin plugin-opts:object udp-over-tcp:bool udp-over-tcp-version:int
		client-fingerprint`), checkSS},
	"ssr":    {settings(address + "password! cipher! obfs! obfs-param protocol! protocol-param udp:bool"), checkSSR},
	"socks5": {settings(address + certs + "username password tls:bool udp:bool"), checkProxy},
	"http":   {settings(address + certs + "username password tls:bool sni headers:{}"), checkProxy},
	"vmess": {settings(v2ray + `alterId:int cipher global-padding:bool authenticated-length:bool tlsmirror-opts:opts
		mekya-opts:opts mkcp-opts:opts`), checkVMess},
	"vless":  {settings(v2ray + "flow encryption xhttp-opts:opts ws-headers:{}"), checkVLESS},
	"trojan": {settings(address + certs + hiding + streamed + "password! sni ss-opts:opts"), checkTrojan},
	"anytls": {settings(address + certs + hiding + `password! alpn:list sni ech-opts:opts client-fingerprint udp:bool
		client-metadata idle-session-check-interval:int idle-session-timeout:int min-idle-session:int disable-reuse:bool`),
		checkAnyTLS},
	"snell": {settings(address + "psk! userkey udp:bool version:int reuse:bool mode obfs-opts:object client-fingerprint"), checkSnell},
	"hysteria": {settings(certs + quic + `server!:host port:int ports protocol obfs-protocol up! up-speed:int down!
		down-speed:int auth auth-str obfs recv-window-conn:int recv-window:int disable-mtu-discovery:bool fast-open:bool
		hop-interval:int`), checkHysteria},
	"hysteria2": {settings(certs + quic + `server!:host port:int ports hop-interval up down password obfs obfs-password
		obfs-min-packet-size:int obfs-max-packet-size:int cwnd:int bbr-profile udp-mtu:int handshake-timeout:int realm-opts:opts
		initial-stream-receive-window:int max-stream-receive-window:int initial-connection-receive-window:int
		max-connection-receive-window:int`), checkHysteria2},
	"tuic": {settings(address + certs + quic + `token uuid password ip heartbeat-interval:int reduce-rtt:bool
		request-timeout:int udp-relay-mode congestion-controller disable-sni:bool max-udp-relay-packet-size:int fast-open:bool
		max-open-streams:int cwnd:int bbr-profile recv-window-conn:int recv-window:int disable-mtu-discovery:bool
		max-datagram-frame-size:int udp-over-stream:bool udp-over-stream-version:int`), checkTUIC},
	"wireguard": {settings(peer + `ip ipv6 private-key! workers:int mtu:int udp:bool persistent-keepalive:int ip-stack:opts
		amnezia-wg-option:opts peers:[]peer remote-dns-resolve:bool dns:list refresh-server-ip-interval:int`), checkWireGuard},
	"ssh": {settings(address + `username! password private-key private-key-passphrase host-key:[] host-key-algorithms:list`),
		checkSSH},
	"mieru": {settings(`server!:host port:int port-range transport! udp:bool username! password! multiplexing handshake-mode
		traffic-pattern`), checkMieru},
	"rematch": {settings("target-rematch-name target-sub-rule"), checkRematch},
	"direct":  {},
	"dns":     {},
	"reject":  {},
}

// usable reads a node by the tables and checks it. Types nobody here knows
// pass: a newer Mihomo may have them, and targets that do not leave them out.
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
			return nil, unsupported("多路复用协议 " + protocol)
		}
	}
	if t, known := types[strings.ToLower(typ)]; known {
		typ = strings.ToLower(typ)
		if out, err = t.settings.read(out, ""); err != nil {
			return nil, err
		}
		if t.check != nil {
			if err := t.check(out); err != nil {
				return nil, err
			}
		}
	}
	out["type"] = typ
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

func invalid(what, value string) error { return fmt.Errorf("%s %q 无效", what, value) }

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
			return "", fmt.Errorf("%s 和 %s 不能同时使用", as, d.name)
		case !tls:
			return "", fmt.Errorf("%s 需要开启 TLS", d.name)
		}
		as = d.name
		var err error
		switch as {
		case "REALITY":
			err = checkReality(n, o)
		case "ShadowTLS":
			if v := Int(o["version"]); v < 0 || v > 3 {
				err = unsupported(fmt.Sprintf("第 %d 版 ShadowTLS", v))
			}
		case "Restls":
			err = checkRestls(o)
		case "JLS":
			err = lacks(o, "jls-opts.", "username", "password")
		}
		if err != nil {
			return "", err
		}
	}
	return as, nil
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
		return errors.New("REALITY 公钥无效")
	}
	o["public-key"] = base64.RawURLEncoding.EncodeToString(key)
	id := strings.TrimSpace(Str(o["short-id"]))
	if b, err := hex.DecodeString(id); err != nil || len(b) > 8 {
		return invalid("REALITY 的 short id", id)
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
			return err
		}
		m["fingerprint"] = hash
	}
	certificate, key := Str(m["certificate"]), Str(m["private-key"])
	switch {
	case certificate == "" && key == "":
		return nil
	// Files are on the device, and there Mihomo reads them.
	case certificate != "" && key != "" && !strings.Contains(certificate+key, "-----BEGIN"):
		return nil
	case len(key) <= maxKey:
		if _, err := tls.X509KeyPair([]byte(certificate), []byte(key)); err == nil {
			return nil
		}
	}
	return errors.New("客户端证书或私钥无效")
}

// maxKey is longer than any private key in use, in bytes. How long it takes to
// read one grows with the square of that.
const maxKey = 32 << 10

// certPin reads the SHA-256 of a certificate, in hex with or without colons,
// or in Base64.
func certPin(s string) (string, error) {
	b, ok := key32(strings.NewReplacer(":", "", " ", "").Replace(s))
	if !ok {
		return "", invalid("证书指纹", s)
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
		return errors.New(name + "不是有效的 Base64")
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
	return recode(o, "config", "ECH 配置")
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
