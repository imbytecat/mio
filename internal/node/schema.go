package node

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Nodes are written by programs and people that do not agree on how: names of
// settings differ in case and in _ for -, numbers come in quotes, and YAML
// takes a password of 0123 for a number. The tables here say which settings a
// node has and what they hold. What is read by them has the names of the
// canonical schema and only these types: string, int, bool, []any and
// map[string]any.

// setting is a setting a mapping can have.
type setting struct {
	key string
	// loose is the key without case and with - for _.
	loose string
	// kind is what it holds: text if it is empty, a host, a port, int, bool,
	// bytes, a mapping of anything (object), or a block. [] and {} in front of
	// one are a list and a mapping of it. A list can also be text, separated by
	// commas.
	kind     string
	required bool
}

type table []setting

// settings reads a table written as `key:kind`, with a ! after the key of
// what a node cannot do without.
func settings(text string) table {
	var t table
	for word := range strings.FieldsSeq(text) {
		s := setting{}
		s.key, s.kind, _ = strings.Cut(word, ":")
		s.key, s.required = strings.CutSuffix(s.key, "!")
		s.loose = settingKey(s.key)
		if s.kind == "opts" {
			s.kind = s.key
		}
		t = append(t, s)
	}
	return t
}

// Settings that several types share.
const (
	address  = " server!:host port!:port "
	certs    = " skip-cert-verify:bool name-cert-verify fingerprint certificate private-key "
	hiding   = " shadow-tls-opts:opts restls-opts:opts jls-opts:opts "
	quic     = " sni alpn:list ech-opts:opts "
	streamed = " udp:bool alpn:list client-fingerprint network ech-opts:opts reality-opts:opts grpc-opts:opts ws-opts:opts "
	v2ray    = address + certs + hiding + streamed + ` uuid! tls:bool servername http-opts:opts h2-opts:opts
		packet-addr:bool xudp:bool packet-encoding `
	peer = " server port:int public-key pre-shared-key reserved:bytes allowed-ips:list "
)

// common are the settings of every node.
var common = settings("name tfo:bool mptcp:bool interface-name routing-mark:int ip-version dialer-proxy smux:opts")

// blocks are the settings that nodes have in mappings of their own.
var blocks = map[string]table{
	"smux": settings(`enabled:bool protocol max-connections:int min-streams:int max-streams:int padding:bool statistic:bool
		only-tcp:bool brutal-opts:opts`),
	"brutal-opts": settings("enabled:bool up down"),

	"ech-opts":        settings("enable:bool config query-server-name"),
	"reality-opts":    settings("public-key! short-id support-x25519mlkem768:bool"),
	"shadow-tls-opts": settings("password version:int"),
	"restls-opts":     settings("password version-hint restls-script"),
	"jls-opts":        settings("username! password!"),
	"tlsmirror-opts": settings(`primary-key explicit-nonce-ciphersuites:[]int defer-instance-derived-write-time:timing
		transport-layer-padding:switch connection-enrolment:opts embedded-traffic-generator:opts sequence-watermarking-enabled:bool`),
	"timing":                     settings("base-nanoseconds:int uniform-random-multiplier-nanoseconds:int"),
	"switch":                     settings("enabled:bool"),
	"connection-enrolment":       settings("primary-ingress-outbound primary-egress-outbound"),
	"embedded-traffic-generator": settings("steps:[]step"),
	"step": settings(`name host path method headers:[]header next-step:[]next connection-ready:bool connection-recall-exit:bool
		wait-time:timing h2-do-not-wait-for-download-finish:bool`),
	"header": settings("name value values:[]"),
	"next":   settings("weight:int goto-location:int"),

	"ws-opts": settings(`path headers:{} max-early-data:int early-data-header-name v2ray-http-upgrade:bool
		v2ray-http-upgrade-fast-open:bool`),
	"http-opts": settings("method path:[] headers:{}[]"),
	"h2-opts":   settings("host:list path"),
	"grpc-opts": settings("grpc-service-name grpc-user-agent ping-interval:int max-connections:int min-streams:int max-streams:int"),
	"xhttp-opts": settings(`path host mode headers:{} no-grpc-header:bool x-padding-bytes x-padding-obfs-mode:bool x-padding-key
		x-padding-header x-padding-placement x-padding-method uplink-http-method session-placement session-key session-table
		session-length seq-placement seq-key uplink-data-placement uplink-data-key uplink-chunk-size sc-max-each-post-bytes
		sc-min-posts-interval-ms max-receive-buffer-per-stream:int reuse-settings:opts download-settings:opts`),
	"reuse-settings": settings(`max-concurrency max-connections c-max-reuse-times h-max-request-times h-max-reusable-secs
		h-keep-alive-period:int`),
	"download-settings": settings(certs + hiding + `path host headers:{} reuse-settings:opts max-receive-buffer-per-stream:int
		server port:int tls:bool alpn:list ech-opts:opts reality-opts:opts servername client-fingerprint`),
	"mkcp-opts": settings(`mtu:int tti:int uplink-capacity:int downlink-capacity:int congestion:bool write-buffer:int
		read-buffer:int seed header`),
	"mekya-opts": settings(`url h2-pool-size:int max-write-delay:int max-request-size:int polling-interval-initial:int
		max-write-size:int max-write-duration-ms:int max-simultaneous-write-connection:int packet-writing-buffer:int kcp:mkcp-opts`),
	"ss-opts": settings("enabled:bool method password"),

	"realm-opts": settings(certs + "enable:bool server-url token realm-id stun-servers:list sni alpn:list"),
	"peer":       settings(peer),
	"ip-stack":   settings("mode congestion-controller"),
	"amnezia-wg-option": settings(`version:int jc:int jmin:int jmax:int s1:int s2:int s3:int s4:int itime:int h1 h2 h3 h4
		i1 i2 i3 i4 i5 j1 j2 j3 header-protection-key content-padding-addition rekey-after-time rekey-timeout reject-after-time
		keepalive-timeout max-handshake-attempts random-trailers:bool disable-cookies:bool`),

	// The options of the plugins of Shadowsocks, some of which Snell has too.
	"obfs plugin": settings("mode host"),
	"v2ray-plugin plugin": settings(certs + `mode! host path tls:bool ech-opts:opts headers:{} mux:bool v2ray-http-upgrade:bool
		v2ray-http-upgrade-fast-open:bool`),
	"gost-plugin plugin": settings(certs + "mode! host path tls:bool ech-opts:opts headers:{} mux:bool"),
	"shadow-tls plugin":  settings(certs + "password host! version:int alpn:list"),
	"restls plugin": settings(`password! host! version-hint! restls-script fingerprint skip-cert-verify:bool name-cert-verify
		force-tls12:bool`),
	"jls plugin": settings("host! username! password! alpn:list"),
	"kcptun plugin": settings(`key crypt mode conn:int autoexpire:int scavengettl:int mtu:int ratelimit:int sndwnd:int rcvwnd:int
		datashard:int parityshard:int dscp:int nocomp:bool acknodelay:bool nodelay:int interval:int resend:int nc:int sockbuf:int
		smuxver:int smuxbuf:int framesize:int streambuf:int keepalive:int`),
}

