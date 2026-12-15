package node

import (
	"fmt"
	"strings"
)

// parseLoon reads one `Name = Type,server,port,…` line of Loon, where the
// secrets come in place and settings follow as key=value.
func parseLoon(pl proxyLine) (Node, error) {
	switch pl.typ {
	case "wireguard":
		return loonWireGuard(pl)
	case "http", "https", "socks5", "socks5-tls":
		return proxyAuthNode(pl)
	}
	// How many arguments are written without a key.
	count := map[string]int{"shadowsocks": 4, "shadowsocksr": 4, "vmess": 4, "vless": 3, "trojan": 3,
		"hysteria2": 3, "anytls": 3}[pl.typ]
	if count == 0 {
		return nil, fmt.Errorf("无法识别的节点类型 %s", pl.typ)
	}
	pos, f, err := positional(pl.args, count)
	if err != nil {
		return nil, err
	}
	server, port, err := endpoint(pos)
	if err != nil {
		return nil, err
	}
	secret := pos[count-1]
	if pl.typ == "vless" {
		// Some exports write the encryption in front, `none:uuid`.
		secret = secret[strings.LastIndex(secret, ":")+1:]
	}
	if secret == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	var n Node
	switch pl.typ {
	case "shadowsocks":
		n, err = loonSS(pl.name, server, port, pos[2], secret, f)
	case "shadowsocksr":
		n, err = loonSSR(pl.name, server, port, pos[2], secret, f)
	case "vmess":
		n = baseNode("vmess", pl.name, server, port)
		n["uuid"], n["cipher"], n["alterId"] = secret, orDefault(pos[2], "auto"), f.num("alterid")
		n, err = loonStream(n, f, false)
	case "vless":
		n = baseNode("vless", pl.name, server, port)
		n["uuid"] = secret
		if flow := f.str("flow"); flow != "" {
			if flow != "xtls-rprx-vision" {
				return nil, unsupported("flow=" + flow)
			}
			n["flow"] = flow
		}
		n, err = loonStream(n, f, false)
	case "trojan":
		n = baseNode("trojan", pl.name, server, port)
		n["password"] = secret
		n, err = loonStream(n, f, true)
	case "hysteria2":
		n, err = loonHysteria2(pl.name, server, port, secret, f)
	case "anytls":
		n = baseNode("anytls", pl.name, server, port)
		n["password"] = secret
		if v := f.num("idle-session-timeout"); v > 0 {
			n["idle-session-timeout"] = v
		}
		var t tlsSpec
		if t, err = loonTLS(f, true); err == nil {
			err = finish(n, t, transport{})
		}
	}
	return finishLine(n, f, err)
}

// loonTLS is lineTLS where a public key means REALITY, which needs TLS.
func loonTLS(f *fields, on bool) (tlsSpec, error) {
	t, err := lineTLS(f, on)
	t.on = t.on || t.publicKey != ""
	return t, err
}

// loonStream sets the transport and TLS of vmess, vless and trojan, which
// Loon writes alike. Trojan is on TLS unless it says otherwise.
func loonStream(n Node, f *fields, tlsDefault bool) (Node, error) {
	on := tlsDefault
	if v, set := f.flag("over-tls"); set {
		on = v
	}
	t, err := loonTLS(f, on)
	if err != nil {
		return nil, err
	}
	tr := transport{kind: strings.ToLower(f.str("transport")), path: f.str("path")}
	if host := f.str("host"); host != "" {
		tr.hosts = []string{host}
	}
	tr.service = orDefault(f.str("service-name", "grpc-service-name"), tr.path)
	if tr.kind != "" && tr.kind != "tcp" && !contains(transports[Str(n["type"])], tr.kind) {
		return nil, unsupported(Str(n["type"]) + " 的 " + tr.kind + " 传输")
	}
	return n, finish(n, t, tr)
}

