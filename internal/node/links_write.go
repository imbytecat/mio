package node

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Links are how nodes get to apps that do not read the configs of Mihomo. No link
// has a place for everything a node can have, so whatever is written is read
// again: a link to another node would be worse than none.

// linkWriters write the links of each type the way most apps do.
var linkWriters = map[string]func(n Node) string{
	"ss": writeSS, "ssr": writeSSR, "vmess": writeVMess, "vless": writeVLESS, "trojan": writeTrojan, "hysteria": writeHysteria,
	"hysteria2": writeHysteria2, "tuic": writeTUIC, "anytls": writeAnyTLS, "naive": writeNaive, "socks5": writeSOCKS, "http": writeHTTP,
	"mieru": writeMieru, "wireguard": writeWireGuard,
}

// Link writes a node as a link; ok is false for one that no link says all of.
func Link(n Node) (link string, ok bool) {
	write := linkWriters[Str(n["type"])]
	if write == nil || Str(n["dialer-proxy"]) != "" {
		return "", false
	}
	link = write(n)
	read, err := parseLink(splitLink(link))
	if err != nil || len(read) != 1 {
		return "", false
	}
	same, err := usable(read[0])
	return link, err == nil && reflect.DeepEqual(essence(n), essence(same))
}

// tuning are the settings that are up to whoever uses a node: its server takes
// whatever they say.
var tuning = setOf(`name tfo mptcp interface-name routing-mark ip-version smux udp client-fingerprint udp-over-tcp-version
	xudp packet-addr packet-encoding global-padding authenticated-length
	max-early-data early-data-header-name v2ray-http-upgrade-fast-open
	grpc-user-agent ping-interval max-connections min-streams max-streams
	uplink-capacity downlink-capacity congestion write-buffer read-buffer
	client-metadata idle-session-check-interval idle-session-timeout min-idle-session disable-reuse
	insecure-concurrency idle-timeout tunnel-timeout
	recv-window-conn recv-window disable-mtu-discovery fast-open hop-interval handshake-timeout cwnd bbr-profile udp-mtu
	initial-stream-receive-window max-stream-receive-window initial-connection-receive-window max-connection-receive-window
	heartbeat-interval reduce-rtt request-timeout max-udp-relay-packet-size max-open-streams max-datagram-frame-size
	workers refresh-server-ip-interval remote-dns-resolve ip-stack max-receive-buffer-per-stream`)

// setOf has the words of a list, for one that is looked up all the time.
func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for word := range strings.FieldsSeq(words) {
		set[word] = true
	}
	return set
}

// carriers are the settings of what can carry a stream.
const carriers = "ws-opts http-opts h2-opts grpc-opts xhttp-opts mkcp-opts mekya-opts"

// essence is what a server gets to see of a node, written the same way for nodes
// that are the same to it.
func essence(n Node) Node {
	out, _ := lean(n).(map[string]any)
	typ, network := Str(out["type"]), Str(out["network"])
	style := tlsStyles[typ]
	switch {
	case style.flag && !Bool(n["tls"]):
		for word := range strings.FieldsSeq(certs + "servername sni alpn ech-opts reality-opts") {
			key, _, _ := strings.Cut(word, ":")
			key, _, _ = strings.Cut(key, "|")
			delete(out, key)
		}
	case style.sni != "":
		out[style.sni] = serverName(n)
	}
	if ech, ok := out["ech-opts"].(map[string]any); ok && !Bool(ech["enable"]) {
		delete(out, "ech-opts")
	}
	if out["ports"] != nil {
		delete(out, "port")
	}
	if network == "tcp" {
		delete(out, "network")
	}
	if typ == "hysteria" && out["protocol"] == "udp" {
		delete(out, "protocol")
	}
	for key := range strings.FieldsSeq(carriers) {
		if o, ok := out[key].(map[string]any); !ok || key != network+"-opts" {
			delete(out, key)
		} else if path, isText := o["path"].(string); isText {
			// What is behind it says how much to send early.
			if path, _ = earlyData(path); path == "/" {
				path = ""
			}
			if o["path"] = path; path == "" {
				delete(o, "path")
			}
		}
	}
	if network == "http" {
		_, _, host, path, _ := streamOf(n)
		out["http-opts"] = Node{"host": host, "path": cmp.Or(path, "/")}
	}
	return out
}

