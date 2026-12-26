package target

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Nodes as sing-box outbounds.

// shadowsocksCiphers are those of sing-box.
var shadowsocksCiphers = strings.Fields(`none aes-128-gcm aes-192-gcm aes-256-gcm chacha20-ietf-poly1305
	xchacha20-ietf-poly1305 2022-blake3-aes-128-gcm 2022-blake3-aes-256-gcm 2022-blake3-chacha20-poly1305
	aes-128-ctr aes-192-ctr aes-256-ctr aes-128-cfb aes-192-cfb aes-256-cfb rc4-md5 chacha20-ietf xchacha20`)

// outbound turns a node into an outbound, or an endpoint. One it runs over
// comes after it.
func (s *singbox) outbound(p proxy) ([]*yaml.Node, error) {
	typ, dialer := p.str("type"), p.str("dialer-proxy")
	if endpoint := endpoints[typ]; endpoint != nil {
		out, err := endpoint(s, p)
		if err != nil {
			return nil, err
		}
		s.dial(out, p)
		return []*yaml.Node{out}, nil
	}
	if typ == "direct" && !s.straight(dialer) {
		// A node that only leads to another one. Where sing-box connects
		// directly, it takes no detour.
		return []*yaml.Node{obj("type", "selector", "tag", p.str("name"), "outbounds", []string{dialer})}, nil
	}
	kind := cmp.Or(outboundTypes[typ], typ)
	out := obj("type", kind, "tag", p.str("name"))
	// ShadowTLS is an outbound of its own, which makes the connections.
	var under *yaml.Node
	var err error
	if p.overTLS() {
		if under, err = s.shadowTLS(p); err != nil {
			return nil, err
		}
	} else if typ != "direct" {
		put(out, "server", p.str("server"), "server_port", positive(p.num("port")))
	}
	udp := when(!node.TakesUDP(p.Node), "tcp")
	switch typ {
	case "direct":
	case "ss":
		err = shadowsocks(out, p)
	case "vmess":
		put(out, "uuid", p.str("uuid"), "security", p.str("cipher"), "alter_id", positive(p.num("alterId")),
			"global_padding", when(p.on("global-padding"), true), "authenticated_length", when(p.on("authenticated-length"), true),
			"network", udp, "packet_encoding", p.packets(), "multiplex", multiplex(p))
		err = s.stream(out, p)
	case "vless":
		if p.set("encryption") {
			return nil, unable("VLESS 加密（encryption）")
		}
		put(out, "uuid", p.str("uuid"), "flow", p.str("flow"), "network", udp, "packet_encoding", p.packets(), "multiplex", multiplex(p))
		err = s.stream(out, p)
	case "trojan":
		put(out, "password", p.str("password"), "network", udp, "multiplex", multiplex(p))
		err = s.stream(out, p)
	case "http":
		put(out, "username", p.str("username"), "password", p.str("password"), "headers", headers(p.headers("headers")))
		err = s.stream(out, p)
	case "socks5":
		if p.on("tls") {
			return nil, unable("使用 TLS 的 SOCKS5")
		}
		put(out, "username", p.str("username"), "password", p.str("password"), "network", udp)
	case "snell":
		mode, o := p.plugged()
		switch mode {
		case "", "http", "tls":
		case "shadow-tls":
			mode = ""
		default:
			return nil, unable("Snell 的 %s", mode)
		}
		switch version := p.num("version"); version {
		case 4, 5:
			// A server of version 5 takes clients of version 4.
			put(out, "version", 4, "obfs_mode", mode, "obfs_host", when(mode != "", cmp.Or(o.str("host"), "bing.com")))
		case 6:
			put(out, "version", 6, "mode", p.str("mode"))
		default:
			return nil, unable("第 %d 版 Snell", version)
		}
		put(out, "psk", p.str("psk"), "userkey", p.str("userkey"), "reuse", when(p.on("reuse"), true), "network", udp)
	case "hysteria":
		if proto := p.str("protocol"); proto != "" && proto != "udp" {
			return nil, unable("Hysteria 的 %s 模式", proto)
		}
		hopping(out, p)
		put(out, "up_mbps", p.mbps("up"), "down_mbps", p.mbps("down"), "obfs", p.str("obfs"), "auth", p.str("auth"),
			"auth_str", p.str("auth-str"))
		err = s.stream(out, p)
	case "hysteria2":
		if p.sub("realm-opts").on("enable") {
			return nil, unable("Hysteria2 的 Realm")
		}
		hopping(out, p)
		put(out, "up_mbps", positive(p.mbps("up")), "down_mbps", positive(p.mbps("down")), "password", p.str("password"))
		if kind := p.str("obfs"); kind != "" {
			put(out, "obfs", obj("type", kind, "password", p.str("obfs-password"),
				"min_packet_size", positive(p.num("obfs-min-packet-size")), "max_packet_size", positive(p.num("obfs-max-packet-size"))))
		}
		put(out, "bbr_profile", p.str("bbr-profile"),
			// Its imitation of Chrome has no place for a certificate.
			"disable_chrome_parrot", when(p.set("certificate"), true))
		err = s.stream(out, p)
	case "tuic":
		if err := p.tuic(); err != nil {
			return nil, err
		}
		put(out, "uuid", p.str("uuid"), "password", p.str("password"), "congestion_control", p.congestion(),
			"udp_relay_mode", when(!p.on("udp-over-stream"), p.str("udp-relay-mode")), "udp_over_stream", when(p.on("udp-over-stream"), true),
			"zero_rtt_handshake", when(p.on("reduce-rtt"), true), "heartbeat", milliseconds(p.num("heartbeat-interval")))
		err = s.stream(out, p)
	case "anytls":
		put(out, "password", p.str("password"), "idle_session_check_interval", seconds(p.num("idle-session-check-interval")),
			"idle_session_timeout", seconds(p.num("idle-session-timeout")), "min_idle_session", positive(p.num("min-idle-session")))
		err = s.stream(out, p)
	case "naive":
		err = s.naive(out, p)
	case "ssh":
		put(out, "user", p.str("username"), "password", p.str("password"))
		if key := p.str("private-key"); strings.Contains(key, "PRIVATE KEY") {
			put(out, "private_key", strings.Split(key, "\n"))
		} else {
			put(out, "private_key_path", key)
		}
		put(out, "private_key_passphrase", p.str("private-key-passphrase"), "host_key", p.strs("host-key"),
			"host_key_algorithms", p.strs("host-key-algorithms"))
	default:
		return nil, unable("%s 节点", node.TypeName(typ))
	}
	if err != nil {
		return nil, err
	}
	if under != nil {
		put(out, "detour", tree.Lookup(under, "tag"))
		return []*yaml.Node{out, under}, nil
	}
	s.dial(out, p)
	return []*yaml.Node{out}, nil
}

