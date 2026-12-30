package node

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Share links have no common standard. Most look like
// `scheme://user@host:port?settings#name`, and every app adds settings of its
// own. One nobody here knows is left out; one that is known and cannot be
// followed keeps the node out, with the reason.

// linkReaders read the links of each scheme.
var linkReaders = map[string]func(link) (Node, error){
	"ss":              ssLink,
	"ssr":             ssrLink,
	"vmess":           vmessLink,
	"vless":           vlessLink,
	"trojan":          trojanLink,
	"trojan-go":       trojanLink,
	"hysteria":        hysteriaLink,
	"hysteria2":       hysteria2Link,
	"hy2":             hysteria2Link,
	"hysteria2+realm": hysteria2Link,
	"hy2+realm":       hysteria2Link,
	"tuic":            tuicLink,
	"anytls":          anytlsLink,
	"naive":           naiveLink,
	"naive+https":     naiveLink,
	"naive+quic":      naiveLink,
	"socks":           socksLink,
	"socks5":          socksLink,
	"socks5h":         socksLink,
	"http":            httpLink,
	"https":           httpLink,
	"wireguard":       wireguardLink,
	"wg":              wireguardLink,
}

// errAddress is for what looks like a link and is no node at all, as opposed
// to a node that cannot be used.
var errAddress = errors.New(notProxy)

// parseLink reads one share link. Only those of mieru can hold several nodes.
func parseLink(l link) ([]Node, error) {
	if l.scheme == "mierus" {
		return mieruLink(l)
	}
	if read, ok := linkReaders[l.scheme]; ok {
		return one(read(l))
	}
	return nil, errors.New("不支持 " + l.scheme + ":// 链接")
}

// link is a share link taken apart. Apps do not agree on what needs escaping,
// so nothing here insists on a valid URL.
type link struct {
	scheme string
	// body is everything before the settings, as written.
	body             string
	user, host, port string
	path             string
	// plain says the address came out of Base64, where nothing is escaped.
	plain bool
	name  string
	// settings have keys in lower case with - for _, as apps differ in both.
	settings *fields
	// all has every value of a setting that can be there more than once.
	all map[string][]string
}

func splitLink(line string) link {
	scheme, rest, _ := strings.Cut(line, "://")
	rest, name, _ := strings.Cut(rest, "#")
	body, query, _ := strings.Cut(rest, "?")
	l := link{scheme: strings.ToLower(scheme), body: body, name: unescape(name)}
	l.address(body)
	l.query(query)
	if l.name == "" {
		l.name = l.settings.str("remarks", "remark")
	}
	return l
}

// address reads `user@host:port/path`.
func (l *link) address(s string) {
	if user, rest, ok := strings.CutLast(s, "@"); ok {
		l.user, s = user, rest
	}
	s, l.path, _ = strings.Cut(s, "/")
	l.host, l.port = s, ""
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "]") {
		l.host, l.port = s[:i], s[i+1:]
	}
	l.host = stripBrackets(l.text(l.host))
}

// base64Settings are the ones apps like to leave unescaped. A + is one in
// their Base64, and a space in all others.
var base64Settings = []string{"pcs", "pinsha256", "hpkp", "ech", "reserved", "publickey", "public-key", "peer-public-key",
	"privatekey", "private-key", "presharedkey", "preshared-key", "pre-shared-key"}

// query reads `key=value&key=value`.
func (l *link) query(s string) {
	first := map[string]any{}
	l.all = map[string][]string{}
	for part := range strings.SplitSeq(s, "&") {
		k, v, _ := strings.Cut(part, "=")
		if k = settingKey(unescape(k)); k == "" {
			continue
		}
		if !slices.Contains(base64Settings, k) {
			v = strings.ReplaceAll(v, "+", " ")
		}
		v = unescape(v)
		if len(l.all[k]) == 0 {
			first[k] = v
		}
		l.all[k] = append(l.all[k], v)
	}
	l.settings = newFields(first)
}

func settingKey(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "_", "-")
}

// unescape resolves %XX. What is no escape stays as it is.
func unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// text resolves the escapes in a part of the address.
func (l link) text(s string) string {
	if l.plain {
		return s
	}
	return unescape(s)
}

