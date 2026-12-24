package node

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	"snell":  {"snell", "psk version:int userkey mode reuse:bool"},
	"ssh":    {"ssh", "user>username password private_key_passphrase host_key:any host_key_algorithms:any"},
}

func singboxResult(outbounds []any) Result {
	s := &singbox{byTag: map[string]map[string]any{}, used: map[string]bool{}}
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok {
			s.byTag[Str(m["tag"])] = m
		}
	}
	r := Result{Format: SingBox, Nodes: []Node{}}
	named := func(m map[string]any) string { return strings.Trim(Str(m["type"])+": "+Str(m["tag"]), ": ") }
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
	// A ShadowTLS outbound only means something under a Shadowsocks one.
	for _, o := range outbounds {
		if m, ok := o.(map[string]any); ok && Str(m["type"]) == "shadowtls" && !s.used[Str(m["tag"])] {
			r.skip(0, named(m), "Mihomo 仅支持将 shadow-tls 与 Shadowsocks 配合使用，未找到关联的 Shadowsocks 节点")
		}
	}
	uniqueNames(r.Nodes)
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
	if typ == "wireguard" {
		err = singboxWireGuard(n, f)
	} else {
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
				set(n, way, bandwidth(f.str(way+"_mbps")))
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
		if mode, host := f.str("obfs_mode"), f.str("obfs_host"); mode != "" && mode != "none" {
			n["obfs-opts"] = obfsOptions(mode, host)
		}
	case "ssh":
		set(n, "private-key", pemText(f, "private_key"))
		// What the client says it is.
		f.str("client_version")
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
	n["cipher"], n["password"] = f.str("method"), f.str("password")
	plugin, options, detour := f.str("plugin"), f.str("plugin_opts"), f.str("detour")
	var err error
	if st := s.byTag[detour]; Str(st["type"]) == "shadowtls" {
		if plugin != "" {
			return unsupported("同时使用插件和 ShadowTLS")
		}
		delete(f.m, "detour")
		s.used[detour] = true
		err = shadowTLS(n, st)
	} else if plugin != "" {
		err = ssPlugin(n, plugin, pluginOptions(options))
	}
	if err != nil {
		return err
	}
	// A bare true is the whole setting.
	if u := f.sub("udp_over_tcp"); u.on("enabled") || f.on("udp_over_tcp") {
		n["udp-over-tcp"] = true
		u.copy(n, "version:int>udp-over-tcp-version")
		return u.done("udp_over_tcp.")
	}
	return nil
}

// shadowTLS folds a ShadowTLS outbound into the Shadowsocks node running
// over it: Mihomo has it as a plugin of the Shadowsocks node, which then
// connects to the ShadowTLS server.
func shadowTLS(n Node, st map[string]any) error {
	f := newFields(st)
	f.get("type", "tag")
	n["server"], n["port"] = f.str("server"), f.num("server_port")
	o := Node{"version": 1}
	f.copy(o, "password version:int")
	t := singboxTLS(f)
	// The browser to imitate is a setting of the node.
	set(n, "client-fingerprint", t.utls)
	t.utls = ""
	n["plugin"], n["plugin-opts"] = "shadow-tls", o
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
		alpn: f.list(",", "alpn"), certificate: pemText(f, "client_certificate"), key: pemText(f, "client_key")}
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
	// Only the versions and ciphers allowed differ; the server decides what
	// it accepts from them.
	t.err = cmp.Or(t.err, f.done("tls.", "min_version", "max_version", "cipher_suites", "curve_preferences", "engine",
		"handshake_timeout", "kernel_tx", "kernel_rx"))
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
		switch {
		case !ok:
			return fmt.Errorf("detour 指向的出站 %s 不存在", tag)
		case Str(target["type"]) != "direct":
			n["dialer-proxy"] = tag
		}
	}
	// Both are on unless a network is picked.
	if network := f.str("network"); switchesUDP(Str(n["type"])) && network != "tcp" {
		n["udp"] = true
	}
	m := f.sub("multiplex")
	if !m.on("enabled") {
		return nil
	}
	smux := Node{"enabled": true}
	m.copy(smux, "protocol max_connections:int min_streams:int max_streams:int padding:bool")
	if b := m.sub("brutal"); b.on("enabled") {
		smux["brutal-opts"] = Node{"enabled": true, "up": bandwidth(b.str("up_mbps")), "down": bandwidth(b.str("down_mbps"))}
		if err := b.done("multiplex.brutal."); err != nil {
			return err
		}
	}
	n["smux"] = smux
	return m.done("multiplex.")
}