func loonSS(name, server string, port int, cipher, password string, f *fields) (Node, error) {
	n := baseNode("ss", name, server, port)
	n["cipher"], n["password"] = cipher, password
	obfs, host := f.str("obfs-name"), f.str("obfs-host")
	f.str("obfs-uri")
	shadowTLS, sni, version := f.str("shadow-tls-password"), f.str("shadow-tls-sni"), f.num("shadow-tls-version")
	insecure, pin := f.on("skip-cert-verify"), pinHex(f.str("tls-cert-sha256"))
	if sni == "" {
		sni = f.str("sni")
	}
	if f.on("udp-over-tcp") {
		n["udp-over-tcp"] = true
		if v := f.num("udp-over-tcp-version"); v > 0 {
			n["udp-over-tcp-version"] = v
		}
	}
	switch {
	case obfs == "none":
		obfs = ""
	case obfs != "" && shadowTLS != "":
		return nil, unsupported("同时使用 obfs 和 shadow-tls")
	}
	switch {
	case obfs != "":
		if obfs != "http" && obfs != "tls" {
			return nil, unsupported("obfs-name=" + obfs)
		}
		o := Node{"mode": obfs}
		if host != "" {
			o["host"] = host
		}
		n["plugin"], n["plugin-opts"] = "obfs", o
	case shadowTLS != "":
		o := Node{"password": shadowTLS}
		if sni != "" {
			o["host"] = sni
		}
		if version != 0 {
			o["version"] = version
		}
		if insecure {
			o["skip-cert-verify"] = true
		}
		if pin != "" {
			o["fingerprint"] = pin
		}
		n["plugin"], n["plugin-opts"] = "shadow-tls", o
	}
	return n, nil
}

func loonSSR(name, server string, port int, cipher, password string, f *fields) (Node, error) {
	n := baseNode("ssr", name, server, port)
	n["cipher"], n["password"] = cipher, password
	n["protocol"], n["obfs"] = orDefault(f.str("protocol"), "origin"), orDefault(f.str("obfs"), "plain")
	if v := f.str("protocol-param"); v != "" {
		n["protocol-param"] = v
	}
	if v := f.str("obfs-param"); v != "" {
		n["obfs-param"] = v
	}
	return n, nil
}

func loonHysteria2(name, server string, port int, password string, f *fields) (Node, error) {
	n := baseNode("hysteria2", name, server, port)
	n["password"] = password
	if down := f.str("download-bandwidth"); down != "" {
		n["down"] = bandwidth(down)
	}
	if ports := f.str("server-ports"); ports != "" {
		// Loon writes a range with a colon, Mihomo with a dash.
		n["ports"] = strings.ReplaceAll(ports, ":", "-")
		if v := f.num("hop-interval"); v > 0 {
			n["hop-interval"] = v
		}
	}
	if key := f.str("salamander-password"); key != "" {
		n["obfs"], n["obfs-password"] = "salamander", key
	}
	t, err := loonTLS(f, true)
	if err != nil {
		return nil, err
	}
	if t.alpn == nil {
		t.alpn = []string{"h3"}
	}
	return n, finish(n, t, transport{})
}

func loonWireGuard(pl proxyLine) (Node, error) {
	f, err := kvFields(pl.args)
	if err != nil {
		return nil, err
	}
	w := wgConfig{name: pl.name, privateKey: f.str("private-key"), mtu: f.num("mtu")}
	for _, a := range []string{f.str("interface-ip"), f.str("interface-ipv6")} {
		if a != "" {
			w.addresses = append(w.addresses, a)
		}
	}
	for _, d := range []string{f.str("dns"), f.str("dnsv6")} {
		if d != "" {
			w.dns = append(w.dns, d)
		}
	}
	keepalive := f.num("keepalive")
	peers := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(f.str("peers")), "["), "]"))
	for _, item := range splitArgs(peers) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		p, err := loonWGPeer(strings.TrimSuffix(strings.TrimPrefix(item, "{"), "}"))
		if err != nil {
			return nil, err
		}
		p.keepalive = keepalive
		w.peers = append(w.peers, p)
	}
	n, err := w.node()
	return finishLine(n, f, err)
}

func loonWGPeer(s string) (wgPeer, error) {
	f, err := kvFields(splitArgs(s))
	if err != nil {
		return wgPeer{}, err
	}
	p := wgPeer{publicKey: f.str("public-key"), preSharedKey: f.str("preshared-key"), allowedIPs: f.list(",", "allowed-ips")}
	host, port, ok := hostPort(f.str("endpoint"))
	if !ok {
		return wgPeer{}, fmt.Errorf("WireGuard 对端缺少 endpoint")
	}
	p.server, p.port = host, port
	if r := strings.Trim(f.str("reserved"), "[] "); r != "" {
		if p.reserved, err = reservedFrom(r); err != nil {
			return wgPeer{}, err
		}
	}
	return p, f.done("WireGuard 对端的 ")
}
