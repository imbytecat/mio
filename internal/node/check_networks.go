package node

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Some nodes are networks of their own, which a device joins. They have an
// address there, and Mihomo has a stack for their packets.

// wireguardKey writes a key as Base64, in which form Mihomo wants it. Others
// also have it in hex.
func wireguardKey(m map[string]any, key, name string) error {
	b, ok := key32(strings.TrimSpace(Str(m[key])))
	if !ok {
		return about(key, errors.New("WireGuard 的"+name+"无效，需要是 32 字节的 Base64 或十六进制"))
	}
	m[key] = base64.StdEncoding.EncodeToString(b)
	return nil
}

func checkWireGuard(n Node) error {
	if err := wireguardKey(n, "private-key", "私钥"); err != nil {
		return err
	}
	peers, _ := n["peers"].([]any)
	if len(peers) == 0 {
		delete(n, "peers")
		if err := checkPeer(n); err != nil {
			return err
		}
	}
	for _, p := range peers {
		m := p.(map[string]any)
		if list, _ := m["allowed-ips"].([]any); len(list) == 0 {
			return about("peers.allowed-ips", errors.New("WireGuard 对端缺少 allowed-ips"))
		}
		if err := checkPeer(m); err != nil {
			return about("peers", err)
		}
	}
	if err := cmp.Or(checkAddresses(n), within(n, limit{"persistent-keepalive", 0, math.MaxUint16})); err != nil {
		return err
	}
	if o, ok := n["amnezia-wg-option"].(map[string]any); ok {
		if err := recode(o, "header-protection-key", "header-protection-key "); err != nil {
			return about("amnezia-wg-option", err)
		}
	}
	return checkTunnel(n)
}

// checkAddresses checks the addresses a device has in the network that a node
// is, and has each where it belongs.
func checkAddresses(n Node) error {
	given := map[string]string{"ip": Str(n["ip"]), "ipv6": Str(n["ipv6"])}
	delete(n, "ip")
	delete(n, "ipv6")
	for _, key := range []string{"ip", "ipv6"} {
		s := strings.TrimSpace(given[key])
		if s == "" {
			continue
		}
		p, err := prefix(s)
		if err != nil {
			return about(key, invalid("本机地址", s, " IP 地址，例如 10.0.0.2/32"))
		}
		family := "ip"
		if p.Addr().Is6() {
			family = "ipv6"
		}
		if n[family] != nil {
			return about(key, errors.New("ip 和 ipv6 需要各是一个 IPv4 和 IPv6 地址"))
		}
		n[family] = s
	}
	if n["ip"] == nil && n["ipv6"] == nil {
		return about("ip", errors.New("缺少本机地址"))
	}
	return nil
}

// checkTunnel checks what a node that is a network of its own has for that:
// the stack its packets go through, their size, and the DNS servers there.
func checkTunnel(n Node) error {
	stack := ""
	if o, ok := n["ip-stack"].(map[string]any); ok {
		if stack = lower(o, "mode"); stack != "" && !oneOf("auto gvisor mips", stack) {
			return about("ip-stack.mode", unsupported("ip-stack.mode "+stack))
		}
		if v := lower(o, "congestion-controller"); v != "" && !oneOf("cubic reno bbr bbr3", v) {
			return about("ip-stack.congestion-controller", unsupported("ip-stack.congestion-controller "+v))
		}
	}
	// Mihomo's own stack goes by the least that IPv6 asks for.
	if mtu := Int(n["mtu"]); mtu > 0 && mtu < 1280 && n["ipv6"] != nil && stack != "gvisor" {
		return about("mtu", errors.New("有 IPv6 地址时，MTU 不能小于 1280"))
	}
	if err := within(n, limit{"mtu", 68, 65535}); err != nil {
		return err
	}
	if list, _ := n["dns"].([]any); Bool(n["remote-dns-resolve"]) {
		for _, s := range list {
			if !isNameServer(Str(s)) {
				return about("dns", invalid("DNS 服务器", Str(s)))
			}
		}
	}
	return nil
}

