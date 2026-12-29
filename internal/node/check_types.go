package node

import (
	"cmp"
	"crypto/mlkem"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/imbytecat/mio/internal/idn"
)

// What the settings of each type may say. A cipher or a mode nobody knows is
// one Mihomo refuses.

const (
	streamCiphers = ` aes-128-ctr aes-192-ctr aes-256-ctr aes-128-cfb aes-192-cfb aes-256-cfb rc4-md5 chacha20 chacha20-ietf
		xchacha20 `
	aeadCiphers = ` aes-128-gcm aes-192-gcm aes-256-gcm chacha20-ietf-poly1305 xchacha20-ietf-poly1305 chacha8-ietf-poly1305
		xchacha8-ietf-poly1305 aes-128-ccm aes-192-ccm aes-256-ccm `
	ssCiphers = "none" + aeadCiphers + streamCiphers + `rabbit128-poly1305 aes-128-gcm-siv aes-256-gcm-siv aegis-128l aegis-256
		aez-384 deoxys-ii-256-128 lea-128-gcm lea-192-gcm lea-256-gcm ascon128 ascon128a`
)

// ss2022Keys has the size of the keys of Shadowsocks 2022, which are what
// others have as passwords.
var ss2022Keys = map[string]int{"2022-blake3-aes-128-gcm": 16, "2022-blake3-aes-256-gcm": 32, "2022-blake3-aes-128-ccm": 16,
	"2022-blake3-aes-256-ccm": 32, "2022-blake3-chacha20-poly1305": 32, "2022-blake3-chacha8-poly1305": 32}

func checkSS(n Node) error {
	if err := lacks(n, "", "cipher"); err != nil {
		return err
	}
	cipher := lower(n, "cipher")
	switch cipher {
	case "plain", "dummy":
		cipher = "none"
	case "chacha20-poly1305", "xchacha20-poly1305":
		cipher = strings.Replace(cipher, "-poly", "-ietf-poly", 1)
	}
	n["cipher"] = cipher
	password := Str(n["password"])
	switch size := ss2022Keys[cipher]; {
	case size > 0:
		keys := strings.Split(password, ":")
		for i, key := range keys {
			b, ok := decodeBase64(key)
			if !ok || len(b) != size {
				return about("password", fmt.Errorf("%s 的密码应为 %d 字节密钥的 Base64", cipher, size))
			}
			keys[i] = base64.StdEncoding.EncodeToString(b)
		}
		if len(keys) > 1 && strings.Contains(cipher, "chacha") {
			return about("password", unsupported(cipher+" 使用多个密钥"))
		}
		n["password"] = strings.Join(keys, ":")
	case !oneOf(ssCiphers, cipher):
		return about("cipher", unsupported("加密方式 "+cipher))
	case password == "" && cipher != "none":
		return missing("password")
	}
	return cmp.Or(checkOverTCP(n), checkPlugin(n, Str(n["plugin"]), "plugin-opts"))
}

func checkOverTCP(n Node) error {
	if v := Int(n["udp-over-tcp-version"]); v < 0 || v > 2 {
		return about("udp-over-tcp-version", unsupported(fmt.Sprintf("第 %d 版 UDP over TCP", v)))
	}
	return nil
}