// outboundTypes are the types sing-box has other names for.
var outboundTypes = map[string]string{"ss": "shadowsocks", "socks5": "socks"}

// dial puts how a node connects at the end of its outbound.
func (s *singbox) dial(out *yaml.Node, p proxy) {
	dialer := p.str("dialer-proxy")
	put(out, "detour", when(!s.straight(dialer), dialer), "bind_interface", p.str("interface-name"))
	if p.num("routing-mark") > 0 {
		s.lost("节点的路由标记（routing-mark）只能在 Linux 上使用，其他系统的 sing-box 会拒绝启动，因此没有写入", "proxies")
	}
	put(out,
		// AnyTLS has no use for it, and sing-box refuses it there.
		"tcp_fast_open", when(p.on("tfo") && p.str("type") != "anytls", true), "tcp_multi_path", when(p.on("mptcp"), true))
	resolver := s.resolver
	switch {
	case p.str("type") == "direct":
		// It finds what it connects to.
		resolver = s.finderOfDirect()
	case s.straight(dialer):
		resolver = s.finderOf(p)
	}
	if strategy := strategies[strings.ToLower(p.str("ip-version"))]; strategy != "" {
		put(out, "domain_resolver", obj("server", resolver, "strategy", strategy))
	} else {
		put(out, "domain_resolver", when(resolver != s.resolver, resolver))
	}
}