func checkPeer(m map[string]any) error {
	if err := cmp.Or(lacks(m, "", "server"), checkHost("server", Str(m["server"]))); err != nil {
		return err
	}
	if err := checkPort(m); err != nil {
		return err
	}
	if err := wireguardKey(m, "public-key", "公钥"); err != nil {
		return err
	}
	if Str(m["pre-shared-key"]) != "" {
		if err := wireguardKey(m, "pre-shared-key", "预共享密钥"); err != nil {
			return err
		}
	}
	list, _ := m["allowed-ips"].([]any)
	for i, v := range list {
		p, err := prefix(Str(v))
		if err != nil {
			return about("allowed-ips", invalid("allowed-ips", Str(v)))
		}
		list[i] = p.String()
	}
	return nil
}

// prefix reads a network, or an address as the only one in its own.
func prefix(s string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Prefix(a.BitLen())
	}
	return netip.ParsePrefix(s)
}

// isNameServer tells whether Mihomo can ask a DNS server written this way.
func isNameServer(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil || s == "system" {
		return true
	}
	if !strings.Contains(s, "://") {
		s = "udp://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "udp", "tcp", "tls", "http", "https", "quic":
		if _, _, err = net.SplitHostPort(u.Host); err != nil {
			_, _, err = net.SplitHostPort(u.Host + ":53")
		}
		return err == nil
	case "ts", "tailscale", "et", "easytier":
		return u.Host != ""
	case "rcode":
		return oneOf("success format_error server_failure name_error not_implemented refused", u.Host)
	}
	return u.Scheme == "system" || u.Scheme == "dhcp"
}

func checkMASQUE(n Node) error {
	if err := lacks(n, "", "private-key", "public-key"); err != nil {
		return err
	}
	private, _ := decodeBase64(Str(n["private-key"]))
	if len(private) > maxKey {
		private = nil
	}
	if _, err := x509.ParseECPrivateKey(private); err != nil {
		return about("private-key", errors.New("MASQUE 的私钥无效，需要是 ECDSA 私钥（DER）的 Base64"))
	}
	public, _ := decodeBase64(Str(n["public-key"]))
	server, _ := x509.ParsePKIXPublicKey(public)
	if _, ok := server.(*ecdsa.PublicKey); !ok {
		return about("public-key", errors.New("MASQUE 的公钥无效，需要是 ECDSA 公钥（DER）的 Base64"))
	}
	n["private-key"], n["public-key"] = base64.StdEncoding.EncodeToString(private), base64.StdEncoding.EncodeToString(public)
	// This one goes by what is behind it, and needs no address there.
	if lower(n, "network") != "h3-l4proxy" {
		if err := checkAddresses(n); err != nil {
			return err
		}
	}
	return cmp.Or(notNegative(n, "handshake-timeout"), checkTunnel(n))
}

func checkOpenVPN(n Node) error {
	if v := lower(n, "dev"); v != "" && v != "tun" {
		return about("dev", unsupported("OpenVPN 的 "+v+" 设备"))
	}
	if v := lower(n, "proto"); v != "" && !oneOf("udp udp4 tcp tcp-client tcp4 tcp4-client", v) {
		return about("proto", unsupported("OpenVPN 的 proto "+v))
	}
	if v := strings.ToLower(Str(n["cipher"])); v != "" && !oneOf(`aes-128-gcm aes-192-gcm aes-256-gcm aes-cbc aes-128-cbc aes-192-cbc
		aes-256-cbc chacha20-poly1305`, v) {
		return about("cipher", unsupported("加密方式 "+Str(n["cipher"])))
	}
	if v := strings.ToLower(Str(n["auth"])); v != "" && !oneOf("md5 sha1 sha-1 sha256 sha384 sha512", v) {
		return about("auth", unsupported("OpenVPN 的 auth "+Str(n["auth"])))
	}
	if v := Str(n["key-direction"]); v != "" && !oneOf("0 1", v) {
		return about("key-direction", invalid("key-direction", v))
	}
	if err := lacks(n, "", "ca"); err != nil {
		return err
	}
	if err := checkCA(n); err != nil {
		return err
	}
	switch cert, key := Str(n["cert"]), Str(n["key"]); {
	case (cert == "") != (key == ""):
		return about("cert", errors.New("cert 和 key 需要一起填写"))
	case cert != "":
		if err := checkVPNCertificate(cert, key); err != nil {
			return about("cert", err)
		}
	case Str(n["username"]) == "":
		return about("username", errors.New("缺少用户名，或者 cert 和 key"))
	}
	var wrapped []string
	for _, w := range []struct {
		key, what string
		read      func(string) (string, bool)
	}{{"tls-auth", "静态密钥", staticKey}, {"tls-crypt", "静态密钥", staticKey}, {"tls-crypt-v2", "客户端密钥", wrappedKey}} {
		s := Str(n[w.key])
		if s == "" {
			continue
		}
		text, ok := w.read(s)
		if !ok {
			return about(w.key, errors.New(w.key+" 不是有效的 OpenVPN "+w.what))
		}
		n[w.key], wrapped = text, append(wrapped, w.key)
	}
	if len(wrapped) > 1 {
		return about(wrapped[1], errors.New(strings.Join(wrapped[:2], " 和 ")+" 只能填写一个"))
	}
	return cmp.Or(within(n, limit{"ping", 0, math.MaxInt32}, limit{"ping-restart", 0, math.MaxInt32},
		limit{"tran-window", 0, math.MaxInt32}, limit{"handshake-timeout", 0, math.MaxInt32}), checkTunnel(n))
}