// checkPlugin checks the options of a plugin of Shadowsocks. Snell has some
// of them, too. Those Mihomo does not know it goes without.
func checkPlugin(n Node, name, key string) error {
	t, known := blocks[name+" plugin"]
	if !known {
		return nil
	}
	o, _ := n[key].(map[string]any)
	o, err := t.read(o, key+".")
	if err != nil {
		return err
	}
	n[key] = o
	switch name {
	case "obfs":
		if mode := lower(o, "mode"); mode != "http" && mode != "tls" {
			return about(key+".mode", unsupported("obfs 模式 "+mode))
		}
	case "v2ray-plugin", "gost-plugin":
		if mode := lower(o, "mode"); mode != "websocket" {
			return about(key+".mode", unsupported(name+" 的 "+mode+" 模式"))
		}
		if Bool(o["tls"]) {
			return about(key, checkTLS(o, true, nil))
		}
	case "shadow-tls":
		// Without a name there is only a connection to whoever answers.
		if err := lacks(o, key+".", "host"); err != nil && !Bool(o["skip-cert-verify"]) {
			return err
		}
		return about(key, cmp.Or(checkShadowTLS(o), checkCertificates(o)))
	case "restls":
		return about(key, cmp.Or(checkRestls(o), checkCertificates(o)))
	case "jls":
		return lacks(o, key+".", "host", "username", "password")
	case "kcptun":
		return about(key, within(o, limit{"conn", 1, math.MaxUint16}, limit{"keepalive", 0, math.MaxUint16}))
	}
	return nil
}

// checkShadowTLS fails for a version there is none of. Written as 0 it is the
// usual one, which Mihomo only takes from a plugin that does not say so.
func checkShadowTLS(o map[string]any) error {
	switch v := Int(o["version"]); {
	case v == 0:
		delete(o, "version")
	case v < 0 || v > 3:
		return about("version", unsupported(fmt.Sprintf("第 %d 版 ShadowTLS", v)))
	}
	return nil
}

// restlsLine is how much to send at a time in a script of Restls: a number,
// what it may differ by, and how many answers to wait for.
var restlsLine = regexp.MustCompile(`^(\d*)(?:[~?](\d+))?(?:<(\d+))?$`)

func checkRestls(o map[string]any) error {
	if hint := lower(o, "version-hint"); hint != "tls12" && hint != "tls13" {
		return about("version-hint", invalid("Restls 的 version-hint", hint))
	}
	for line := range strings.SplitSeq(strings.ReplaceAll(Str(o["restls-script"]), " ", ""), ",") {
		m := restlsLine.FindStringSubmatch(line)
		if m == nil {
			return about("restls-script", invalid("Restls 的 restls-script", line))
		}
		size, more, answers := Int(m[1]), Int(m[2]), Int(m[3])
		if size > math.MaxInt16 || more > math.MaxInt16 || size+more > math.MaxInt16+1 || answers >= math.MaxUint8 {
			return about("restls-script", invalid("Restls 的 restls-script", line))
		}
	}
	return nil
}

func checkSSR(n Node) error {
	for _, s := range [][3]string{
		{"cipher", "加密方式", "none" + streamCiphers},
		{"obfs", "混淆方式", "plain http_simple http_post random_head tls1.2_ticket_auth tls1.2_ticket_fastauth"},
		{"protocol", "协议", "origin auth_sha1_v4 auth_aes128_md5 auth_aes128_sha1 auth_chain_a auth_chain_b"},
	} {
		if err := lacks(n, "", s[0]); err != nil {
			return err
		}
		v := strings.TrimSuffix(lower(n, s[0]), "_compatible")
		if s[0] == "cipher" && (v == "plain" || v == "dummy") {
			v = "none"
		}
		if !oneOf(s[2], v) {
			return about(s[0], unsupported("ShadowsocksR 的"+s[1]+" "+v))
		}
		n[s[0]] = v
	}
	return nil
}

func checkProxy(n Node) error { return checkTLS(n, Bool(n["tls"]), nil) }

