package node

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/jsonc"
)

// parseJSON reads a text written in JSON as a sing-box config, a SIP008
// document, or a list or a single one of their entries. Clash configs in
// JSON are left to the reader of YAML.
func parseJSON(text string) (Result, bool) {
	var v any
	if json.Unmarshal(jsonc.Strict([]byte(text)), &v) != nil {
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

// singbox converts outbounds, which may need each other: Shadowsocks and
// Snell go through ShadowTLS, any outbound may dial through a detour.
type singbox struct {
	byTag map[string]map[string]any
	// used has the ShadowTLS outbounds that became part of another node.
	used map[string]bool
}

// singboxStructure is what a config is made of besides proxies. Nothing is
// lost with it.
const singboxStructure = "direct block dns selector urltest"

// singboxHarmless are the dial and TCP settings that tune a connection
// without changing where it goes.
var singboxHarmless = []string{"reuse_addr", "connect_timeout", "udp_fragment", "tcp_keep_alive",
	"tcp_keep_alive_interval", "disable_tcp_keep_alive", "bind_address_no_port", "brutal_debug", "gso"}

// singboxDial are those that say how to make a connection.
var singboxDial = []string{"detour", "tcp_fast_open", "tcp_multi_path", "routing_mark", "bind_interface",
	"domain_resolver", "domain_strategy"}

// singboxTypes has what an outbound of each type is called here, and those of
// its settings that need no more than another name.
var singboxTypes = map[string]struct{ typ, settings string }{
	"shadowsocks":  {"ss", ""},
	"shadowsocksr": {"ssr", "method>cipher password obfs protocol obfs_param protocol_param"},
	"vmess":        {"vmess", "uuid security>cipher alter_id:int>alterId global_padding:bool authenticated_length:bool"},
	"vless":        {"vless", "uuid flow"},
	"trojan":       {"trojan", "password"},
	"http":         {"http", "username password"},
	"socks":        {"socks5", "username password"},
	"hysteria": {"hysteria", `up down auth auth_str obfs recv_window_conn:int recv_window:int
		disable_mtu_discovery:bool`},
	"hysteria2": {"hysteria2", "password bbr_profile"},
	"tuic": {"tuic", `uuid password congestion_control>congestion-controller udp_relay_mode udp_over_stream:bool
		zero_rtt_handshake:bool>reduce-rtt heartbeat:ms>heartbeat-interval`},
	"anytls": {"anytls", "password idle_session_check_interval:s idle_session_timeout:s min_idle_session:int"},
	"naive":  {"naive", "username password insecure_concurrency:int"},
	"snell":  {"snell", "psk version:int userkey mode reuse:bool"},
	"ssh":    {"ssh", "user>username password private_key_passphrase host_key:any host_key_algorithms:any"},
	"tailscale": {"tailscale", `state_directory>state-dir auth_key control_url ephemeral:bool hostname advertise_tags:any exit_node
		exit_node_allow_lan_access:bool`},
}

func singboxResult(outbounds []any) Result {
	s := &singbox{byTag: map[string]map[string]any{}, used: map[string]bool{}}
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok {
			s.byTag[Str(m["tag"])] = m
		}
	}
	r := Result{Format: SingBox, Nodes: []Node{}}
	named := func(m map[string]any) string { return cmp.Or(Str(m["tag"]), Str(m["type"])) }
	for _, o := range outbounds {
		m, ok := o.(map[string]any)
		if !ok {
			r.skip(0, Str(o), notNode)
			continue
		}
		n, err := s.node(m)
		switch {
		case err == errIgnore:
		case err != nil:
			r.skip(0, named(m), err.Error())
		default:
			r.take(n, 0, named(m))
		}
	}
	// A ShadowTLS outbound only means something under one of the others.
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok && Str(m["type"]) == "shadowtls" && !s.used[Str(m["tag"])] {
			r.skip(0, named(m), "ShadowTLS 仅支持与 Shadowsocks 或 Snell 配合使用，未找到使用它的节点")
		}
	}
	return r
}

