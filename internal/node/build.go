package node

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
)

// tlsSpec is the TLS side of a node, whatever it was written in. Each format
// fills it in, and apply writes it with the keys the node's type has for it.
type tlsSpec struct {
	// err is why the settings cannot be followed, for apply to return.
	err error
	on  bool
	sni string
	// noSNI keeps the name to itself.
	noSNI    bool
	insecure bool
	// certName is the name the server's certificate is for, when that is
	// not sni.
	certName string
	alpn     []string
	// pin is the SHA-256 of the server's certificate.
	pin string
	// certificate and key are the client's own, as text or the path of a file.
	certificate, key string
	// ca are the certificates to trust instead of the usual ones, as text.
	ca string
	// utls is the browser fingerprint to imitate.
	utls string
	// publicKey and shortID turn TLS into REALITY, mlkem says what is said
	// under MLKEM.
	publicKey, shortID string
	mlkem              bool
	ech                Node
}

type tlsStyle struct {
	// flag means TLS is optional and switched by `tls`; otherwise the
	// protocol always runs on TLS.
	flag bool
	// sni is the key of the server name, empty when the type has none.
	sni                                 string
	alpn, utls, reality, ech, noSNI, ca bool
}

var tlsStyles = map[string]tlsStyle{
	"vmess":     {flag: true, sni: "servername", alpn: true, utls: true, reality: true, ech: true},
	"vless":     {flag: true, sni: "servername", alpn: true, utls: true, reality: true, ech: true},
	"trojan":    {sni: "sni", alpn: true, utls: true, reality: true, ech: true},
	"anytls":    {sni: "sni", alpn: true, utls: true, ech: true},
	"naive":     {sni: "sni", ech: true, ca: true},
	"hysteria":  {sni: "sni", alpn: true, ech: true},
	"hysteria2": {sni: "sni", alpn: true, ech: true},
	"tuic":      {sni: "sni", alpn: true, ech: true, noSNI: true},
	"http":      {flag: true, sni: "sni"},
	"socks5":    {flag: true},
	// The plugins of Shadowsocks that run on TLS have it in their options.
	"v2ray-plugin": {flag: true},
	"shadow-tls":   {sni: "host", alpn: true},
}

func (t tlsSpec) apply(n Node) error { return t.write(n, Str(n["type"])) }

// write sets TLS on a mapping with the keys of a type.
func (t tlsSpec) write(n Node, typ string) error {
	st := tlsStyles[typ]
	if t.err != nil {
		return t.err
	}
	if !t.on {
		if !st.flag {
			return unsupported("没有 TLS 的 " + typ)
		}
		return nil
	}
	if st.flag {
		n["tls"] = true
	}
	switch {
	case t.sni == "":
	case st.sni != "":
		n[st.sni] = t.sni
	case t.sni != Str(n["server"]):
		return unsupported(typ + " 的 TLS 服务器名称（sni）")
	}
	if t.insecure {
		n["skip-cert-verify"] = true
	}
	set(n, "name-cert-verify", t.certName)
	if t.noSNI {
		if !st.noSNI {
			return unsupported(typ + " 的 disable-sni")
		}
		n["disable-sni"] = true
	}
	set(n, "fingerprint", t.pin)
	if t.certificate != "" || t.key != "" {
		n["certificate"], n["private-key"] = t.certificate, t.key
	}
	if t.ca != "" {
		if !st.ca {
			return unsupported(typ + " 的 CA 证书（certificate）")
		}
		n["ca"] = t.ca
	}
	if len(t.alpn) > 0 {
		if !st.alpn {
			return unsupported(typ + " 的 alpn")
		}
		n["alpn"] = t.alpn
	}
	if t.publicKey != "" {
		if !st.reality {
			return unsupported(typ + " 的 REALITY")
		}
		o := Node{"public-key": t.publicKey, "short-id": t.shortID}
		if t.mlkem {
			o[MLKEM] = true
		}
		n["reality-opts"] = o
	}
	if t.utls != "" {
		if !st.utls {
			return unsupported(typ + " 的 TLS 指纹伪装（client-fingerprint）")
		}
		n["client-fingerprint"] = t.utls
	}
	if t.ech != nil {
		if !st.ech {
			return unsupported(typ + " 的 ECH")
		}
		n["ech-opts"] = t.ech
	}
	return nil
}

