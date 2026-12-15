package node

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// tlsSpec is the TLS side of a node in neutral terms; each format fills it
// in, and apply writes it the way Mihomo spells it for the node's type.
type tlsSpec struct {
	on       bool
	sni      string
	insecure bool
	alpn     []string
	// pin is the SHA-256 of the server certificate, Mihomo's fingerprint.
	pin string
	// utls is the browser fingerprint to imitate.
	utls string
	// publicKey and shortID turn TLS into REALITY.
	publicKey, shortID string
	ech                Node
}

type tlsStyle struct {
	// flag means TLS is optional and switched by `tls`; otherwise the
	// protocol always runs on TLS.
	flag bool
	// sni is the key of the server name, empty when the type has none.
	sni                      string
	alpn, utls, reality, ech bool
}

var tlsStyles = map[string]tlsStyle{
	"vmess":     {flag: true, sni: "servername", alpn: true, utls: true, reality: true, ech: true},
	"vless":     {flag: true, sni: "servername", alpn: true, utls: true, reality: true, ech: true},
	"trojan":    {sni: "sni", alpn: true, utls: true, reality: true, ech: true},
	"anytls":    {sni: "sni", alpn: true, utls: true, ech: true},
	"hysteria":  {sni: "sni", alpn: true, ech: true},
	"hysteria2": {sni: "sni", alpn: true, ech: true},
	"tuic":      {sni: "sni", alpn: true, ech: true},
	"http":      {flag: true, sni: "sni"},
	"socks5":    {flag: true},
}