// unwrap resolves an address in Base64: all of `user@host:port`, as the first
// links of Shadowsocks and those of Shadowrocket have it, or `host:port`
// alone.
func (l link) unwrap() link {
	user, rest, ok := strings.CutLast(l.body, "@")
	if !ok {
		user, rest = "", l.body
	}
	if strings.Contains(rest, ":") {
		return l
	}
	for _, s := range []string{rest, strings.TrimSuffix(rest, "/")} {
		text, ok := decodeText(unescape(s))
		if !ok || !strings.Contains(text, ":") {
			continue
		}
		if user != "" {
			text = unescape(user) + "@" + text
		}
		l.plain = true
		l.address(text)
		break
	}
	return l
}

// secret is the whole user part, for the protocols that have just a password.
func (l link) secret() string { return l.text(l.user) }

// pair reads the user part as `user:password`. The bool says whether it has
// a password.
func (l link) pair() (user, password string, both bool) {
	if user, password, both = strings.Cut(l.user, ":"); both {
		return l.text(user), l.text(password), true
	}
	return strings.Cut(l.text(l.user), ":")
}

// login is pair for the protocols whose links may have it in Base64.
func (l link) login() (user, password string, both bool) {
	if user, password, both = l.pair(); !both {
		if text, ok := decodeText(user); ok && strings.Contains(text, ":") {
			return strings.Cut(text, ":")
		}
	}
	return user, password, both
}

// node starts the node of a link, which needs an address.
func (l link) node(typ string) (Node, error) {
	// One that cannot be used has its name to be told by.
	name := linkName(l.name)
	if l.host == "" {
		return Node{"name": name}, errors.New("缺少服务器地址")
	}
	if l.port == "" {
		return Node{"name": name}, errors.New("缺少端口")
	}
	port, err := parsePort(l.port)
	if err := cmp.Or(err, l.masked()); err != nil {
		return Node{"name": name}, err
	}
	n := baseNode(typ, name, l.host, port)
	// A link says nothing about UDP, which these relay unless set up not to.
	if oneOf("ss ssr vmess vless trojan anytls mieru", typ) && !l.settings.off("udp") {
		n["udp"] = true
	}
	l.settings.copy(n, "tfo:bool")
	return n, nil
}

// mask is something Xray wraps a connection in at the very end, one of its
// FinalMask.
type mask struct {
	Type     string
	Settings map[string]any
}

// ofMKCP is for the masks that mKCP always had.
func (m mask) ofMKCP() bool { return strings.EqualFold(m.Type, "mkcp-legacy") }

func (l link) masks() ([]mask, error) {
	s := l.settings.str("fm")
	if s == "" {
		return nil, nil
	}
	var m struct{ TCP, UDP []mask }
	if json.Unmarshal([]byte(s), &m) != nil {
		return nil, errors.New("FinalMask（fm）不是有效的 JSON")
	}
	return append(m.TCP, m.UDP...), nil
}

// masked fails for a link with a mask there is no setting for. The server
// waits for all of them, except for those that only shape the client's own
// packets.
func (l link) masked() error {
	masks, err := l.masks()
	mkcp := oneOf("kcp mkcp", strings.ToLower(l.settings.str("net", "type")))
	for _, m := range masks {
		if !oneOf("fragment noise filter udphop", strings.ToLower(m.Type)) && !(mkcp && m.ofMKCP()) {
			return unsupported("FinalMask 的 " + m.Type)
		}
	}
	return err
}

// linkName is a name as a link has it. Escapes can hide any bytes in it.
func linkName(name string) string { return strings.TrimSpace(validText(name)) }

// decodeBase64 reads Base64 in either alphabet, padded or not, also when it
// is broken into lines.
func decodeBase64(s string) ([]byte, bool) {
	s = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimSpace(s))
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "=\r\n"))
	return b, err == nil
}

// decodeText is decodeBase64 for what only may be some: it says no if what
// comes out is no text.
func decodeText(s string) (string, bool) {
	b, ok := decodeBase64(s)
	return string(b), ok && printable(b)
}

// decodeJSON reads a JSON object, which may be in Base64. Keys are written
// like those of settings.
func decodeJSON(s string) (map[string]any, bool) {
	if b, ok := decodeBase64(s); ok {
		s = validText(string(b))
	}
	var m map[string]any
	if json.NewDecoder(strings.NewReader(s)).Decode(&m) != nil || m == nil {
		return nil, false
	}
	out := make(map[string]any, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out[settingKey(k)] = m[k]
	}
	return out, true
}