// transport is how a node carries its stream over TLS or TCP: plain, or one
// of the V2Ray transports.
type transport struct {
	// err is why the settings cannot be followed, for apply to return.
	err error
	// kind is "", "tcp", "ws", "httpupgrade", "http", "h2", "grpc", "xhttp" or
	// "mkcp".
	kind        string
	path        string
	hosts       []string
	headers     map[string]string
	method      string
	service     string
	earlyData   int
	earlyHeader string
	// fastOpen is the HTTP upgrade's early data switch.
	fastOpen bool
	// xhttp has the other settings of XHTTP, and mkcp all of mKCP's, named as
	// a node has them.
	xhttp, mkcp Node
}

// transports lists what can carry each protocol.
var transports = map[string][]string{
	"vmess":  {"ws", "httpupgrade", "http", "h2", "grpc", "mkcp"},
	"vless":  {"ws", "httpupgrade", "http", "h2", "grpc", "xhttp"},
	"trojan": {"ws", "httpupgrade", "grpc"},
}

// plainHTTP is what Xray speaks where there is no TLS to agree on more with.
// Mihomo would start with HTTP/2, which not every proxy in front of a server
// takes.
var plainHTTP = []string{"http/1.1"}

// separate has the other direction of XHTTP do without what it does not say. It
// starts from nothing for Xray, for Mihomo from what the node has and the
// direction there.
func separate(n, there, down Node) {
	for key, off := range map[string]any{"tls": false, "servername": down["server"], "skip-cert-verify": false, "name-cert-verify": "",
		"fingerprint": "", "reality-opts": Node{"public-key": ""}, "ech-opts": Node{"enable": false}} {
		if n[key] != nil && down[key] == nil && off != nil {
			down[key] = off
		}
	}
	if there["host"] != nil && down["host"] == nil {
		set(down, "host", cmp.Or(Str(down["servername"]), Str(down["server"])))
	}
	switch {
	case down["alpn"] != nil:
	case down["tls"] != true:
		down["alpn"] = plainHTTP
	case n["alpn"] != nil:
		down["alpn"] = []string{"h2"}
	}
}

func (t transport) apply(n Node) error {
	if t.err != nil || t.kind == "" || t.kind == "tcp" {
		return t.err
	}
	typ := Str(n["type"])
	if !slices.Contains(transports[typ], t.kind) {
		return unsupported(typ + " 的 " + t.kind + " 传输")
	}
	host := ""
	if len(t.hosts) > 0 {
		host = t.hosts[0]
	}
	switch t.kind {
	case "ws", "httpupgrade":
		n["network"] = "ws"
		o := Node{}
		set(o, "path", t.path)
		h := map[string]string{}
		maps.Copy(h, t.headers)
		if host != "" {
			h["Host"] = host
		}
		if len(h) > 0 {
			o["headers"] = h
		}
		if t.earlyData > 0 {
			o["max-early-data"] = t.earlyData
			set(o, "early-data-header-name", t.earlyHeader)
		}
		if t.kind == "httpupgrade" {
			o["v2ray-http-upgrade"] = true
			if t.fastOpen {
				o["v2ray-http-upgrade-fast-open"] = true
			}
		}
		n["ws-opts"] = o
	case "http":
		n["network"] = "http"
		o := Node{"path": []string{cmp.Or(t.path, "/")}}
		set(o, "method", t.method)
		h := map[string][]string{}
		for k, v := range t.headers {
			h[k] = []string{v}
		}
		if len(t.hosts) > 0 {
			h["Host"] = t.hosts
		}
		if len(h) > 0 {
			o["headers"] = h
		}
		n["http-opts"] = o
	case "h2":
		n["network"] = "h2"
		o := Node{"path": cmp.Or(t.path, "/")}
		if len(t.hosts) > 0 {
			o["host"] = t.hosts
		}
		n["h2-opts"] = o
	case "grpc":
		n["network"] = "grpc"
		n["grpc-opts"] = Node{"grpc-service-name": t.service}
	case "xhttp":
		n["network"] = "xhttp"
		o := Node{"path": cmp.Or(t.path, "/")}
		set(o, "host", host)
		if len(t.headers) > 0 {
			o["headers"] = t.headers
		}
		maps.Copy(o, t.xhttp)
		n["xhttp-opts"] = o
		// A stream both ways takes HTTP/2.
		if !Bool(n["tls"]) && !strings.EqualFold(Str(o["mode"]), "stream-one") {
			n["alpn"] = plainHTTP
		}
		if down, ok := o["download-settings"].(Node); ok {
			separate(n, o, down)
		}
	case "mkcp":
		if n["network"] = "mkcp"; len(t.mkcp) > 0 {
			n["mkcp-opts"] = t.mkcp
		}
	}
	return nil
}

