package node

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// quanxTag splits off the tag, which is the node's name and always the last
// setting. It is taken as the rest of the line, as names may hold commas.
func quanxTag(s string) (rest, tag string) {
	lower := strings.ToLower(s)
	for i := strings.LastIndex(lower, "tag="); i >= 0; i = strings.LastIndex(lower[:i], "tag=") {
		before := strings.TrimRight(s[:i], " \t")
		if before == "" || strings.HasSuffix(before, ",") {
			return strings.TrimRight(before, ", "), strings.TrimSpace(s[i+4:])
		}
	}
	return s, ""
}

// alpnFromHex reads tls-alpn, which Quantumult X writes as hex of the
// protocols with a length byte in front of each.
func alpnFromHex(s string) ([]string, error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("tls-alpn 不是十六进制")
	}
	var out []string
	for len(b) > 0 {
		n := int(b[0])
		if n == 0 || len(b) < 1+n {
			return nil, fmt.Errorf("tls-alpn 格式不对")
		}
		out = append(out, string(b[1:1+n]))
		b = b[1+n:]
	}
	return out, nil
}

// quanxTLS reads the TLS settings. Quantumult X checks the server
// certificate only when told to, so a line without tls-verification has
// skip-cert-verify.
func quanxTLS(f *fields, on bool, sni string) (tlsSpec, error) {
	verify, _ := f.flag("tls-verification")
	t := tlsSpec{on: on, sni: orDefault(f.str("tls-host"), sni), insecure: !verify, pin: pinHex(f.str("tls-cert-sha256")),
		publicKey: f.str("reality-base64-pubkey"), shortID: f.str("reality-hex-shortid")}
	t.on = t.on || t.publicKey != ""
	if a := f.str("tls-alpn"); a != "" {
		var err error
		if t.alpn, err = alpnFromHex(a); err != nil {
			return t, err
		}
	}
	return t, nil
}

// quanxTransport reads obfs, which for the V2Ray-based protocols picks the
// transport and TLS: ws and wss are WebSocket without and with TLS,
// over-tls is TLS alone, http is HTTP camouflage.
func quanxTransport(f *fields) (tr transport, tls bool, host string, err error) {
	obfs := f.str("obfs")
	host, path := f.str("obfs-host"), f.str("obfs-uri")
	switch obfs {
	case "", "none":
	case "over-tls":
		tls = true
	case "ws", "wss":
		tr = transport{kind: "ws", path: path}
		tls = obfs == "wss"
	case "http":
		tr = transport{kind: "http", path: path}
	default:
		return tr, false, host, unsupported("obfs=" + obfs)
	}
	if host != "" && tr.kind != "" {
		tr.hosts = []string{host}
	}
	return tr, tls, host, nil
}

// parseQuanX reads one Quantumult X server line: `type=host:port, key=value,
// …, tag=name`.
func parseQuanX(line string) (Node, error) {
	left, right, _ := strings.Cut(line, "=")
	typ := strings.ToLower(strings.TrimSpace(left))
	right, name := quanxTag(right)
	args := splitArgs(right)
	server, port, ok := hostPort(args[0])
	if !ok {
		return nil, fmt.Errorf("地址 %q 不对", args[0])
	}
	f, err := kvFields(args[1:])
	if err != nil {
		return nil, err
	}
	name = orDefault(name, defaultName(server, port))
	var n Node
	switch typ {
	case "shadowsocks":
		n, err = quanxSS(name, server, port, f)
	case "vmess", "vless":
		n, err = quanxV2Ray(typ, name, server, port, f)
	case "trojan":
		n, err = quanxTrojan(name, server, port, f)
	case "http", "socks5":
		n = baseNode(typ, name, server, port)
		if u := f.str("username"); u != "" {
			n["username"] = u
		}
		if p := f.str("password"); p != "" {
			n["password"] = p
		}
		var t tlsSpec
		if t, err = quanxTLS(f, f.on("over-tls"), ""); err == nil {
			err = finish(n, t, transport{})
		}
	case "anytls":
		n = baseNode("anytls", name, server, port)
		n["password"] = f.str("password")
		on := true
		if v, set := f.flag("over-tls"); set {
			on = v
		}
		var t tlsSpec
		if t, err = quanxTLS(f, on, ""); err == nil {
			err = finish(n, t, transport{})
		}
	case "hysteria2":
		n, err = quanxHysteria2(name, server, port, f)
	case "mieru":
		return nil, fmt.Errorf("暂不支持 mieru")
	default:
		return nil, fmt.Errorf("无法识别的节点类型 %s", typ)
	}
	return finishLine(n, f, err)
}