// lean is a value without tuning, and without what says nothing.
func lean(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := Node{}
	for key, value := range m {
		if value = lean(value); !isZero(value) && value != 0 && !tuning[key] {
			out[key] = value
		}
	}
	return out
}

// serverName is the one a node asks for over TLS.
func serverName(n Node) string {
	key := tlsStyles[Str(n["type"])].sni
	name := Str(n[key])
	if name == "" && key == "servername" && Str(n["network"]) == "ws" {
		name = headerHost(inner(n, "ws-opts"))
	}
	return cmp.Or(name, Str(n["server"]))
}

// inner is a mapping of a node, an empty one when it has none.
func inner(n Node, key string) Node {
	m, _ := n[key].(map[string]any)
	return m
}

// texts are those of a list.
func texts(v any) []string {
	var out []string
	list, _ := items(v)
	for _, item := range list {
		out = append(out, Str(item))
	}
	return out
}

func headerHost(o Node) string { return Str(inner(o, "headers")["Host"]) }

// says is what a link says: a setting and its value.
type says [][2]string

func (s *says) add(key, value string) {
	if value != "" {
		*s = append(*s, [2]string{key, value})
	}
}

// copy adds settings of a node, by a table like those of fields.copy: the key of
// the node, and after a > what the link calls it if that is another word.
func (s *says) copy(n Node, table string) {
	for word := range strings.FieldsSeq(table) {
		key, name, _ := strings.Cut(word, ">")
		if v := n[key]; !isZero(v) && v != 0 {
			s.add(cmp.Or(name, key), Str(v))
		}
	}
}

// escape has a text mean nothing to those who take a link apart. Not all of them
// read + as a space.
func escape(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }

// linkTo puts a link together. user is written as it is.
func linkTo(scheme, user string, n Node, s says) string {
	out := scheme + "://"
	if user != "" {
		out += user + "@"
	}
	port := Str(n["port"])
	if port == "" {
		// The first of those it hops between.
		port = strings.FieldsFunc(Str(n["ports"])+",", func(r rune) bool { return r == ',' || r == '-' || r == ' ' })[0]
	}
	out += net.JoinHostPort(Str(n["server"]), port)
	for i, setting := range s {
		out += map[bool]string{true: "?", false: "&"}[i == 0] + setting[0] + "=" + escape(setting[1])
	}
	return out + "#" + escape(Str(n["name"]))
}

// tlsOf is what links say of the TLS of a node, and in one word. host is the one
// it asks for besides, which others would ask for with TLS as well.
func tlsOf(n Node, host string) (how string, s says) {
	style := tlsStyles[Str(n["type"])]
	if style.flag && !Bool(n["tls"]) {
		return "none", nil
	}
	how = "tls"
	if name := serverName(n); style.sni != "" && (name != Str(n["server"]) || host != "") {
		s.add("sni", name)
	}
	s.copy(n, "client-fingerprint>fp")
	s.add("alpn", strings.Join(texts(n["alpn"]), ","))
	if reality := inner(n, "reality-opts"); reality != nil {
		how = "reality"
		s.copy(reality, "public-key>pbk short-id>sid")
		if Bool(reality[MLKEM]) {
			s.add(MLKEM, "1")
		}
	}
	if Bool(n["skip-cert-verify"]) {
		// Apps have two names for it.
		s.add("insecure", "1")
		s.add("allowInsecure", "1")
	}
	s.copy(n, "fingerprint>pcs name-cert-verify>vcn")
	if ech := inner(n, "ech-opts"); Bool(ech["enable"]) {
		s.copy(ech, "config>ech")
	}
	return how, s
}