// finderOf is the server to ask where a node is. One with several peers has
// them all found by the same one.
func (s *singbox) finderOf(p proxy) string {
	names := p.hosts()
	if len(names) == 0 {
		return s.resolver
	}
	// A server is also asked how to encrypt the first message to a node.
	if tag := s.hosts.server(names...); tag != "" {
		if t, _ := p.security(); !t.asksDNS() {
			return tag
		}
		s.changed("从 DNS 查询 ECH 配置的节点，在 sing-box 中不使用 hosts 里的地址，而是由同一个 DNS 服务器解析", "hosts")
	}
	host := names[0]
	if _, known := s.finders[host]; !known {
		servers, _ := s.plan.NodeServers(s.dnsFrom, host)
		s.finders[host] = s.finder(servers)
		if !slices.ContainsFunc(servers, s.near) {
			s.finds(s.finders[host], behindNodes)
		}
	}
	return s.finders[host]
}

// finderOfDirect is the server to ask where connections without a proxy go.
func (s *singbox) finderOfDirect() string {
	if len(s.dnsFrom.Direct) > 0 {
		return s.first(s.dnsFrom.Direct)
	}
	return s.first(s.dnsFrom.Main)
}

// unproxied reports whether connections to an outbound, which is no group, go
// where they are meant to without a proxy.
func (s *singbox) unproxied(outbound string) bool { return straight(s.byName.past(outbound, nil)) }

// straight reports whether to go through an outbound is to go without. That
// is so for a node that connects directly and has no settings for it, and
// sing-box does not start with one on the way.
func (s *singbox) straight(outbound string) bool {
	return straight(s.byName.past(outbound, func(p proxy) bool {
		return p.str("interface-name") != "" || p.on("tfo") || p.on("mptcp") || strategies[strings.ToLower(p.str("ip-version"))] != ""
	}))
}

var strategies = map[string]string{"ipv4": "ipv4_only", "ipv6": "ipv6_only", "ipv4-prefer": "prefer_ipv4", "ipv6-prefer": "prefer_ipv6"}

// stream adds the TLS and transport of a node.
func (s *singbox) stream(out *yaml.Node, p proxy) error {
	typ := p.str("type")
	t, err := p.security()
	if err != nil {
		return err
	}
	c, err := p.carrier()
	if err != nil {
		return err
	}
	if t.on {
		alpn := t.alpn
		if typ == "tuic" && len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		tls := obj("enabled", true, "server_name", serverName(t, c, typ), "insecure", when(t.insecure, true),
			"disable_sni", when(typ == "tuic" && p.on("disable-sni"), true), "alpn", alpn)
		pem(tls, "client_certificate", t.certificate)
		pem(tls, "client_key", t.key)
		if t.publicKey != "" {
			put(tls, "reality", obj("enabled", true, "public_key", t.publicKey, "short_id", t.shortID))
		}
		if typ != "hysteria" && typ != "hysteria2" && typ != "tuic" {
			put(tls, "utls", imitating(t.fingerprint))
		}
		put(out, "tls", put(tls, "ech", encrypted(t)))
	}
	if path, _, more := strings.Cut(c.path, "?"); more {
		// sing-box would escape the question mark.
		c.path = path
		s.changed("sing-box 的传输路径不能带参数，已去掉 ? 后面的部分", "proxies")
	}
	switch c.kind {
	case "ws":
		h := c.headers
		if host := c.host(); host != "" {
			h["Host"] = host
		}
		put(out, "transport", obj("type", "ws", "path", c.path, "headers", headers(h),
			"max_early_data", positive(c.earlyData), "early_data_header_name", when(c.earlyData > 0, c.earlyHeader)))
	case "httpupgrade":
		put(out, "transport", obj("type", "httpupgrade", "host", c.host(), "path", c.path, "headers", headers(c.headers)))
	case "http", "h2":
		if (c.kind == "h2") != t.on {
			return unable("%s 的 HTTP/1.1 over TLS 传输", node.TypeName(typ))
		}
		put(out, "transport", obj("type", "http", "host", c.hosts, "path", c.path, "method", c.method, "headers", headers(c.headers)))
	case "grpc":
		put(out, "transport", obj("type", "grpc", "service_name", c.service))
	}
	return nil
}