// hopping takes the ports a Hysteria link hops between: a list in place of
// its port, or a setting. The port itself is then the first one.
func (l *link) hopping() (string, error) {
	ports := l.settings.str("mport", "ports")
	if strings.ContainsAny(l.port, ",-") {
		ports, l.port = l.port, ""
	}
	if ports == "" {
		return "", nil
	}
	for part := range strings.SplitSeq(ports, ",") {
		from, to, isRange := strings.Cut(part, "-")
		a, err := parsePort(from)
		if err != nil {
			return "", err
		}
		if isRange {
			if b, err := parsePort(to); err != nil || b < a {
				return "", fmt.Errorf("端口范围“%s”无效", part)
			}
		}
		if l.port == "" {
			l.port = strconv.Itoa(a)
		}
	}
	return ports, nil
}

// tls reads the TLS settings of a link for a type of node. browser is the
// fingerprint a link without one stands for, host where else the server's
// name may be.
func (l link) tls(typ string, on bool, browser, host string) tlsSpec {
	f, style := l.settings, tlsStyles[typ]
	host, _ = hostHeaders(host)
	t := tlsSpec{on: on, sni: cmp.Or(f.str("sni", "peer"), hostName(host)), publicKey: f.str("pbk"), shortID: f.str("sid"),
		insecure: f.on("allowinsecure", "allow-insecure", "insecure", "skip-cert-verify") || f.off("verify-cert"),
		pin:      f.str("pcs", "pinsha256", "hpkp"),
		mlkem:    l.mlkem()}
	// Apps write these for protocols that have no use for them, too.
	if style.alpn {
		t.alpn = f.list(",", "alpn")
	}
	if style.utls {
		if t.utls = strings.ToLower(cmp.Or(f.str("fp"), browser)); t.utls == "none" {
			t.utls = ""
		}
	}
	if style.ech {
		t.ech = echOptions(f.str("ech"))
	}
	// Any of these names will do for Xray. Mihomo compares with one.
	if names := f.list(",", "vcn"); len(names) > 0 {
		t.certName = names[0]
	}
	if reality := strings.EqualFold(f.str("security"), "reality") || strings.EqualFold(f.str("tls"), "reality"); on && reality && t.publicKey == "" {
		t.err = errors.New("缺少 REALITY 公钥（pbk）")
	}
	return t
}

// mlkem says whether the server knows the key exchange of MLKEM. Few links do,
// but some have what only came later: Xray signs with ML-DSA-65 since 25.7.26
// and has the encryption of VLESS since 25.9.5, Mihomo since 1.19.13.
func (l link) mlkem() bool {
	f := l.settings
	if f.has(MLKEM) {
		return f.on(MLKEM)
	}
	return f.has("pqv") || isVLESSEncryption(f.str("encryption"))
}

// echOptions reads Xray's setting for Encrypted Client Hello: the config, or
// the DNS server to ask for it, after the name to ask for and a +.
func echOptions(s string) Node {
	if s == "" {
		return nil
	}
	o := Node{"enable": true}
	if _, ok := decodeBase64(s); ok {
		o["config"] = s
	} else if name, server, ok := strings.Cut(s, "+"); ok && strings.Contains(server, "://") {
		o["query-server-name"] = name
	}
	return o
}

// hostName is the first host of a list, without its port.
func hostName(hosts string) string {
	host, _, _ := strings.Cut(hosts, ",")
	host = strings.TrimSpace(host)
	if name, port, ok := strings.Cut(host, ":"); ok && !strings.Contains(port, ":") {
		return name
	}
	return stripBrackets(host)
}

// secured says whether a link asks for TLS, in Xray's words or Shadowrocket's.
// One that says nothing does with a key for REALITY.
func (l link) secured() bool {
	security, tls := l.settings.str("security"), l.settings.str("tls")
	if security == "" && tls == "" {
		return l.settings.has("pbk")
	}
	return saysTLS(security) || saysTLS(tls)
}

// wrapped says the same of a protocol that comes with TLS, unless its link
// goes without.
func (l link) wrapped() bool { return !strings.EqualFold(l.settings.str("security"), "none") }

func saysTLS(s string) bool {
	s = strings.ToLower(s)
	return strings.HasSuffix(s, "tls") || s == "reality" || s == "1" || s == "true"
}