// finish sets the TLS and transport of a node.
func finish(n Node, t tlsSpec, tr transport) error {
	if err := t.apply(n); err != nil {
		return err
	}
	return tr.apply(n)
}

// switchesUDP is true for the types with a `udp` switch. That of OpenVPN
// switches nothing.
func switchesUDP(typ string) bool {
	return typ != "openvpn" && slices.ContainsFunc(types[typ].settings, func(s setting) bool { return s.key == "udp" })
}

// WithoutUDP says why connections over UDP cannot go through a node, and
// whether its switch for them is all it takes; "" when they can. Most types
// have that switch, which is off unless the node says otherwise; those on QUIC
// always take them, and so does any node in connections it shares.
func WithoutUDP(n Node) (why string, off bool) {
	mux, _ := n["smux"].(map[string]any)
	switch typ := Str(n["type"]); {
	case Bool(mux["enabled"]) && !Bool(mux["only-tcp"]):
		return "", false
	case typ == "naive" && !(Bool(n["udp"]) && Bool(n["udp-over-tcp"])):
		return "没有同时开启 UDP 和 UDP over TCP", false
	case switchesUDP(typ) && !Bool(n["udp"]):
		return "没有开启 UDP", true
	case typ == "http" || typ == "ssh":
		return "不支持 UDP", false
	}
	return "", false
}

// takesUDP tells whether connections over UDP can go through a node.
func takesUDP(n Node) bool {
	why, _ := WithoutUDP(n)
	return why == ""
}

// ipVersions turns the spellings of the per-node IP preference into
// Mihomo's.
var ipVersions = map[string]string{
	"dual": "dual", "ipv4": "ipv4", "v4-only": "ipv4", "ipv4-only": "ipv4", "ipv6": "ipv6", "v6-only": "ipv6",
	"ipv6-only": "ipv6", "ipv4-prefer": "ipv4-prefer", "prefer-v4": "ipv4-prefer", "v4-prefer": "ipv4-prefer",
	"ipv6-prefer": "ipv6-prefer", "prefer-v6": "ipv6-prefer", "v6-prefer": "ipv6-prefer",
}

// lineHarmless are the settings of Surge, Loon and Quantumult X lines that
// only tune the client app (latency tests, QUIC blocking, notifications, how
// many streams share a connection…) or the old VMess header the server accepts
// either way; leaving them out does not change where traffic goes or how it is
// protected. The browser of tls-profile is read where a node can have one.
var lineHarmless = []string{"test-url", "test-timeout", "test-udp", "server_check_url", "server_check_timeout",
	"block-quic", "ecn", "no-error-alert", "hybrid", "allow-other-interface", "server-dns", "tls13",
	"tls-no-session-ticket", "tls-no-session-reuse", "vmess-aead", "aead", "always-use-connect",
	"max-stream-count", "tls-profile"}

// applyCommon sets what every line format spells alike: TCP fast open, UDP
// relay, the dialer behind it and the IP preference.
func applyCommon(n Node, f *fields) error {
	f.copy(n, "tfo:bool fast-open:bool>tfo")
	if typ := Str(n["type"]); f.on("udp", "udp-relay") {
		if switchesUDP(typ) {
			n["udp"] = true
		} else if typ == "http" {
			return unsupported("http 的 UDP 转发")
		}
	}
	if p := f.str("underlying-proxy"); p != "" && !strings.EqualFold(p, "direct") {
		n["dialer-proxy"] = p
	}
	if v := f.str("ip-mode", "ip-version"); v != "" {
		mode, ok := ipVersions[strings.ToLower(v)]
		if !ok {
			return unsupported("ip-mode=" + v)
		}
		n["ip-version"] = mode
	}
	return nil
}

