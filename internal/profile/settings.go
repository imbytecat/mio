package profile

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The settings of Mihomo are all in the tables of this file, with what each of
// them holds. Whatever has to know goes by them: the checks, the search for
// what a config names, and the file devices get. A test compares them with the
// source of Mihomo.
//
// Mihomo itself is no part of Mio, for it says nothing about a setting it does
// not know, such as one with a letter missing.

// A form says what a setting holds. It is one of the types below, or nil for
// what others look at.
type form any

type (
	// block is a mapping of settings.
	block map[string]form

	// entries is a mapping with keys that are names. It says how these are
	// written, nil for any way.
	entries struct {
		key *syntax
		of  form
	}

	// list has several values.
	list struct {
		of form
		// orOne says that a value by itself stands for a list of one.
		orOne bool
		// keep says that a list stays when nothing is left in it: without one,
		// Mihomo would go by its own.
		keep bool
	}

	// scalar is a single value.
	scalar struct {
		kind kind
		// is says how a text is written, nil for any way.
		is *syntax
		// least and most are what a number may be.
		least, most int
		// lenient says that Mihomo only passes over what it cannot read.
		lenient bool
		// blank says that an empty text is not the same as none.
		blank bool
	}

	// either is a text, or a mapping of settings that says the same.
	either struct {
		text  scalar
		block block
	}

	// depends is what a setting holds because of another one beside it.
	depends func(beside *yaml.Node) form

	// partly is a mapping of which Mio only knows some settings. There can be
	// any others in it, where those of inside may be at any depth.
	partly struct{ block, inside block }

	// gone is a setting Mihomo has no more, and says what to do instead.
	gone string
)

// kind is what a value is read as.
type kind int8

const (
	aText kind = iota
	aNumber
	aSwitch
)

// Short forms for the tables.
var (
	text     = scalar{}
	toggle   = scalar{kind: aSwitch}
	integer  = scalar{kind: aNumber, least: math.MinInt32, most: math.MaxInt32}
	count    = number(math.MaxInt32)
	mark     = number(math.MaxUint32)
	port     = number(math.MaxUint16)
	uid      = number(math.MaxUint32 - 1)
	servers  = listOf(serverText)
	networks = listOf(prefixText)
)

func as(is *syntax) scalar        { return scalar{is: is} }
func number(most int) scalar      { return scalar{kind: aNumber, most: most} }
func many(of form) list           { return list{of: of} }
func listOf(is *syntax) list      { return many(as(is)) }
func word(words ...string) scalar { return as(oneOf(strings.ToLower, words...)) }

func (s scalar) tolerated() scalar { s.lenient = true; return s }
func (s scalar) orBlank() scalar   { s.blank = true; return s }

// entryKeys hold the nodes, groups and rules of a config, in the order one is
// read in.
var entryKeys = []string{"proxies", "proxy-providers", "proxy-groups", "rule-providers", "rules", "sub-rules"}

// geoSetting says where devices get the Geo databases, which is from Mio.
const geoSetting = "geox-url"

