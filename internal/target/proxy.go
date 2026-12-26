package target

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
)

// Nodes come in Mihomo's schema, checked and with values as node.Check leaves
// them. What the clients call differently is read here once, with Mihomo's
// defaults, for every target that is not Mihomo.

// proxy reads the settings of a node.
type proxy struct{ node.Node }

func (p proxy) str(key string) string { return node.Str(p.Node[key]) }
func (p proxy) num(key string) int    { return node.Int(p.Node[key]) }
func (p proxy) on(key string) bool    { return node.Bool(p.Node[key]) }
func (p proxy) mbps(key string) int   { return node.Mbps(p.str(key)) }

// strs reads a list, or a single value.
func (p proxy) strs(key string) []string {
	list, ok := p.Node[key].([]any)
	if !ok {
		list = []any{p.Node[key]}
	}
	var out []string
	for _, item := range list {
		if s := node.Str(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (p proxy) sub(key string) proxy {
	m, _ := p.Node[key].(map[string]any)
	return proxy{m}
}

// peers are what a node connects to: itself, but for a WireGuard node that has
// several.
func (p proxy) peers() []proxy {
	list, _ := p.Node["peers"].([]any)
	if len(list) == 0 {
		return []proxy{p}
	}
	out := make([]proxy, len(list))
	for i, item := range list {
		m, _ := item.(map[string]any)
		out[i] = proxy{m}
	}
	return out
}

// joins reports whether a node is a network the device is in, with a DNS server
// of its own.
func (p proxy) joins() bool { return p.str("type") == "tailscale" || p.str("type") == "easytier" }

// hosts are the names to look up to reach a node. One with addresses has
// none.
func (p proxy) hosts() []string {
	var out []string
	add := func(host string) {
		if host != "" && !isAddress(host) {
			out = append(out, host)
		}
	}
	switch p.str("type") {
	case "tailscale":
		add(hostOf(cmp.Or(p.str("control-url"), "https://controlplane.tailscale.com")))
	case "easytier":
		for _, peer := range p.strs("peers") {
			add(hostOf(peer))
		}
	default:
		for _, peer := range p.peers() {
			add(peer.str("server"))
		}
	}
	return out
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func isAddress(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}

// headers reads HTTP headers. Mihomo sends any one of several values.
func (p proxy) headers(key string) map[string]string {
	out, h := map[string]string{}, p.sub(key)
	for k := range h.Node {
		if values := h.strs(k); len(values) > 0 {
			out[k] = values[0]
		}
	}
	return out
}

// set reports whether a setting is there and switched on.
func (p proxy) set(key string) bool {
	switch v := p.Node[key].(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case map[string]any:
		for _, key := range []string{"enable", "enabled"} {
			if on, said := v[key]; said && !node.Bool(on) {
				return false
			}
		}
		return len(v) > 0
	case []any:
		return len(v) > 0
	}
	return node.Int(p.Node[key]) != 0
}

// Builtin outbounds.
const (
	direct = "DIRECT"
	reject = "REJECT"
	pass   = profile.Pass
	global = "GLOBAL"
)

// canonical is the builtin outbound that does what one of the others does.
// Any other name stays as it is.
func canonical(name string) string {
	switch name {
	case "COMPATIBLE":
		return direct
	case "REJECT-DROP":
		return reject
	case "PASS-RULE":
		return pass
	}
	return name
}

// straight reports whether what is reached through an outbound is reached
// without a proxy.
func straight(outbound string) bool { return outbound == "" || canonical(outbound) == direct }

// proxies are the nodes of a profile by their names.
type proxies map[string]proxy

func proxiesOf(p *profile.Plan) proxies {
	out := make(proxies, len(p.Nodes))
	for _, n := range p.Nodes {
		out[node.Str(n["name"])] = proxy{n}
	}
	return out
}

// past follows an outbound over nodes that only connect directly, be it
// through another one, to what is behind them. It stops at those with
// settings a client cannot do without, if it says so.
func (list proxies) past(outbound string, stop func(proxy) bool) string {
	// A way over all of them is the longest there is.
	for range list {
		p := list[outbound]
		if p.str("type") != "direct" || stop != nil && stop(p) {
			break
		}
		outbound = p.str("dialer-proxy")
	}
	return outbound
}

// packets is how a VMess or VLESS node carries UDP, which takes three
// settings in Mihomo.
func (p proxy) packets() string {
	vless, said := p.str("type") == "vless", p.str("packet-encoding")
	addresses := said == "packetaddr" || said == "packet"
	switch {
	case !vless && p.str("type") != "vmess":
		return ""
	case vless && addresses:
		return "packetaddr"
	case p.on("xudp"), !vless && said == "xudp", vless && !p.on("packet-addr"):
		return "xudp"
	case addresses, p.on("packet-addr"):
		return "packetaddr"
	}
	return ""
}

// congestion is how a TUIC node avoids congestion. Mihomo takes what it does
// not know for nothing.
func (p proxy) congestion() string {
	switch way := strings.ReplaceAll(p.str("congestion-controller"), "-", "_"); way {
	case "cubic", "new_reno", "bbr":
		return way
	case "bbr_meta_v1", "bbr_meta_v2":
		return "bbr"
	}
	return ""
}

// tuic fails for the TUIC nodes the clients do not take.
func (p proxy) tuic() error {
	if p.str("token") != "" {
		return unable("第 4 版 TUIC")
	}
	return nil
}

// errUnable is why a client has to go without something.
type errUnable struct {
	// what the client has no counterpart for, or the whole reason.
	what  string
	whole bool
}

func (e errUnable) Error() string { return e.what }

// in puts the reason into a sentence about a client.
func (e errUnable) in(client string) string {
	if e.whole {
		return e.what
	}
	return client + " 不支持" + profile.Spaced(e.what)
}

// unable names what a client has no counterpart for.
func unable(what string, a ...any) error { return errUnable{what: fmt.Sprintf(what, a...)} }

// lacking gives any other reason.
func lacking(reason string, a ...any) error {
	return errUnable{what: fmt.Sprintf(reason, a...), whole: true}
}

// refuse fails for the first of the settings a node has, which are pairs of
// a key and what it is called.
func (p proxy) refuse(settings ...string) error {
	for i := 0; i+1 < len(settings); i += 2 {
		if p.set(settings[i]) {
			return unable("%s", settings[i+1])
		}
	}
	return nil
}

// disguises are the TLS camouflages only Mihomo has.
var disguises = []string{"shadow-tls-opts", "ShadowTLS", "restls-opts", "Restls", "jls-opts", "JLS", "tlsmirror-opts", "TLSMirror",
	"ss-opts", "Trojan-Go 的 Shadowsocks 加密"}

// security is the TLS side of a node.
type security struct {
	on       bool
	sni      string
	insecure bool
	alpn     []string
	// fingerprint is the browser to imitate.
	fingerprint string
	// publicKey and shortID turn TLS into REALITY.
	publicKey, shortID string
	// ech switches Encrypted Client Hello on, with a config in Base64 or
	// one looked up in DNS for echName.
	ech                bool
	echConfig, echName string
	// certificate and key are the client's own, as PEM or a path.
	certificate, key string
}

// asksDNS reports whether a client has to ask a DNS server how to encrypt its
// first message.
func (s security) asksDNS() bool { return s.ech && s.echConfig == "" }

// optionalTLS are the types that run without TLS unless told to.
var optionalTLS = []string{"vmess", "vless", "http", "socks5"}

func (p proxy) security() (security, error) {
	typ := p.str("type")
	s := security{on: !slices.Contains(optionalTLS, typ) || p.on("tls")}
	if !s.on {
		return s, nil
	}
	if err := p.refuse(disguises...); err != nil {
		return s, err
	}
	s.sni = p.str("sni")
	if typ == "vmess" || typ == "vless" {
		s.sni = p.str("servername")
	}
	s.alpn = p.strs("alpn")
	s.fingerprint = browser(p.str("client-fingerprint"))
	if r := p.sub("reality-opts"); r.set("public-key") && (typ == "vmess" || typ == "vless" || typ == "trojan") {
		// It knows its server by the key, and has no use for the rest.
		s.publicKey, s.shortID = r.str("public-key"), r.str("short-id")
		return s, nil
	}
	s.insecure = p.on("skip-cert-verify")
	if e := p.sub("ech-opts"); e.on("enable") {
		s.ech, s.echConfig, s.echName = true, e.str("config"), e.str("query-server-name")
	}
	if typ == "naive" {
		// It has a browser do all that, without certificates of its own or pins.
		return s, nil
	}
	s.certificate, s.key = p.str("certificate"), p.str("private-key")
	return s, p.refuse("fingerprint", "证书指纹（fingerprint）", "name-cert-verify", "指定证书名称（name-cert-verify）")
}

// naiveVerifies is a note on NaiveProxy nodes.
const naiveVerifies = "NaiveProxy 节点不能跳过证书验证（skip-cert-verify），服务器的证书无效时会连不上。自签名的证书可以写进节点的 ca"

// nameless fails for a NaiveProxy node that has a password alone, which only
// Mihomo sends.
func (p proxy) nameless() error {
	if p.str("username") == "" && p.str("password") != "" {
		return unable("只有密码、没有用户名的 NaiveProxy")
	}
	return nil
}

// browsers are the fingerprints all clients know.
var browsers = strings.Fields("chrome firefox safari ios android edge 360 qq randomized random")

// browser is a fingerprint by the name every client knows it by, so without
// the version of chrome120. Names nobody knows are none: Mihomo passes over
// them, but others refuse the file.
func browser(name string) string {
	for _, b := range browsers {
		if strings.HasPrefix(strings.ToLower(name), b) {
			return b
		}
	}
	return ""
}

// plugged gives the plugin a Shadowsocks or Snell node hides behind, and its
// options.
func (p proxy) plugged() (name string, o proxy) {
	if p.str("type") == "snell" {
		o = p.sub("obfs-opts")
		return o.str("mode"), o
	}
	return p.str("plugin"), p.sub("plugin-opts")
}

// hops is how many seconds a node stays on one of its ports, at least and at
// most, if these differ; 0 leaves it to the client. Mihomo makes five of less
// than that, with which the others never connect.
func (p proxy) hops() (least, most int) {
	low, high, _ := strings.Cut(p.str("hop-interval"), "-")
	least, _ = strconv.Atoi(low)
	if most, _ = strconv.Atoi(high); least > 0 || most > 0 {
		least = max(cmp.Or(least, 30), 5)
	}
	if most <= least {
		most = 0
	}
	return least, most
}

// overTLS reports whether a node hides behind ShadowTLS.
func (p proxy) overTLS() bool { name, _ := p.plugged(); return name == "shadow-tls" }

// shadowTLS reads the ShadowTLS a node hides behind.
func (p proxy) shadowTLS() (version int, password string, t security, err error) {
	_, o := p.plugged()
	if err = o.refuse("fingerprint", "ShadowTLS 的证书指纹", "name-cert-verify", "ShadowTLS 的指定证书名称",
		"certificate", "ShadowTLS 的客户端证书"); err != nil {
		return 0, "", security{}, err
	}
	version = cmp.Or(o.num("version"), 2)
	t = security{on: true, sni: o.str("host"), insecure: o.on("skip-cert-verify"), alpn: o.strs("alpn")}
	if version > 1 {
		// Version 1 only works with TLS 1.2, and browsers ask for 1.3.
		t.fingerprint = browser(p.str("client-fingerprint"))
	}
	return version, o.str("password"), t, nil
}

// carrier is how a node carries its stream.
type carrier struct {
	// kind is "", "ws", "httpupgrade", "http", "h2" or "grpc".
	kind string
	path string
	// hosts are the Host headers, headers the others.
	hosts       []string
	headers     map[string]string
	method      string
	service     string
	earlyData   int
	earlyHeader string
}

func (c carrier) host() string {
	if len(c.hosts) > 0 {
		return c.hosts[0]
	}
	return ""
}

func (p proxy) carrier() (carrier, error) {
	c := carrier{kind: p.str("network")}
	take := func(o proxy) {
		c.headers, c.hosts = o.headers("headers"), o.sub("headers").strs("Host")
		delete(c.headers, "Host")
	}
	switch c.kind {
	case "", "tcp":
		c.kind = ""
	case "ws":
		o := p.sub("ws-opts")
		c.path, c.earlyData, c.earlyHeader = o.str("path"), o.num("max-early-data"), o.str("early-data-header-name")
		take(o)
		if o.on("v2ray-http-upgrade") {
			c.kind = "httpupgrade"
		}
		// The size of early data may be a part of the path, as in Xray, and
		// counts more there.
		if u, err := url.Parse(c.path); err == nil {
			q := u.Query()
			if size, err := strconv.Atoi(q.Get("ed")); err == nil {
				c.earlyData, c.earlyHeader = size, "Sec-WebSocket-Protocol"
				q.Del("ed")
				u.RawQuery = q.Encode()
				c.path = u.String()
			}
		}
	case "http":
		o := p.sub("http-opts")
		if paths := o.strs("path"); len(paths) > 0 {
			c.path = paths[0]
		}
		c.method = o.str("method")
		take(o)
	case "h2":
		o := p.sub("h2-opts")
		c.path, c.hosts = o.str("path"), o.strs("host")
	case "grpc":
		c.service = cmp.Or(p.sub("grpc-opts").str("grpc-service-name"), "GunService")
		if path, whole := strings.CutPrefix(c.service, "/"); whole {
			// The others only take the name and make the path of it.
			name, ok := strings.CutSuffix(path, "/Tun")
			if !ok || strings.Contains(name, "/") {
				return c, unable("自定义的 gRPC 路径")
			}
			c.service = name
		}
	default:
		return c, unable("%s 传输", c.kind)
	}
	path, _, _ := strings.Cut(c.path, "?")
	if _, err := url.PathUnescape(path); err != nil {
		return c, lacking("传输路径不是有效的网址路径")
	}
	return c, nil
}

// serverName is the name TLS asks for: that of the node, the host of its
// WebSocket or HTTP upgrade, or "" for the server's address.
func serverName(s security, c carrier, typ string) string {
	if s.sni == "" && (c.kind == "ws" || c.kind == "httpupgrade") && (typ == "vmess" || typ == "vless") {
		return c.host()
	}
	return s.sni
}

// refused collects what a client has to go without, by reason.
type refused struct {
	*notes
	reasons []string
	names   map[string][]string
	paths   map[string][]any
}

func (n *notes) refused() *refused {
	return &refused{notes: n, names: map[string][]string{}, paths: map[string][]any{}}
}

func (r *refused) add(name string, err error, path ...any) {
	reason := err.Error()
	if e, ok := errors.AsType[errUnable](err); ok {
		reason = e.in(r.target.ID)
	}
	if len(r.names[reason]) == 0 {
		r.reasons = append(r.reasons, reason)
		r.paths[reason] = path
	}
	r.names[reason] = append(r.names[reason], name)
}

// report notes each reason once, with the first few names. The place says
// where, if that is not plain from the names.
func (r *refused) report(place, unit string) {
	for _, reason := range r.reasons {
		r.lost(fmt.Sprintf("%s%s，已去掉 %s", place, reason, counted(r.names[reason], unit)), r.paths[reason]...)
	}
}

// counted names a few things and says how many there are.
func counted(names []string, unit string) string {
	const most = 3
	text := strings.Join(names[:min(len(names), most)], "、")
	if len(names) > most {
		text += " 等"
	}
	return fmt.Sprintf("%d %s：%s", len(names), unit, text)
}

var errNoNodes = errors.New("没有可用的节点")
