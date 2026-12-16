package node

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// parseJSON reads a text written in JSON as a sing-box config, a SIP008
// document, or a list or a single one of their entries. Clash configs in
// JSON are left to the YAML reader, which they are as well.
func parseJSON(text string) (Result, bool) {
	if !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "[") {
		return Result{}, false
	}
	var v any
	if json.Unmarshal([]byte(text), &v) != nil {
		return Result{}, false
	}
	switch x := v.(type) {
	case map[string]any:
		switch {
		case x["outbounds"] != nil || x["endpoints"] != nil:
			return singboxResult(append(asList(x["outbounds"]), asList(x["endpoints"])...)), true
		case x["servers"] != nil:
			return sip008(asList(x["servers"])), true
		case x["proxies"] != nil:
			return Result{}, false
		case isSingBoxEntry(x):
			return singboxResult([]any{x}), true
		case isSIP008Entry(x):
			return sip008([]any{x}), true
		}
	case []any:
		if len(x) == 0 {
			return Result{}, false
		}
		first, _ := x[0].(map[string]any)
		switch {
		case isSingBoxEntry(first):
			return singboxResult(x), true
		case isSIP008Entry(first):
			return sip008(x), true
		}
	}
	return Result{}, false
}

// A sing-box entry has a tag or server_port where Clash's has name and port.
func isSingBoxEntry(m map[string]any) bool {
	_, hasType := m["type"]
	_, hasName := m["name"]
	_, hasTag := m["tag"]
	_, hasPort := m["server_port"]
	return hasType && !hasName && (hasTag || hasPort)
}

func isSIP008Entry(m map[string]any) bool {
	_, hasType := m["type"]
	_, hasPort := m["server_port"]
	_, hasMethod := m["method"]
	return !hasType && hasPort && hasMethod
}

func asList(v any) []any {
	list, _ := v.([]any)
	return list
}

// singbox converts outbounds, which may need each other: a Shadowsocks
// outbound goes through ShadowTLS, any outbound may dial through a detour.
type singbox struct {
	byTag    map[string]map[string]any
	consumed map[string]bool
}

// Structure of a sing-box config rather than proxies; nothing is lost with
// them.
var singboxStructure = []string{"direct", "block", "dns", "selector", "urltest"}

// singboxHarmless are the dial and TCP settings that tune a connection
// without changing where it goes.
var singboxHarmless = []string{"reuse_addr", "connect_timeout", "udp_fragment", "domain_resolver", "tcp_keep_alive",
	"tcp_keep_alive_interval", "disable_tcp_keep_alive", "bind_address_no_port", "brutal_debug", "gso"}

func singboxResult(outbounds []any) Result {
	s := &singbox{byTag: map[string]map[string]any{}, consumed: map[string]bool{}}
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok {
			s.byTag[Str(m["tag"])] = m
		}
	}
	r := Result{Format: SingBox, Nodes: []Node{}}
	skip := func(m map[string]any, reason string) {
		r.Skipped = append(r.Skipped, Skipped{Text: strings.TrimSpace(Str(m["type"]) + ": " + Str(m["tag"])), Reason: reason})
	}
	for _, o := range outbounds {
		m, ok := o.(map[string]any)
		if !ok {
			r.Skipped = append(r.Skipped, Skipped{Text: Str(o), Reason: "不是节点"})
			continue
		}
		n, err := s.node(m)
		switch {
		case err == errIgnore:
		case err != nil:
			skip(m, err.Error())
		default:
			r.Nodes = append(r.Nodes, n)
		}
	}
	// A ShadowTLS outbound only means something under a Shadowsocks one.
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok && Str(m["type"]) == "shadowtls" && !s.consumed[Str(m["tag"])] {
			skip(m, "Mihomo 仅支持将 shadow-tls 与 Shadowsocks 配合使用，未找到关联的 Shadowsocks 节点")
		}
	}
	uniqueNames(r.Nodes)
	return r
}