// settings are those at the top of a config.
var settings = block{
	"mode":              word("rule", "global", "direct"),
	"log-level":         word("debug", "info", "warning", "error", "silent"),
	"ipv6":              toggle,
	"interface-name":    text,
	"routing-mark":      mark,
	"unified-delay":     toggle,
	"tcp-concurrent":    toggle,
	"find-process-mode": word("strict", "always", "off"),
	// Less than nothing leaves these to the system.
	"keep-alive-idle": integer, "keep-alive-interval": integer, "disable-keep-alive": toggle,
	"global-ua": text, "etag-support": toggle,
	"global-client-fingerprint": gone("请在节点上设置 client-fingerprint"),

	"mixed-port": port, "port": port, "socks-port": port, "redir-port": port, "tproxy-port": port,
	"allow-lan": toggle, "bind-address": as(bindText), "authentication": listOf(loginText),
	"skip-auth-prefixes": networks, "lan-allowed-ips": networks, "lan-disallowed-ips": networks,
	"inbound-tfo": toggle, "inbound-mptcp": toggle,
	"ss-config": text, "vmess-config": text,
	"tuic-server": block{
		"enable": toggle, "listen": as(listenText), "token": many(text), "users": entries{of: text},
		"certificate": text, "private-key": text, "congestion-controller": text, "max-idle-time": count,
		"authentication-timeout": count, "alpn": many(text), "max-udp-relay-packet-size": count, "cwnd": count,
	},
	"listeners": many(listener),
	"tunnels": many(either{as(tunnelText), block{
		"network": many(word("tcp", "udp").tolerated()), "address": text, "target": text, "proxy": as(outboundText),
	}}),
	"iptables": block{"enable": toggle, "inbound-interface": text, "bypass": many(text), "dns-redirect": toggle},

	"external-controller": as(listenText), "external-controller-tls": as(listenText),
	"external-controller-unix": text, "external-controller-pipe": text, "external-controller-routing-mark": mark,
	"external-controller-cors": block{"allow-origins": listOf(originText), "allow-private-network": toggle},
	"external-doh-server":      as(pathText).tolerated(),
	"external-ui":              text, "external-ui-name": as(folderText), "external-ui-url": as(urlText),
	"secret": text,
	"tls": block{
		"certificate": text, "private-key": text, "client-auth-cert": text, "ech-key": text, "custom-certifactes": many(text),
		"client-auth-type": word("request", "require-any", "verify-if-given", "require-and-verify").tolerated(),
	},
	"profile": block{"store-selected": toggle, "store-fake-ip": toggle},

	"geodata-mode": toggle, "geodata-loader": word("memconservative", "memc", "standard"),
	"geosite-matcher": word("succinct", "mph", "hybrid").tolerated(),
	"geo-auto-update": toggle, "geo-update-interval": count,
	geoSetting: block{"geoip": as(urlText), "geosite": as(urlText), "mmdb": as(urlText), "asn": as(urlText)},

	"hosts": entries{domainText, list{of: as(hostText), orOne: true}},
	"dns":   dnsSettings, "tun": tunSettings, "sniffer": snifferSettings,
	"ntp": block{
		"enable": toggle, "server": text, "port": port, "interval": count, "dialer-proxy": as(outboundText), "write-to-system": toggle,
	},
	"experimental": block{
		"fingerprints": many(text), "quic-go-disable-gso": toggle, "quic-go-disable-ecn": toggle, "dialer-ip4p-convert": toggle,
	},
	"clash-for-android": block{"append-system-dns": toggle, "ui-subtitle-pattern": text},

	"proxies": nil, "proxy-providers": nil, "proxy-groups": nil, "rule-providers": nil, "rules": nil, "sub-rules": nil,
}

// policy says which servers answer for some names.
var policy = entries{namesText, list{of: as(serverText), orOne: true}}

var dnsSettings = block{
	"enable": toggle, "listen": as(listenText), "listen-routing-mark": mark, "ipv6": toggle, "ipv6-timeout": count,
	"prefer-h3": toggle, "use-hosts": toggle, "use-system-hosts": toggle, "respect-rules": toggle,
	"cache-algorithm": word("lru", "arc").tolerated(), "cache-max-size": count,

	"enhanced-mode": word("fake-ip", "redir-host", "normal"),
	"fake-ip-range": as(pool4Text).orBlank(), "fake-ip-range6": as(pool6Text), "fake-ip-ttl": count, "fake-ip-disable-mapping": toggle,
	"fake-ip-filter-mode": word("blacklist", "whitelist", "rule"),
	"fake-ip-filter": depends(func(dns *yaml.Node) form {
		if ruled(dns) {
			return list{of: as(fakeRuleText), keep: true}
		}
		return list{of: as(nameText), keep: true}
	}),

	"nameserver": servers, "nameserver-policy": policy, "default-nameserver": listOf(bootstrapText),
	"proxy-server-nameserver": servers, "proxy-server-nameserver-policy": policy,
	"direct-nameserver": servers, "direct-nameserver-follow-policy": toggle,
	"fallback": servers, "fallback-lazy-query": toggle,
	"fallback-filter": block{
		"geoip": toggle, "geoip-code": as(countryText), "ipcidr": networks, "domain": listOf(domainText), "geosite": listOf(categoryText),
	},
}

// ruled reports whether the fake-ip filter is a list of rules.
func ruled(dns *yaml.Node) bool {
	return strings.EqualFold(textOf(tree.Lookup(dns, "fake-ip-filter-mode")), "rule")
}

