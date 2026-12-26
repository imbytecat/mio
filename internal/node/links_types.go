package node

import (
	"cmp"
	"errors"
	"net"
	"strings"
)

// ssLink reads `ss://method:password@host:port`, with the first half plain or
// in Base64 (https://shadowsocks.org/doc/sip002.html), or all of it. Panels
// for Xray add the transport and TLS that its other links have.
func ssLink(l link) (Node, error) {
	l = l.unwrap()
	n, err := l.node("ss")
	if err != nil {
		return nil, err
	}
	method, password, both := l.login()
	if !both {
		return nil, missing("cipher")
	}
	n["cipher"], n["password"] = method, password
	f := l.settings
	if l.secured() {
		return nil, unsupported("ss 的 TLS")
	}
	if err := l.transport(f.str("type"), f.str("headertype"), "", "").apply(n); err != nil {
		return nil, err
	}
	if f.on("udp-over-tcp", "uot") {
		n["udp-over-tcp"] = true
	}
	name, text, _ := strings.Cut(f.str("plugin"), ";")
	options := pluginOptions(text)
	// Shadowrocket keeps the options of these in settings of their own, and
	// the address they connect to, which is then the one that counts.
	for _, plugin := range []string{"shadow-tls", "v2ray-plugin"} {
		m, ok := decodeJSON(f.str(plugin))
		if !ok {
			continue
		}
		name, options = plugin, map[string]string{}
		for k, v := range m {
			if !isZero(v) {
				options[k] = Str(v)
			}
		}
		set(n, "server", stripBrackets(options["address"]))
		if port, err := parsePort(options["port"]); err == nil {
			n["port"] = port
		}
	}
	if name == "" || name == "none" {
		return n, nil
	}
	// Apps leave options in their links that nobody knows.
	if err := ssPlugin(n, name, options); n["plugin"] == nil {
		return nil, err
	}
	return n, nil
}

// ssrLink reads ShadowsocksR's links, all of which is Base64:
// `host:port:protocol:method:obfs:password/?obfsparam=…&protoparam=…&remarks=…`,
// where the password and the settings are Base64 again.
func ssrLink(l link) (Node, error) {
	text, ok := decodeText(l.body)
	if !ok {
		return nil, errors.New("链接的内容不是有效的 Base64")
	}
	address, query, _ := strings.Cut(text, "?")
	// The server can be an IPv6 address, so the others count from the end.
	parts := strings.Split(strings.TrimSuffix(address, "/"), ":")
	rest := len(parts) - 5
	if rest < 1 {
		return nil, errors.New("链接的内容不完整")
	}
	l.query(strings.ReplaceAll(query, "+", "-"))
	decoded := func(s string) string {
		if text, ok := decodeText(s); ok {
			return text
		}
		return s
	}
	f := l.settings
	l.host, l.port = stripBrackets(strings.Join(parts[:rest], ":")), parts[rest]
	l.name = cmp.Or(decoded(f.str("remarks")), l.name)
	n, err := l.node("ssr")
	if err != nil {
		return n, err
	}
	password, ok := decodeText(parts[rest+4])
	if !ok {
		return n, missing("password")
	}
	n["protocol"], n["cipher"], n["obfs"], n["password"] = parts[rest+1], parts[rest+2], parts[rest+3], password
	set(n, "obfs-param", decoded(f.str("obfsparam")))
	set(n, "protocol-param", decoded(f.str("protoparam")))
	return n, nil
}

// vmessLink reads v2rayN's links, which are JSON in Base64
// (https://github.com/2dust/v2rayN/wiki/Description-of-VMess-share-link), and
// those that look like the ones of VLESS.
func vmessLink(l link) (Node, error) {
	m, ok := decodeJSON(l.body)
	if !ok {
		if b, ok := decodeBase64(l.body); ok && strings.HasPrefix(string(b), "{") {
			return nil, errors.New("链接的内容不是有效的 JSON")
		}
		return v2rayLink("vmess", l)
	}
	f := newFields(m)
	l.settings = f
	l.host, l.port, l.name = stripBrackets(f.str("add")), f.str("port"), cmp.Or(f.str("ps", "remark"), l.name)
	n, err := l.node("vmess")
	if err != nil {
		return n, err
	}
	n["xudp"] = true
	f.copy(n, "id>uuid aid:int>alterId scy>cipher")
	host := f.str("host")
	return n, finish(n, l.tls("vmess", saysTLS(f.str("tls")), "", host), l.transport(f.str("net"), f.str("type"), host, f.str("path")))
}

func vlessLink(l link) (Node, error) { return v2rayLink("vless", l) }