func (s *singbox) node(m map[string]any) (Node, error) {
	f := newFields(m)
	typ, tag := f.str("type"), f.str("tag")
	if typ == "" {
		return nil, missing("type")
	}
	if typ == "shadowtls" || oneOf(singboxStructure, typ) {
		return nil, errIgnore
	}
	n := Node{"name": tag}
	var err error
	switch typ {
	case "wireguard":
		err = singboxWireGuard(n, f)
	case "openvpn-client":
		err = singboxOpenVPN(n, f)
	default:
		err = s.build(typ, n, f)
	}
	if err != nil {
		return nil, err
	}
	if err := s.common(n, f); err != nil {
		return nil, err
	}
	return n, f.done("", singboxHarmless...)
}

// build fills in what is specific to the type.
func (s *singbox) build(typ string, n Node, f *fields) error {
	here, known := singboxTypes[typ]
	if !known {
		return unsupported(typ)
	}
	n["type"] = here.typ
	if typ == "ssh" {
		n["port"], n["username"] = 22, "root"
	}
	f.copy(n, "server server_port:int>port")
	f.copy(n, here.settings)
	switch typ {
	case "shadowsocks":
		return s.shadowsocks(n, f)
	case "vmess", "vless":
		// How UDP rides in them.
		switch f.str("packet_encoding") {
		case "xudp":
			n["xudp"] = true
		case "packetaddr":
			n["packet-addr"] = true
		}
	case "http":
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
	case "socks":
		if v := f.str("version"); v != "" && v != "5" {
			return unsupported("SOCKS" + v)
		}
	case "hysteria", "hysteria2":
		for _, way := range []string{"up", "down"} {
			if n[way] == nil {
				set(n, way, f.str(way+"_mbps"))
			}
		}
		if typ == "hysteria2" {
			o := f.sub("obfs")
			o.copy(n, `type>obfs password>obfs-password min_packet_size:int>obfs-min-packet-size
				max_packet_size:int>obfs-max-packet-size`)
			if err := o.done("obfs."); err != nil {
				return err
			}
		}
		// Mihomo does not look like Chrome here to begin with.
		f.on("disable_chrome_parrot")
		hopping(n, f)
	case "snell":
		mode, host := f.str("obfs_mode"), f.str("obfs_host")
		if mode == "none" {
			mode = ""
		}
		if over, err := s.overShadowTLS(n, f, mode != ""); over || err != nil {
			return err
		}
		if mode != "" {
			hide(n, "obfs", obfsOptions(mode, host))
		}
	case "ssh":
		set(n, "private-key", pemText(f, "private_key"))
		// What the client says it is.
		f.str("client_version")
	case "naive":
		if f.on("quic") {
			n["protocol"] = "quic"
		}
		if h, ok := f.get("extra_headers"); ok {
			headers, err := headerValues(h)
			if err != nil {
				return err
			}
			n["extra-headers"] = headers
		}
		// How much may be on its way at a time.
		f.get("stream_receive_window", "quic_session_receive_window", "quic_congestion_control")
		if err := overTCP(n, f); err != nil {
			return err
		}
	case "tailscale":
		// Off unless switched on, while Mihomo asks the device.
		n["accept-routes"] = f.on("accept_routes")
		f.get("listen_port", "udp_timeout", "system_interface_name", "system_interface_mtu")
	}
	if _, has := tlsStyles[here.typ]; !has {
		return nil
	}
	t := singboxTLS(f)
	return finish(n, t, singboxTransport(f, t.on))
}

// pemText reads a certificate or key, which is text, a list of its lines, or
// in a file.
func pemText(f *fields, key string) string {
	path := f.str(key + "_path")
	return cmp.Or(strings.Join(f.list("\n", key), "\n"), path)
}

// shadowsocks maps the plugin and ShadowTLS detour of a Shadowsocks outbound.
func (s *singbox) shadowsocks(n Node, f *fields) error {
	n["cipher"], n["password"] = f.str("method"), f.secret("password")
	plugin, options := f.str("plugin"), f.str("plugin_opts")
	over, err := s.overShadowTLS(n, f, plugin != "")
	if !over && err == nil && plugin != "" {
		err = ssPlugin(n, plugin, pluginOptions(options))
	}
	if err != nil {
		return err
	}
	return overTCP(n, f)
}

