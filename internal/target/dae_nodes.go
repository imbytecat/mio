package target

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
)

// Nodes as links, the only form dae reads them in. dae passes over what it
// does not know in a link without a word, so whatever a node needs and dae
// has no parameter for is found here.

// daeCiphers are the Shadowsocks ciphers of dae.
var daeCiphers = strings.Fields(`none aes-128-gcm aes-256-gcm chacha20-ietf-poly1305
	2022-blake3-aes-128-gcm 2022-blake3-aes-256-gcm 2022-blake3-chacha20-poly1305
	aes-128-cfb aes-192-cfb aes-256-cfb aes-128-ctr aes-192-ctr aes-256-ctr rc4-md5 chacha20-ietf`)

// link writes a node as a link. Without a label it is a hop on the way to
// another node.
func (d *dae) link(p proxy, label string) (string, error) {
	typ := p.str("type")
	port := strconv.Itoa(p.num("port"))
	u := url.URL{Scheme: typ, Host: net.JoinHostPort(rule.ASCII(p.str("server")), port)}
	q := url.Values{}
	set := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	d.pass(p)
	switch typ {
	case "ss":
		cipher := p.str("cipher")
		if !slices.Contains(daeCiphers, cipher) {
			return "", unable("Shadowsocks 加密方式 %s", cipher)
		}
		if p.on("udp-over-tcp") {
			d.skip("UDP over TCP")
		}
		if p.str("plugin") == "shadow-tls" {
			// As a plugin it would shake hands the way dae is told to for
			// all nodes, which versions 1 and 3 fail with for a browser.
			version, password, t, err := p.shadowTLS()
			if err != nil {
				return "", err
			}
			u.Scheme = "shadowtls"
			set("version", strconv.Itoa(version))
			set("password", password)
			set("sni", t.sni)
			set("allowInsecure", flag(t.insecure))
			set("inner-cipher", cipher)
			// There has to be one even for no encryption.
			set("inner-ss-pass", cmp.Or(p.str("password"), "none"))
			set("tlsImplementation", "tls")
			if version == 2 && t.fingerprint != "" {
				set("tlsImplementation", "utls")
				set("utlsImitate", lookalike(t.fingerprint))
			}
			break
		}
		u.User = url.UserPassword(cipher, p.str("password"))
		plugin, err := d.plugin(p)
		if err != nil {
			return "", err
		}
		set("plugin", plugin)
	case "ssr":
		text := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
		// The server goes without the brackets of IPv6.
		body := fmt.Sprintf("%s:%s:%s:%s:%s:%s/?obfsparam=%s&protoparam=%s&remarks=%s", u.Hostname(), port, p.str("protocol"), p.str("cipher"),
			p.str("obfs"), text(p.str("password")), text(p.str("obfs-param")), text(p.str("protocol-param")), text(label))
		return "ssr://" + text(body), nil
	case "vmess", "vless":
		return d.v2ray(p, u, label)
	case "trojan":
		t, err := d.security(p)
		if err != nil {
			return "", err
		}
		c, err := p.carrier()
		if err != nil {
			return "", err
		}
		u.User = url.User(p.str("password"))
		set("sni", cmp.Or(t.sni, u.Hostname()))
		set("allowInsecure", flag(t.insecure))
		switch c.kind {
		case "":
		case "ws", "httpupgrade":
			set("host", c.host())
			set("path", c.path)
			d.passHeaders(c)
			set("type", c.kind)
		case "grpc":
			set("serviceName", c.service)
			set("type", c.kind)
		default:
			return "", unable("Trojan 的 %s 传输", c.kind)
		}
	case "tuic":
		if err := p.tuic(); err != nil {
			return "", err
		}
		t, err := d.security(p)
		if err != nil {
			return "", err
		}
		u.User = url.UserPassword(p.str("uuid"), p.str("password"))
		set("sni", t.sni)
		set("allow_insecure", flag(t.insecure))
		set("disable_sni", flag(p.on("disable-sni")))
		set("alpn", cmp.Or(strings.Join(t.alpn, ","), "h3"))
		set("congestion_control", p.congestion())
		set("udp_relay_mode", p.str("udp-relay-mode"))
	case "hysteria2":
		if p.sub("realm-opts").on("enable") {
			return "", unable("Hysteria2 的 Realm")
		}
		t, err := d.security(p.without("fingerprint"))
		if err != nil {
			return "", err
		}
		u.User = url.User(p.str("password"))
		if ports := p.str("ports"); ports != "" {
			u.Host = net.JoinHostPort(u.Hostname(), "") + ports
			d.hop = cmp.Or(d.hop, p.str("hop-interval"))
		}
		set("sni", t.sni)
		set("insecure", flag(t.insecure))
		set("pinSHA256", p.str("fingerprint"))
		if t.ech && t.echConfig == "" {
			return "", unable("从 DNS 查询 ECH 配置")
		}
		set("ech", t.echConfig)
		switch obfs := p.str("obfs"); obfs {
		case "":
		case "salamander":
			if len(p.str("obfs-password")) < 4 {
				// Everyone else fails too, but dae goes down with it.
				return "", lacking("Hysteria2 的混淆密码至少要有 4 个字符")
			}
			set("obfs", obfs)
			set("obfs-password", p.str("obfs-password"))
		default:
			return "", unable("Hysteria2 混淆方式 %s", obfs)
		}
		// Only both make a difference.
		if up, down := mbps(p.str("up")), mbps(p.str("down")); up > 0 && down > 0 {
			set("upmbps", strconv.Itoa(up))
			set("downmbps", strconv.Itoa(down))
		}
	case "anytls":
		t, err := d.security(p)
		if err != nil {
			return "", err
		}
		u.User = url.User(p.str("password"))
		set("sni", t.sni)
		set("insecure", flag(t.insecure))
	case "socks5", "http":
		if p.str("username") != "" {
			u.User = url.UserPassword(p.str("username"), p.str("password"))
		}
		if !p.on("tls") {
			break
		}
		if typ == "socks5" {
			return "", unable("使用 TLS 的 SOCKS5")
		}
		t, err := d.security(p)
		if err != nil {
			return "", err
		}
		u.Scheme = "https"
		set("sni", cmp.Or(t.sni, u.Hostname()))
		// Skipping all checks does not reach these on its own.
		set("allowInsecure", flag(t.insecure || d.insecure))
		if p.set("headers") {
			d.skip("HTTP 代理的请求头")
		}
	default:
		return "", unable("%s 节点", typeName(typ))
	}
	u.RawQuery = q.Encode()
	return labelled(u.String(), label), nil
}