// checkVPNCertificate checks the certificate of an OpenVPN client. A single
// one that is broken, or that nobody trusts any more, keeps sing-box from
// starting.
func checkVPNCertificate(certificate, key string) error {
	pair, err := ownCertificate(certificate, key)
	if err != nil {
		return err
	}
	for _, der := range pair.Certificate {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return errors.New("客户端证书无效")
		}
		public, isRSA := c.PublicKey.(*rsa.PublicKey)
		if c.SignatureAlgorithm == x509.MD2WithRSA || c.SignatureAlgorithm == x509.MD5WithRSA || isRSA && public.N.BitLen() < 1024 {
			return errors.New("客户端证书的签名或密钥太弱，现在的客户端都不接受")
		}
	}
	return nil
}

// staticKeySize is how long a static key of OpenVPN is, in bytes.
const staticKeySize = 256

// staticKey reads a static key, which is in lines of hex, and writes it the way
// OpenVPN does. Some have comments between them.
func staticKey(text string) (string, bool) {
	var digits strings.Builder
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "-----BEGIN OpenVPN Static key") &&
			!strings.HasPrefix(line, "-----END OpenVPN Static key") {
			digits.WriteString(line)
		}
	}
	b, err := hex.DecodeString(digits.String())
	if err != nil || len(b) != staticKeySize {
		return "", false
	}
	lines := []string{"-----BEGIN OpenVPN Static key V1-----"}
	for line := range slices.Chunk(b, 16) {
		lines = append(lines, hex.EncodeToString(line))
	}
	return strings.Join(append(lines, "-----END OpenVPN Static key V1-----"), "\n"), true
}

// wrappedKey reads the key of one client: the key itself, and behind it what the
// server gave with it.
func wrappedKey(text string) (string, bool) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "OpenVPN tls-crypt-v2 client key" || len(block.Bytes) <= staticKeySize {
		return "", false
	}
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))), true
}

// tailscaleTag is a tag the way Tailscale has them.
var tailscaleTag = regexp.MustCompile(`^tag:[A-Za-z][0-9A-Za-z-]*$`)

func checkTailscale(n Node) error {
	tags, _ := n["advertise-tags"].([]any)
	for _, tag := range tags {
		if !tailscaleTag.MatchString(Str(tag)) {
			return about("advertise-tags", invalid("advertise-tags", Str(tag), "类似 tag:proxy 的写法"))
		}
	}
	// What joins with the secret of an OAuth client belongs to its tags.
	if len(tags) == 0 && strings.HasPrefix(Str(n["auth-key"]), "tskey-client-") {
		return about("advertise-tags", errors.New("auth-key 是 OAuth 客户端密钥时，需要填写 advertise-tags"))
	}
	return nil
}