// overTCP reads whether UDP goes over the connections of a node. The version is
// the newer one unless it says otherwise, for Mihomo it is the older one.
func overTCP(n Node, f *fields) error {
	u := f.sub("udp_over_tcp")
	// A bare true is the whole setting.
	if !u.on("enabled") && !f.on("udp_over_tcp") {
		return nil
	}
	n["udp-over-tcp"], n["udp-over-tcp-version"] = true, cmp.Or(u.num("version"), 2)
	return u.done("udp_over_tcp.")
}

// overShadowTLS folds the ShadowTLS outbound a node runs over into it: here
// it is a plugin of the node, which then connects to the ShadowTLS server.
// hidden tells that the node has another plugin. The bool is false for a node
// that does not run over any.
func (s *singbox) overShadowTLS(n Node, f *fields, hidden bool) (bool, error) {
	detour := f.str("detour")
	st := s.byTag[detour]
	if Str(st["type"]) != "shadowtls" {
		return false, nil
	}
	if hidden {
		return true, unsupported("同时使用插件和 ShadowTLS")
	}
	s.used[detour] = true
	// The other one makes the connections, the way it says.
	for _, k := range singboxDial {
		delete(f.m, k)
		if v, ok := st[k]; ok {
			f.m[k] = v
		}
	}
	return true, shadowTLS(n, newFields(st))
}

func shadowTLS(n Node, f *fields) error {
	f.get(append(singboxDial, "type", "tag")...)
	n["server"], n["port"] = f.str("server"), f.num("server_port")
	o := Node{"version": 1}
	f.copy(o, "password version:int")
	t := singboxTLS(f)
	t.sni = cmp.Or(t.sni, Str(n["server"]))
	// The browser to imitate is a setting of the node.
	set(n, "client-fingerprint", t.utls)
	t.utls = ""
	hide(n, "shadow-tls", o)
	if err := t.write(o, "shadow-tls"); err != nil {
		return err
	}
	return f.done("ShadowTLS 的 ", singboxHarmless...)
}

// headerValues reads HTTP headers whose values are a string or a list.
func headerValues(v any) (map[string]string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, wrongKind("headers", "对象")
	}
	out := map[string]string{}
	for k, value := range m {
		if list, ok := value.([]any); ok {
			if len(list) != 1 {
				return nil, unsupported("一个请求头有多个值")
			}
			value = list[0]
		}
		out[k] = Str(value)
	}
	return out, nil
}

// singboxTLS reads the `tls` object, whose absence means no TLS.
func singboxTLS(owner *fields) tlsSpec {
	f := owner.sub("tls")
	t := tlsSpec{on: f.on("enabled"), sni: f.str("server_name"), noSNI: f.on("disable_sni"), insecure: f.on("insecure"),
		alpn: f.list(",", "alpn"), certificate: pemText(f, "client_certificate"), key: pemText(f, "client_key"),
		ca: pemText(f, "certificate")}
	if u := f.sub("utls"); u.on("enabled") {
		t.utls = cmp.Or(u.str("fingerprint"), "chrome")
		t.err = u.done("tls.utls.")
	}
	if r := f.sub("reality"); r.on("enabled") {
		if t.publicKey, t.shortID = r.str("public_key"), r.str("short_id"); t.publicKey == "" {
			t.err = errors.New("REALITY 缺少 public_key")
		}
		t.err = cmp.Or(t.err, r.done("tls.reality."))
	}
	if e := f.sub("ech"); e.on("enabled") {
		t.ech = Node{"enable": true}
		e.copy(t.ech, "query_server_name")
		config := slices.DeleteFunc(e.list("\n", "config"), func(line string) bool { return strings.HasPrefix(line, "-----") })
		set(t.ech, "config", strings.Join(config, ""))
		t.err = cmp.Or(t.err, e.done("tls.ech.", "pq_signature_schemes_enabled", "dynamic_record_sizing_disabled"))
	}
	// Only the versions and ciphers allowed differ, and the pieces the first
	// message is sent in; the server decides what it accepts from them.
	t.err = cmp.Or(t.err, f.done("tls.", "min_version", "max_version", "cipher_suites", "curve_preferences", "engine",
		"fragment", "fragment_fallback_delay", "record_fragment", "handshake_timeout", "kernel_tx", "kernel_rx"))
	return t
}