// hostHeaders reads the Host header, or all headers as JSON the way
// Shadowrocket has them.
func hostHeaders(s string) (host string, headers map[string]string) {
	var m map[string]any
	if !strings.HasPrefix(s, "{") || json.Unmarshal([]byte(s), &m) != nil {
		return s, nil
	}
	headers = textMap(m)
	for k, v := range headers {
		if strings.EqualFold(k, "host") {
			host = v
			delete(headers, k)
		}
	}
	return host, headers
}

// transport reads what carries the stream, under the names V2Ray, Xray and
// others have given it over the years. header is what plain TCP pretends to
// be.
func (l link) transport(kind, header, host, path string) transport {
	f := l.settings
	t := transport{kind: strings.ToLower(kind), path: path}
	switch t.kind {
	case "", "tcp", "raw", "none", "original":
		if !strings.EqualFold(header, "http") {
			return transport{}
		}
		t.kind = "http"
	case "http":
		t.kind = "h2"
	case "websocket":
		t.kind = "ws"
	case "gun":
		t.kind = "grpc"
	case "splithttp":
		t.kind = "xhttp"
	case "kcp":
		t.kind = "mkcp"
	}
	host, t.headers = hostHeaders(host)
	for h := range strings.SplitSeq(host, ",") {
		if h = strings.TrimSpace(h); h != "" {
			t.hosts = append(t.hosts, h)
		}
	}
	switch t.kind {
	case "http":
		t.method = f.str("method")
	case "grpc":
		t.service = cmp.Or(f.str("servicename"), path)
	case "ws", "httpupgrade":
		t.path, t.earlyData = earlyData(path)
		if t.earlyData == 0 {
			t.earlyData = f.num("ed")
		}
		if t.earlyData > 0 {
			t.earlyHeader = cmp.Or(f.str("eh"), earlyHeader)
		}
		if t.kind == "httpupgrade" {
			t.fastOpen, t.earlyData = t.earlyData > 0, 0
		}
	case "xhttp":
		t.xhttp, t.err = xhttpOptions(f.str("mode"), f.str("extra"), l.mlkem())
	case "mkcp":
		// v2rayN has the seed where others have their path.
		t.mkcp, t.err = l.mkcp(header, cmp.Or(f.str("seed"), path))
	}
	return t
}

// mkcp reads the settings of mKCP. Xray has the header and the seed among its
// masks by now, the seed without a header.
func (l link) mkcp(header, seed string) (o Node, err error) {
	masks, _ := l.masks()
	masks = slices.DeleteFunc(masks, func(m mask) bool { return !m.ofMKCP() })
	obscured := len(masks) == 0
	for _, m := range masks {
		if h := Str(m.Settings["header"]); h != "" {
			header = h
		} else {
			seed, obscured = Str(m.Settings["value"]), true
		}
	}
	if !obscured {
		err = unsupported("只有伪装、没有混淆的 mKCP")
	}
	o = Node{}
	set(o, "seed", seed)
	if !strings.EqualFold(header, "none") {
		set(o, "header", header)
	}
	l.settings.copy(o, "mtu:int tti:int")
	return o, err
}

// earlyHeader is where links have it sent that do not say so.
const earlyHeader = "Sec-WebSocket-Protocol"

// earlyData takes the size of WebSocket's early data out of a path, where
// V2Ray and Xray have it as `?ed=2048`.
func earlyData(path string) (string, int) {
	base, query, ok := strings.Cut(path, "?")
	if !ok {
		return path, 0
	}
	size := 0
	var rest []string
	for part := range strings.SplitSeq(query, "&") {
		if v, isSize := strings.CutPrefix(part, "ed="); isSize {
			if n, err := strconv.Atoi(v); err == nil {
				size = n
				continue
			}
		}
		rest = append(rest, part)
	}
	if len(rest) > 0 {
		base += "?" + strings.Join(rest, "&")
	}
	return base, size
}