// read gives the settings of a mapping their names and types. What the table
// does not have stays as it is. path is where the mapping is in the node.
func (t table) read(m map[string]any, path string) (map[string]any, error) {
	out := maps.Clone(m)
	if out == nil {
		out = map[string]any{}
	}
	spelled := make(map[string]string, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		spelled[settingKey(k)] = k
	}
	for _, s := range t {
		key, has := s.key, false
		if _, has = m[key]; !has {
			key, has = spelled[s.loose]
		}
		v, where := m[key], path+s.key
		delete(out, key)
		switch {
		// Nothing in place of a number or a mapping leaves the setting out. A
		// list of nothing does not: it can be there to replace a default.
		case has && v != nil && (s.kind == "" || !isEmpty(v) || (s.kind == "list" || s.kind[0] == '[') && !isText(v)):
			x, err := read(v, s.kind, where)
			if err != nil {
				return nil, err
			}
			out[s.key] = x
		case s.required && has && s.kind == "":
			out[s.key] = ""
		case s.required:
			return nil, missing(where)
		}
	}
	return out, nil
}

func isText(v any) bool { _, ok := text(v); return ok }

// read reads a value of a kind.
func read(v any, kind, path string) (any, error) {
	if of, ok := strings.CutPrefix(kind, "[]"); ok || kind == "list" {
		if !ok {
			of = ""
		}
		list, isList := items(v)
		if s, ok := text(v); !isList && ok {
			// One value that is no list is one of one.
			parts := []string{s}
			if kind == "list" {
				parts = strings.Split(s, ",")
			}
			for _, part := range parts {
				list, isList = append(list, strings.TrimSpace(part)), true
			}
		}
		if !isList {
			return nil, wrongKind(path, "列表")
		}
		out := make([]any, 0, len(list))
		for _, x := range list {
			if x == nil {
				continue
			}
			x, err := read(x, of, path)
			if err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, nil
	}
	if of, ok := strings.CutPrefix(kind, "{}"); ok {
		m, ok := entries(v)
		if !ok {
			return nil, wrongKind(path, "对象")
		}
		out := make(map[string]any, len(m))
		for k, x := range m {
			if x == nil {
				continue
			}
			x, err := read(x, of, path+"."+k)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	}
	switch kind {
	case "", "host":
		s, ok := text(v)
		if !ok {
			return nil, wrongKind(path, "文本")
		}
		if kind == "" {
			return s, nil
		}
		if s = stripBrackets(s); s == "" {
			return nil, missing(path)
		}
		return s, nil
	case "int", "port":
		n, ok := whole(v)
		if !ok {
			return nil, wrongKind(path, "整数")
		}
		if kind == "port" && (n < 1 || n > 65535) {
			s, _ := text(v)
			return nil, fmt.Errorf("端口 %s 无效", s)
		}
		return n, nil
	case "bool":
		if b, ok := truth(v); ok {
			return b, nil
		}
		return nil, wrongKind(path, " true 或 false")
	case "bytes":
		return threeBytes(v, path)
	}
	m, ok := entries(v)
	if !ok {
		return nil, wrongKind(path, "对象")
	}
	if kind == "object" {
		out := maps.Clone(m)
		maps.DeleteFunc(out, func(_ string, v any) bool { return v == nil })
		return out, nil
	}
	return blocks[kind].read(m, path+".")
}

func wrongKind(path, kind string) error { return fmt.Errorf("%s 需要是%s", path, kind) }

// settingNames call what a node cannot do without by a name people know.
var settingNames = map[string]string{"server": "服务器地址", "port": "端口", "password": "密码", "cipher": "加密方式", "uuid": " UUID",
	"username": "用户名", "private-key": "私钥", "psk": "密码（psk）", "obfs": "混淆方式（obfs）", "protocol": "协议（protocol）",
	"up": "上传速度（up）", "down": "下载速度（down）"}

func missing(path string) error {
	return errors.New("缺少" + cmp.Or(settingNames[path], " "+path))
}

// written is a value that YAML takes for something else than text, and how it
// is written. Only the setting it is for says which one is meant.
type written struct {
	value any
	text  string
}

// text is a value as text, the way it is written. Bytes that are not UTF-8,
// which links can have, are none: JSON and the API cannot carry them.
func text(v any) (string, bool) {
	switch x := v.(type) {
	case written:
		return x.text, true
	case string:
		return x, utf8.ValidString(x)
	case bool, int, int64, uint64, float64:
		return Str(x), true
	}
	return "", false
}

// whole is a value as a whole number. The fraction of others is cut off.
func whole(v any) (int, bool) {
	switch x := plain(v).(type) {
	case int, int64, uint64, float64:
		return Int(x), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 0, 64)
		return int(n), err == nil
	}
	return 0, false
}

// truth is a value as true or false.
func truth(v any) (value, ok bool) {
	switch x := plain(v).(type) {
	case bool:
		return x, true
	case int, int64, uint64, float64:
		return Int(x) != 0, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "yes", "y", "on", "1":
			return true, true
		case "false", "no", "n", "off", "0":
			return false, true
		}
	}
	return false, false
}