// singboxTransport reads the `transport` object.
func singboxTransport(owner *fields, tls bool) transport {
	f := owner.sub("transport")
	t := transport{kind: f.str("type"), path: f.str("path"), hosts: f.list(",", "host")}
	if h, ok := f.get("headers"); ok {
		t.headers, t.err = headerValues(h)
		for k, v := range t.headers {
			if strings.EqualFold(k, "host") {
				t.hosts = append(t.hosts, v)
				delete(t.headers, k)
			}
		}
	}
	switch t.kind {
	case "http":
		// sing-box runs this transport as HTTP/2 under TLS, Mihomo calls that h2.
		t.method = f.str("method")
		if tls {
			t.kind = "h2"
			if len(t.headers) > 0 {
				t.err = unsupported("HTTP/2 传输的自定义请求头")
			}
		}
	case "ws":
		t.earlyData, t.earlyHeader = f.num("max_early_data"), f.str("early_data_header_name")
	case "grpc":
		t.service = f.str("service_name")
	}
	// Keep-alive timings of gRPC do not change what is carried.
	t.err = cmp.Or(t.err, f.done("transport.", "idle_timeout", "ping_timeout", "permit_without_stream"))
	return t
}

// hopping reads server_ports and how often the QUIC protocols change between
// them, which can be random within a range.
func hopping(n Node, f *fields) {
	set(n, "ports", strings.ReplaceAll(strings.Join(f.list(",", "server_ports"), ","), ":", "-"))
	least, most := f.duration("hop_interval", time.Second), f.duration("hop_interval_max", time.Second)
	if least > 0 || most > 0 {
		least = cmp.Or(least, 30)
		n["hop-interval"] = spanText(least, max(least, most))
	}
}

// singboxWireGuard reads an endpoint, or an outbound from before there were
// any, which is its own only peer.
func singboxWireGuard(n Node, f *fields) error {
	f.copy(n, "private_key mtu:int workers:int")
	f.get("listen_port", "udp_timeout", "name", "interface_name")
	for _, k := range []string{"system", "system_interface"} {
		if f.on(k) {
			return unsupported("WireGuard 的 " + k)
		}
	}
	var peers []Node
	read := func(p *fields) {
		peer := Node{"server": p.str("server", "address"), "port": p.num("server_port", "port")}
		p.copy(peer, "public_key peer_public_key>public-key pre_shared_key allowed_ips:any reserved:any")
		p.copy(n, "persistent_keepalive_interval:int>persistent-keepalive")
		peers = append(peers, peer)
	}
	addresses := f.list(",", "address", "local_address")
	list, _ := f.get("peers")
	for _, item := range asList(list) {
		m, _ := item.(map[string]any)
		p := newFields(m)
		read(p)
		if err := p.done("WireGuard 对端的 "); err != nil {
			return err
		}
	}
	if len(peers) == 0 && f.has("peer_public_key") {
		read(f)
	}
	return wireguard(n, addresses, nil, peers)
}