var tunSettings = block{
	"enable": toggle, "stack": word("system", "gvisor", "mixed", "mips"), "device": text, "mtu": port,
	"dns-hijack": listOf(hijackText), "dns-mode": word("hijack", "native", "disabled").tolerated(),
	"auto-route": toggle, "auto-redirect": toggle, "auto-detect-interface": toggle, "strict-route": toggle,
	"inet6-address": listOf(card6Text), "loopback-address": listOf(addressText),

	"route-address": networks, "route-exclude-address": networks,
	"route-address-set": listOf(setText), "route-exclude-address-set": listOf(setText),
	"inet4-route-address": networks, "inet6-route-address": networks,
	"inet4-route-exclude-address": networks, "inet6-route-exclude-address": networks,
	"include-interface": many(text), "exclude-interface": many(text),
	"include-uid": many(uid), "include-uid-range": listOf(uidRangeText),
	"exclude-uid": many(uid), "exclude-uid-range": listOf(uidRangeText),
	"exclude-src-port": many(port), "exclude-src-port-range": listOf(portRangeText),
	"exclude-dst-port": many(port), "exclude-dst-port-range": listOf(portRangeText),
	"include-android-user": many(count), "include-package": many(text), "exclude-package": many(text),
	"include-mac-address": listOf(macText), "exclude-mac-address": listOf(macText),

	"gso": toggle, "gso-max-size": mark, "endpoint-independent-nat": toggle,
	"udp-timeout": count, "icmp-timeout": count, "disable-icmp-forwarding": toggle, "congestion-controller": text,
	"iproute2-table-index": count, "iproute2-rule-index": count,
	"auto-redirect-input-mark": mark, "auto-redirect-output-mark": mark, "auto-redirect-iproute2-fallback-rule-index": count,
	"file-descriptor": count, "recvmsgx": toggle, "sendmsgx": toggle, "processors-per-channel": count,
}

var snifferSettings = block{
	"enable": toggle, "override-destination": toggle, "force-dns-mapping": toggle, "parse-pure-ip": toggle,
	"sniff":        entries{snifferText, block{"ports": listOf(portsText), "override-destination": toggle}},
	"force-domain": listOf(sniffedText), "skip-domain": listOf(sniffedText),
	"skip-src-address": listOf(placesText), "skip-dst-address": listOf(placesText),
	// What came before sniff.
	"sniffing": listOf(snifferText), "port-whitelist": listOf(portsText),
}

// listener is what every type of listener has. There are hundreds of others,
// among them more outbounds to go through.
var listener = partly{
	block: block{
		"name": text, "type": text, "listen": as(addressText), "port": as(manyPortsText),
		"rule": as(rulesText), "proxy": as(outboundText), "routing-mark": mark,
		"route-address-set": listOf(setText), "route-exclude-address-set": listOf(setText),
	},
	inside: block{"proxy": as(outboundText)},
}

// listenerTypes are the types there are.
var listenerTypes = strings.Fields(`socks http tproxy redir mixed tunnel tun shadowsocks snell vmess vless trojan hysteria2
	hysteria2-realm tuic shadowquic anytls mieru sudoku trusttunnel naive`)

const (
	allProxies   = "include-all-proxies"
	allProviders = "include-all-providers"
)

// drawing are the settings of a group that say where its members come from.
var drawing = block{
	"proxies": many(text), "use": many(text), "include-all": toggle, allProxies: toggle, allProviders: toggle,
	"filter": text, "exclude-filter": text, "exclude-type": text, "empty-fallback": text,
}

// disabled switches off a source, a node, a group or a rule.
const disabled = node.Disabled

// groupSettings are those of a group.
var groupSettings = with(drawing, block{
	"name": text, "type": text, disabled: toggle, "default-selected": text,
	"url": as(urlText), "interval": count, "timeout": count, "tolerance": port, "lazy": toggle,
	"max-failed-times": count, "expected-status": as(statusText),
	"strategy": word("consistent-hashing", "round-robin", "sticky-sessions"), "hash-key": word("in-user"),
	"disable-udp": toggle, "hidden": toggle, "icon": text,
	"interface-name": gone("请在节点上设置"), "routing-mark": gone("请在节点上设置"), "dialer-proxy": gone("请在节点上设置"),
})

// processing is what a provider does to its nodes.
var processing = block{
	disabled: toggle, "filter": text, "exclude-filter": text, "exclude-type": text, "dialer-proxy": text,
	"override": with(settable, extra, block{
		"proxy-name":        many(block{"pattern": text, "target": text}),
		"additional-prefix": text, "additional-suffix": text, "dialer-proxy": text,
	}),
}

// extra are the settings a config gives the nodes of a source for where it is
// used, see node.Processing.
var extra = block{
	"ip-version":     word("dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer").tolerated(),
	"interface-name": text, "routing-mark": mark, "up": as(rateText), "down": as(rateText),
	"udp-over-tcp": toggle, "name-cert-verify": text,
}

var settable = func() block {
	out := block{}
	for _, key := range node.Settable {
		out[key] = toggle
	}
	return out
}()

func with(blocks ...block) block {
	out := block{}
	for _, b := range blocks {
		maps.Copy(out, b)
	}
	return out
}