func (s *singbox) node(m map[string]any) (Node, error) {
	f := newFields(m)
	typ := f.str("type")
	for _, t := range append(singboxStructure, "shadowtls") {
		if typ == t {
			return nil, errIgnore
		}
	}
	f.str("tag")
	var n Node
	var err error
	if typ == "wireguard" {
		n, err = s.wireguard(f)
	} else {
		server, port := stripBrackets(f.str("server")), f.num("server_port")
		// Behind ShadowTLS, the address to connect to is ShadowTLS's.
		viaShadowTLS := typ == "shadowsocks" && Str(s.byTag[f.str("detour")]["type"]) == "shadowtls"
		if !viaShadowTLS {
			if server == "" {
				return nil, fmt.Errorf("缺少服务器地址")
			}
			if port == 0 && !f.has("server_ports") {
				return nil, fmt.Errorf("缺少端口")
			}
		}
		n = baseNode("", orDefault(Str(m["tag"]), defaultName(server, port)), server, port)
		if port == 0 {
			delete(n, "port")
		}
		err = s.build(typ, n, f)
	}
	if err != nil {
		return nil, err
	}
	if err := s.common(n, f); err != nil {
		return nil, err
	}
	if err := f.done("", singboxHarmless...); err != nil {
		return nil, err
	}
	return n, nil
}

// build fills in what is specific to the type.
func (s *singbox) build(typ string, n Node, f *fields) error {
	str := func(key, to string) {
		if v := f.str(key); v != "" {
			n[to] = v
		}
	}
	need := func(key, to, what string) error {
		v := f.str(key)
		if v == "" {
			return fmt.Errorf("缺少%s", what)
		}
		n[to] = v
		return nil
	}
	switch typ {
	case "shadowsocks":
		n["type"] = "ss"
		if err := need("method", "cipher", "加密方式"); err != nil {
			return err
		}
		if m := f.str("method"); m != "none" {
			if err := need("password", "password", "密码"); err != nil {
				return err
			}
		}
		return s.shadowsocks(n, f)
	case "shadowsocksr":
		n["type"] = "ssr"
		for _, k := range [][3]string{{"method", "cipher", "加密方式"}, {"password", "password", "密码"}, {"obfs", "obfs", "混淆"}, {"protocol", "protocol", "协议"}} {
			if err := need(k[0], k[1], k[2]); err != nil {
				return err
			}
		}
		str("obfs_param", "obfs-param")
		str("protocol_param", "protocol-param")
		return nil
	case "vmess":
		n["type"] = "vmess"
		if err := need("uuid", "uuid", " UUID"); err != nil {
			return err
		}
		n["cipher"], n["alterId"] = orDefault(f.str("security"), "auto"), f.num("alter_id")
		packetEncoding(n, f)
		if f.on("global_padding") {
			n["global-padding"] = true
		}
		if f.on("authenticated_length") {
			n["authenticated-length"] = true
		}
		return s.stream(n, f)
	case "vless":
		n["type"] = "vless"
		if err := need("uuid", "uuid", " UUID"); err != nil {
			return err
		}
		str("flow", "flow")
		packetEncoding(n, f)
		return s.stream(n, f)
	case "trojan":
		n["type"] = "trojan"
		if err := need("password", "password", "密码"); err != nil {
			return err
		}
		return s.stream(n, f)
	case "http":
		n["type"] = "http"
		str("username", "username")
		str("password", "password")
		if p := f.str("path"); p != "" && p != "/" {
			return unsupported("http 出站的 path")
		}
		if h, ok := f.get("headers"); ok {
			headers, err := headerValues(h)
			if err != nil {
				return err
			}
			n["headers"] = headers
		}
		return s.stream(n, f)
	case "socks":
		n["type"] = "socks5"
		if v := f.str("version"); v != "" && v != "5" {
			return unsupported("SOCKS" + v)
		}
		str("username", "username")
		str("password", "password")
		if f.has("udp_over_tcp") {
			return unsupported("socks 的 udp_over_tcp")
		}
		return nil
	case "hysteria":
		n["type"] = "hysteria"
		return s.hysteria(n, f)
	case "hysteria2":
		n["type"] = "hysteria2"
		return s.hysteria2(n, f)
	case "tuic":
		n["type"] = "tuic"
		if err := need("uuid", "uuid", " UUID"); err != nil {
			return err
		}
		str("password", "password")
		str("congestion_control", "congestion-controller")
		str("udp_relay_mode", "udp-relay-mode")
		if f.on("udp_over_stream") {
			n["udp-over-stream"] = true
		}
		if f.on("zero_rtt_handshake") {
			n["reduce-rtt"] = true
		}
		if d := f.str("heartbeat"); d != "" {
			dur, err := parseDuration(d)
			if err != nil {
				return err
			}
			n["heartbeat-interval"] = int(dur / time.Millisecond)
		}
		return s.stream(n, f)
	case "anytls":
		n["type"] = "anytls"
		if err := need("password", "password", "密码"); err != nil {
			return err
		}
		for _, k := range [][2]string{{"idle_session_check_interval", "idle-session-check-interval"},
			{"idle_session_timeout", "idle-session-timeout"}} {
			if d := f.str(k[0]); d != "" {
				dur, err := parseDuration(d)
				if err != nil {
					return err
				}
				n[k[1]] = int(dur / time.Second)
			}
		}
		if v := f.num("min_idle_session"); v > 0 {
			n["min-idle-session"] = v
		}
		return s.stream(n, f)
	}
	return unsupported(typ)
}