func checkVMess(n Node) error {
	cipher := cmp.Or(lower(n, "cipher"), "auto")
	if cipher == "chacha20-ietf-poly1305" {
		// The name others have for it. Mihomo only uses it for Shadowsocks.
		cipher = "chacha20-poly1305"
	}
	if !oneOf("auto none zero aes-128-cfb aes-128-gcm chacha20-poly1305", cipher) {
		return about("cipher", unsupported("加密方式 "+cipher))
	}
	n["cipher"], n["alterId"] = cipher, Int(n["alterId"])
	if err := checkStream(n, Bool(n["tls"]), disguises); err != nil {
		return err
	}
	switch Str(n["network"]) {
	case "mkcp", "kcp":
		for _, d := range disguises[1:4] {
			if n[d.key] != nil {
				return about(d.key, fmt.Errorf("%s 不能用于 mKCP", d.name))
			}
		}
		o, _ := n["mkcp-opts"].(map[string]any)
		if h := strings.ToLower(Str(o["header"])); h != "" && !oneOf("none noop srtp utp wechat-video wechat dtls wireguard", h) {
			return about("mkcp-opts.header", unsupported("mKCP 的 "+h+" 伪装"))
		}
	case "mekya":
		o, _ := n["mekya-opts"].(map[string]any)
		if s := Str(o["url"]); s != "" {
			if u, err := url.Parse(s); err != nil || u.Host == "" || u.Scheme != "" && u.Scheme != "https" {
				return about("mekya-opts.url", invalid("mekya-opts 的 url", s))
			}
		}
	}
	return nil
}

func checkVLESS(n Node) error {
	switch flow := lower(n, "flow"); {
	case strings.HasPrefix(flow, visionFlow):
		// Its variants only differ in what the client lets through.
		n["flow"] = visionFlow
	case len(flow) >= len(visionFlow):
		return about("flow", unsupported("流控 "+flow))
	default:
		// Mihomo does not look at shorter ones, such as none.
		delete(n, "flow")
	}
	switch e := Str(n["encryption"]); {
	case e == "", strings.EqualFold(e, "none"):
		delete(n, "encryption")
	case !isVLESSEncryption(e):
		return about("encryption", errors.New("VLESS 的 encryption 无效"))
	}
	if err := checkStream(n, Bool(n["tls"]), disguises[:4]); err != nil {
		return err
	}
	if x, ok := n["xhttp-opts"].(map[string]any); ok && Str(n["network"]) == "xhttp" {
		return checkXHTTP(n, x)
	}
	return nil
}

// isVLESSEncryption tells the encryption of VLESS from other text: how it
// looks, how it starts, and the server's keys, between lengths of padding.
func isVLESSEncryption(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) < 4 || parts[0] != "mlkem768x25519plus" || !oneOf("native xorpub random", parts[1]) || !oneOf("1rtt 0rtt", parts[2]) {
		return false
	}
	keys, paddings, total := 0, 0, 0
	for _, part := range parts[3:] {
		if len(part) >= 20 {
			key, err := base64.RawURLEncoding.DecodeString(part)
			if err == nil && len(key) != 32 {
				_, err = mlkem.NewEncapsulationKey768(key)
			}
			if err != nil {
				return false
			}
			keys++
			continue
		}
		// probability-from-to
		var chance, from, to int
		if n, err := fmt.Sscanf(strings.ReplaceAll(part, "-", " ")+" 0", "%d %d %d", &chance, &from, &to); n < 3 || err != nil {
			return false
		}
		if paddings == 0 && (chance < 100 || from < 35 || to < 35) {
			return false
		}
		// Every other one is a time to wait.
		if paddings%2 == 0 {
			total += max(from, to)
		}
		paddings++
	}
	return keys > 0 && total <= 18+math.MaxUint16
}

// span reads a number or a range of them, whose ends can come in any order.
func span(s string) (low, high int, ok bool) {
	first, last, isRange := strings.Cut(s, "-")
	low, err := strconv.Atoi(strings.Trim(first, "[] "))
	if high = low; isRange && err == nil {
		high, err = strconv.Atoi(strings.Trim(last, "[] "))
	}
	low, high = min(low, high), max(low, high)
	return low, high, err == nil && low >= 0
}

// spanText writes a range in the one way everybody reads.
func spanText(low, high int) string {
	if low == high {
		return strconv.Itoa(low)
	}
	return fmt.Sprintf("%d-%d", low, high)
}

// sessionTables has the number of characters in the tables that have a name.
var sessionTables = map[string]int{"ALPHABET": 26, "alphabet": 26, "Alphabet": 52, "BASE36": 36, "base36": 36, "Base62": 62,
	"HEX": 16, "hex": 16, "number": 10}

