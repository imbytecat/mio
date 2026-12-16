package node

import (
	"fmt"
	"strconv"
	"strings"
)

// positional takes the first n arguments, which Surge and Loon write without
// a key, and reads the rest as key=value settings.
func positional(args []string, n int) ([]string, *fields, error) {
	if len(args) < n {
		return nil, nil, fmt.Errorf("缺少参数：需要服务器地址和端口")
	}
	pos := make([]string, n)
	for i := range pos {
		pos[i] = unquote(args[i])
	}
	f, err := kvFields(args[n:])
	return pos, f, err
}

// endpoint reads the server and port that open every node line.
func endpoint(pos []string) (string, int, error) {
	server := stripBrackets(pos[0])
	if server == "" {
		return "", 0, fmt.Errorf("缺少服务器地址")
	}
	port, err := parsePort(pos[1])
	return server, port, err
}

// lineTLS reads the TLS settings Surge and Loon share.
func lineTLS(f *fields, on bool) (tlsSpec, error) {
	t := tlsSpec{on: on, sni: f.str("sni", "tls-name"), insecure: f.on("skip-cert-verify"),
		pin: pinHex(f.str("server-cert-fingerprint-sha256", "tls-cert-sha256")), alpn: f.list(",", "alpn"),
		publicKey: f.str("public-key"), shortID: f.str("short-id")}
	if strings.EqualFold(t.sni, "off") {
		return t, unsupported("sni=off（不发送服务器名称）")
	}
	return t, nil
}

// headerList reads `Name:Value|Name:Value` into the Host and other headers.
func headerList(s string) (hosts []string, headers map[string]string) {
	for _, h := range strings.Split(s, "|") {
		k, v, ok := strings.Cut(h, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" {
			continue
		}
		if strings.EqualFold(k, "host") {
			hosts = append(hosts, v)
			continue
		}
		if headers == nil {
			headers = map[string]string{}
		}
		headers[k] = v
	}
	return hosts, headers
}

// finishLine applies what all lines share and refuses what is left over.
func finishLine(n Node, f *fields, err error) (Node, error) {
	if err != nil {
		return nil, err
	}
	if err := applyCommon(n, f); err != nil {
		return nil, err
	}
	if err := f.done("", lineHarmless...); err != nil {
		return nil, err
	}
	return n, nil
}

// finish sets the TLS and transport of a node, in that order.
func finish(n Node, t tlsSpec, tr transport) error {
	if err := t.apply(n); err != nil {
		return err
	}
	return tr.apply(n)
}

// parseSurge reads one `Name = type, …` line of Surge. wg are its
// [WireGuard name] sections.
func parseSurge(pl proxyLine, wg map[string][]string) (Node, error) {
	switch pl.typ {
	case "direct", "reject", "reject-tinygif", "reject-drop", "reject-no-drop":
		return nil, errIgnore
	case "ssh", "external", "tailscale":
		return nil, unsupported(pl.typ)
	case "wireguard":
		return surgeWireGuard(pl, wg)
	case "http", "https", "socks5", "socks5-tls":
		return proxyAuthNode(pl)
	}
	pos, f, err := positional(pl.args, 2)
	if err != nil {
		return nil, err
	}
	server, port, err := endpoint(pos)
	if err != nil {
		return nil, err
	}
	var n Node
	switch pl.typ {
	case "ss":
		n, err = surgeSS(pl.name, server, port, f)
	case "vmess":
		n, err = surgeVMess(pl.name, server, port, f)
	case "trojan":
		n, err = surgeTrojan(pl.name, server, port, f)
	case "snell":
		n, err = surgeSnell(pl.name, server, port, f)
	case "tuic", "tuic-v5":
		n, err = surgeTUIC(pl.name, server, port, f)
	case "hysteria2":
		n, err = surgeHysteria2(pl.name, server, port, f)
	case "anytls":
		n, err = surgeAnyTLS(pl.name, server, port, f)
	default:
		return nil, fmt.Errorf("无法识别的节点类型 %s", pl.typ)
	}
	return finishLine(n, f, err)
}