// shadowsocks maps the plugin and ShadowTLS detour of a Shadowsocks outbound.
func (s *singbox) shadowsocks(n Node, f *fields) error {
	plugin, options := f.str("plugin"), f.str("plugin_opts")
	detour := f.str("detour")
	if st, ok := s.byTag[detour]; ok && Str(st["type"]) == "shadowtls" {
		if plugin != "" {
			return unsupported("同时使用插件和 ShadowTLS")
		}
		delete(f.m, "detour")
		s.consumed[detour] = true
		return s.shadowTLS(n, st)
	}
	if plugin != "" {
		p, o, err := ssPlugin(plugin, options, Str(n["server"]))
		if err != nil {
			return err
		}
		n["plugin"], n["plugin-opts"] = p, o
	}
	if f.on("udp_over_tcp") {
		// A bare true is the whole setting.
		n["udp-over-tcp"] = true
		return nil
	}
	u := f.sub("udp_over_tcp")
	if u == nil {
		return nil
	}
	if u.on("enabled") {
		n["udp-over-tcp"] = true
		if v := u.num("version"); v > 0 {
			n["udp-over-tcp-version"] = v
		}
	}
	return u.done("udp_over_tcp.")
}

// packetEncoding is how UDP rides in VMess and VLESS.
func packetEncoding(n Node, f *fields) {
	switch f.str("packet_encoding") {
	case "xudp":
		n["xudp"] = true
	case "packetaddr":
		n["packet-addr"] = true
	}
}

// shadowTLS folds a ShadowTLS outbound into the Shadowsocks node running
// over it: Mihomo has it as a plugin of the Shadowsocks node, which then
// connects to the ShadowTLS server.
func (s *singbox) shadowTLS(n Node, st map[string]any) error {
	f := newFields(st)
	f.str("type")
	f.str("tag")
	n["server"], n["port"] = stripBrackets(f.str("server")), f.num("server_port")
	o := Node{"password": f.str("password"), "version": orDefault(f.str("version"), "1")}
	o["version"] = Int(o["version"])
	t, err := s.tls(f)
	if err != nil {
		return err
	}
	if !t.on {
		return unsupported("没有 TLS 的 ShadowTLS")
	}
	if t.sni != "" {
		o["host"] = t.sni
	}
	if t.insecure {
		o["skip-cert-verify"] = true
	}
	if t.pin != "" {
		o["fingerprint"] = t.pin
	}
	if len(t.alpn) > 0 {
		o["alpn"] = t.alpn
	}
	if t.utls != "" {
		n["client-fingerprint"] = t.utls
	}
	if t.publicKey != "" || t.ech != nil {
		return unsupported("ShadowTLS 的 REALITY 或 ECH")
	}
	if err := f.done("ShadowTLS 的 ", singboxHarmless...); err != nil {
		return err
	}
	n["plugin"], n["plugin-opts"] = "shadow-tls", o
	return nil
}