// pluginOptions reads SIP003 plugin options, `k=v;flag;k=v`, where a
// backslash escapes the separators.
func pluginOptions(s string) map[string]string {
	out := map[string]string{}
	var cur strings.Builder
	var parts []string
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == ';':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	parts = append(parts, cur.String())
	for _, p := range parts {
		if p == "" {
			continue
		}
		k, v, _ := strings.Cut(p, "=")
		out[k] = v
	}
	return out
}

// hide puts a Shadowsocks or Snell node behind a plugin. Snell knows a few
// itself and has their name among the options.
func hide(n Node, plugin string, o Node) {
	if Str(n["type"]) != "snell" {
		n["plugin"], n["plugin-opts"] = plugin, o
		return
	}
	if n["obfs-opts"] = o; plugin != "obfs" {
		o["mode"] = plugin
	}
}

// obfsOptions are the options of simple-obfs.
func obfsOptions(mode, host string) Node {
	o := Node{"mode": mode}
	set(o, "host", host)
	return o
}

// pluginHarmless are options that only matter to a plugin's own log or to the
// server's side.
const pluginHarmless = "loglevel fast-open cert key failover obfs-uri server localaddr address port"

// ssPlugin sets a SIP003 plugin of a Shadowsocks node. An option without a
// counterpart is an error, which comes after all others are set.
func ssPlugin(n Node, name string, opts map[string]string) error {
	take := func(keys ...string) string {
		v := ""
		for _, k := range keys {
			v = cmp.Or(v, opts[k])
			delete(opts, k)
		}
		return v
	}
	var o Node
	plugin := strings.ToLower(name)
	switch plugin {
	case "obfs-local", "simple-obfs", "obfs":
		mode := take("obfs", "mode")
		if mode == "" {
			return errors.New("缺少 obfs 模式")
		}
		plugin, o = "obfs", obfsOptions(mode, take("obfs-host", "host"))
	case "v2ray-plugin", "xray-plugin", "gost-plugin":
		if plugin == "xray-plugin" {
			// Its WebSocket mode speaks the same protocol as v2ray-plugin's.
			plugin = "v2ray-plugin"
		}
		// The plugin itself falls back to the server's name.
		o = Node{"mode": cmp.Or(take("mode", "obfs"), "websocket"), "host": cmp.Or(take("host", "obfs-host"), Str(n["server"]))}
		if _, ok := opts["tls"]; ok && !oneOf("0 false", take("tls")) {
			o["tls"] = true
		}
		set(o, "path", take("path"))
		// The certificate to trust, without the lines around it.
		if raw, ok := decodeBase64(take("certRaw")); ok && len(raw) > 0 {
			sum := sha256.Sum256(raw)
			o["fingerprint"] = hex.EncodeToString(sum[:])
		}
		if mux := take("mux"); mux != "" {
			o["mux"] = !oneOf("0 false", mux)
		}
	case "shadow-tls", "shadowtls":
		plugin, o = "shadow-tls", Node{}
		set(o, "host", take("host", "sni"))
		set(o, "password", take("password"))
		set(o, "version", take("version"))
	default:
		return unsupported("Shadowsocks 插件 " + name)
	}
	hide(n, plugin, o)
	for _, k := range slices.Sorted(maps.Keys(opts)) {
		if !oneOf(pluginHarmless, strings.ToLower(k)) {
			return unsupported(name + " 的选项 " + k)
		}
	}
	return nil
}

// set writes a setting that says something.
func set(n Node, key, value string) {
	if value != "" {
		n[key] = value
	}
}

// stripBrackets removes the brackets of an IPv6 literal.
func stripBrackets(s string) string { return strings.Trim(strings.TrimSpace(s), "[]") }

// baseNode starts a node with the fields every type has.
func baseNode(typ, name, server string, port int) Node {
	return Node{"name": name, "type": typ, "server": server, "port": port}
}