// xhttpKeys gives the settings in the `extra` of Xray's XHTTP their names in
// the canonical schema.
var xhttpKeys = map[string]string{
	"noGRPCHeader":         "no-grpc-header",
	"xPaddingBytes":        "x-padding-bytes",
	"xPaddingObfsMode":     "x-padding-obfs-mode",
	"xPaddingKey":          "x-padding-key",
	"xPaddingHeader":       "x-padding-header",
	"xPaddingPlacement":    "x-padding-placement",
	"xPaddingMethod":       "x-padding-method",
	"uplinkHTTPMethod":     "uplink-http-method",
	"sessionPlacement":     "session-placement",
	"sessionIDPlacement":   "session-placement",
	"sessionKey":           "session-key",
	"sessionIDKey":         "session-key",
	"sessionIDTable":       "session-table",
	"sessionIDLength":      "session-length",
	"seqPlacement":         "seq-placement",
	"seqKey":               "seq-key",
	"uplinkDataPlacement":  "uplink-data-placement",
	"uplinkDataKey":        "uplink-data-key",
	"uplinkChunkSize":      "uplink-chunk-size",
	"scMaxEachPostBytes":   "sc-max-each-post-bytes",
	"scMinPostsIntervalMs": "sc-min-posts-interval-ms",
}

// xmuxKeys does the same for how XHTTP reuses its connections.
var xmuxKeys = map[string]string{
	"maxConcurrency":   "max-concurrency",
	"maxConnections":   "max-connections",
	"cMaxReuseTimes":   "c-max-reuse-times",
	"hMaxRequestTimes": "h-max-request-times",
	"hMaxReusableSecs": "h-max-reusable-secs",
	"hKeepAlivePeriod": "h-keep-alive-period",
}

// xhttpOptions reads the settings of XHTTP besides path and host: its mode,
// and the JSON that Xray keeps all others in. mlkem is what is known of the
// server.
func xhttpOptions(mode, extra string, mlkem bool) (Node, error) {
	o := Node{}
	set(o, "mode", mode)
	if extra == "" {
		return o, nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(extra), &m) != nil {
		return nil, errors.New("XHTTP 的 extra 不是有效的 JSON")
	}
	xhttpExtra(m, o)
	if d, ok := m["downloadSettings"].(map[string]any); ok {
		down, err := xhttpDownload(d, mlkem)
		if err != nil {
			return nil, err
		}
		o["download-settings"] = down
	}
	return o, nil
}

// xhttpExtra copies what a stream in one direction has.
func xhttpExtra(m map[string]any, o Node) {
	translate(m, o, xhttpKeys)
	if h := textMap(m["headers"]); len(h) > 0 {
		o["headers"] = h
	}
	if x, ok := m["xmux"].(map[string]any); ok {
		reuse := Node{}
		if translate(x, reuse, xmuxKeys); len(reuse) > 0 {
			o["reuse-settings"] = reuse
		}
	}
}

// xhttpDownload reads where the other direction comes from. That is another
// address, with the same server behind it.
func xhttpDownload(m map[string]any, mlkem bool) (Node, error) {
	f := newFields(m)
	o := Node{}
	set(o, "server", stripBrackets(f.str("address")))
	f.copy(o, "port:int")
	security := strings.ToLower(f.str("security"))
	if security == "tls" || security == "reality" {
		s := f.sub(security + "Settings")
		t := tlsSpec{on: true, sni: s.str("serverName"), insecure: s.on("allowInsecure"), alpn: s.list(",", "alpn"),
			utls: s.str("fingerprint"), publicKey: s.str("publicKey", "password"), shortID: s.str("shortId"),
			mlkem: mlkem || s.has("mldsa65Verify")}
		if err := t.write(o, "vless"); err != nil {
			return nil, err
		}
	}
	x, inner := f.sub("xhttpSettings"), Node{}
	x.copy(o, "path host")
	if h := textMap(x.m["headers"]); len(h) > 0 {
		o["headers"] = h
	}
	// Of the rest, only the reuse of connections can differ.
	xhttpExtra(x.sub("extra").m, inner)
	if reuse, ok := inner["reuse-settings"]; ok {
		o["reuse-settings"] = reuse
	}
	return o, nil
}

// translate copies the settings that are on, renamed. Ranges of numbers can
// be a number, `from-to` or an object.
func translate(from map[string]any, to Node, names map[string]string) {
	for k, v := range from {
		name, ok := names[k]
		if !ok || isZero(v) {
			continue
		}
		switch x := v.(type) {
		case float64:
			to[name] = int(x)
		case map[string]any:
			to[name] = fmt.Sprintf("%d-%d", Int(x["from"]), Int(x["to"]))
		default:
			to[name] = v
		}
	}
}

// textMap keeps the entries of a mapping that are text.
func textMap(v any) map[string]string {
	m, _ := v.(map[string]any)
	out := map[string]string{}
	for k, v := range m {
		if s := Str(v); s != "" {
			out[k] = s
		}
	}
	return out
}