func checkZeroTier(n Node) error {
	if err := lacks(n, "", "network"); err != nil {
		return err
	}
	// The first digits are the node that is in charge of the network.
	switch id, ok := hexID(Str(n["network"]), 16); {
	case !ok:
		return about("network", invalid("ZeroTier 网络 ID", Str(n["network"]), " 16 位十六进制"))
	case id>>24 == 0:
		return about("network", invalid("ZeroTier 网络 ID", Str(n["network"])))
	}
	if s := Str(n["identity-secret"]); s != "" && !isZeroTierIdentity(s) {
		return about("identity-secret", errors.New("ZeroTier 的 identity-secret 无效"))
	}
	if err := within(n, limit{"mtu", 1280, 10000}, limit{"physical-mtu", 510, 10324}, limit{"primary-port", 0, 65535},
		limit{"secondary-port", -1, 65535}, limit{"remote-trace-level", 0, 30}); err != nil {
		return err
	}
	if port := Int(n["primary-port"]); port != 0 && port == Int(n["secondary-port"]) {
		return about("secondary-port", errors.New("primary-port 和 secondary-port 不能相同"))
	}
	worlds := map[uint64]bool{}
	orbits, _ := n["orbit"].([]any)
	for _, v := range orbits {
		o := v.(map[string]any)
		world, ok := hexID(Str(o["world"]), 16)
		if !ok || !isZeroTierNode(Str(o["seed"])) {
			return about("orbit", errors.New("orbit 的 world 需要是 16 位、seed 需要是 10 位的十六进制 ID"))
		}
		if worlds[world] {
			return about("orbit", errors.New("orbit 里有两个 world 相同"))
		}
		worlds[world] = true
	}
	if v := lower(n, "tcp-fallback-mode"); v != "" && !oneOf("auto force disable", v) {
		return about("tcp-fallback-mode", unsupported("tcp-fallback-mode "+v))
	}
	if v := Str(n["tcp-fallback-relay"]); v != "" {
		host, port, err := net.SplitHostPort(v)
		if p, notPort := strconv.ParseUint(port, 10, 16); err != nil || notPort != nil || p == 0 || host == "" {
			return about("tcp-fallback-relay", invalid("tcp-fallback-relay", v))
		}
	}
	if v := Str(n["remote-trace-target"]); v != "" && !isZeroTierNode(v) {
		return about("remote-trace-target", invalid("remote-trace-target", v))
	}
	return checkTunnel(n)
}

// hexID reads an ID of so many digits in hex. None is 0.
func hexID(s string, digits int) (uint64, bool) {
	id, err := strconv.ParseUint(s, 16, 64)
	return id, err == nil && len(s) == digits && id != 0
}

// isZeroTierNode tells whether text is the ID of a node. None starts with ff.
func isZeroTierNode(s string) bool {
	id, ok := hexID(s, 10)
	return ok && id>>32 != 0xff
}

// isZeroTierIdentity tells whether text has the form of who a device is there:
// the ID of its node, the only type there is, and its public and private keys.
// Whether they belong together takes too long to find out.
func isZeroTierIdentity(s string) bool {
	parts := strings.Split(s, ":")
	if len(parts) != 4 || !isZeroTierNode(parts[0]) || parts[1] != "0" {
		return false
	}
	public, notHex := hex.DecodeString(parts[2])
	private, notHex2 := hex.DecodeString(parts[3])
	return notHex == nil && notHex2 == nil && len(public) == 64 && len(private) == 64
}

func checkEasyTier(n Node) error {
	if err := lacks(n, "", "network-name"); err != nil {
		return err
	}
	peers, _ := n["peers"].([]any)
	listeners, _ := n["listeners"].([]any)
	silent, says := n["no-listener"]
	switch {
	case Bool(silent) && len(listeners) > 0:
		return about("listeners", errors.New("开启 no-listener 时不能填写 listeners"))
	case len(peers) == 0 && len(listeners) == 0 && (!says || Bool(silent)):
		return missing("peers")
	}
	keyed := Str(n["local-private-key"]) != ""
	if Str(n["local-public-key"]) != "" && !keyed {
		return about("local-private-key", errors.New("填写 local-public-key 时还需要 local-private-key"))
	}
	for _, v := range peers {
		u, err := url.Parse(Str(v))
		if err != nil || Str(v) == "" {
			return about("peers", invalid("peers", Str(v)))
		}
		for pair := range strings.SplitSeq(u.RawQuery, "&") {
			name, value, _ := strings.Cut(pair, "=")
			name, err := url.PathUnescape(name)
			if err != nil {
				return about("peers", invalid("peers", Str(v)))
			}
			if settingKey(name) != "peer-public-key" {
				continue
			}
			key, err := url.PathUnescape(value)
			if err != nil {
				return about("peers", invalid("peers", Str(v)))
			}
			keyed = keyed || key != ""
		}
	}
	if secure, says := n["secure-mode"]; keyed && says && !Bool(secure) {
		return about("secure-mode", errors.New("使用密钥时不能关闭 secure-mode"))
	}
	return nil
}