func checkXHTTP(n, x map[string]any) error {
	mode := lower(x, "mode")
	if mode != "" && !oneOf("auto stream-one stream-up packet-up", mode) {
		return about("xhttp-opts.mode", unsupported("XHTTP 的 "+mode+" 模式"))
	}
	// ranges says how the settings have to be written, and whether they may
	// be zero.
	ranges := func(m any, path string, zero bool, keys ...string) error {
		o, _ := m.(map[string]any)
		for _, key := range keys {
			if s := Str(o[key]); strings.TrimSpace(s) != "" {
				low, high, ok := span(s)
				if !ok || high == 0 && !zero {
					return about(path+key, invalid(path+key, s))
				}
				o[key] = spanText(low, high)
			}
		}
		return nil
	}
	if err := ranges(x, "xhttp-opts.", false, "sc-max-each-post-bytes", "sc-min-posts-interval-ms"); err != nil {
		return err
	}
	reuse := []string{"max-concurrency", "max-connections", "c-max-reuse-times", "h-max-request-times", "h-max-reusable-secs"}
	if err := ranges(x["reuse-settings"], "xhttp-opts.reuse-settings.", true, reuse...); err != nil {
		return err
	}
	if table := Str(x["session-table"]); table != "" && table != "uuid" {
		size := cmp.Or(sessionTables[table], len(table))
		length := cmp.Or(strings.TrimSpace(Str(x["session-length"])), "16-32")
		from, to, ok := span(length)
		// There have to be enough of them for one not to come up twice.
		many := float64(0)
		for l := from; ok && l <= to && many < 1<<31; l++ {
			if size == 1 {
				many = float64(to - from)
				break
			}
			many += math.Pow(float64(size), float64(l))
		}
		if !ok || from == 0 || many < 1<<31 || strings.ContainsFunc(table, func(r rune) bool { return r > 127 }) {
			return about("xhttp-opts.session-table", errors.New("XHTTP 的 session-table 或 session-length 无效"))
		}
	}
	down, _ := x["download-settings"].(map[string]any)
	for _, m := range []map[string]any{x, down} {
		if v := Int(m["max-receive-buffer-per-stream"]); v < 0 || v > math.MaxInt32 {
			return about("xhttp-opts.max-receive-buffer-per-stream", invalid("max-receive-buffer-per-stream", strconv.Itoa(v)))
		}
	}
	if down == nil {
		return nil
	}
	if mode == "stream-one" {
		return about("xhttp-opts.download-settings", errors.New("XHTTP 的 stream-one 模式不能使用 download-settings"))
	}
	if x["reuse-settings"] != nil {
		if err := ranges(down["reuse-settings"], "xhttp-opts.download-settings.reuse-settings.", true, reuse...); err != nil {
			return err
		}
	}
	// What it does not say is as on the node, and a disguise that it switches
	// off is there for that.
	m := maps.Clone(n)
	maps.Copy(m, down)
	if err := checkTLS(m, Bool(m["tls"]), disguises[:4]); err != nil {
		return about("xhttp-opts.download-settings", fmt.Errorf("download-settings：%w", err))
	}
	for key := range down {
		if v, ok := m[key]; ok {
			down[key] = v
		} else if key == "fingerprint" {
			down[key] = ""
		}
	}
	if m["client-fingerprint"] != n["client-fingerprint"] {
		down["client-fingerprint"] = m["client-fingerprint"]
	}
	return nil
}

func checkTrojan(n Node) error {
	if o, ok := n["ss-opts"].(map[string]any); ok && Bool(o["enabled"]) {
		if err := lacks(o, "ss-opts.", "password"); err != nil {
			return err
		}
		method := lower(o, "method")
		if name, ok := strings.CutPrefix(method, "aead_"); ok {
			// The names the first standard had for them.
			name = strings.ReplaceAll(name, "_", "-")
			method = strings.Replace(name, "-poly1305", "-ietf-poly1305", 1)
		}
		if method != "" && !oneOf("dummy"+aeadCiphers+streamCiphers, method) {
			return about("ss-opts.method", unsupported("加密方式 "+method))
		}
	}
	return checkStream(n, true, disguises[:4])
}

