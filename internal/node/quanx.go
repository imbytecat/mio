package node

import (
	"cmp"
	"encoding/hex"
	"errors"
	"strings"
)

// quanxTag splits off the tag, which is the node's name and always the last
// setting. It is taken as the rest of the line, as names may hold commas.
func quanxTag(s string) (rest, tag string) {
	const key = "tag="
	// Lower case can take more bytes than the text, so it cannot be searched
	// in place of it.
	for i := len(s) - len(key); i >= 0; i-- {
		if !strings.EqualFold(s[i:i+len(key)], key) {
			continue
		}
		before := strings.TrimRight(s[:i], " \t")
		if before == "" || strings.HasSuffix(before, ",") {
			return strings.TrimRight(before, ", "), strings.TrimSpace(s[i+len(key):])
		}
	}
	return s, ""
}

// alpnFromHex reads tls-alpn, which Quantumult X writes as hex of the
// protocols with a length byte in front of each.
func alpnFromHex(s string) ([]string, error) {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, errors.New("tls-alpn 不是十六进制")
	}
	var out []string
	for len(b) > 0 {
		n := int(b[0])
		if n == 0 || len(b) < 1+n {
			return nil, errors.New("tls-alpn 格式无效")
		}
		out = append(out, string(b[1:1+n]))
		b = b[1+n:]
	}
	return out, nil
}

// quanxTLS reads the TLS settings. Quantumult X checks the server
// certificate only when told to, so a line without tls-verification has
// skip-cert-verify. That may also be the name the certificate is for.
func quanxTLS(f *fields, on bool, sni string) tlsSpec {
	t := tlsSpec{on: on, sni: cmp.Or(f.str("tls-host"), sni), insecure: !f.on("tls-verification"), pin: f.str("tls-cert-sha256"),
		publicKey: f.str("reality-base64-pubkey"), shortID: f.str("reality-hex-shortid")}
	if name := f.str("tls-verification"); strings.Contains(name, ".") {
		t.insecure = false
		if name != t.sni {
			t.certName = name
		}
	}
	t.on = t.on || t.publicKey != ""
	t.alpn, t.err = alpnFromHex(f.str("tls-alpn"))
	return t
}

// quanxStream reads obfs, which for the V2Ray-based protocols picks the
// transport and TLS: ws and wss are WebSocket without and with TLS, over-tls
// is TLS alone, http is HTTP camouflage.
func quanxStream(n Node, f *fields) error {
	obfs, host, tls := f.str("obfs"), f.str("obfs-host"), f.on("over-tls")
	t := transport{path: f.str("obfs-uri")}
	switch obfs {
	case "", "none":
	case "over-tls":
		tls = true
	case "ws":
		t.kind = "ws"
	case "wss":
		t.kind, tls = "ws", true
	case "http":
		t.kind = "http"
	default:
		return unsupported("obfs=" + obfs)
	}
	if host != "" {
		t.hosts = []string{host}
	}
	return finish(n, quanxTLS(f, tls, host), t)
}

// parseQuanX reads one Quantumult X server line: `type=host:port, key=value,
// …, tag=name`.
func parseQuanX(line string) (Node, error) {
	left, right, _ := strings.Cut(line, "=")
	right, name := quanxTag(right)
	args := splitArgs(right)
	server, port, _ := hostPort(args[0])
	f, err := kvFields(args[1:])
	if err != nil {
		return nil, err
	}
	typ := strings.ToLower(strings.TrimSpace(left))
	n := baseNode(typ, name, server, port)
	switch typ {
	case "shadowsocks":
		err = quanxSS(n, f)
	case "vmess":
		f.copy(n, "password>uuid method>cipher")
		err = quanxStream(n, f)
	case "vless":
		f.str("method")
		f.copy(n, "password>uuid vless-flow>flow")
		err = quanxStream(n, f)
	case "trojan":
		f.copy(n, "password")
		err = quanxStream(n, f)
	case "http", "socks5":
		f.copy(n, "username password")
		err = quanxTLS(f, f.on("over-tls"), "").apply(n)
	case "anytls":
		f.copy(n, "password")
		err = quanxTLS(f, !f.off("over-tls"), "").apply(n)
	case "hysteria2":
		err = lineHysteria2(n, f, f.secret("password"), quanxTLS(f, true, ""))
	case "mieru":
		return nil, unsupported("mieru")
	}
	return finishLine(n, f, err)
}

func quanxSS(n Node, f *fields) error {
	obfs, host, path, t := f.str("obfs"), f.str("obfs-host"), f.str("obfs-uri"), quanxTLS(f, false, "")
	n["cipher"], n["password"] = f.str("method"), f.secret("password")
	if f.has("ssr-protocol") {
		n["type"], n["obfs"] = "ssr", cmp.Or(obfs, "plain")
		f.copy(n, "ssr-protocol>protocol ssr-protocol-param>protocol-param obfs-host>obfs-param")
		return nil
	}
	n["type"] = "ss"
	switch v := f.str("udp-over-tcp"); v {
	case "sp.v1", "sp.v2":
		n["udp-over-tcp"], n["udp-over-tcp-version"] = true, Int(v[len("sp.v"):])
	default:
		set(n, "udp-over-tcp", v)
	}
	switch obfs {
	case "", "none":
	case "ws", "wss":
		o := Node{"mode": "websocket", "host": cmp.Or(host, Str(n["server"])), "mux": false}
		set(o, "path", path)
		n["plugin"], n["plugin-opts"] = "v2ray-plugin", o
		// The certificate is always for the host that is asked for.
		t.on, t.sni = obfs == "wss", ""
		return t.write(o, "v2ray-plugin")
	default:
		n["plugin"], n["plugin-opts"] = "obfs", obfsOptions(obfs, host)
	}
	return nil
}