// headerValues reads HTTP headers whose values are a string or a list.
func headerValues(v any) (map[string]string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("headers 需要是对象")
	}
	out := map[string]string{}
	for k, val := range m {
		switch x := val.(type) {
		case string:
			out[k] = x
		case []any:
			if len(x) != 1 {
				return nil, unsupported("一个请求头有多个值")
			}
			out[k] = Str(x[0])
		}
	}
	return out, nil
}

// stream reads the TLS and transport objects of an outbound.
func (s *singbox) stream(n Node, f *fields) error {
	t, err := s.tls(f)
	if err != nil {
		return err
	}
	tr, err := s.transport(f, t.on)
	if err != nil {
		return err
	}
	return finish(n, t, tr)
}

// tls reads the `tls` object, whose absence means no TLS.
func (s *singbox) tls(owner *fields) (tlsSpec, error) {
	f := owner.sub("tls")
	if f == nil {
		return tlsSpec{}, nil
	}
	t := tlsSpec{on: f.on("enabled"), sni: f.str("server_name"), insecure: f.on("insecure"), alpn: f.list(",", "alpn")}
	if u := f.sub("utls"); u != nil {
		if u.on("enabled") {
			t.utls = orDefault(u.str("fingerprint"), "chrome")
		}
		if err := u.done("tls.utls."); err != nil {
			return t, err
		}
	}
	if r := f.sub("reality"); r != nil {
		if r.on("enabled") {
			t.publicKey, t.shortID = r.str("public_key"), r.str("short_id")
			if t.publicKey == "" {
				return t, fmt.Errorf("REALITY 缺少 public_key")
			}
		}
		if err := r.done("tls.reality."); err != nil {
			return t, err
		}
	}
	if e := f.sub("ech"); e != nil {
		if e.on("enabled") {
			ech := Node{"enable": true}
			var body []string
			for _, line := range e.list("\n", "config") {
				if !strings.HasPrefix(line, "-----") {
					body = append(body, line)
				}
			}
			if len(body) > 0 {
				ech["config"] = strings.Join(body, "")
			}
			if q := e.str("query_server_name"); q != "" {
				ech["query-server-name"] = q
			}
			t.ech = ech
		}
		if err := e.done("tls.ech.", "pq_signature_schemes_enabled", "dynamic_record_sizing_disabled"); err != nil {
			return t, err
		}
	}
	// Only the versions and ciphers allowed differ; the server decides what
	// it accepts from them.
	return t, f.done("tls.", "min_version", "max_version", "cipher_suites", "curve_preferences")
}

// transport reads the `transport` object.
func (s *singbox) transport(owner *fields, tls bool) (transport, error) {
	f := owner.sub("transport")
	if f == nil {
		return transport{}, nil
	}
	kind := f.str("type")
	t := transport{kind: kind, path: f.str("path")}
	hosts := f.list(",", "host")
	if h, ok := f.get("headers"); ok {
		headers, err := headerValues(h)
		if err != nil {
			return t, err
		}
		for k, v := range headers {
			if strings.EqualFold(k, "host") {
				hosts = append(hosts, v)
				delete(headers, k)
			}
		}
		t.headers = headers
	}
	t.hosts = hosts
	switch kind {
	case "", "tcp":
	case "http":
		// sing-box runs this transport as HTTP/2 under TLS, Mihomo calls that h2.
		t.method = f.str("method")
		if tls {
			t.kind = "h2"
		}
		if len(t.headers) > 0 {
			return t, unsupported("HTTP 传输的自定义请求头")
		}
	case "ws":
		t.earlyData = f.num("max_early_data")
		t.earlyHeader = f.str("early_data_header_name")
	case "httpupgrade":
		if len(t.headers) > 0 {
			return t, unsupported("HTTP 升级传输的自定义请求头")
		}
	case "grpc":
		t.service = f.str("service_name")
	default:
		return t, unsupported(kind + " 传输")
	}
	// Keep-alive timings of gRPC do not change what is carried.
	return t, f.done("transport.", "idle_timeout", "ping_timeout", "permit_without_stream")
}