func checkAnyTLS(n Node) error { return checkTLS(n, true, disguises[1:4]) }

func checkTrustTunnel(n Node) error {
	need := "h2"
	if Bool(n["quic"]) {
		need = "h3"
	}
	if list, _ := n["alpn"].([]any); len(list) > 0 && !slices.Contains(list, any(need)) {
		return about("alpn", errors.New("alpn 需要有 "+need))
	}
	return checkTLS(n, true, nil)
}

// NaiveProxy is the network stack of Chrome, and it takes what a browser takes:
// there is no way around the check of a certificate, and names are in the
// letters of the DNS.
func checkNaive(n Node) error {
	protocol := lower(n, "protocol")
	if protocol == "" && Bool(n["quic"]) {
		// Stash has a switch for it.
		protocol = "quic"
		n["protocol"] = protocol
	}
	delete(n, "quic")
	if protocol != "" && !oneOf("https http quic", protocol) {
		return about("protocol", unsupported("NaiveProxy 的 protocol "+protocol))
	}
	if err := cmp.Or(checkWebName(n, "server", "服务器地址"), checkWebName(n, "sni", "sni")); err != nil {
		return err
	}
	switch ech, _ := n["ech-opts"].(map[string]any); {
	case protocol != "http":
		if Str(n["ca"]) != "" {
			if err := checkCA(n); err != nil {
				return err
			}
		}
	case Bool(ech["enable"]):
		return about("ech-opts", errors.New("NaiveProxy 仅在 protocol 为 https 或 quic 时支持 ECH"))
	}
	return cmp.Or(checkECH(n), checkOverTCP(n), within(n, limit{"insecure-concurrency", 1, math.MaxInt32},
		limit{"idle-timeout", 1, math.MaxInt32}, limit{"tunnel-timeout", 1, math.MaxInt32}))
}

var (
	// webName is a name a browser can ask for, webNumber one that it takes for
	// an address.
	webName   = regexp.MustCompile(`^[0-9A-Za-z._-]{1,254}$`)
	webNumber = regexp.MustCompile(`(?i)(^|\.)([0-9]+|0x[0-9a-f]*)\.?$`)
)

// checkWebName writes the name in a setting the way it is in the DNS.
func checkWebName(n Node, key, what string) error {
	name := Str(n[key])
	if a, err := netip.ParseAddr(name); name == "" || err == nil && a.Zone() == "" {
		return nil
	}
	ascii := idn.ASCII(name)
	if !webName.MatchString(ascii) || webNumber.MatchString(ascii) {
		return about(key, invalid(what, name, "域名或 IP 地址"))
	}
	n[key] = ascii
	return nil
}

func checkSnell(n Node) error {
	o, _ := n["obfs-opts"].(map[string]any)
	o, err := settings("mode").read(o, "obfs-opts.")
	if err != nil {
		return err
	}
	name := lower(o, "mode")
	switch n["obfs-opts"] = o; name {
	case "":
		delete(n, "obfs-opts")
	case "http", "tls":
		name = "obfs"
	case "shadow-tls", "restls", "jls":
	default:
		return about("obfs-opts.mode", unsupported("Snell 的 obfs 模式 "+name))
	}
	if err := checkPlugin(n, name, "obfs-opts"); err != nil {
		return err
	}
	version, key, mode := cmp.Or(Int(n["version"]), 1), Str(n["userkey"]), lower(n, "mode")
	if n["version"] = version; mode == "default" {
		delete(n, "mode")
		mode = ""
	}
	if version < 1 || version > 6 {
		return about("version", unsupported(fmt.Sprintf("Snell v%d", version)))
	}
	if !mayRelayUDP(n) {
		delete(n, "udp")
	}
	if version < 6 {
		switch {
		case key != "":
			return about("userkey", fmt.Errorf("Snell v%d 不支持 userkey", version))
		case mode != "":
			return about("mode", fmt.Errorf("Snell v%d 不支持 mode", version))
		}
		return nil
	}
	psk := Str(n["psk"])
	switch {
	case len(psk) < 12 || len(psk) > 255:
		return about("psk", errors.New("Snell v6 的密码（psk）应为 12 到 255 个字节"))
	case len(key) > 255:
		return about("userkey", errors.New("Snell 的 userkey 超过 255 个字节"))
	case mode != "" && !oneOf("unshaped unsafe-raw", mode):
		return about("mode", unsupported("Snell 的 "+mode+" 模式"))
	case name == "obfs":
		return about("obfs-opts", errors.New("Snell v6 不支持 obfs"))
	}
	return nil
}