func surgeSS(name, server string, port int, f *fields) (Node, error) {
	cipher := f.str("encrypt-method")
	if cipher == "" {
		return nil, fmt.Errorf("缺少加密方式")
	}
	password := f.str("password")
	if password == "" && cipher != "none" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("ss", name, server, port)
	n["cipher"], n["password"] = cipher, password
	obfs, host, shadowTLS := f.str("obfs"), f.str("obfs-host"), f.str("shadow-tls-password")
	// The path only matters to the server's HTTP camouflage, which ignores it.
	f.str("obfs-uri")
	sni, version := f.str("shadow-tls-sni"), f.num("shadow-tls-version")
	switch {
	case obfs != "" && shadowTLS != "":
		return nil, unsupported("同时使用 obfs 和 shadow-tls")
	case obfs != "":
		if obfs != "http" && obfs != "tls" {
			return nil, unsupported("obfs=" + obfs)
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
		n["plugin"], n["plugin-opts"] = "shadow-tls", o
	}
	return n, nil
}

// wsTransport reads Surge's WebSocket settings, shared by vmess and trojan.
func wsTransport(f *fields) transport {
	hosts, headers := headerList(f.str("ws-headers"))
	path, upgrade, fast := f.str("ws-path"), f.on("ws-http-upgrade"), f.on("ws-http-upgrade-fast-open")
	if !f.on("ws") {
		return transport{}
	}
	t := transport{kind: "ws", path: path, hosts: hosts, headers: headers}
	if upgrade {
		t.kind, t.fastOpen = "httpupgrade", fast
	}
	return t
}

func surgeVMess(name, server string, port int, f *fields) (Node, error) {
	uuid := f.str("username")
	if uuid == "" {
		return nil, fmt.Errorf("缺少 UUID")
	}
	n := baseNode("vmess", name, server, port)
	n["uuid"], n["alterId"], n["cipher"] = uuid, 0, orDefault(f.str("encrypt-method"), "aes-128-gcm")
	t, err := lineTLS(f, f.on("tls"))
	if err != nil {
		return nil, err
	}
	return n, finish(n, t, wsTransport(f))
}

func surgeTrojan(name, server string, port int, f *fields) (Node, error) {
	password := f.str("password")
	if password == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("trojan", name, server, port)
	n["password"] = password
	t, err := lineTLS(f, true)
	if err != nil {
		return nil, err
	}
	return n, finish(n, t, wsTransport(f))
}

func surgeSnell(name, server string, port int, f *fields) (Node, error) {
	psk := f.str("psk")
	if psk == "" {
		return nil, fmt.Errorf("缺少密码（psk）")
	}
	n := baseNode("snell", name, server, port)
	version := f.num("version")
	if version == 0 {
		version = 1
	}
	n["psk"], n["version"] = psk, version
	if f.on("reuse") {
		n["reuse"] = true
	}
	if mode := f.str("mode"); mode != "" && mode != "default" {
		n["mode"] = mode
	}
	obfs, host := f.str("obfs"), f.str("obfs-host")
	f.str("obfs-uri")
	if obfs != "" {
		if obfs != "http" && obfs != "tls" {
			return nil, unsupported("obfs=" + obfs)
		}
		o := Node{"mode": obfs}
		if host != "" {
			o["host"] = host
		}
		n["obfs-opts"] = o
	}
	return n, nil
}

func surgeTUIC(name, server string, port int, f *fields) (Node, error) {
	n := baseNode("tuic", name, server, port)
	if token := f.str("token"); token != "" {
		n["token"] = token
	} else {
		uuid, password := f.str("uuid"), f.str("password")
		if uuid == "" || password == "" {
			return nil, fmt.Errorf("缺少 UUID 或密码")
		}
		n["uuid"], n["password"] = uuid, password
	}
	t, err := lineTLS(f, true)
	if err != nil {
		return nil, err
	}
	if t.alpn == nil {
		t.alpn = []string{"h3"}
	}
	return n, finish(n, t, transport{})
}

// bandwidth turns a rate in Mbit/s into Mihomo's text for it.
func bandwidth(mbps string) string {
	if _, err := strconv.ParseFloat(mbps, 64); err == nil {
		return mbps + " Mbps"
	}
	return mbps
}

func surgeHysteria2(name, server string, port int, f *fields) (Node, error) {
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
		n["ports"] = strings.ReplaceAll(ports, ";", ",")
		if v := f.num("port-hopping-interval"); v > 0 {
			n["hop-interval"] = v
		}
	}
	if key := f.str("salamander-password"); key != "" {
		n["obfs"], n["obfs-password"] = "salamander", key
	}
	t, err := lineTLS(f, true)
	if err != nil {
		return nil, err
	}
	if t.alpn == nil {
		t.alpn = []string{"h3"}
	}
	return n, finish(n, t, transport{})
}

