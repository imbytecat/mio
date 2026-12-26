package target

import (
	"cmp"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
)

// Nodes as links, the only form dae reads them in. dae passes over what it
// does not know in a link without a word, so whatever a node needs and dae
// has no parameter for is found here.

// daeCiphers are the Shadowsocks ciphers of dae.
var daeCiphers = strings.Fields(`none aes-128-gcm aes-256-gcm chacha20-ietf-poly1305
	2022-blake3-aes-128-gcm 2022-blake3-aes-256-gcm 2022-blake3-chacha20-poly1305
	aes-128-cfb aes-192-cfb aes-256-cfb aes-128-ctr aes-192-ctr aes-256-ctr rc4-md5 chacha20-ietf`)

// daeLink is a link in the making.
type daeLink struct {
	url.URL
	query url.Values
	// label is the name to put behind it.
	label string
}

func (l *daeLink) set(key, value string) {
	if value != "" {
		l.query.Set(key, value)
	}
}

// encoded makes a link of text that is all in Base64, its name included.
func (l *daeLink) encoded(text string) { l.Opaque, l.label = "//"+text, "" }

// daeLinks write the links of each type of node.
var daeLinks = map[string]func(*dae, proxy, *daeLink) error{
	"ss":        (*dae).shadowsocks,
	"ssr":       (*dae).shadowsocksR,
	"vmess":     (*dae).v2ray,
	"vless":     (*dae).v2ray,
	"trojan":    (*dae).trojan,
	"tuic":      (*dae).tuic,
	"hysteria2": (*dae).hysteria2,
	"anytls":    (*dae).anytls,
	"naive":     (*dae).naive,
	"socks5":    (*dae).plain,
	"http":      (*dae).plain,
}

// link writes a node as a link. Without a label it is a hop on the way to
// another node.
func (d *dae) link(p proxy, label string) (string, error) {
	d.pass(p)
	typ := p.str("type")
	write, known := daeLinks[typ]
	if !known {
		return "", unable("%s 节点", node.TypeName(typ))
	}
	l := &daeLink{query: url.Values{}, label: label}
	l.Scheme, l.Host = typ, net.JoinHostPort(p.str("server"), strconv.Itoa(p.num("port")))
	if err := write(d, p, l); err != nil {
		return "", err
	}
	l.RawQuery = l.query.Encode()
	return labelled(l.String(), l.label), nil
}

func (d *dae) shadowsocks(p proxy, l *daeLink) error {
	cipher := p.str("cipher")
	if !slices.Contains(daeCiphers, cipher) {
		return unable("Shadowsocks 加密方式 %s", cipher)
	}
	if p.on("udp-over-tcp") {
		d.skip("UDP over TCP")
	}
	if !p.overTLS() {
		l.User = url.UserPassword(cipher, p.str("password"))
		plugin, err := d.plugin(p)
		l.set("plugin", plugin)
		return err
	}
	// As a plugin it would shake hands the way dae is told to for all nodes,
	// which versions 1 and 3 fail with for a browser.
	version, password, t, err := p.shadowTLS()
	switch {
	case err != nil:
		return err
	case version > 1 && password == "":
		return unable("没有密码的 ShadowTLS")
	}
	l.Scheme = "shadowtls"
	l.set("version", strconv.Itoa(version))
	l.set("password", password)
	l.set("sni", t.sni)
	l.set("allowInsecure", flag(t.insecure))
	l.set("inner-cipher", cipher)
	// There has to be one even for no encryption.
	l.set("inner-ss-pass", cmp.Or(p.str("password"), "none"))
	l.set("tlsImplementation", "tls")
	if version == 2 && t.fingerprint != "" {
		l.set("tlsImplementation", "utls")
		l.set("utlsImitate", lookalike(t.fingerprint))
	}
	return nil
}