// v2rayLink reads links of VMess and VLESS with their settings behind the
// address: Xray's (https://github.com/XTLS/Xray-core/discussions/716), and
// Shadowrocket's, which has other names for some.
func v2rayLink(typ string, l link) (Node, error) {
	l = l.unwrap()
	n, err := l.node(typ)
	if err != nil {
		return nil, err
	}
	f := l.settings
	cipher, id, both := l.pair()
	if !both {
		cipher, id = "", cipher
	}
	set(n, "uuid", id)
	if typ == "vmess" {
		set(n, "cipher", cipher)
		f.copy(n, "alterid:int>alterId encryption>cipher")
	} else {
		if f.str("xtls") == "2" {
			n["flow"] = visionFlow
		}
		f.copy(n, "flow encryption")
	}
	switch strings.ToLower(f.str("packetencoding")) {
	case "none":
	case "packet", "packetaddr":
		n["packet-addr"] = true
	default:
		n["xudp"] = true
	}
	kind, header, host := f.str("type", "net"), f.str("headertype"), f.str("host", "obfsparam")
	if obfs := f.str("obfs"); kind == "" && obfs != "" {
		// Shadowrocket's http is the camouflage, not HTTP/2.
		if kind = obfs; strings.EqualFold(obfs, "http") {
			kind, header = "tcp", "http"
		}
	}
	return n, finish(n, l.tls(typ, l.secured(), "chrome", host), l.transport(kind, header, host, f.str("path")))
}

const visionFlow = "xtls-rprx-vision"

// trojanLink reads the links of Trojan, with Xray's settings, and those of
// Trojan-Go (https://azadzadeh.github.io/trojan-go/en/developer/url/).
func trojanLink(l link) (Node, error) {
	if l.scheme == "trojan-go" {
		l.port = cmp.Or(l.port, "443")
	}
	n, err := l.node("trojan")
	if err != nil {
		return nil, err
	}
	set(n, "password", l.secret())
	f := l.settings
	if e := f.str("encryption"); e != "" && !strings.EqualFold(e, "none") {
		// ss;method:password
		rest, isSS := strings.CutPrefix(e, "ss;")
		method, password, ok := strings.Cut(rest, ":")
		if !isSS || !ok {
			return nil, unsupported("encryption=" + e)
		}
		n["ss-opts"] = Node{"enabled": true, "method": method, "password": password}
	}
	kind, host, path := f.str("type"), f.str("host"), f.str("path")
	// Shadowrocket has WebSocket as a plugin of Shadowsocks.
	if name, text, _ := strings.Cut(f.str("plugin"), ";"); name == "obfs-local" {
		if o := pluginOptions(text); o["obfs"] == "websocket" {
			kind, host, path = "ws", o["obfs-host"], o["obfs-uri"]
		}
	}
	return n, finish(n, l.tls("trojan", l.wrapped(), "chrome", host), l.transport(kind, f.str("headertype"), host, path))
}

// hysteriaLink reads the links of the first Hysteria
// (https://v1.hysteria.network/docs/uri-scheme/), which cannot do without the
// speed of the line.
func hysteriaLink(l link) (Node, error) {
	ports, err := l.hopping()
	if err != nil {
		return nil, err
	}
	n, err := l.node("hysteria")
	if err != nil {
		return nil, err
	}
	f := l.settings
	set(n, "up", f.str("up", "upmbps"))
	set(n, "down", f.str("down", "downmbps"))
	set(n, "ports", ports)
	set(n, "auth-str", cmp.Or(f.secret("auth"), l.secret()))
	if p := f.str("protocol"); p != "udp" {
		set(n, "protocol", p)
	}
	// `obfs` names the only method there is, with the password next to it, or
	// is the password.
	switch obfs := f.str("obfs"); {
	case f.has("obfsparam"):
		n["obfs"] = f.str("obfsparam")
	case obfs != "" && obfs != "xplus" && obfs != "none":
		n["obfs"] = obfs
	}
	return n, l.tls("hysteria", true, "", "").apply(n)
}

// hysteria2Link reads the links of Hysteria 2
// (https://v2.hysteria.network/docs/developers/URI-Scheme/). With +realm the
// address is that of a server that arranges the connection.
func hysteria2Link(l link) (Node, error) {
	ports, err := l.hopping()
	if err != nil {
		return nil, err
	}
	l.port = cmp.Or(l.port, "443")
	n, err := l.node("hysteria2")
	if err != nil {
		return nil, err
	}
	f := l.settings
	password := l.secret()
	if strings.HasSuffix(l.scheme, "+realm") {
		o := Node{"enable": true, "server-url": "https://" + net.JoinHostPort(l.host, l.port)}
		set(o, "token", password)
		set(o, "realm-id", l.text(l.path))
		if stun := l.all["stun"]; len(stun) > 0 {
			o["stun-servers"] = stun
		}
		n["realm-opts"], password = o, f.str("auth")
	}
	set(n, "password", password)
	set(n, "ports", ports)
	set(n, "up", f.str("up", "upmbps"))
	set(n, "down", f.str("down", "downmbps"))
	if f.str("obfs") != "none" {
		f.copy(n, "obfs obfs-password minpacketsize:int>obfs-min-packet-size maxpacketsize:int>obfs-max-packet-size")
	}
	return n, l.tls("hysteria2", true, "", "").apply(n)
}