func quanxSS(name, server string, port int, f *fields) (Node, error) {
	method, password := f.str("method"), f.str("password")
	if method == "" || password == "" {
		return nil, fmt.Errorf("缺少加密方式或密码")
	}
	obfs, host, path := f.str("obfs"), f.str("obfs-host"), f.str("obfs-uri")
	if proto := f.str("ssr-protocol"); proto != "" {
		n := baseNode("ssr", name, server, port)
		n["cipher"], n["password"], n["protocol"] = method, password, proto
		n["obfs"] = orDefault(obfs, "plain")
		if v := f.str("ssr-protocol-param"); v != "" {
			n["protocol-param"] = v
		}
		if host != "" {
			n["obfs-param"] = host
		}
		return n, nil
	}
	n := baseNode("ss", name, server, port)
	n["cipher"], n["password"] = method, password
	switch v := f.str("udp-over-tcp"); v {
	case "":
	case "true", "sp.v1", "sp.v2":
		n["udp-over-tcp"] = true
		if v == "sp.v1" {
			n["udp-over-tcp-version"] = 1
		} else if v == "sp.v2" {
			n["udp-over-tcp-version"] = 2
		}
	case "false":
	default:
		return nil, unsupported("udp-over-tcp=" + v)
	}
	switch obfs {
	case "", "none":
	case "http", "tls":
		o := Node{"mode": obfs}
		if host != "" {
			o["host"] = host
		}
		n["plugin"], n["plugin-opts"] = "obfs", o
	case "ws", "wss":
		o := Node{"mode": "websocket", "host": orDefault(host, server), "mux": false}
		if path != "" {
			o["path"] = path
		}
		if obfs == "wss" {
			t, err := quanxTLS(f, true, host)
			if err != nil {
				return nil, err
			}
			if len(t.alpn) > 0 || t.publicKey != "" {
				return nil, unsupported("Shadowsocks WebSocket 的 alpn 或 REALITY")
			}
			o["tls"] = true
			if t.insecure {
				o["skip-cert-verify"] = true
			}
			if t.pin != "" {
				o["fingerprint"] = t.pin
			}
		}
		n["plugin"], n["plugin-opts"] = "v2ray-plugin", o
	default:
		return nil, unsupported("Shadowsocks 的 obfs=" + obfs)
	}
	return n, nil
}

func quanxV2Ray(typ, name, server string, port int, f *fields) (Node, error) {
	password := f.str("password")
	if password == "" {
		return nil, fmt.Errorf("缺少 UUID")
	}
	n := baseNode(typ, name, server, port)
	n["uuid"] = password
	if typ == "vmess" {
		n["alterId"], n["cipher"] = 0, orDefault(f.str("method"), "auto")
	} else {
		f.str("method")
		if flow := f.str("vless-flow"); flow != "" {
			if flow != "xtls-rprx-vision" {
				return nil, unsupported("vless-flow=" + flow)
			}
			n["flow"] = flow
		}
	}
	tr, tls, host, err := quanxTransport(f)
	if err != nil {
		return nil, err
	}
	t, err := quanxTLS(f, tls, host)
	if err != nil {
		return nil, err
	}
	return n, finish(n, t, tr)
}

func quanxTrojan(name, server string, port int, f *fields) (Node, error) {
	password := f.str("password")
	if password == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("trojan", name, server, port)
	n["password"] = password
	tr, tls, host, err := quanxTransport(f)
	if err != nil {
		return nil, err
	}
	t, err := quanxTLS(f, f.on("over-tls") || tls, host)
	if err != nil {
		return nil, err
	}
	return n, finish(n, t, tr)
}

func quanxHysteria2(name, server string, port int, f *fields) (Node, error) {
	password := f.str("password")
	if password == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("hysteria2", name, server, port)
	n["password"] = password
	if down := f.str("download-bandwidth"); down != "" {
		n["down"] = bandwidth(down)
	}
	if ports := f.str("port-hopping"); ports != "" {
		n["ports"] = ports
		if v := f.num("port-hopping-interval"); v > 0 {
			n["hop-interval"] = v
		}
	}
	if key := f.str("salamander-password"); key != "" {
		n["obfs"], n["obfs-password"] = "salamander", key
	}
	t, err := quanxTLS(f, true, "")
	if err != nil {
		return nil, err
	}
	if t.alpn == nil {
		t.alpn = []string{"h3"}
	}
	return n, finish(n, t, transport{})
}