// encrypted is how to encrypt the first message; nil for not at all.
func encrypted(t security) *yaml.Node {
	if !t.ech {
		return nil
	}
	out := obj("enabled", true, "query_server_name", t.echName)
	if t.echConfig != "" {
		put(out, "config", []string{"-----BEGIN ECH CONFIGS-----", t.echConfig, "-----END ECH CONFIGS-----"})
	}
	return out
}

// pem puts a certificate or key, given as its text or as a path.
func pem(m *yaml.Node, key, value string) {
	if strings.Contains(value, "-----BEGIN") {
		put(m, key, strings.Split(strings.TrimSpace(value), "\n"))
	} else {
		put(m, key+"_path", value)
	}
}

func headers(h map[string]string) *yaml.Node {
	out := obj()
	for _, k := range slices.Sorted(maps.Keys(h)) {
		put(out, k, h[k])
	}
	return out
}

func multiplex(p proxy) *yaml.Node {
	m := p.sub("smux")
	if !m.on("enabled") {
		return nil
	}
	out := obj("enabled", true, "protocol", m.str("protocol"), "max_connections", positive(m.num("max-connections")),
		"min_streams", positive(m.num("min-streams")), "max_streams", positive(m.num("max-streams")), "padding", when(m.on("padding"), true))
	if b := m.sub("brutal-opts"); b.on("enabled") {
		put(out, "brutal", obj("enabled", true, "up_mbps", b.mbps("up"), "down_mbps", b.mbps("down")))
	}
	return out
}

// hopping adds the ports a QUIC node hops between.
func hopping(out *yaml.Node, p proxy) {
	var ports []string
	for part := range strings.FieldsFuncSeq(p.str("ports"), func(r rune) bool { return r == ',' }) {
		from, to, ok := strings.Cut(part, "-")
		if !ok {
			to = from
		}
		ports = append(ports, from+":"+to)
	}
	if len(ports) == 0 {
		return
	}
	least, most := p.hops()
	put(out, "server_ports", ports, "hop_interval", seconds(least), "hop_interval_max", seconds(most))
}

// naiveCongestion are the names sing-box has for the ways NaiveProxy avoids
// congestion.
var naiveCongestion = map[string]string{"bbr": "bbr", "bbr2": "bbr2", "cubic": "cubic", "reno": "reno", "new-reno": "reno", "new_reno": "reno"}

// naive adds what a NaiveProxy node has. A browser does the rest, and lets
// nobody tell it how.
func (s *singbox) naive(out *yaml.Node, p proxy) error {
	if p.str("protocol") == "http" {
		return unable("不使用 TLS 的 NaiveProxy")
	}
	t, err := p.security()
	if err = cmp.Or(err, p.nameless()); err != nil {
		return err
	}
	if t.insecure {
		s.changed(naiveVerifies, "proxies")
	}
	s.changed("一些 sing-box 程序不带 NaiveProxy，例如部分 Linux 版，它们会拒绝整份配置。sing-box version 列出的 Tags 里要有 with_naive_outbound", "proxies")
	extra := map[string]string{}
	for line := range strings.SplitSeq(p.str("extra-headers"), "\r\n") {
		if name, value, ok := strings.Cut(line, ":"); ok {
			extra[name] = strings.TrimSpace(value)
		}
	}
	quic := p.str("protocol") == "quic"
	put(out, "username", p.str("username"), "password", p.str("password"),
		// Every one of them is a browser.
		"insecure_concurrency", positive(min(p.num("insecure-concurrency"), 8)), "extra_headers", headers(extra), "quic", when(quic, true),
		"quic_congestion_control", when(quic, naiveCongestion[strings.ToLower(p.str("congestion-controller"))]),
		"udp_over_tcp", when(p.on("udp"), overTCP(p)))
	tls := obj("enabled", true, "server_name", t.sni)
	pem(tls, "certificate", p.str("ca"))
	put(out, "tls", put(tls, "ech", encrypted(t)))
	return nil
}