// portRanges writes the ports a node hops between as `a-b,c`.
func portRanges(s string) (string, error) {
	if s = strings.TrimSpace(s); s == "*" {
		return "", nil
	}
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '/' }) {
		low, high, ok := span(part)
		if !ok || low < 1 || high > math.MaxUint16 {
			return "", invalid("端口范围", part, "端口或端口范围，例如 20000-30000")
		}
		out = append(out, spanText(low, high))
	}
	if len(out) > 28 {
		return "", errors.New("端口范围超过 28 段")
	}
	return strings.Join(out, ","), nil
}

// checkPort checks the only port of a node or a peer.
func checkPort(m map[string]any) error {
	switch port := Int(m["port"]); {
	case port == 0:
		return missing("port")
	case port < 0 || port > math.MaxUint16:
		return about("port", fmt.Errorf("端口 %d 无效", port))
	}
	return nil
}

// checkPorts checks the port of a node or those it hops between.
func checkPorts(n Node) error {
	ports, err := portRanges(Str(n["ports"]))
	if err != nil {
		return about("ports", err)
	}
	if ports == "" {
		delete(n, "ports")
		return checkPort(n)
	}
	if n["ports"] = ports; checkPort(n) != nil {
		delete(n, "port")
	}
	return nil
}

var (
	// rates are the ways to write how fast a line is. Without a unit it is a
	// number of Mbit/s, and only a capital B with a time next to it is a byte.
	rates = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*([KMGTkmgt]?)(?:(B)(?:ps|/s)|(?i:b(?:it)?(?:ps|/s)?))?$`)
	// ratesInMihomo are those that Mihomo reads.
	ratesInMihomo = regexp.MustCompile(`^\d+\s*[KMGT][Bb]ps$`)
)

// mbps is how many Mbit/s a rate has: one at least, or none when it does not
// say.
func mbps(rate string) int {
	m := rates.FindStringSubmatch(strings.TrimSpace(rate))
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || n == 0 {
		return 0
	}
	switch unit := strings.ToUpper(m[2]); {
	case unit == "K":
		n /= 1e3
	case unit == "G":
		n *= 1e3
	case unit == "T":
		n *= 1e6
	case unit == "" && strings.TrimSpace(rate) != m[1]:
		n /= 1e6
	}
	if m[3] != "" {
		n *= 8
	}
	return int(min(max(math.Round(n), 1), math.MaxInt32))
}

// rated writes a rate in the words of Mihomo and tells whether there is one.
// Otherwise the setting goes: Mihomo does without it as well.
func rated(m map[string]any, key string) bool {
	rate := strings.TrimSpace(Str(m[key]))
	speed := mbps(rate)
	switch {
	case speed == 0:
		delete(m, key)
	case ratesInMihomo.MatchString(rate):
		m[key] = rate
	default:
		m[key] = strconv.Itoa(speed) + " Mbps"
	}
	return speed > 0
}

// Rate writes a rate in the words of Mihomo. It is false for what is none.
func Rate(text string) (string, bool) {
	m := map[string]any{"rate": text}
	ok := rated(m, "rate")
	return Str(m["rate"]), ok
}

func checkHysteria(n Node) error {
	for _, way := range []string{"up", "down"} {
		// The words of Stash, which come first in Mihomo.
		if speed := Int(n[way+"-speed"]); speed > 0 {
			n[way] = strconv.Itoa(speed)
		}
		delete(n, way+"-speed")
		if rate := Str(n[way]); rate == "" {
			return missing(way)
		} else if !rated(n, way) {
			return about(way, invalid(settingNames[way], rate, "速率，例如 100 Mbps"))
		}
	}
	if protocol := Str(n["obfs-protocol"]); protocol != "" {
		n["protocol"] = protocol
	}
	delete(n, "obfs-protocol")
	if err := recode(n, "auth", "auth "); err != nil {
		return err
	}
	if err := cmp.Or(checkPorts(n), notNegative(n, "hop-interval")); err != nil {
		return err
	}
	return checkTLS(n, true, nil)
}

func checkHysteria2(n Node) error {
	switch obfs := lower(n, "obfs"); {
	case obfs == "":
	case Str(n["obfs-password"]) == "":
		return about("obfs-password", errors.New("缺少混淆密码（obfs-password）"))
	case obfs == "gecko":
		from, to := cmp.Or(Int(n["obfs-min-packet-size"]), 512), cmp.Or(Int(n["obfs-max-packet-size"]), 1200)
		if from < 0 || to < from || to > 2048 {
			return about("obfs-min-packet-size", errors.New("gecko 混淆的包大小无效"))
		}
	case obfs != "salamander":
		return about("obfs", unsupported("混淆方式 "+obfs))
	}
	rated(n, "up")
	rated(n, "down")
	if err := checkPorts(n); err != nil {
		return err
	}
	if s := strings.TrimSpace(Str(n["hop-interval"])); s != "" && n["ports"] != nil {
		low, high, ok := span(s)
		if !ok {
			return about("hop-interval", invalid("端口跳跃间隔", s, "秒数，例如 30 或 15-30"))
		}
		n["hop-interval"] = spanText(low, high)
	}
	if o, ok := n["realm-opts"].(map[string]any); ok && Bool(o["enable"]) {
		if n["ports"] != nil {
			return about("realm-opts", errors.New("realm 不能与端口跳跃同时使用"))
		}
		if err := lacks(o, "realm-opts.", "server-url"); err != nil {
			return err
		}
		if err := checkCertificates(o); err != nil {
			return about("realm-opts", err)
		}
	}
	return checkTLS(n, true, nil)
}

func checkTUIC(n Node) error {
	if n["token"] == nil {
		id := Str(n["uuid"])
		if id == "" {
			return about("uuid", errors.New("缺少 UUID 或令牌"))
		}
		if _, err := uuid.Parse(id); err != nil {
			// Mihomo would sign in with nothing but zeros and not say so.
			return about("uuid", invalid("UUID", id, "标准格式，例如 123e4567-e89b-12d3-a456-426614174000"))
		}
	}
	lower(n, "congestion-controller")
	lower(n, "udp-relay-mode")
	if v := Int(n["udp-over-stream-version"]); v < 0 || v > 2 {
		return about("udp-over-stream-version", unsupported(fmt.Sprintf("第 %d 版 UDP over Stream", v)))
	}
	// Where to connect to, when the server is no more than a name for TLS.
	if ip := stripBrackets(Str(n["ip"])); ip != "" {
		if err := checkHost("ip", ip); err != nil {
			return err
		}
		n["server"], n["sni"] = ip, cmp.Or(Str(n["sni"]), Str(n["server"]))
	}
	delete(n, "ip")
	return checkTLS(n, true, nil)
}

func checkShadowQUIC(n Node) error {
	list, _ := n["quic-versions"].([]any)
	for _, v := range list {
		if !oneOf("v1 1 rfc9000 rfc-9000 v2 2 rfc9369 rfc-9369", settingKey(Str(v))) {
			return about("quic-versions", unsupported("QUIC 版本 "+Str(v)))
		}
	}
	return nil
}

func checkSSH(n Node) error {
	// Without this it is the path of a file on the device.
	if key := Str(n["private-key"]); strings.Contains(key, "PRIVATE KEY") && !opens(key, Str(n["private-key-passphrase"])) {
		return about("private-key", errors.New("SSH 私钥无效，或私钥的密码（private-key-passphrase）不正确"))
	}
	keys, _ := n["host-key"].([]any)
	for _, key := range keys {
		if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(Str(key))); err != nil {
			return about("host-key", invalid("SSH 主机密钥", Str(key)))
		}
	}
	return nil
}

// tried are the passphrases of SSH keys that were tried. One takes a tenth of
// a second by design, while the same nodes are read again and again.
var tried = struct {
	sync.Mutex
	opens map[[32]byte]bool
	took  time.Duration
}{opens: map[[32]byte]bool{}}

// opens tells whether an SSH key can be read with a passphrase, "" for none.
func opens(key, passphrase string) bool {
	if len(key) > maxKey {
		return false
	}
	if passphrase == "" {
		_, err := ssh.ParsePrivateKey([]byte(key))
		return err == nil
	}
	tried.Lock()
	defer tried.Unlock()
	id := sha256.Sum256([]byte(passphrase + "\n" + key))
	// Nobody has that many. Whoever sends them does not get all of the time
	// there is, and leaves the rest for Mihomo to find out.
	if ok, known := tried.opens[id]; known || tried.took > 30*time.Second {
		return ok || !known
	}
	start := time.Now()
	_, err := ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(passphrase))
	if took := time.Since(start); took > time.Millisecond {
		tried.opens[id], tried.took = err == nil, tried.took+took
	}
	return err == nil
}

func checkMieru(n Node) error {
	if err := lacks(n, "", "username", "password"); err != nil {
		return err
	}
	if len(Str(n["username"])) > 64 || len(Str(n["password"])) > 64 {
		return errors.New("mieru 的用户名和密码不能超过 64 个字节")
	}
	if ports := Str(n["port-range"]); ports == "" {
		if err := checkPort(n); err != nil {
			return err
		}
	} else {
		from, to, ok := span(ports)
		switch {
		case Int(n["port"]) != 0:
			return about("port-range", errors.New("port 和 port-range 只能填写一个"))
		case !ok || from < 1 || to > math.MaxUint16:
			return about("port-range", invalid("端口范围", ports, "端口或端口范围，例如 20000-30000"))
		}
		delete(n, "port")
		// It has to be a range even for a single port.
		n["port-range"] = fmt.Sprintf("%d-%d", from, to)
	}
	for _, s := range [][2]string{{"transport", "TCP UDP"},
		{"multiplexing", "MULTIPLEXING_DEFAULT MULTIPLEXING_OFF MULTIPLEXING_LOW MULTIPLEXING_MIDDLE MULTIPLEXING_HIGH"},
		{"handshake-mode", "HANDSHAKE_DEFAULT HANDSHAKE_STANDARD HANDSHAKE_NO_WAIT"}} {
		v := strings.ToUpper(Str(n[s[0]]))
		if delete(n, s[0]); v == "" && s[0] != "transport" {
			continue
		}
		if !oneOf(s[1], v) {
			return about(s[0], invalid("mieru 的 "+s[0], v))
		}
		n[s[0]] = v
	}
	if s := Str(n["traffic-pattern"]); s != "" {
		// It is a Protobuf message, whose numbers have limits nobody writes past.
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || proto.Unmarshal(b, &emptypb.Empty{}) != nil {
			return about("traffic-pattern", errors.New("mieru 的 traffic-pattern 无效"))
		}
	}
	return nil
}

func checkRematch(n Node) error {
	if n["target-rematch-name"] == nil && n["target-sub-rule"] == nil {
		return errors.New("缺少 target-rematch-name 或 target-sub-rule")
	}
	return nil
}