// at is the form of what a mapping has under a key. known is false for a
// setting there is none of.
func (b block) at(m *yaml.Node, key string) (f form, known bool) {
	f, known = b[key]
	if by, ok := f.(depends); ok {
		f = by(m)
	}
	return f, known
}

// at is the form of what a listener has under a key. Users and headers have
// names of their own.
func (p partly) at(key string) form {
	key = strings.ReplaceAll(key, "_", "-")
	if key == "users" || key == "headers" {
		return nil
	}
	for _, known := range []block{p.block, p.inside} {
		if f, ok := known[key]; ok {
			return f
		}
	}
	return partly{inside: p.inside}
}

// behind is a path that goes on.
func behind(path []any, next ...any) []any { return append(slices.Clip(path), next...) }

// eachText goes through the texts of a setting that are written in some way,
// the names of entries included.
func eachText(f form, n *yaml.Node, path []any, fn func(path []any, text *yaml.Node, is *syntax)) {
	if tree.IsNull(n) {
		return
	}
	switch f := f.(type) {
	case block:
		for key, value := range tree.Pairs(n) {
			of, _ := f.at(n, key.Value)
			eachText(of, value, behind(path, key.Value), fn)
		}
	case partly:
		for key, value := range tree.Pairs(n) {
			eachText(f.at(key.Value), value, behind(path, key.Value), fn)
		}
		if n.Kind == yaml.SequenceNode {
			for i, item := range n.Content {
				eachText(f, item, behind(path, i), fn)
			}
		}
	case entries:
		for key, value := range tree.Pairs(n) {
			at := behind(path, key.Value)
			if f.key != nil {
				fn(at, key, f.key)
			}
			eachText(f.of, value, at, fn)
		}
	case list:
		if n.Kind != yaml.SequenceNode {
			eachText(f.of, n, path, fn)
			return
		}
		for i, item := range n.Content {
			eachText(f.of, item, behind(path, i), fn)
		}
	case either:
		if n.Kind == yaml.MappingNode {
			eachText(f.block, n, path, fn)
			return
		}
		eachText(f.text, n, path, fn)
	case scalar:
		if f.is != nil && n.Kind == yaml.ScalarNode && n.Value != "" {
			fn(path, n, f.is)
		}
	}
}

// made is the value of a setting with what change makes of each text that is
// written in some way: none, one or several. It leaves out what says nothing
// then, and is nil when that is all.
func made(f form, n *yaml.Node, change func(is *syntax, text string) []string) *yaml.Node {
	if f == nil {
		return n
	}
	if tree.IsNull(n) {
		return nil
	}
	out := *n
	out.Content = nil
	switch f := f.(type) {
	case block:
		for key, value := range tree.Pairs(n) {
			of, _ := f.at(n, key.Value)
			if value = made(of, value, change); value != nil {
				out.Content = append(out.Content, key, value)
			}
		}
		return &out
	case partly:
		for key, value := range tree.Pairs(n) {
			if value = made(f.at(key.Value), value, change); value != nil {
				out.Content = append(out.Content, key, value)
			}
		}
		if n.Kind == yaml.SequenceNode {
			for _, item := range n.Content {
				if item = made(f, item, change); item != nil {
					out.Content = append(out.Content, item)
				}
			}
		}
		return &out
	case entries:
		_, settings := f.of.(block)
		seen := map[string]bool{}
		for key, value := range tree.Pairs(n) {
			if value = made(f.of, value, change); value == nil && settings {
				// Under a name, nothing still says something: "sniff: {QUIC: }".
				value = tree.NewMapping()
			}
			if value == nil {
				continue
			}
			names := []string{key.Value}
			if f.key != nil {
				names = change(f.key, key.Value)
			}
			for _, name := range names {
				if !seen[name] {
					seen[name] = true
					out.Content = append(out.Content, reworded(key, name), value)
				}
			}
		}
		if f.key != nil {
			out.Content = disjoint(out.Content)
		}
		return &out
	case list:
		if n.Kind != yaml.SequenceNode {
			return made(f.of, n, change)
		}
		one, single := f.of.(scalar)
		for _, item := range n.Content {
			if single {
				out.Content = append(out.Content, one.made(item, change)...)
			} else if item = made(f.of, item, change); item != nil {
				out.Content = append(out.Content, item)
			}
		}
		if len(out.Content) == 0 && len(n.Content) > 0 && !f.keep {
			return nil
		}
		return &out
	case either:
		if n.Kind == yaml.MappingNode {
			return made(f.block, n, change)
		}
		return made(f.text, n, change)
	case scalar:
		if list := f.made(n, change); len(list) > 0 {
			return list[0]
		}
	}
	return nil
}