// overTCP is how a node carries UDP over TCP; nil when it does not.
func overTCP(p proxy) *yaml.Node {
	if !p.on("udp-over-tcp") {
		return nil
	}
	return obj("enabled", true, "version", max(1, p.num("udp-over-tcp-version")))
}

// shadowsocks adds what a Shadowsocks node has. Over ShadowTLS, UDP only gets
// through as TCP.
func shadowsocks(out *yaml.Node, p proxy) error {
	cipher, uot, shared := p.str("cipher"), p.on("udp-over-tcp"), multiplex(p)
	if !slices.Contains(shadowsocksCiphers, cipher) {
		return unable("Shadowsocks 加密方式 %s", cipher)
	}
	plugin, options, err := p.plugin()
	put(out, "method", cipher, "password", p.str("password"), "plugin", plugin, "plugin_opts", options,
		"network", when(!node.TakesUDP(p.Node) || p.overTLS() && !uot && shared == nil, "tcp"),
		"udp_over_tcp", overTCP(p),
		"multiplex", shared)
	return err
}

// shadowTLS is the outbound that makes the connections for a node that hides
// behind ShadowTLS, which is not a plugin here.
func (s *singbox) shadowTLS(p proxy) (*yaml.Node, error) {
	version, password, t, err := p.shadowTLS()
	if err != nil {
		return nil, err
	}
	out := obj("type", "shadowtls", "tag", s.tags.Own(p.str("name")+" · ShadowTLS"), "server", p.str("server"), "server_port", p.num("port"),
		"version", version, "password", password, "tls", obj("enabled", true, "server_name", t.sni, "insecure", when(t.insecure, true),
			"alpn", t.alpn, "utls", imitating(t.fingerprint)))
	s.dial(out, p)
	return out, nil
}

// imitating is the TLS of a browser; nil for none.
func imitating(browser string) any {
	return when(browser != "", obj("enabled", true, "fingerprint", browser))
}

// plugin gives the plugin of a Shadowsocks node with its options.
func (p proxy) plugin() (name, options string, err error) {
	o := p.sub("plugin-opts")
	switch name := p.str("plugin"); name {
	case "", "shadow-tls":
		return "", "", nil
	case "obfs":
		return "obfs-local", "obfs=" + o.str("mode") + ";obfs-host=" + cmp.Or(o.str("host"), "bing.com"), nil
	case "v2ray-plugin":
		if err := o.refuse("skip-cert-verify", "v2ray-plugin 的跳过证书验证", "fingerprint", "v2ray-plugin 的证书指纹",
			"name-cert-verify", "v2ray-plugin 的指定证书名称", "headers", "v2ray-plugin 的自定义请求头", "ech-opts", "v2ray-plugin 的 ECH",
			"certificate", "v2ray-plugin 的客户端证书", "v2ray-http-upgrade", "v2ray-plugin 的 HTTP 升级"); err != nil {
			return "", "", err
		}
		opts := []string{"mode=" + o.str("mode")}
		if o.on("tls") {
			opts = append(opts, "tls")
		}
		for _, k := range []string{"host", "path"} {
			if v := o.str(k); v != "" {
				opts = append(opts, k+"="+escapePlugin(v))
			}
		}
		// Multiplexing is on unless switched off.
		if _, said := o.Node["mux"]; said && !o.on("mux") {
			opts = append(opts, "mux=0")
		}
		return name, strings.Join(opts, ";"), nil
	default:
		return "", "", unable("Shadowsocks 插件 %s", name)
	}
}

func escapePlugin(s string) string {
	return strings.NewReplacer(`\`, `\\`, `;`, `\;`, `=`, `\=`).Replace(s)
}