func (t tlsSpec) apply(n Node) error {
	typ := Str(n["type"])
	st, known := tlsStyles[typ]
	if !known {
		if t.on {
			return unsupported(typ + " 使用 TLS")
		}
		return nil
	}
	if !t.on {
		if !st.flag {
			return fmt.Errorf("Mihomo 的 %s 总是使用 TLS，不能关闭", typ)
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
	if t.pin != "" {
		n["fingerprint"] = t.pin
	}
	if len(t.alpn) > 0 {
		if !st.alpn {
			return unsupported(typ + " 的 alpn")
		}
		n["alpn"] = t.alpn
	}
	if t.utls != "" {
		if !st.utls {
			return unsupported(typ + " 的 TLS 指纹伪装（client-fingerprint）")
		}
		n["client-fingerprint"] = t.utls
	}
	if t.publicKey != "" {
		if !st.reality {
			return unsupported(typ + " 的 REALITY")
		}
		r := Node{"public-key": t.publicKey}
		if t.shortID != "" {
			r["short-id"] = t.shortID
		}
		n["reality-opts"] = r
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
	// kind is "", "tcp", "ws", "httpupgrade", "http", "h2", "grpc" or "xhttp".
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
}

// transports lists what each protocol of Mihomo can carry.
var transports = map[string][]string{
	"vmess":  {"ws", "httpupgrade", "http", "h2", "grpc"},
	"vless":  {"ws", "httpupgrade", "http", "h2", "grpc", "xhttp"},
	"trojan": {"ws", "httpupgrade", "grpc"},
}

func (t transport) apply(n Node) error {
	if t.kind == "" || t.kind == "tcp" {
		return nil
	}
	typ := Str(n["type"])
	if !contains(transports[typ], t.kind) {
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
		if t.path != "" {
			o["path"] = t.path
		}
		h := map[string]string{}
		for k, v := range t.headers {
			h[k] = v
		}
		if host != "" {
			h["Host"] = host
		}
		if len(h) > 0 {
			o["headers"] = h
		}
		if t.earlyData > 0 {
			o["max-early-data"] = t.earlyData
			if t.earlyHeader != "" {
				o["early-data-header-name"] = t.earlyHeader
			}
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
		o := Node{"path": []string{orDefault(t.path, "/")}}
		if t.method != "" {
			o["method"] = t.method
		}
		if len(t.hosts) > 0 {
			o["headers"] = map[string][]string{"Host": t.hosts}
		}
		n["http-opts"] = o
	case "h2":
		n["network"] = "h2"
		o := Node{"path": orDefault(t.path, "/")}
		if len(t.hosts) > 0 {
			o["host"] = t.hosts
		}
		n["h2-opts"] = o
	case "grpc":
		n["network"] = "grpc"
		n["grpc-opts"] = Node{"grpc-service-name": t.service}
	case "xhttp":
		n["network"] = "xhttp"
		o := Node{"path": orDefault(t.path, "/")}
		if host != "" {
			o["host"] = host
		}
		n["xhttp-opts"] = o
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// udpTypes are the types with a `udp` switch in Mihomo; hysteria, hysteria2
// and tuic always relay UDP.
var udpTypes = []string{"ss", "ssr", "vmess", "vless", "trojan", "socks5", "snell", "wireguard", "anytls"}

// ipVersions turns the spellings of the per-node IP preference into
// Mihomo's.
var ipVersions = map[string]string{
	"dual": "dual", "ipv4": "ipv4", "v4-only": "ipv4", "ipv4-only": "ipv4", "ipv6": "ipv6", "v6-only": "ipv6",
	"ipv6-only": "ipv6", "ipv4-prefer": "ipv4-prefer", "prefer-v4": "ipv4-prefer", "v4-prefer": "ipv4-prefer",
	"ipv6-prefer": "ipv6-prefer", "prefer-v6": "ipv6-prefer", "v6-prefer": "ipv6-prefer",
}

// lineHarmless are the settings of Surge, Loon and Quantumult X lines that
// only tune the client app (latency tests, QUIC blocking, notifications…) or
// the old VMess header the server accepts either way; leaving them out does
// not change where traffic goes or how it is protected.
var lineHarmless = []string{"test-url", "test-timeout", "test-udp", "server_check_url", "server_check_timeout",
	"block-quic", "ecn", "no-error-alert", "hybrid", "allow-other-interface", "server-dns", "tls13",
	"tls-no-session-ticket", "tls-no-session-reuse", "vmess-aead", "aead", "always-use-connect"}

// applyCommon sets what every line format spells alike: TCP fast open, UDP
// relay, the dialer behind it and the IP preference.
func applyCommon(n Node, f *fields) error {
	if f.on("tfo", "fast-open") {
		n["tfo"] = true
	}
	typ := Str(n["type"])
	if udp, set := f.flag("udp", "udp-relay"); set && udp {
		if contains(udpTypes, typ) {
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
func pluginOptions(s string) (map[string]string, error) {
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
	return out, nil
}

// ssPlugin maps a SIP003 plugin of a Shadowsocks server to a plugin of
// Mihomo, where server is the address the plugin connects to.
func ssPlugin(name, options, server string) (string, Node, error) {
	opts, err := pluginOptions(options)
	if err != nil {
		return "", nil, err
	}
	// Options that only matter to the plugin's own logging or server side.
	harmless := map[string]bool{"loglevel": true, "fast-open": true, "cert": true, "key": true, "certraw": true,
		"failover": true, "obfs-uri": true, "server": true, "localaddr": true}
	take := func(keys ...string) string {
		var v string
		for _, k := range keys {
			if x, ok := opts[k]; ok {
				if v == "" {
					v = x
				}
				delete(opts, k)
			}
		}
		return v
	}
	rest := func(prefix string) error {
		for k := range opts {
			if !harmless[strings.ToLower(k)] {
				return unsupported(prefix + " 的选项 " + k)
			}
		}
		return nil
	}
	switch strings.ToLower(name) {
	case "obfs-local", "simple-obfs", "obfs":
		mode := take("obfs", "mode")
		if mode != "http" && mode != "tls" {
			return "", nil, unsupported("obfs 模式 " + mode)
		}
		o := Node{"mode": mode}
		if h := take("obfs-host", "host"); h != "" {
			o["host"] = h
		}
		return "obfs", o, rest("obfs")
	case "v2ray-plugin", "xray-plugin", "gost-plugin":
		plugin := strings.ToLower(name)
		if plugin == "xray-plugin" {
			// Its WebSocket mode speaks the same protocol as v2ray-plugin's.
			plugin = "v2ray-plugin"
		}
		mode := orDefault(take("mode"), "websocket")
		if mode != "websocket" {
			return "", nil, unsupported(name + " 的 " + mode + " 模式")
		}
		o := Node{"mode": "websocket"}
		if _, ok := opts["tls"]; ok {
			delete(opts, "tls")
			o["tls"] = true
		}
		// Mihomo falls back to bing.com, v2ray-plugin to the server.
		o["host"] = orDefault(take("host"), server)
		if p := take("path"); p != "" {
			o["path"] = p
		}
		if m := take("mux"); m != "" {
			o["mux"] = m != "0" && m != "false"
		}
		return plugin, o, rest(name)
	case "shadow-tls", "shadowtls":
		o := Node{}
		if h := take("host", "sni"); h != "" {
			o["host"] = h
		}
		if p := take("password"); p != "" {
			o["password"] = p
		}
		if v := take("version"); v != "" {
			o["version"] = Int(v)
		}
		return "shadow-tls", o, rest(name)
	}
	return "", nil, unsupported("Shadowsocks 插件 " + name)
}

// uniqueNames numbers repeated names the way Mihomo's link converter does,
// so that no node is lost to the duplicate check of processing.
func uniqueNames(nodes []Node) {
	seen := map[string]int{}
	for _, n := range nodes {
		name := Str(n["name"])
		if i, ok := seen[name]; ok {
			seen[name] = i + 1
			n["name"] = fmt.Sprintf("%s-%02d", name, i+1)
		} else {
			seen[name] = 0
		}
	}
}

// defaultName names a node that has no name after its address.
func defaultName(server string, port int) string {
	return server + ":" + strconv.Itoa(port)
}

// stripBrackets removes the brackets of an IPv6 literal.
func stripBrackets(s string) string { return strings.Trim(strings.TrimSpace(s), "[]") }

// pinHex normalizes a certificate fingerprint to bare hex.
func pinHex(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ':' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s))
}

// baseNode starts a node with the fields every type has.
func baseNode(typ, name, server string, port int) Node {
	return Node{"name": name, "type": typ, "server": server, "port": port}
}