func (s scalar) made(n *yaml.Node, change func(is *syntax, text string) []string) []*yaml.Node {
	switch {
	case tree.IsNull(n), n.Value == "" && n.Kind == yaml.ScalarNode && (s.kind != aText || s.is != nil && !s.blank):
		return nil
	case n.Kind != yaml.ScalarNode, s.kind != aText:
		return []*yaml.Node{n}
	case s.is == nil, n.Value == "":
		return []*yaml.Node{reworded(n, n.Value)}
	}
	var out []*yaml.Node
	for _, text := range change(s.is, n.Value) {
		out = append(out, reworded(n, text))
	}
	return out
}

// reworded is a text in the place of another, with the quotes that has. Of
// what YAML reads as something else, only the numbers everybody reads the same
// way stay without any: ports.
func reworded(n *yaml.Node, text string) *yaml.Node {
	number, err := strconv.Atoi(text)
	if text == n.Value && (n.ShortTag() == "!!str" || err == nil && number >= 0 && strconv.Itoa(number) == text) {
		return n
	}
	out := tree.Text(text)
	if quotes := n.Style & (yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle); quotes != 0 {
		out.Style = quotes
	}
	return out
}

// tidied writes a text the one way Mio does.
func tidied(is *syntax, text string) string {
	if read, ok := is.read(text); ok {
		return read
	}
	return text
}

// setting finds a setting of the config; nil when it says nothing about it.
func (c *Config) setting(path ...string) *yaml.Node {
	n := c.root
	for _, key := range path {
		n = tree.Lookup(n, key)
	}
	return n
}

// eachText goes through the texts in the settings of the config, as far as
// Mihomo looks at them.
func (c *Config) eachText(fn func(path []any, text *yaml.Node, is *syntax)) {
	eachText(settings, c.root, nil, func(path []any, text *yaml.Node, is *syntax) {
		if !c.idle(path) {
			fn(path, text, is)
		}
	})
}

// idle reports whether Mihomo has no use for a setting because of others.
func (c *Config) idle(path []any) bool {
	if len(path) < 2 || path[0] != "dns" {
		return false
	}
	switch path[1] {
	case "fake-ip-filter":
		return !strings.EqualFold(textOf(c.setting("dns", "enhanced-mode")), "fake-ip")
	case "fallback-filter":
		return len(tree.Items(c.setting("dns", "fallback"))) == 0
	}
	return false
}

// known reports whether a config may have a key at the top.
func known(key string) bool { _, ok := settings[key]; return ok }

// lineKey finds the key a line begins with.
var lineKey = regexp.MustCompile(`(?m)^[\s{]*["']?([\w-]+)["']?\s*:`)

// IsConfig reports whether there is anything of a config in a text, which may
// say something else altogether, such as why there is none. One that cannot be
// read, for a mistake in it, has a line for a setting all the same.
func IsConfig(text []byte) bool {
	c, err := Parse(text)
	if err != nil {
		return slices.ContainsFunc(lineKey.FindAllSubmatch(text, -1), func(m [][]byte) bool { return known(string(m[1])) })
	}
	for key := range tree.Pairs(c.root) {
		if known(key.Value) {
			return true
		}
	}
	return false
}

// called is what messages call the setting at a path.
func (c *Config) called(path ...any) string {
	if len(path) > 2 {
		name := textOf(tree.Lookup(c.entry(path), "name"))
		switch path[0] {
		case "proxy-groups":
			name = "策略组“" + name + "”"
		case "listeners":
			name = "监听器“" + name + "”"
		case "proxy-providers":
			name = "来源“" + c.ProxyProvider(fmt.Sprint(path[1])).Name + "”"
		default:
			name = "“”"
		}
		if !strings.Contains(name, "“”") {
			return name + "的 " + joined(path[2:]...)
		}
	}
	return joined(path...)
}

// joined writes a path: "dns.nameserver", or "tunnels 第 1 项的 proxy".
func joined(path ...any) string {
	var b strings.Builder
	after := false
	for i, key := range path {
		n, item := key.(int)
		switch {
		case item:
			b.WriteString(" 第 " + strconv.Itoa(n+1) + " 项")
		case after:
			b.WriteString("的 " + fmt.Sprint(key))
		case i > 0:
			b.WriteString("." + fmt.Sprint(key))
		default:
			b.WriteString(fmt.Sprint(key))
		}
		after = item
	}
	return b.String()
}

// entry is one of a list at the top of the config.
func (c *Config) entry(path []any) *yaml.Node {
	i, ok := path[1].(int)
	if items := tree.Items(tree.Lookup(c.root, fmt.Sprint(path[0]))); ok && i < len(items) {
		return items[i]
	}
	return nil
}