func (d *dae) shadowsocksR(p proxy, l *daeLink) error {
	text := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	// The server goes without the brackets of IPv6.
	l.encoded(text(fmt.Sprintf("%s:%s:%s:%s:%s:%s/?obfsparam=%s&protoparam=%s&remarks=%s", l.Hostname(), l.Port(), p.str("protocol"), p.str("cipher"),
		p.str("obfs"), text(p.str("password")), text(p.str("obfs-param")), text(p.str("protocol-param")), text(l.label))))
	return nil
}

func (d *dae) trojan(p proxy, l *daeLink) error {
	t, err := d.security(p)
	if err != nil {
		return err
	}
	c, err := p.carrier()
	if err != nil {
		return err
	}
	l.User = url.User(p.str("password"))
	l.set("sni", cmp.Or(t.sni, l.Hostname()))
	l.set("allowInsecure", flag(t.insecure))
	l.set("type", c.kind)
	switch c.kind {
	case "":
	case "ws", "httpupgrade":
		// The others ask for the name in TLS, dae for the server's address.
		l.set("host", cmp.Or(c.host(), t.sni))
		l.set("path", c.path)
		d.passHeaders(c)
	case "grpc":
		l.set("serviceName", c.service)
	default:
		return unable("Trojan 的 %s 传输", c.kind)
	}
	return nil
}

func (d *dae) tuic(p proxy, l *daeLink) error {
	if err := p.tuic(); err != nil {
		return err
	}
	t, err := d.security(p)
	if err != nil {
		return err
	}
	l.User = url.UserPassword(p.str("uuid"), p.str("password"))
	l.set("sni", t.sni)
	l.set("allow_insecure", flag(t.insecure))
	l.set("disable_sni", flag(p.on("disable-sni")))
	l.set("alpn", cmp.Or(strings.Join(t.alpn, ","), "h3"))
	l.set("congestion_control", p.congestion())
	l.set("udp_relay_mode", p.str("udp-relay-mode"))
	return nil
}

func (d *dae) hysteria2(p proxy, l *daeLink) error {
	if p.sub("realm-opts").on("enable") {
		return unable("Hysteria2 的 Realm")
	}
	t, err := d.security(p.without("fingerprint"))
	if err != nil {
		return err
	}
	l.User = url.User(p.str("password"))
	if ports := p.str("ports"); ports != "" {
		l.Host = net.JoinHostPort(l.Hostname(), "") + ports
	}
	l.set("sni", t.sni)
	l.set("insecure", flag(t.insecure))
	l.set("pinSHA256", p.str("fingerprint"))
	if t.asksDNS() {
		return unable("从 DNS 查询 ECH 配置")
	}
	l.set("ech", t.echConfig)
	switch obfs := p.str("obfs"); obfs {
	case "":
	case "salamander":
		if len(p.str("obfs-password")) < 4 {
			// Everyone else fails too, but dae goes down with it.
			return lacking("Hysteria2 的混淆密码至少要有 4 个字符")
		}
		l.set("obfs", obfs)
		l.set("obfs-password", p.str("obfs-password"))
	default:
		return unable("Hysteria2 混淆方式 %s", obfs)
	}
	// It goes by both or by none.
	switch up, down := p.mbps("up"), p.mbps("down"); {
	case up > 0 && down > 0:
		l.set("upmbps", strconv.Itoa(up))
		l.set("downmbps", strconv.Itoa(down))
	case up > 0 || down > 0:
		d.skip("只有一个方向的速度（up 或 down）")
	}
	return nil
}

func (d *dae) anytls(p proxy, l *daeLink) error {
	t, err := d.security(p)
	if err != nil {
		return err
	}
	l.User = url.User(p.str("password"))
	l.set("sni", t.sni)
	l.set("insecure", flag(t.insecure))
	return nil
}