// singboxOpenVPN reads the endpoint of an OpenVPN client. The routes it has are
// for what uses it as an interface, and no connection from here asks for them.
func singboxOpenVPN(n Node, f *fields) error {
	n["type"] = "openvpn"
	if mode := f.str("mode"); mode != "" && mode != "tls" {
		return unsupported("OpenVPN 的 " + mode + " 模式")
	}
	f.copy(n, "network>proto")
	remote := f
	if list, ok := f.get("servers"); ok {
		if servers := asList(list); len(servers) == 1 {
			m, _ := servers[0].(map[string]any)
			remote = newFields(m)
		} else {
			return unsupported("一个 OpenVPN 节点有多个服务器")
		}
	}
	remote.copy(n, "server server_port:int>port network>proto")
	f.copy(n, `username password mtu:int ping_interval:s>ping ping_restart:s handshake_window:s>handshake-timeout
		data_ciphers_fallback data_ciphers_fallback>cipher data_ciphers:any`)
	// Without them these are on offer, and this is how packets are signed.
	if n["data-ciphers"] == nil {
		n["data-ciphers"] = []string{"AES-256-GCM", "AES-128-GCM", "CHACHA20-POLY1305"}
	}
	n["auth"] = cmp.Or(f.str("auth"), "SHA1")
	// All the others mark packets alike, and only differ in what is compressed.
	if lzo := f.str("compression_lzo"); !oneOf("none disabled off", cmp.Or(lzo, "none")) {
		n["comp-lzo"] = "adaptive"
	}
	if v := f.str("compression"); v != "" && !oneOf("none no disabled off", v) {
		return unsupported("OpenVPN 的 compression " + v)
	}
	f.get("name", "udp_timeout", "udp_mapping", "udp_filtering", "udp_nat_max", "remote_random", "auth_retry", "mss_fix",
		"mss_fix_disabled", "mss_fix_mode", "replay_window", "replay_window_time", "allow_compression", "route_no_pull",
		"pull_filters", "routes", "route_gateway", "route_metric", "redirect_gateway", "redirect_gateway_flags",
		"redirect_private", "block_ipv6", "topology", "ping_restart_disabled", "renegotiate_interval", "renegotiate_disabled",
		"renegotiate_bytes", "renegotiate_packets", "tls_timeout", "explicit_exit_notify")
	t := f.sub("tls")
	set(n, "ca", pemText(t, "certificate"))
	set(n, "cert", pemText(t, "client_certificate"))
	set(n, "key", pemText(t, "client_key"))
	if v := t.str("remote_certificate_tls"); v != "" && v != "server" {
		return unsupported("tls.remote_certificate_tls " + v)
	}
	w := t.sub("control_wrap")
	switch kind := w.str("type"); {
	case oneOf("tls_auth tls_crypt tls_crypt_v2", kind):
		n[settingKey(kind)] = pemText(w, "key")
	case kind != "":
		return unsupported("tls.control_wrap.type " + kind)
	}
	switch w.str("direction") {
	case "server":
		n["key-direction"] = "0"
	case "client":
		n["key-direction"] = "1"
	}
	return cmp.Or(w.done("tls.control_wrap."), t.done("tls.", "version_min", "version_max", "cipher", "groups", "certificate_profile"))
}

// singboxStrategies are the names here of what domain_strategy can say.
var singboxStrategies = map[string]string{"prefer_ipv4": "ipv4-prefer", "prefer_ipv6": "ipv6-prefer", "ipv4_only": "ipv4",
	"ipv6_only": "ipv6"}

// common reads the dial settings every outbound has.
func (s *singbox) common(n Node, f *fields) error {
	f.copy(n, "tcp_fast_open:bool>tfo tcp_multi_path:bool>mptcp routing_mark:int bind_interface>interface-name")
	if strategy := cmp.Or(f.sub("domain_resolver").str("strategy"), f.str("domain_strategy")); strategy != "" {
		mode, ok := singboxStrategies[strategy]
		if !ok {
			return unsupported("strategy=" + strategy)
		}
		n["ip-version"] = mode
	}
	if tag := f.str("detour"); tag != "" {
		target, ok := s.byTag[tag]
		switch typ := Str(target["type"]); {
		case !ok:
			return fmt.Errorf("detour 指向的出站“%s”不存在", tag)
		case oneOf("block dns", typ):
			return fmt.Errorf("detour 指向的出站“%s”不是代理", tag)
		case typ != "direct":
			n["dialer-proxy"] = tag
		}
	}
	m := f.sub("multiplex")
	// Both are on unless a network is picked. ShadowTLS and NaiveProxy have none
	// but TCP, where UDP needs something to ride in.
	rides := n["plugin"] != "shadow-tls" && n["type"] != "naive" || m.on("enabled") || Bool(n["udp-over-tcp"])
	if network := f.str("network"); switchesUDP(Str(n["type"])) && network != "tcp" && rides {
		n["udp"] = true
	}
	if !m.on("enabled") {
		return nil
	}
	smux := Node{"enabled": true}
	m.copy(smux, "protocol max_connections:int min_streams:int max_streams:int padding:bool")
	if b := m.sub("brutal"); b.on("enabled") {
		smux["brutal-opts"] = Node{"enabled": true, "up": b.str("up_mbps"), "down": b.str("down_mbps")}
		if err := b.done("multiplex.brutal."); err != nil {
			return err
		}
	}
	n["smux"] = smux
	return m.done("multiplex.")
}