// v2ray writes a VMess or VLESS node, which have the same transports.
func (d *dae) v2ray(p proxy, u url.URL, label string) (string, error) {
	typ := p.str("type")
	t, err := d.security(p)
	if err != nil {
		return "", err
	}
	c, err := p.carrier()
	if err != nil {
		return "", err
	}
	security, sni := "none", ""
	if t.on {
		security, sni = "tls", cmp.Or(serverName(t, c, typ), u.Hostname())
	}
	network, header := cmp.Or(c.kind, "tcp"), "none"
	switch c.kind {
	case "ws", "httpupgrade":
		d.passHeaders(c)
	case "http":
		// HTTP/1.1 in front of the stream.
		network, header = "tcp", "http"
		d.passHeaders(c)
	case "h2", "grpc":
		if !t.on {
			return "", unable("不使用 TLS 的 %s 传输", c.kind)
		}
		if c.kind == "h2" && d.says("tls_implementation") == "utls" {
			return "", lacking("dae 选择 uTLS 后不能使用 h2 传输")
		}
		if c.kind == "grpc" {
			c.path = c.service
		}
	}
	if t.publicKey != "" {
		switch {
		case typ == "vmess":
			return "", unable("VMess 的 REALITY")
		case c.kind != "":
			return "", unable("REALITY 配合 %s 传输", c.kind)
		}
		security = "reality"
	}
	if typ == "vmess" {
		if p.num("alterId") > 0 {
			return "", unable("VMess 的旧式认证（alterId 大于 0）")
		}
		info := map[string]any{"v": "2", "ps": label, "add": u.Hostname(), "port": u.Port(), "id": p.str("uuid"), "aid": "0",
			"net": network, "type": header, "host": c.host(), "path": c.path, "tls": map[bool]string{true: security}[t.on], "sni": sni,
			"alpn": strings.Join(t.alpn, ",")}
		if t.insecure {
			info["allowInsecure"] = true
		}
		b, err := json.Marshal(info)
		return "vmess://" + base64.StdEncoding.EncodeToString(b), err
	}
	if t.insecure && !d.insecure {
		return "", lacking("dae 不能单独为 VLESS 节点跳过证书验证。需要时可以在 dae 的设置里跳过所有证书验证（allow_insecure）")
	}
	if p.set("encryption") {
		return "", unable("VLESS 加密（encryption）")
	}
	q := url.Values{}
	for _, param := range [][2]string{{"type", network}, {"security", security}, {"sni", sni}, {"host", c.host()}, {"flow", p.str("flow")}} {
		if param[1] != "" {
			q.Set(param[0], param[1])
		}
	}
	if header != "none" {
		q.Set("headerType", header)
	}
	if c.kind == "grpc" {
		q.Set("serviceName", c.service)
	} else if c.path != "" {
		q.Set("path", c.path)
	}
	if len(t.alpn) > 0 {
		q.Set("alpn", strings.Join(t.alpn, ","))
	}
	if security == "reality" {
		q.Set("pbk", t.publicKey)
		q.Set("sid", t.shortID)
		q.Set("fp", t.fingerprint)
	}
	u.User = url.User(p.str("uuid"))
	u.RawQuery = q.Encode()
	return labelled(u.String(), label), nil
}