// streamOf is what links say of what carries the stream of a node: what plain TCP
// pretends to be is its header.
func streamOf(n Node) (kind, header, host, path string, more says) {
	network := Str(n["network"])
	o := inner(n, network+"-opts")
	path, _ = o["path"].(string)
	switch network {
	case "ws":
		kind, host = "ws", headerHost(o)
		if Bool(o["v2ray-http-upgrade"]) {
			kind = "httpupgrade"
		} else if size := Int(o["max-early-data"]); size > 0 && Str(o["early-data-header-name"]) == earlyHeader {
			path, _ = earlyData(path)
			path += map[bool]string{true: "&", false: "?"}[strings.Contains(path, "?")] + "ed=" + strconv.Itoa(size)
		}
	case "http":
		kind, header = "tcp", "http"
		host = strings.Join(texts(inner(o, "headers")["Host"]), ",")
		if paths := texts(o["path"]); len(paths) > 0 {
			path = paths[0]
		}
	case "h2":
		kind, host = "http", strings.Join(texts(o["host"]), ",")
	case "grpc":
		kind, header = "grpc", "gun"
		path = Str(o["grpc-service-name"])
	case "xhttp":
		kind, host = "xhttp", Str(o["host"])
		more.copy(o, "mode")
		more.add("extra", xhttpExtraOf(o))
	case "mkcp":
		kind, header, path = "kcp", cmp.Or(Str(o["header"]), "none"), Str(o["seed"])
		more.copy(o, "mtu tti")
	default:
		kind = cmp.Or(network, "tcp")
	}
	return kind, header, host, path, more
}

// xhttpExtraOf writes what xhttpOptions reads, but for the other direction.
func xhttpExtraOf(o Node) string {
	extra := Node{}
	for name, key := range xhttpKeys {
		if v := o[key]; !isZero(v) {
			extra[name] = v
		}
	}
	if h := inner(o, "headers"); len(h) > 0 {
		extra["headers"] = h
	}
	reuse := Node{}
	for name, key := range xmuxKeys {
		if v := inner(o, "reuse-settings")[key]; !isZero(v) {
			reuse[name] = v
		}
	}
	if len(reuse) > 0 {
		extra["xmux"] = reuse
	}
	if len(extra) == 0 {
		return ""
	}
	return jsonText(extra)
}

// jsonText writes JSON the way apps do, without escapes nobody needs.
func jsonText(v any) string {
	var b strings.Builder
	to := json.NewEncoder(&b)
	to.SetEscapeHTML(false)
	_ = to.Encode(v)
	return strings.TrimSpace(b.String())
}

func writeSS(n Node) string {
	cipher, password := Str(n["cipher"]), Str(n["password"])
	user := base64.RawURLEncoding.EncodeToString([]byte(cipher + ":" + password))
	if ss2022Keys[cipher] > 0 {
		// The standard has these in plain text.
		user = cipher + ":" + escape(password)
	}
	var s says
	o, plugin := inner(n, "plugin-opts"), ""
	switch name := Str(n["plugin"]); name {
	case "obfs":
		plugin = pluginText("obfs-local", o, "mode>obfs host>obfs-host")
	case "v2ray-plugin":
		plugin = pluginText(name, o, "mode host path tls mux")
	case "shadow-tls":
		plugin = pluginText(name, o, "host password version")
	}
	s.add("plugin", plugin)
	if Bool(n["udp-over-tcp"]) {
		s.add("uot", "1")
	}
	return linkTo("ss", user, n, s)
}

