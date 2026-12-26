package node

import (
	"errors"
	"fmt"
	"strings"
)

// start reads what every line of Surge and Loon opens with: the server, the
// port and, up to count, what else comes without a key. The rest are settings.
func (pl proxyLine) start(count int) (n Node, more []string, f *fields, err error) {
	if len(pl.args) < count {
		return nil, nil, nil, errors.New("缺少参数：需要服务器地址和端口")
	}
	bare := make([]string, count)
	for i := range bare {
		bare[i] = unquote(pl.args[i])
	}
	port, err := parsePort(bare[1])
	if err != nil {
		return nil, nil, nil, err
	}
	f, err = kvFields(pl.args[count:])
	return baseNode(pl.typ, pl.name, bare[0], port), bare[2:], f, err
}

// lineTLS reads the TLS settings Surge and Loon share.
func lineTLS(f *fields, on bool) tlsSpec {
	t := tlsSpec{on: on, sni: f.str("sni", "tls-name"), insecure: f.on("skip-cert-verify"),
		pin: f.str("server-cert-fingerprint-sha256", "tls-cert-sha256"), alpn: f.list(",", "alpn"),
		publicKey: f.str("public-key"), shortID: f.str("short-id")}
	if strings.EqualFold(t.sni, "off") {
		t.err = unsupported("sni=off（不发送服务器名称）")
	}
	return t
}

// headerList reads `Name:Value|Name:Value` into the Host and other headers.
func headerList(s string) (hosts []string, headers map[string]string) {
	headers = map[string]string{}
	for h := range strings.SplitSeq(s, "|") {
		k, v, _ := strings.Cut(h, ":")
		switch k, v = strings.TrimSpace(k), unquote(v); {
		case strings.EqualFold(k, "host"):
			hosts = append(hosts, v)
		case k != "" && v != "":
			headers[k] = v
		}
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
	return n, f.done("", lineHarmless...)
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
		return lineProxy(pl)
	}
	n, _, f, err := pl.start(2)
	if err != nil {
		return nil, err
	}
	switch pl.typ {
	case "ss":
		n["cipher"], n["password"] = f.str("encrypt-method"), f.secret("password")
		err = linePlugin(n, f, f.str("obfs"))
	case "vmess":
		n["cipher"] = "aes-128-gcm"
		f.copy(n, "username>uuid encrypt-method>cipher")
		err = finish(n, lineTLS(f, f.on("tls")), surgeTransport(f))
	case "trojan":
		f.copy(n, "password")
		err = finish(n, lineTLS(f, true), surgeTransport(f))
	case "snell":
		f.copy(n, "psk version:int reuse:bool mode")
		err = linePlugin(n, f, f.str("obfs"))
	case "tuic", "tuic-v5":
		n["type"] = "tuic"
		f.copy(n, "token uuid password")
		err = lineTLS(f, true).apply(n)
	case "hysteria2":
		err = lineHysteria2(n, f, f.secret("password"), lineTLS(f, true))
	case "anytls":
		f.copy(n, "password")
		if f.off("reuse") {
			n["disable-reuse"] = true
		}
		err = lineTLS(f, true).apply(n)
	}
	return finishLine(n, f, err)
}

// linePlugin reads what a Shadowsocks or Snell node of Surge or Loon hides
// behind: obfs, or ShadowTLS.
func linePlugin(n Node, f *fields, obfs string) error {
	host, password, t := f.str("obfs-host"), f.str("shadow-tls-password"), lineTLS(f, true)
	t.sni = f.str("shadow-tls-sni", "sni")
	// The path only matters to the server's HTTP camouflage, which ignores it.
	f.str("obfs-uri")
	o := Node{}
	f.copy(o, "shadow-tls-password>password shadow-tls-version:int>version")
	switch hides := obfs != "" && obfs != "none"; {
	case hides && password != "":
		return unsupported("同时使用 obfs 和 shadow-tls")
	case hides:
		hide(n, "obfs", obfsOptions(obfs, host))
	case password != "":
		hide(n, "shadow-tls", o)
		return t.write(o, "shadow-tls")
	}
	return nil
}