// security is the TLS side of a node, as far as dae has it.
func (d *dae) security(p proxy) (security, error) {
	t, err := p.security()
	switch {
	case err != nil:
	case t.certificate != "" || t.key != "":
		err = unable("客户端证书")
	case t.ech && p.str("type") != "hysteria2":
		err = unable("%s 的 ECH", typeName(p.str("type")))
	case t.publicKey != "" && p.str("type") == "trojan":
		err = unable("Trojan 的 REALITY")
	}
	return t, err
}

// plugin is the SIP003 plugin of a Shadowsocks node.
func (d *dae) plugin(p proxy) (string, error) {
	o := p.sub("plugin-opts")
	var opts []string
	add := func(key, value string) {
		if value != "" {
			opts = append(opts, key+"="+value)
		}
	}
	switch plugin := p.str("plugin"); plugin {
	case "":
		return "", nil
	case "obfs":
		opts = []string{"obfs-local"}
		add("obfs", o.str("mode"))
		add("obfs-host", cmp.Or(o.str("host"), "bing.com"))
	case "v2ray-plugin":
		if err := o.refuse("fingerprint", "v2ray-plugin 的证书指纹", "name-cert-verify", "v2ray-plugin 的指定证书名称",
			"ech-opts", "v2ray-plugin 的 ECH", "certificate", "v2ray-plugin 的客户端证书", "v2ray-http-upgrade", "v2ray-plugin 的 HTTP 升级"); err != nil {
			return "", err
		}
		if path := o.str("path"); path != "" && path != "/" {
			return "", unable("v2ray-plugin 的路径（path）")
		}
		if _, said := o.Node["mux"]; said && !o.on("mux") {
			return "", unable("关闭了多路复用（mux）的 v2ray-plugin")
		}
		if o.on("skip-cert-verify") && !d.insecure {
			return "", lacking("dae 不能单独为 v2ray-plugin 跳过证书验证。需要时可以在 dae 的设置里跳过所有证书验证（allow_insecure）")
		}
		opts = []string{"v2ray-plugin"}
		if o.on("tls") {
			opts = append(opts, "tls")
		}
		add("host", o.str("host"))
		if o.set("headers") {
			d.skip("WebSocket 请求头")
		}
	default:
		return "", unable("Shadowsocks 插件 %s", plugin)
	}
	return strings.Join(opts, ";"), nil
}