func (d *dae) naive(p proxy, l *daeLink) error {
	switch p.str("protocol") {
	case "quic":
		return unable("NaiveProxy 的 QUIC 模式")
	case "http":
		return unable("不使用 TLS 的 NaiveProxy")
	}
	t, err := d.security(p)
	if err = cmp.Or(err, p.nameless(), p.refuse("ca", "NaiveProxy 的 CA 证书（ca）")); err != nil {
		return err
	}
	if p.set("extra-headers") {
		d.skip("NaiveProxy 的请求头（extra-headers）")
	}
	if p.on("udp") && p.on("udp-over-tcp") {
		d.skip("NaiveProxy 的 UDP（udp-over-tcp）")
	}
	l.Scheme = "naive+https"
	if p.str("username") != "" {
		l.User = url.UserPassword(p.str("username"), p.str("password"))
	}
	l.set("sni", t.sni)
	l.set("allowInsecure", flag(t.insecure))
	return nil
}

// plain writes a SOCKS5 or HTTP proxy.
func (d *dae) plain(p proxy, l *daeLink) error {
	if p.str("username") != "" {
		l.User = url.UserPassword(p.str("username"), p.str("password"))
	}
	if p.set("headers") {
		d.skip("HTTP 代理的请求头")
	}
	if !p.on("tls") {
		return nil
	}
	if p.str("type") == "socks5" {
		return unable("使用 TLS 的 SOCKS5")
	}
	t, err := d.security(p)
	if err != nil {
		return err
	}
	l.Scheme = "https"
	l.set("sni", cmp.Or(t.sni, l.Hostname()))
	// Skipping all checks does not reach these on its own.
	l.set("allowInsecure", flag(t.insecure || d.insecure))
	return nil
}

// v2ray writes a VMess or VLESS node, which have the same transports.
func (d *dae) v2ray(p proxy, l *daeLink) error {
	typ := p.str("type")
	t, err := d.security(p)
	if err != nil {
		return err
	}
	c, err := p.carrier()
	if err != nil {
		return err
	}
	security, sni := "none", ""
	if t.on {
		security, sni = "tls", cmp.Or(serverName(t, c, typ), l.Hostname())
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
			return unable("不使用 TLS 的 %s 传输", c.kind)
		}
		if c.kind == "h2" && d.says("tls_implementation") == "utls" {
			return lacking("dae 选择 uTLS 后不能使用 h2 传输")
		}
		if c.kind == "grpc" {
			c.path = c.service
		}
	}
	if t.publicKey != "" {
		switch {
		case typ == "vmess":
			return unable("VMess 的 REALITY")
		case c.kind != "":
			return unable("REALITY 配合 %s 传输", c.kind)
		}
		security = "reality"
	}
	if typ == "vmess" {
		if p.num("alterId") > 0 {
			return unable("VMess 的旧式认证（alterId 大于 0）")
		}
		info := map[string]any{"v": "2", "ps": l.label, "add": l.Hostname(), "port": l.Port(), "id": userID(p.str("uuid")), "aid": "0",
			"net": network, "type": header, "host": c.host(), "path": c.path, "tls": map[bool]string{true: security}[t.on], "sni": sni,
			"alpn": strings.Join(t.alpn, ",")}
		if t.insecure {
			info["allowInsecure"] = true
		}
		b, err := json.Marshal(info)
		l.encoded(base64.StdEncoding.EncodeToString(b))
		return err
	}
	if t.insecure && !d.insecure {
		return lacking("dae 不能单独为 VLESS 节点跳过证书验证。需要时可以在 dae 的设置里跳过所有证书验证（allow_insecure）")
	}
	if p.set("encryption") {
		return unable("VLESS 加密（encryption）")
	}
	l.User = url.User(userID(p.str("uuid")))
	l.set("type", network)
	l.set("security", security)
	l.set("sni", sni)
	l.set("host", c.host())
	l.set("flow", p.str("flow"))
	if header != "none" {
		l.set("headerType", header)
	}
	if c.kind == "grpc" {
		l.set("serviceName", c.service)
	} else {
		l.set("path", c.path)
	}
	l.set("alpn", strings.Join(t.alpn, ","))
	if security == "reality" {
		l.query.Set("pbk", t.publicKey)
		l.query.Set("sid", t.shortID)
		l.query.Set("fp", t.fingerprint)
	}
	return nil
}