func surgeAnyTLS(name, server string, port int, f *fields) (Node, error) {
	password := f.str("password")
	if password == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("anytls", name, server, port)
	n["password"] = password
	if reuse, set := f.flag("reuse"); set && !reuse {
		n["disable-reuse"] = true
	}
	t, err := lineTLS(f, true)
	if err != nil {
		return nil, err
	}
	return n, finish(n, t, transport{})
}

// proxyAuthNode reads the HTTP and SOCKS5 lines of Surge and Loon, which
// put the user name and password in place and may have TLS.
func proxyAuthNode(pl proxyLine) (Node, error) {
	count := 2
	for count < len(pl.args) && count < 4 {
		if _, _, isSetting := keyValue(pl.args[count]); isSetting {
			break
		}
		count++
	}
	pos, f, err := positional(pl.args, count)
	if err != nil {
		return nil, err
	}
	server, port, err := endpoint(pos)
	if err != nil {
		return nil, err
	}
	typ := "http"
	if strings.HasPrefix(pl.typ, "socks5") {
		typ = "socks5"
	}
	n := baseNode(typ, pl.name, server, port)
	if len(pos) > 2 && pos[2] != "" {
		n["username"] = pos[2]
	}
	if len(pos) > 3 && pos[3] != "" {
		n["password"] = pos[3]
	}
	on := pl.typ == "https" || pl.typ == "socks5-tls" || f.on("over-tls", "tls")
	t, err := lineTLS(f, on)
	if err != nil {
		return nil, err
	}
	return finishLine(n, f, finish(n, t, transport{}))
}

// surgeWireGuard reads a wireguard node, whose keys and peers are in the
// [WireGuard name] section it points to.
func surgeWireGuard(pl proxyLine, sections map[string][]string) (Node, error) {
	f, err := kvFields(pl.args)
	if err != nil {
		return nil, err
	}
	name := f.str("section-name")
	lines, ok := sections[name]
	if !ok {
		return nil, fmt.Errorf("未找到 [WireGuard %s] 配置段", name)
	}
	var w wgConfig
	var peers []string
	for _, line := range lines {
		k, v, found := strings.Cut(line, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if !found {
			continue
		}
		switch k {
		case "private-key":
			w.privateKey = unquote(v)
		case "self-ip", "self-ip-v6":
			w.addresses = append(w.addresses, unquote(v))
		case "dns-server":
			for _, d := range splitArgs(v) {
				if d = unquote(d); d != "" {
					w.dns = append(w.dns, d)
				}
			}
		case "mtu":
			w.mtu, _ = strconv.Atoi(v)
		case "peer":
			peers = append(peers, splitArgs(v)...)
		default:
			return nil, unsupported("[WireGuard] 的 " + k)
		}
	}
	for _, p := range peers {
		peer, err := surgeWGPeer(p)
		if err != nil {
			return nil, err
		}
		w.peers = append(w.peers, peer)
	}
	w.name = pl.name
	n, err := w.node()
	return finishLine(n, f, err)
}

func surgeWGPeer(s string) (wgPeer, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "("), ")")
	f, err := kvFields(splitArgs(s))
	if err != nil {
		return wgPeer{}, err
	}
	p := wgPeer{publicKey: f.str("public-key"), preSharedKey: f.str("preshared-key"),
		allowedIPs: f.list(",", "allowed-ips"), keepalive: f.num("keepalive")}
	host, port, ok := hostPort(f.str("endpoint"))
	if !ok {
		return wgPeer{}, fmt.Errorf("WireGuard 对端缺少 endpoint")
	}
	p.server, p.port = host, port
	if id := f.str("client-id"); id != "" {
		if p.reserved, err = reservedFrom(id); err != nil {
			return wgPeer{}, err
		}
	}
	return p, f.done("WireGuard 对端的 ")
}