// pass notes the settings of a node that dae has none of, but that the node
// works without.
func (d *dae) pass(p proxy) {
	d.mptcp = d.mptcp || p.on("mptcp")
	if p.sub("smux").on("enabled") {
		d.skip("多路复用（smux）")
	}
	for _, s := range [][2]string{{"interface-name", "出口网卡（interface-name）"}, {"routing-mark", "路由标记（routing-mark）"},
		{"ip-version", "IP 版本（ip-version）"}, {"tfo", "TCP Fast Open（tfo）"}} {
		if v := p.str(s[0]); p.set(s[0]) && v != "dual" {
			d.skip(s[1])
		}
	}
}

func (d *dae) passHeaders(c carrier) {
	if len(c.headers) > 0 || c.method != "" && c.method != "GET" {
		d.skip("传输层的请求头")
	}
}

// skip notes a setting nodes have to go without.
func (d *dae) skip(setting string) {
	if !slices.Contains(d.skipped, setting) {
		d.skipped = append(d.skipped, setting)
	}
}

// without is a node without some of its settings.
func (p proxy) without(keys ...string) proxy {
	out := maps.Clone(p.Node)
	for _, k := range keys {
		delete(out, k)
	}
	return proxy{out}
}

func flag(on bool) string {
	if on {
		return "1"
	}
	return ""
}

// labelled adds the name of a node to its link. It stays readable: dae takes
// everything as it is but for what ends the link.
func labelled(link, label string) string {
	if label == "" {
		return link
	}
	return link + "#" + strings.NewReplacer("%", "%25", ">", "%3E", "'", "%27", `"`, "%22").Replace(label)
}

// nodes turns the nodes into links, without those dae cannot use or that
// connect through one of them.
func (d *dae) nodes() error {
	byName := map[string]node.Node{}
	for _, n := range d.plan.Nodes {
		byName[node.Str(n["name"])] = n
	}
	lost := d.refused()
	var plain []string
	for _, n := range d.plan.Nodes {
		name := node.Str(n["name"])
		label := quotable(name)
		way, err := d.way(proxy{n}, byName)
		var link string
		if err == nil {
			link, err = d.chain(way, label)
		}
		if err != nil {
			lost.add(name, err, "proxies")
			continue
		}
		if !d.imitate(way) {
			plain = append(plain, name)
		}
		d.labels[name] = label
		d.order = append(d.order, name)
		d.links = append(d.links, link)
	}
	lost.report("", "个节点")
	if len(plain) > 0 && len(d.browsers) > 0 && d.says("tls_implementation") == "" {
		clear(d.browsers)
		d.changed("dae 只能让所有节点一起模仿浏览器（client-fingerprint），而有的节点这样会连不上，因此没有模仿。需要时可以在 dae 的设置里选择 uTLS。会连不上的有 "+counted(plain, "个节点"), "proxies")
	}
	if len(d.skipped) > 0 {
		d.changed("dae 没有这些节点设置，已忽略："+strings.Join(d.skipped, "、"), "proxies")
	}
	if len(d.links) == 0 && len(d.plan.Nodes) > 0 {
		return errNoNodes
	}
	return nil
}

// imitate counts the browsers the nodes on a way want to look like. dae
// does this for all nodes or for none, and it is false for a way that then
// stops working: servers agree on HTTP/2 with a browser, which WebSocket
// cannot run on, and which dae's own HTTP/2 does not notice.
func (d *dae) imitate(way []proxy) bool {
	for _, p := range way {
		t, _ := p.security()
		c, _ := p.carrier()
		typ, plugin := p.str("type"), p.sub("plugin-opts")
		stream := typ == "vmess" || typ == "vless" || typ == "trojan"
		switch {
		case !t.on || t.publicKey != "":
		case c.kind == "h2", typ == "trojan" && (c.kind == "ws" || c.kind == "httpupgrade"), plugin.on("tls"):
			return false
		case t.fingerprint == "":
		case stream && (c.kind == "" || c.kind == "http"):
			d.browsers[lookalike(t.fingerprint)]++
		case stream, typ == "anytls", plugin.num("version") == 3:
			d.skip("WebSocket 和 gRPC 等节点的浏览器指纹（client-fingerprint）")
		}
	}
	return true
}

