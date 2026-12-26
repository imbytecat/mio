package profile

import (
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// geoSetting says where clients get the Geo databases, which is from Mio.
const geoSetting = "geox-url"

// settings checks that the common part of the config holds common settings
// only, and that each of them is what it should be.
func (d *checker) settings() {
	held := holders(d.c.written)
	check := func(m *yaml.Node, s *setting, quoted bool, of string, path ...any) {
		eachSetting(m, s, path, func(at []any, key, value *yaml.Node, s *setting) {
			name := of + joined(at[len(path):])
			if s != nil {
				for _, f := range s.faults(key, value, quoted) {
					d.add("error", f.line, name+f.text, append(at, f.at...)...)
				}
				return
			}
			if used, ok := held[key.Value]; ok && len(at) == 1 {
				if !used {
					d.add("warning", key.Line, name+" 中的锚点未被引用，不会写入输出", at...)
				}
				return
			}
			if len(at) == 1 && key.Value == geoSetting {
				d.adoptable(key.Line, "GEO 数据库由 Mio 统一下载，地址在规则库中设置，配置中不需要 "+name, at...)
				return
			}
			d.adoptable(key.Line, name+" 不是通用设置。Mihomo 的设置请移到 mihomo 部分", at...)
		})
	}
	check(d.c.root, configSettings, false, "")
	for _, g := range d.c.Groups {
		check(g.node, groupSettings, true, "策略组「"+g.Name+"」的 ", "proxy-groups", g.Index)
	}
	d.ports()
	d.hosts()
	d.dns()
	d.tun()
}

// joined writes the place of a setting.
func joined(path []any) string {
	keys := make([]string, len(path))
	for i, key := range path {
		keys[i] = fmt.Sprint(key)
	}
	return strings.Join(keys, ".")
}

// fault is something wrong with a setting: what to say after its name, and
// where in it that is.
type fault struct {
	line int
	text string
	at   []any
}

// faults finds what is wrong with a setting: clients refuse a whole file for
// one value of another kind. In groups, numbers and switches may be quoted.
func (s *setting) faults(key, value *yaml.Node, quoted bool) []fault {
	whole := func(want string) []fault { return []fault{{key.Line, Needs(want), nil}} }
	switch {
	case s.entry:
		if s.is == nil && !tree.IsNull(value) && value.Kind != yaml.MappingNode {
			return whole("一组键值，例如 {}")
		}
		if s.is != nil && (value.Kind == yaml.MappingNode || len(tree.Items(value)) == 0) {
			return whole(s.is.name)
		}
		return s.parts(key, value)
	case s.typ == nil || empty(value):
		return nil
	case s.keys != nil && value.Kind != yaml.MappingNode:
		return whole("一组键值")
	case s.names != nil:
		var out []fault
		first := map[string]string{}
		for key := range tree.Pairs(value) {
			name, ok := s.names.read(key.Value)
			switch same := first[name]; {
			case !ok:
				out = append(out, fault{key.Line, Inside(key.Value, s.names.name), []any{key.Value}})
			case same != "" && same != key.Value:
				out = append(out, fault{key.Line, fmt.Sprintf(" 中的「%s」与「%s」是同一个名称", key.Value, same), []any{key.Value}})
			default:
				first[name] = key.Value
			}
		}
		return out
	case s.keys != nil:
		return nil
	}
	if s.typ == reflect.TypeFor[[]node.Rename]() {
		if value.Kind != yaml.SequenceNode || slices.ContainsFunc(value.Content, func(item *yaml.Node) bool {
			return empty(tree.Lookup(item, "pattern")) || tree.Lookup(item, "target") == nil
		}) {
			return whole("重命名规则列表，每项填写 pattern 和 target")
		}
		return nil
	}
	typed := value
	if quoted && value.Kind == yaml.ScalarNode {
		typed = &yaml.Node{Kind: yaml.ScalarNode, Value: value.Value}
	}
	if typed.Decode(reflect.New(s.typ).Interface()) != nil {
		switch s.typ {
		case reflect.TypeFor[[]string]():
			return whole("文本列表")
		case reflect.TypeFor[[]int]():
			return whole("整数列表")
		case reflect.TypeFor[int]():
			return whole("整数，不加引号")
		case reflect.TypeFor[string]():
			return whole("单个值")
		}
		return whole("true 或 false")
	}
	if s.typ == reflect.TypeFor[int]() || s.typ == reflect.TypeFor[[]int]() {
		for _, n := range tree.Items(value) {
			if i := numberOf(n); i < 0 || i > s.max {
				return whole(fmt.Sprintf("0 到 %d 之间的整数", s.max))
			}
		}
		return nil
	}
	return s.parts(key, value)
}

// parts finds the texts in a value that are not written as they should be.
func (s *setting) parts(key, value *yaml.Node) []fault {
	var out []fault
	if s.is == nil {
		return nil
	}
	for i, text := range tree.Items(value) {
		if _, ok := s.is.read(text.Value); ok && text.Kind == yaml.ScalarNode {
			continue
		}
		if value.Kind != yaml.SequenceNode {
			return []fault{{key.Line, Needs(s.is.name), nil}}
		}
		out = append(out, fault{text.Line, Inside(text.Value, s.is.name), []any{i}})
	}
	return out
}

// Needs is what to say after the name of a setting that should be something
// else, and Inside of one with a part that should be.
func Needs(want string) string { return " 需要是" + Spaced(want) }

func Inside(part, want string) string {
	return fmt.Sprintf(" 中的「%s」需要是%s", part, Spaced(want))
}

// Spaced puts a space in front of Latin text that follows Chinese.
func Spaced(s string) string {
	if s != "" && s[0] < 0x80 {
		return " " + s
	}
	return s
}

// listeners are the settings that make a client listen for connections.
var listeners = [][]string{{"mixed-port"}, {"port"}, {"socks-port"}, {"redir-port"}, {"tproxy-port"}, {"external-controller"}, {"dns", "listen"}}

// ports checks that everything can listen: when two settings ask for the
// same port, sing-box does not start, and Mihomo leaves one of them out.
func (d *checker) ports() {
	value := func(path ...string) string { return textOf(d.c.setting(path...)) }
	home := "127.0.0.1"
	if isOn(d.c.setting("allow-lan")) {
		home = strings.Trim(value("bind-address"), "[]")
	}
	type address struct{ name, host, port string }
	var taken []address
	for _, path := range listeners {
		at := address{strings.Join(path, "."), home, value(path...)}
		if s, ok := readListen(at.port); ok {
			at.host, at.port, _ = net.SplitHostPort(s)
		} else if !validPort(at.port, false) {
			continue
		}
		if path[0] == "dns" && !isOn(d.c.setting("dns", "enable")) {
			continue
		}
		if i := slices.IndexFunc(taken, func(other address) bool {
			return other.port == at.port && (other.host == at.host || everywhere(other.host) || everywhere(at.host))
		}); i >= 0 {
			place := make([]any, len(path))
			for i, key := range path {
				place[i] = key
			}
			d.add("error", d.c.setting(path...).Line, fmt.Sprintf("%s 与 %s 使用了同一个端口 %s", at.name, taken[i].name, at.port), place...)
			continue
		}
		taken = append(taken, at)
		if ip, _ := readAddress(at.host); path[0] == "external-controller" && !ip.IsLoopback() && value("secret") == "" {
			d.add("warning", d.c.setting(path...).Line, "external-controller 允许其他设备访问，请设置密钥（secret）", "secret")
		}
	}
}

// everywhere tells whether a host to listen on stands for every address.
func everywhere(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err != nil || ip.IsUnspecified()
}

// hosts checks what names stand for.
func (d *checker) hosts() {
	other, keys := links{}, map[string]*yaml.Node{}
	var names []string
	for key, value := range tree.Pairs(d.c.setting("hosts")) {
		list := tree.Items(value)
		if len(list) == 1 {
			if to, _ := readHost(list[0].Value); !isAddress(to) {
				name, _ := readName(key.Value)
				other[name], keys[name], names = []string{to}, key, append(names, name)
			}
			continue
		}
		if slices.ContainsFunc(list, func(n *yaml.Node) bool { return !isAddress(n.Value) }) {
			d.add("error", key.Line, "hosts."+key.Value+" 填写多个值时，都需要是 IP 地址", "hosts", key.Value)
		}
	}
	for _, way := range other.loops(names) {
		key := keys[way[0]]
		d.add("error", key.Line, "hosts 中的域名互相指向："+strings.Join(way, " → "), "hosts", key.Value)
	}
}

// dns checks what the DNS settings say together. What is missing is a problem
// of the place it belongs to.
func (d *checker) dns() {
	for _, key := range []string{"nameserver", "default-nameserver"} {
		if n := d.c.setting("dns", key); n != nil && n.Kind == yaml.SequenceNode && len(n.Content) == 0 {
			d.add("error", n.Line, "dns."+key+" 至少需要一个服务器", "dns", key)
		}
	}
	if n := d.c.setting("dns", "respect-rules"); isOn(n) && len(tree.Items(d.c.setting("dns", "proxy-server-nameserver"))) == 0 {
		d.add("error", n.Line, "启用 dns.respect-rules 时需要填写 proxy-server-nameserver：连接节点之前，要先解析它的域名", "dns", "proxy-server-nameserver")
	}
	mode := d.c.setting("dns", "fake-ip-filter-mode")
	if strings.EqualFold(textOf(mode), "rule") && empty(d.c.setting("dns", "fake-ip-filter")) {
		d.add("error", mode.Line, "dns.fake-ip-filter-mode 为 rule 时，需要在 fake-ip-filter 中填写规则", "dns", "fake-ip-filter")
	}
	own := map[string]bool{}
	for part, sets := range tree.Pairs(d.c.Section("mihomo")) {
		for name := range tree.Pairs(sets) {
			own[name.Value] = own[name.Value] || plainKey(part.Value) == "rule-providers"
		}
	}
	for _, use := range d.c.nameUses() {
		if use.Type != "RULE-SET" || use.path[0] == "mihomo" && own[use.Value] {
			continue
		}
		where := use.setting()
		switch {
		case d.c.RuleProvider(use.Value) == nil:
			d.add("error", use.line, fmt.Sprintf("%s 使用的规则集「%s」不存在", where, use.Value), use.path...)
		case strings.Contains(use.Value, ":"):
			// Mihomo takes such a name for something else.
			d.add("error", use.line, fmt.Sprintf("规则集「%s」的名称包含冒号，不能用在 %s 中，请先重命名", use.Value, where), use.path...)
		}
	}
}

// servers checks what DNS servers have beside their address: parameters, and
// what they are reached through. Mihomo takes a name it does not know for that
// of a network interface, which no other client does.
func (d *checker) servers() {
	d.c.eachServer(func(path []any, n *yaml.Node, srv DNSServer) {
		if srv.Unknown != "" {
			d.add("warning", n.Line, fmt.Sprintf("DNS 服务器「%s」的参数 %s 无法识别，不会生效", n.Value, srv.Unknown), path...)
		}
		if _, known := d.outbounds[srv.Host]; srv.OfNode() && known && !d.c.answers(srv) {
			d.add("error", n.Line, fmt.Sprintf("DNS 服务器「%s」需要一个 %s 节点，「%s」不是", n.Value, node.TypeName(srv.Type), srv.Host), path...)
		} else if srv.OfNode() {
			d.outbound(srv.Host, n.Line, fmt.Sprintf("DNS 服务器「%s」的节点「%s」不存在", n.Value, srv.Host), path...)
		}
		if srv.Outbound != "" && srv.Outbound != ByRules && !slices.Contains(reserved, srv.Outbound) {
			msg := fmt.Sprintf("DNS 服务器「%s」的出口「%s」不存在", n.Value, srv.Outbound)
			if len(d.pending) == 0 {
				msg += "。网卡名称请写在 mihomo 部分的 dns 中"
			}
			d.outbound(srv.Outbound, n.Line, msg, path...)
		}
	})
}

// eachServer calls fn for the DNS servers in the settings.
func (c *Config) eachServer(fn func(path []any, n *yaml.Node, srv DNSServer)) {
	eachSetting(c.root, configSettings, nil, func(path []any, _, value *yaml.Node, s *setting) {
		if s == nil || s.is != syntaxes["server"] && s.is != syntaxes["bootstrap"] {
			return
		}
		for i, n := range tree.Items(value) {
			srv, ok := ParseDNSServer(n.Value)
			if !ok {
				continue
			}
			at := path
			if value.Kind == yaml.SequenceNode {
				at = append(slices.Clone(path), i)
			}
			fn(at, n, srv)
		}
	})
}

// tun checks what the settings of the virtual network card say together.
func (d *checker) tun() {
	redirect, route := d.c.setting("tun", "auto-redirect"), d.c.setting("tun", "auto-route")
	if isOn(redirect) && !empty(route) && !isOn(route) {
		d.add("error", redirect.Line, "tun.auto-redirect 需要同时启用 auto-route", "tun", "auto-redirect")
	}
	// Systems refuse to set up a card with less.
	least, why := 1280, "tun.mtu 至少为 1280。关闭 ipv6 后可以更小"
	if v6 := d.c.setting("ipv6"); !empty(v6) && !isOn(v6) {
		least, why = 68, "tun.mtu 至少为 68"
	}
	if mtu := d.c.setting("tun", "mtu"); numberOf(mtu) > 0 && numberOf(mtu) < least {
		d.add("error", mtu.Line, why, "tun", "mtu")
	}
	if name := d.c.setting("tun", "device"); !empty(name) && (len(name.Value) > 15 || strings.ContainsAny(name.Value, "/: \t")) {
		d.add("warning", name.Line, fmt.Sprintf("网卡名称「%s」不能在 Linux 上使用：最多 15 个字节，不能包含空格、斜杠和冒号", name.Value), "tun", "device")
	}
}