func (s *singbox) hysteria(n Node, f *fields) error {
	if f.has("up_mbps") || f.has("up") {
		n["up"] = orDefault(f.str("up"), bandwidth(f.str("up_mbps")))
	}
	if f.has("down_mbps") || f.has("down") {
		n["down"] = orDefault(f.str("down"), bandwidth(f.str("down_mbps")))
	}
	if n["up"] == nil || n["down"] == nil {
		return fmt.Errorf("缺少 up 或 down 带宽")
	}
	if v := f.str("auth"); v != "" {
		n["auth"] = v
	}
	if v := f.str("auth_str"); v != "" {
		n["auth-str"] = v
	}
	if v := f.str("obfs"); v != "" {
		n["obfs"] = v
	}
	for _, k := range [][2]string{{"recv_window_conn", "recv-window-conn"}, {"recv_window", "recv-window"}} {
		if v := f.num(k[0]); v > 0 {
			n[k[1]] = v
		}
	}
	if f.on("disable_mtu_discovery") {
		n["disable-mtu-discovery"] = true
	}
	if err := hopping(n, f); err != nil {
		return err
	}
	return s.stream(n, f)
}

func (s *singbox) hysteria2(n Node, f *fields) error {
	if v := f.str("password"); v != "" {
		n["password"] = v
	}
	if v := f.num("up_mbps"); v > 0 {
		n["up"] = bandwidth(strconv.Itoa(v))
	}
	if v := f.num("down_mbps"); v > 0 {
		n["down"] = bandwidth(strconv.Itoa(v))
	}
	if o := f.sub("obfs"); o != nil {
		if typ := o.str("type"); typ != "" {
			if typ != "salamander" {
				return unsupported("obfs 类型 " + typ)
			}
			n["obfs"], n["obfs-password"] = typ, o.str("password")
		}
		if err := o.done("obfs."); err != nil {
			return err
		}
	}
	if err := hopping(n, f); err != nil {
		return err
	}
	return s.stream(n, f)
}

// hopping reads server_ports and hop_interval of the QUIC protocols.
func hopping(n Node, f *fields) error {
	if ports := f.list(",", "server_ports"); len(ports) > 0 {
		n["ports"] = strings.ReplaceAll(strings.Join(ports, ","), ":", "-")
	}
	if d := f.str("hop_interval"); d != "" {
		dur, err := parseDuration(d)
		if err != nil {
			return err
		}
		n["hop-interval"] = int(dur / time.Second)
	}
	return nil
}

func (s *singbox) wireguard(f *fields) (Node, error) {
	w := wgConfig{name: f.str("tag"), privateKey: f.str("private_key"), mtu: f.num("mtu")}
	legacy := f.has("local_address")
	w.addresses = f.list(",", "local_address", "address")
	f.get("listen_port", "udp_timeout")
	for _, k := range []string{"system", "system_interface"} {
		if f.on(k) {
			return nil, unsupported("WireGuard 的 " + k)
		}
	}
	f.str("name", "interface_name")
	var peers []any
	if f.has("peers") {
		peers = asList(f.m["peers"])
	}
	if legacy && len(peers) == 0 {
		// The older outbound is its own single peer.
		peers = []any{map[string]any{"server": f.str("server"), "server_port": f.num("server_port"),
			"public_key": f.str("peer_public_key"), "pre_shared_key": f.str("pre_shared_key"), "reserved": f.m["reserved"]}}
	}
	f.get("server", "server_port", "peer_public_key", "pre_shared_key", "reserved")
	for _, p := range peers {
		m, _ := p.(map[string]any)
		peer, err := singboxPeer(m, legacy)
		if err != nil {
			return nil, err
		}
		w.peers = append(w.peers, peer)
	}
	n, err := w.node()
	if err != nil {
		return nil, err
	}
	if v := f.num("workers"); v > 0 {
		n["workers"] = v
	}
	return n, nil
}