// lookalike is the browser dae imitates for one nodes ask for. Its random
// ones fail at times, and Android and 360 stop at TLS 1.2, which is too old
// for some nodes.
func lookalike(browser string) string {
	switch browser {
	case "random", "randomized", "android", "360":
		return "chrome"
	}
	return browser
}

// way lists a node and those it is reached through, the closest to it first.
func (d *dae) way(p proxy, nodes map[string]node.Node) ([]proxy, error) {
	way := []proxy{p}
	dialer := p.str("dialer-proxy")
	for range len(nodes) + len(d.plan.Groups) + 1 {
		if g := d.byName[dialer]; g != nil {
			d.changed("dae 的链式代理只能经过固定的节点：前置代理是策略组的节点，会固定经过它的默认成员", "proxies")
			// Groups of all nodes have the node itself in them.
			members := g.ByChoice()
			first := slices.IndexFunc(members, func(m string) bool {
				return !slices.ContainsFunc(way, func(p proxy) bool { return node.Str(p.Node["name"]) == m })
			})
			if first < 0 {
				return nil, lacking("前置代理在 dae 里不可用")
			}
			dialer = members[first]
			continue
		}
		if straight(dialer) {
			return way, nil
		}
		n, ok := nodes[dialer]
		if !ok {
			return nil, lacking("前置代理在 dae 里不可用")
		}
		way = append(way, proxy{n})
		dialer = node.Str(n["dialer-proxy"])
	}
	return nil, lacking("前置代理互相引用")
}

// chain is the link of a node with those of the nodes on its way.
func (d *dae) chain(way []proxy, label string) (string, error) {
	var links []string
	for i, p := range way {
		if i+1 < len(way) {
			if err := through(p, way[i+1]); err != nil {
				return "", err
			}
			if p.str("ports") != "" {
				p = p.onePort()
				d.skip("经过前置代理的端口跳跃（ports）")
			}
		}
		link, err := d.link(p, label)
		if err != nil && i > 0 {
			err = lacking("前置代理在 dae 里不可用")
		}
		if err != nil {
			return "", err
		}
		links, label = append(links, link), ""
	}
	return strings.Join(links, " -> "), nil
}

// through fails for a node dae cannot reach through another one. AnyTLS and
// the UDP of Shadowsocks 2022 need a connection that knows its addresses,
// as few protocols of dae make: the former does not connect without, and
// the latter takes dae down.
func through(p, hop proxy) error {
	typ, over := p.str("type"), hop.str("type")
	name, vision, fine := typeName(typ), over == "vless" && hop.set("flow"), true
	switch {
	case typ == "anytls":
		fine = vision || hop.is2022() || slices.Contains([]string{"anytls", "socks5", "tuic", "hysteria2"}, over)
	case p.is2022():
		// The last two have no UDP at all.
		fine = vision || over == "anytls" || over == "http" || hop.str("plugin") == "shadow-tls"
		name += " 2022"
	case typ == "hysteria2":
		fine = over != "anytls" || p.str("obfs") != ""
	case over == "http" && !hop.on("tls"):
		// Requests in plain HTTP are passed on, not carried.
		t, _ := p.security()
		c, _ := p.carrier()
		fine = (t.on || c.kind == "") && (p.str("plugin") != "v2ray-plugin" || p.sub("plugin-opts").on("tls"))
		name = "不使用 TLS 的 WebSocket 等传输"
	}
	if fine {
		return nil
	}
	return unable("经过 %s 节点连接%s", typeName(over), spaced(name))
}

func (p proxy) is2022() bool { return strings.HasPrefix(p.str("cipher"), "2022-") }

// onePort is a node that keeps to its port, or to the first it could use.
func (p proxy) onePort() proxy {
	port := p.num("port")
	if port == 0 {
		first, _, _ := strings.Cut(strings.ReplaceAll(p.str("ports"), "-", ","), ",")
		port = node.Int(first)
	}
	p = p.without("ports", "hop-interval")
	p.Node["port"] = port
	return p
}