// surgeTransport reads the WebSocket settings of vmess and trojan.
func surgeTransport(f *fields) transport {
	t := transport{kind: "ws", path: f.str("ws-path")}
	t.hosts, t.headers = headerList(f.str("ws-headers"))
	upgrade, fast := f.on("ws-http-upgrade"), f.on("ws-http-upgrade-fast-open")
	switch {
	case !f.on("ws"):
		return transport{}
	case upgrade:
		t.kind, t.fastOpen = "httpupgrade", fast
	}
	return t
}

// proxySettings are the settings an HTTP or SOCKS5 line can have, also those
// that no node has a place for.
const proxySettings = `username password over-tls tls sni tls-name skip-cert-verify server-cert-fingerprint-sha256
	tls-cert-sha256 tls-pubkey-sha256 alpn public-key short-id client-cert tfo fast-open udp udp-relay
	underlying-proxy ip-mode ip-version interface tos headers shadow-tls-password shadow-tls-sni shadow-tls-version
	block-quic test-url test-timeout test-udp ecn hybrid no-error-alert allow-other-interface always-use-connect`

// lineProxy reads the HTTP and SOCKS5 lines of Surge and Loon, which may have
// TLS. The user name and password come in place, if there are any. They can
// have a = in them, so only what is known to be a setting is none of them.
func lineProxy(pl proxyLine) (Node, error) {
	count := 2
	for count < min(len(pl.args), 4) && !names(pl.args[count:count+1], proxySettings) {
		count++
	}
	n, login, f, err := pl.start(count)
	if err != nil {
		return nil, err
	}
	on := pl.typ == "https" || pl.typ == "socks5-tls" || f.on("over-tls", "tls")
	n["type"] = strings.TrimSuffix(strings.TrimSuffix(pl.typ, "-tls"), "s")
	f.copy(n, "username password")
	for i, value := range login {
		set(n, []string{"username", "password"}[i], value)
	}
	return finishLine(n, f, lineTLS(f, on).apply(n))
}

// surgeWireGuardHarmless are the settings of a section about what others on
// the network can do with the tunnel, and those that only tune it.
var surgeWireGuardHarmless = []string{"prefer-ipv6", "allow-peer-access", "accept-incoming", "peer-passthrough-ports", "listen-port"}

// surgeWireGuard reads a wireguard node, whose keys and peers are in the
// [WireGuard name] section it points to.
func surgeWireGuard(pl proxyLine, sections map[string][]string) (Node, error) {
	f, err := kvFields(pl.args)
	if err != nil {
		return nil, err
	}
	name := f.str("section-name")
	lines, ok := sections[strings.ToLower(name)]
	if !ok {
		return nil, fmt.Errorf("未找到 [WireGuard %s] 配置段", name)
	}
	s, err := kvFields(lines)
	if err != nil {
		return nil, err
	}
	// Peers can have a line each.
	var all []string
	for _, line := range lines {
		if key, value, _ := keyValue(line); key == "peer" {
			all = append(all, value)
		}
	}
	s.str("peer")
	n := Node{"name": pl.name}
	s.copy(n, "private-key mtu:int")
	peers, err := linePeers(n, strings.Join(all, ","))
	if err != nil {
		return nil, err
	}
	err = wireguard(n, []string{s.str("self-ip"), s.str("self-ip-v6")}, s.list(",", "dns-server"), peers)
	if err := s.done("[WireGuard] 的 ", surgeWireGuardHarmless...); err != nil {
		return nil, err
	}
	return finishLine(n, f, err)
}

// linePeers reads the peers of a WireGuard node of Surge or Loon, which are in
// brackets. Some have a setting the node has for all of them.
func linePeers(n Node, text string) ([]Node, error) {
	var peers []Node
	for _, item := range splitArgs(strings.Trim(text, "[]")) {
		if item == "" {
			continue
		}
		f, err := kvFields(splitArgs(strings.Trim(item, "(){}")))
		if err != nil {
			return nil, err
		}
		server, port, ok := hostPort(f.str("endpoint"))
		if !ok {
			return nil, errors.New("WireGuard 对端缺少 endpoint")
		}
		p := Node{"server": server, "port": port}
		f.copy(p, "public-key preshared-key>pre-shared-key allowed-ips client-id>reserved reserved")
		f.copy(n, "keepalive:int>persistent-keepalive")
		if err := f.done("WireGuard 对端的 "); err != nil {
			return nil, err
		}
		peers = append(peers, p)
	}
	return peers, nil
}