func singboxPeer(m map[string]any, legacy bool) (wgPeer, error) {
	f := newFields(m)
	p := wgPeer{server: stripBrackets(f.str("server", "address")), port: f.num("server_port", "port"),
		publicKey: f.str("public_key"), preSharedKey: f.str("pre_shared_key"), allowedIPs: f.list(",", "allowed_ips"),
		keepalive: f.num("persistent_keepalive_interval")}
	if p.server == "" || p.port <= 0 {
		return p, fmt.Errorf("WireGuard 对端缺少地址或端口")
	}
	if len(p.allowedIPs) == 0 && legacy {
		p.allowedIPs = []string{"0.0.0.0/0", "::/0"}
	}
	if v, ok := f.get("reserved"); ok {
		switch x := v.(type) {
		case string:
			r, err := reservedFrom(x)
			if err != nil {
				return p, err
			}
			p.reserved = r
		case []any:
			for _, b := range x {
				p.reserved = append(p.reserved, Int(b))
			}
			if len(p.reserved) != 3 {
				return p, fmt.Errorf("WireGuard 的 reserved 需要是三个字节")
			}
		}
	}
	return p, f.done("WireGuard 对端的 ")
}

// common reads the dial settings every outbound has.
func (s *singbox) common(n Node, f *fields) error {
	if f.on("tcp_fast_open") {
		n["tfo"] = true
	}
	if f.on("tcp_multi_path") {
		n["mptcp"] = true
	}
	if v := f.num("routing_mark"); v > 0 {
		n["routing-mark"] = v
	}
	if v := f.str("bind_interface"); v != "" {
		n["interface-name"] = v
	}
	if v := f.str("domain_strategy"); v != "" {
		mode, ok := map[string]string{"prefer_ipv4": "ipv4-prefer", "prefer_ipv6": "ipv6-prefer", "ipv4_only": "ipv4",
			"ipv6_only": "ipv6"}[v]
		if !ok {
			return unsupported("domain_strategy=" + v)
		}
		n["ip-version"] = mode
	}
	if tag := f.str("detour"); tag != "" {
		target, ok := s.byTag[tag]
		switch {
		case !ok:
			return fmt.Errorf("detour 指向的出站 %s 不存在", tag)
		case Str(target["type"]) != "direct":
			n["dialer-proxy"] = tag
		}
	}
	// Both are on unless a network is picked.
	if network := f.str("network"); contains(udpTypes, Str(n["type"])) && network != "tcp" {
		n["udp"] = true
	}
	if m := f.sub("multiplex"); m != nil && m.on("enabled") {
		smux := Node{"enabled": true}
		for _, k := range [][2]string{{"protocol", "protocol"}} {
			if v := m.str(k[0]); v != "" {
				smux[k[1]] = v
			}
		}
		for _, k := range [][2]string{{"max_connections", "max-connections"}, {"min_streams", "min-streams"}, {"max_streams", "max-streams"}} {
			if v := m.num(k[0]); v > 0 {
				smux[k[1]] = v
			}
		}
		if m.on("padding") {
			smux["padding"] = true
		}
		if b := m.sub("brutal"); b != nil {
			if b.on("enabled") {
				smux["brutal-opts"] = Node{"enabled": true, "up": bandwidth(strconv.Itoa(b.num("up_mbps"))),
					"down": bandwidth(strconv.Itoa(b.num("down_mbps")))}
			}
			if err := b.done("multiplex.brutal."); err != nil {
				return err
			}
		}
		if err := m.done("multiplex."); err != nil {
			return err
		}
		n["smux"] = smux
	} else if m != nil {
		return m.done("multiplex.")
	}
	return nil
}

// parseDuration reads sing-box's durations, `30s` or `1m30s`; a bare number
// is seconds.
func parseDuration(s string) (time.Duration, error) {
	if secs, err := strconv.Atoi(s); err == nil {
		return time.Duration(secs) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("时间 %q 无效", s)
	}
	return d, nil
}
