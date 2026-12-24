package target

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/node"
)

// Nodes come in Mihomo's schema, checked and with values as node.Check leaves
// them. What the clients call differently is read here once, with Mihomo's
// defaults, for every target that is not Mihomo.

// proxy reads the settings of a node.
type proxy struct{ node.Node }

func (p proxy) str(key string) string { return strings.TrimSpace(node.Str(p.Node[key])) }
func (p proxy) num(key string) int    { return node.Int(p.Node[key]) }
func (p proxy) on(key string) bool    { return node.Bool(p.Node[key]) }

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
	pass   = "PASS"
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

var uuidText = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-?[0-9A-Fa-f]{4}){3}-?[0-9A-Fa-f]{12}$`)

// tuic fails for the TUIC nodes the clients do not take.
func (p proxy) tuic() error {
	if p.str("token") != "" {
		return unable("第 4 版 TUIC")
	}
	if !uuidText.MatchString(p.str("uuid")) {
		return lacking("TUIC 节点的用户 ID（uuid）格式有误")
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
	return client + " 不支持" + spaced(e.what)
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

// optionalTLS are the types that run without TLS unless told to.
var optionalTLS = []string{"vmess", "vless", "http", "socks5"}

func (p proxy) security() (security, error) {
	typ := p.str("type")
	s := security{on: !slices.Contains(optionalTLS, typ) || p.on("tls")}
	if !s.on {
		return s, nil
	}
	if err := p.refuse("fingerprint", "证书指纹（fingerprint）", "name-cert-verify", "指定证书名称（name-cert-verify）"); err != nil {
		return s, err
	}
	if err := p.refuse(disguises...); err != nil {
		return s, err
	}
	s.sni = p.str("sni")
	if typ == "vmess" || typ == "vless" {
		s.sni = p.str("servername")
	}
	s.insecure = p.on("skip-cert-verify")
	s.alpn = p.strs("alpn")
	s.fingerprint = browser(p.str("client-fingerprint"))
	s.certificate, s.key = p.str("certificate"), p.str("private-key")
	if typ == "vmess" || typ == "vless" || typ == "trojan" {
		r := p.sub("reality-opts")
		s.publicKey, s.shortID = r.str("public-key"), r.str("short-id")
	}
	// REALITY has no use for it.
	if e := p.sub("ech-opts"); e.on("enable") && s.publicKey == "" {
		s.ech, s.echConfig, s.echName = true, e.str("config"), e.str("query-server-name")
	}
	return s, nil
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

// shadowTLS reads the ShadowTLS plugin of a Shadowsocks node.
func (p proxy) shadowTLS() (version int, password string, t security, err error) {
	o := p.sub("plugin-opts")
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
		c.headers = o.headers("headers")
		for k := range c.headers {
			if strings.EqualFold(k, "Host") {
				c.hosts = o.sub("headers").strs(k)
				delete(c.headers, k)
			}
		}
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
		// The size of early data may be a part of the path, as in Xray.
		if u, err := url.Parse(c.path); err == nil && u.Query().Get("ed") != "" {
			q := u.Query()
			if c.earlyData == 0 {
				c.earlyData, _ = strconv.Atoi(q.Get("ed"))
				c.earlyHeader = "Sec-WebSocket-Protocol"
			}
			q.Del("ed")
			u.RawQuery = q.Encode()
			c.path = u.String()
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

// mbps reads a bandwidth such as "100", "100 Mbps" or "12.5 MB/s" in
// megabits per second.
func mbps(text string) int {
	text = strings.TrimSpace(text)
	i := 0
	for i < len(text) && (text[i] >= '0' && text[i] <= '9' || text[i] == '.') {
		i++
	}
	n, err := strconv.ParseFloat(text[:i], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToLower(strings.TrimSpace(text[i:]))
	if strings.HasSuffix(unit, "/s") || strings.HasSuffix(unit, "ps") {
		// Capital B counts bytes.
		if strings.Contains(text[i:], "B") {
			n *= 8
		}
	}
	switch {
	case strings.HasPrefix(unit, "k"):
		n /= 1000
	case strings.HasPrefix(unit, "g"):
		n *= 1000
	case strings.HasPrefix(unit, "t"):
		n *= 1000 * 1000
	case strings.HasPrefix(unit, "b"):
		n /= 1000 * 1000
	}
	return max(1, int(n+0.5))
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
		reason = e.in(r.client)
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

// spaced puts a space in front of Latin text that follows Chinese.
func spaced(s string) string {
	if s != "" && s[0] < 0x80 {
		return " " + s
	}
	return s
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