// tuicLink reads `tuic://uuid:password@host:port`, or a token for version 4.
func tuicLink(l link) (Node, error) {
	n, err := l.node("tuic")
	if err != nil {
		return nil, err
	}
	if user, password, both := l.pair(); both {
		set(n, "uuid", user)
		set(n, "password", password)
	} else {
		set(n, "token", user)
	}
	l.settings.copy(n, `congestion-control>congestion-controller congestion-controller udp-relay-mode disable-sni:bool
		reduce-rtt:bool zero-rtt-handshake:bool>reduce-rtt`)
	return n, l.tls("tuic", true, "", "").apply(n)
}

// anytlsLink reads the links of AnyTLS, whose password is the user part, or
// what follows a colon in it
// (https://github.com/anytls/anytls-go/blob/main/docs/uri_scheme.md).
func anytlsLink(l link) (Node, error) {
	l.port = cmp.Or(l.port, "443")
	n, err := l.node("anytls")
	if err != nil {
		return nil, err
	}
	if _, after, both := strings.Cut(l.user, ":"); both {
		l.user = after
	}
	set(n, "password", l.secret())
	return n, l.tls("anytls", l.wrapped(), "", "").apply(n)
}

// naiveLink reads the links of NaiveProxy
// (https://gist.github.com/DuckSoft/ca03913b0a26fc77a1da4d01cc6ab2f1), with
// what other apps have added to them.
func naiveLink(l link) (Node, error) {
	l.port = cmp.Or(l.port, "443")
	n, err := l.node("naive")
	if err != nil {
		return nil, err
	}
	if l.scheme == "naive+quic" {
		n["protocol"] = "quic"
	}
	user, password, _ := l.pair()
	set(n, "username", user)
	set(n, "password", password)
	l.settings.copy(n, "insecure-concurrency:int extra-headers")
	t := l.tls("naive", true, "", "")
	t.ca = l.settings.str("cert")
	return n, t.apply(n)
}

func socksLink(l link) (Node, error) { return proxyLink("socks5", l.unwrap()) }

// httpLink reads an HTTP proxy. Any other address on the web starts alike,
// but hardly has a port and no path.
func httpLink(l link) (Node, error) {
	if l = l.unwrap(); l.port == "" || l.path != "" {
		return nil, errAddress
	}
	return proxyLink("http", l)
}

func proxyLink(typ string, l link) (Node, error) {
	n, err := l.node(typ)
	if err != nil {
		return nil, err
	}
	user, password, _ := l.login()
	set(n, "username", user)
	set(n, "password", password)
	return n, l.tls(typ, l.scheme == "https" || l.settings.on("tls"), "", "").apply(n)
}

// mieruLink reads the simple links of mieru
// (https://github.com/enfein/mieru/blob/main/docs/client-install.md), which
// have a node for every port.
func mieruLink(l link) ([]Node, error) {
	f := l.settings
	user, password, _ := l.pair()
	ports, protocols := l.all["port"], l.all["protocol"]
	if len(ports) == 0 || len(ports) != len(protocols) {
		return nil, errors.New("端口（port）和协议（protocol）需要成对填写")
	}
	name := cmp.Or(linkName(cmp.Or(l.name, f.str("profile"))), l.host)
	var out []Node
	for i, port := range ports {
		// The port names one of a range for now.
		l.port, _, _ = strings.Cut(port, "-")
		n, err := l.node("mieru")
		if err != nil {
			return nil, err
		}
		if n["name"] = name; len(ports) > 1 {
			n["name"] = name + ":" + port + "/" + protocols[i]
		}
		if strings.Contains(port, "-") {
			delete(n, "port")
			n["port-range"] = port
		}
		n["transport"], n["username"], n["password"] = protocols[i], user, password
		f.copy(n, "multiplexing handshake-mode traffic-pattern")
		out = append(out, n)
	}
	return out, nil
}

// wireguardLink reads `wireguard://key@host:port?publickey=…&address=…`, which
// several apps write alike.
func wireguardLink(l link) (Node, error) {
	l.port = cmp.Or(l.port, "51820")
	n, err := l.node("wireguard")
	if err != nil {
		return nil, err
	}
	f := l.settings
	f.copy(n, `privatekey>private-key private-key publickey>public-key peer-public-key>public-key public-key
		presharedkey>pre-shared-key preshared-key>pre-shared-key pre-shared-key allowedips>allowed-ips allowed-ips reserved
		keepalive:int>persistent-keepalive persistentkeepalive:int>persistent-keepalive persistent-keepalive:int mtu:int`)
	set(n, "private-key", l.secret())
	// What it says about its only peer is on the node already.
	return n, wireguard(n, f.list(",", "address", "ip"), f.list(",", "dns"), []Node{n})
}