// threeBytes reads the reserved bytes of WireGuard packets, which some services
// such as Cloudflare WARP need: a list, `1/2/3`, or Base64.
func threeBytes(v any, path string) (any, error) {
	list, isList := items(v)
	if s, ok := text(v); !isList && ok {
		if b, ok := decodeBase64(s); ok && len(b) == 3 {
			list = []any{int(b[0]), int(b[1]), int(b[2])}
		} else {
			list, _ = items(strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("/,[] ", r) }))
		}
	}
	out := []any{}
	for _, b := range list {
		if n, ok := whole(b); ok && n >= 0 && n < 256 {
			out = append(out, n)
		}
	}
	if len(out) != 3 || len(list) != 3 {
		return nil, wrongKind(path, "三个字节")
	}
	return out, nil
}

// items are the elements of a list of any type.
func items(v any) ([]any, bool) {
	if list, ok := v.([]any); ok {
		return list, true
	}
	r := reflect.ValueOf(v)
	if r.Kind() != reflect.Slice {
		return nil, false
	}
	list := make([]any, r.Len())
	for i := range list {
		list[i] = r.Index(i).Interface()
	}
	return list, true
}

// entries are those of a mapping of any type.
func entries(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	r := reflect.ValueOf(v)
	if r.Kind() != reflect.Map || r.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	m := make(map[string]any, r.Len())
	for i := r.MapRange(); i.Next(); {
		m[i.Key().String()] = i.Value().Interface()
	}
	return m, true
}

// plain is what YAML takes a value for, with lists and mappings of one type.
func plain(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int, float64:
		return v
	case written:
		if _, isTime := x.value.(time.Time); isTime {
			return x.text
		}
		return x.value
	}
	if list, ok := items(v); ok {
		out := make([]any, len(list))
		for i, x := range list {
			out[i] = plain(x)
		}
		return out
	}
	if m, ok := entries(v); ok {
		out := make(map[string]any, len(m))
		for k, x := range m {
			out[k] = plain(x)
		}
		return out
	}
	return v
}

// yamlValue reads YAML with how its scalars are written.
type yamlValue struct{ value any }

func (y *yamlValue) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.MappingNode:
		var m map[string]yamlValue
		if err := n.Decode(&m); err != nil {
			return err
		}
		out := make(map[string]any, len(m))
		for k, x := range m {
			out[k] = x.value
		}
		y.value = out
	case yaml.SequenceNode:
		var list []yamlValue
		if err := n.Decode(&list); err != nil {
			return err
		}
		out := make([]any, len(list))
		for i, x := range list {
			out[i] = x.value
		}
		y.value = out
	default:
		if err := n.Decode(&y.value); err != nil {
			return err
		}
		if s, isText := y.value.(string); isText && !utf8.ValidString(s) {
			return errors.New("not text")
		} else if !isText && y.value != nil {
			y.value = written{y.value, n.Value}
		}
	}
	return nil
}