// pluginText writes what pluginOptions reads.
func pluginText(name string, o Node, table string) string {
	var s says
	s.copy(o, table)
	if mux, ok := o["mux"].(bool); ok && !mux && name == "v2ray-plugin" {
		s.add("mux", "0")
	}
	for _, option := range s {
		value := strings.NewReplacer(`\`, `\\`, ";", `\;`).Replace(option[1])
		if name += ";" + option[0]; option[1] != "true" {
			name += "=" + value
		} else if option[0] == "mux" {
			name += "=1"
		}
	}
	return name
}

func writeSSR(n Node) string {
	b64 := base64.RawURLEncoding.EncodeToString
	var at []string
	for _, key := range []string{"server", "port", "protocol", "cipher", "obfs"} {
		at = append(at, Str(n[key]))
	}
	text := strings.Join(at, ":") + ":" + b64([]byte(Str(n["password"]))) + "/?remarks=" + b64([]byte(Str(n["name"])))
	for _, key := range []string{"obfs-param", "protocol-param"} {
		if v := Str(n[key]); v != "" {
			text += "&" + strings.NewReplacer("protocol", "proto", "-", "").Replace(key) + "=" + b64([]byte(v))
		}
	}
	return "ssr://" + b64([]byte(text))
}

// vmessText is the JSON in the links of v2rayN.
type vmessText struct {
	V           string `json:"v"`
	Name        string `json:"ps"`
	Server      string `json:"add"`
	Port        string `json:"port"`
	ID          string `json:"id"`
	AlterID     string `json:"aid"`
	Cipher      string `json:"scy"`
	Network     string `json:"net"`
	Header      string `json:"type"`
	Host        string `json:"host"`
	Path        string `json:"path"`
	TLS         string `json:"tls"`
	SNI         string `json:"sni"`
	ALPN        string `json:"alpn"`
	Fingerprint string `json:"fp"`
	Insecure    string `json:"insecure,omitempty"`
	// These only some apps know.
	Pin       string `json:"pcs,omitempty"`
	CertName  string `json:"vcn,omitempty"`
	ECH       string `json:"ech,omitempty"`
	PublicKey string `json:"pbk,omitempty"`
	ShortID   string `json:"sid,omitempty"`
	MLKEM     string `json:"support-x25519mlkem768,omitempty"`
	MTU       string `json:"mtu,omitempty"`
	TTI       string `json:"tti,omitempty"`
}

func writeVMess(n Node) string {
	t := vmessText{V: "2", Name: Str(n["name"]), Server: Str(n["server"]), Port: Str(n["port"]), ID: Str(n["uuid"]),
		AlterID: strconv.Itoa(Int(n["alterId"])), Cipher: cmp.Or(Str(n["cipher"]), "auto")}
	var more says
	t.Network, t.Header, t.Host, t.Path, more = streamOf(n)
	if t.Network == "http" {
		t.Network = "h2"
	}
	t.Header = cmp.Or(t.Header, "none")
	how, s := tlsOf(n, t.Host)
	if how != "none" {
		t.TLS = how
	}
	at := map[string]*string{"sni": &t.SNI, "alpn": &t.ALPN, "fp": &t.Fingerprint, "insecure": &t.Insecure, "pcs": &t.Pin, "vcn": &t.CertName,
		"ech": &t.ECH, "pbk": &t.PublicKey, "sid": &t.ShortID, MLKEM: &t.MLKEM, "mtu": &t.MTU, "tti": &t.TTI}
	for _, setting := range slices.Concat(s, more) {
		if to := at[setting[0]]; to != nil {
			*to = setting[1]
		}
	}
	return "vmess://" + base64.StdEncoding.EncodeToString([]byte(jsonText(t)))
}

// writeXray writes a link with the settings that Xray has for all of them.
func writeXray(scheme, user string, n Node, s says) string {
	kind, header, host, path, more := streamOf(n)
	how, tls := tlsOf(n, host)
	s.add("security", how)
	s = append(s, tls...)
	s.add("type", kind)
	switch kind {
	case "grpc":
		s.add("serviceName", path)
		s.add("mode", header)
	default:
		s.add("headerType", header)
		s.add("host", host)
		s.add("path", path)
	}
	return linkTo(scheme, user, n, append(s, more...))
}

func writeVLESS(n Node) string {
	var s says
	s.add("encryption", cmp.Or(Str(n["encryption"]), "none"))
	s.copy(n, "flow")
	if Bool(n["packet-addr"]) {
		s.add("packetEncoding", "packetaddr")
	}
	return writeXray("vless", escape(Str(n["uuid"])), n, s)
}

func writeTrojan(n Node) string {
	var s says
	if o := inner(n, "ss-opts"); Bool(o["enabled"]) {
		s.add("encryption", "ss;"+Str(o["method"])+":"+Str(o["password"]))
	}
	return writeXray("trojan", escape(Str(n["password"])), n, s)
}

func writeHysteria(n Node) string {
	_, s := tlsOf(n, "")
	for i := range s {
		if s[i][0] == "sni" {
			s[i][0] = "peer"
		}
	}
	s.copy(n, "protocol auth-str>auth ports>mport")
	for _, key := range []string{"up", "down"} {
		s.add(key+"mbps", strings.TrimSuffix(Str(n[key]), " Mbps"))
	}
	if obfs := Str(n["obfs"]); obfs != "" {
		s.add("obfs", "xplus")
		s.add("obfsParam", obfs)
	}
	return linkTo("hysteria", "", n, s)
}

func writeHysteria2(n Node) string {
	_, s := tlsOf(n, "")
	for i := range s {
		if s[i][0] == "pcs" {
			s[i][0] = "pinSHA256"
		}
	}
	s.copy(n, "obfs obfs-password obfs-min-packet-size>minPacketSize obfs-max-packet-size>maxPacketSize ports>mport")
	for _, key := range []string{"up", "down"} {
		s.add(key, strings.TrimSuffix(Str(n[key]), " Mbps"))
	}
	return linkTo("hysteria2", escape(Str(n["password"])), n, s)
}

func writeTUIC(n Node) string {
	_, s := tlsOf(n, "")
	if Bool(n["skip-cert-verify"]) {
		s.add("allow_insecure", "1")
	}
	s.copy(n, "congestion-controller>congestion_control udp-relay-mode>udp_relay_mode")
	if Bool(n["disable-sni"]) {
		s.add("disable_sni", "1")
	}
	user := escape(Str(n["token"]))
	if id := Str(n["uuid"]); id != "" {
		user = escape(id) + ":" + escape(Str(n["password"]))
	}
	return linkTo("tuic", user, n, s)
}

func writeAnyTLS(n Node) string {
	_, s := tlsOf(n, "")
	return linkTo("anytls", escape(Str(n["password"])), n, s)
}

func writeNaive(n Node) string {
	_, s := tlsOf(n, "")
	s.copy(n, "extra-headers ca>cert insecure-concurrency")
	scheme := "naive+https"
	if Str(n["protocol"]) == "quic" {
		scheme = "naive+quic"
	}
	return linkTo(scheme, login(n), n, s)
}

// login is who uses a node, in plain text.
func login(n Node) string {
	user, password := escape(Str(n["username"])), escape(Str(n["password"]))
	if password != "" {
		user += ":" + password
	}
	return user
}

func writeSOCKS(n Node) string {
	how, s := tlsOf(n, "")
	if how == "tls" {
		s.add("tls", "1")
	}
	user := ""
	if name, password := Str(n["username"]), Str(n["password"]); name != "" || password != "" {
		user = base64.RawURLEncoding.EncodeToString([]byte(name + ":" + password))
	}
	return linkTo("socks", user, n, s)
}

func writeHTTP(n Node) string {
	how, s := tlsOf(n, "")
	return linkTo(map[bool]string{true: "https", false: "http"}[how == "tls"], login(n), n, s)
}

func writeMieru(n Node) string {
	var s says
	s.add("profile", Str(n["name"]))
	s.add("port", cmp.Or(Str(n["port-range"]), Str(n["port"])))
	s.copy(n, "transport>protocol multiplexing handshake-mode traffic-pattern")
	host := Str(n["server"])
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	out := "mierus://" + escape(Str(n["username"])) + ":" + escape(Str(n["password"])) + "@" + host
	for i, setting := range s {
		out += map[bool]string{true: "?", false: "&"}[i == 0] + setting[0] + "=" + escape(setting[1])
	}
	return out + "#" + escape(Str(n["name"]))
}

func writeWireGuard(n Node) string {
	var s says
	s.copy(n, "public-key>publickey pre-shared-key>presharedkey")
	s.add("reserved", strings.Join(texts(n["reserved"]), ","))
	var own []string
	for _, a := range []string{Str(n["ip"]), Str(n["ipv6"])} {
		if a != "" && !strings.Contains(a, "/") {
			a += map[bool]string{true: "/128", false: "/32"}[strings.Contains(a, ":")]
		}
		if a != "" {
			own = append(own, a)
		}
	}
	s.add("address", strings.Join(own, ","))
	s.add("allowedips", strings.Join(texts(n["allowed-ips"]), ","))
	s.add("dns", strings.Join(texts(n["dns"]), ","))
	s.copy(n, "mtu persistent-keepalive>keepalive")
	return linkTo("wireguard", escape(Str(n["private-key"])), n, s)
}