// userID is the user of a VMess or VLESS node. It can be any text, and every
// client makes the same UUID of that, but dae with the escapes of a link in it.
func userID(text string) string {
	id, err := uuid.Parse(text)
	if err != nil {
		sum := sha1.Sum(append(make([]byte, len(id)), text...))
		copy(id[:], sum[:])
		id[6], id[8] = id[6]&0x0f|0x50, id[8]&0x3f|0x80
	}
	return id.String()
}

// Links of the first types say what to speak over TLS. The others speak the
// one thing dae knows.
var (
	withALPN  = []string{"vmess", "vless", "tuic"}
	usualALPN = map[string]string{"hysteria2": "h3"}
)

// security is the TLS side of a node, as far as dae has it.
func (d *dae) security(p proxy) (security, error) {
	t, err := p.security()
	switch {
	case err != nil:
	case t.certificate != "" || t.key != "":
		err = unable("客户端证书")
	case t.ech && p.str("type") != "hysteria2":
		err = unable("%s 的 ECH", node.TypeName(p.str("type")))
	case t.publicKey != "" && p.str("type") == "trojan":
		err = unable("Trojan 的 REALITY")
	case len(t.alpn) > 0 && !slices.Contains(withALPN, p.str("type")) && strings.Join(t.alpn, ",") != usualALPN[p.str("type")]:
		d.skip("ALPN（alpn）")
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
	if _, said := p.Node["udp"]; said && !p.on("udp") && p.str("type") != "naive" {
		d.skip("关闭 UDP（udp: false）")
	}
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
	byName := proxiesOf(d.plan)
	lost := d.refused()
	var plain []string
	// What dae cannot write is gone from the names, which may be all that
	// told two apart.
	labels := node.Names{}
	for _, n := range d.plan.Nodes {
		name := node.Str(n["name"])
		label := labels.Own(quotable(name))
		way, err := d.way(proxy{n}, byName)
		if err == nil && len(way) == 0 {
			d.straights[name] = true
			continue
		}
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
		// What is behind another node is found from there, and keeps to one
		// port.
		first := way[len(way)-1]
		if hosts := first.hosts(); len(hosts) > 0 {
			d.hosts[name] = hosts[0]
		}
		if first.str("ports") != "" {
			least, _ := first.hops()
			d.hops[cmp.Or(least, usualHop)]++
		}
		d.order = append(d.order, name)
		d.links = append(d.links, link)
	}
	lost.report("", "个节点")
	if len(plain) > 0 && len(d.browsers) > 0 && d.says("tls_implementation") == "" {
		clear(d.browsers)
		d.changed("dae 只能让所有节点一起模仿浏览器（client-fingerprint），而有的节点这样会连不上，因此没有模仿。需要时可以在 dae 的设置里选择 uTLS。会连不上的有 "+counted(plain, "个节点"), "proxies")
	}
	if len(d.browsers) > 1 && d.says("utls_imitate") == "" {
		d.changed("dae 只能让所有节点模仿同一个浏览器（client-fingerprint），已选用最多节点使用的 "+majority(d.browsers), "proxies")
	}
	if len(d.hops) > 1 && d.says("udphop_interval") == "" {
		d.changed("dae 所有节点使用同一个端口跳跃间隔（hop-interval），已选用最多节点使用的 "+strconv.Itoa(majority(d.hops))+" 秒", "proxies")
	}
	if len(d.skipped) > 0 {
		d.changed("dae 没有这些节点设置，已忽略："+strings.Join(d.skipped, "、"), "proxies")
	}
	if len(d.links) == 0 && len(d.straights) < len(d.plan.Nodes) {
		return errNoNodes
	}
	return nil
}

// usualHop is how many seconds clients stay on a port unless a node says so.
const usualHop = 30

// majority is what most nodes want where dae has one setting for all of them.
func majority[T cmp.Ordered](wanted map[T]int) (value T) {
	for _, v := range slices.Sorted(maps.Keys(wanted)) {
		if wanted[v] > wanted[value] {
			value = v
		}
	}
	return value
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
// Nodes that connect directly are no part of it, so there may be none. A group
// on the way stands for the first of its members that dae can go through.
func (d *dae) way(p proxy, nodes proxies) ([]proxy, error) {
	// path has the nodes so far, and hop is what the last one connects through.
	var next func(path []proxy, hop string) ([]proxy, error)
	grouped := false
	// What a node cannot go through once, it cannot go through again.
	failed := map[[2]string]error{}
	next = func(path []proxy, hop string) ([]proxy, error) {
		if straight(hop) {
			return path, nil
		}
		in := func(name string) bool {
			return slices.ContainsFunc(path, func(p proxy) bool { return p.str("name") == name })
		}
		var last proxy
		for _, p := range path {
			if p.str("type") != "direct" {
				last = p
			}
		}
		key := [2]string{last.str("name"), hop}
		if err := failed[key]; err != nil {
			return nil, err
		}
		loop := lacking("前置代理互相引用")
		// This holds while it is being looked into.
		failed[key] = loop
		found, err := []proxy(nil), lacking("前置代理在 dae 里不可用")
		if g := d.byName[hop]; g != nil {
			var first error
			for _, member := range g.ByChoice() {
				// Groups of all nodes have those on the way in them.
				if in(member) {
					continue
				}
				if found, err = next(path, member); err == nil {
					grouped = true
					break
				}
				first = cmp.Or(first, err)
			}
			if err != nil {
				err = cmp.Or(first, err)
			}
		} else if n, ok := nodes[hop]; ok && d.writable(n) {
			err = loop
			if !in(hop) {
				if err = nil; last.Node != nil && n.str("type") != "direct" {
					err = through(last, n)
				}
				if err == nil {
					found, err = next(append(slices.Clip(path), n), n.str("dialer-proxy"))
				}
			}
		}
		if failed[key] = err; err != nil {
			return nil, err
		}
		return found, nil
	}
	path, err := next([]proxy{p}, p.str("dialer-proxy"))
	if err != nil {
		return nil, err
	}
	if grouped {
		d.changed("dae 的链式代理只能经过固定的节点：前置代理是策略组的节点，会固定经过它的默认成员，默认成员不能用时经过组里下一个能用的", "proxies")
	}
	var way []proxy
	for _, p := range path {
		if p.str("type") == "direct" {
			d.pass(p)
		} else {
			way = append(way, p)
		}
	}
	return way, nil
}

// writable reports whether dae can have a node.
func (d *dae) writable(p proxy) bool {
	name := p.str("name")
	ok, known := d.fine[name]
	if !known {
		// What the link leaves out does not matter unless it is used.
		_, err := (&dae{own: d.own, insecure: d.insecure}).link(p, "")
		ok = err == nil || p.str("type") == "direct"
		d.fine[name] = ok
	}
	return ok
}

// chain is the link of a node with those of the nodes on its way.
func (d *dae) chain(way []proxy, label string) (string, error) {
	var links []string
	for i, p := range way {
		if i+1 < len(way) && p.str("ports") != "" {
			p = p.onePort()
			d.skip("经过前置代理的端口跳跃（ports）")
		}
		link, err := d.link(p, label)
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
	name, vision, fine := node.TypeName(typ), over == "vless" && hop.set("flow"), true
	switch {
	case over == "naive" && (typ == "hysteria2" || typ == "tuic"):
		// It only carries TCP.
		fine = false
	case typ == "anytls":
		fine = vision || hop.is2022() || slices.Contains([]string{"anytls", "socks5", "tuic", "hysteria2"}, over)
	case p.is2022():
		// The last three have no UDP at all.
		fine = vision || over == "anytls" || over == "http" || over == "naive" || hop.overTLS()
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
	return unable("经过 %s 节点连接%s", node.TypeName(over), profile.Spaced(name))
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
