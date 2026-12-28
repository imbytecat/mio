package profile

import (
	"fmt"
	"maps"
	"math"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/spell"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// fault is something wrong with a setting.
type fault struct {
	level string
	line  int
	// path leads to the setting, and at from there to what is wrong.
	path, at []any
	// text goes on after the name of the setting.
	text string
}

// inspector finds what is wrong with settings, by what they are to hold.
type inspector struct {
	faults []fault
	// loose says that Mihomo reads them out of what the YAML comes to, as it
	// does with everything in a list or under a name. A number may be in quotes
	// there, and "yes" is a text.
	loose bool
	// unknown is told of the settings nobody knows, and of those there are.
	unknown func(path []any, key *yaml.Node, others block)
}

func (in *inspector) add(level string, line int, path, at []any, text string) {
	in.faults = append(in.faults, fault{level, line, path, at, text})
}

// look goes through the value n that a key has.
func (in *inspector) look(f form, key, n *yaml.Node, path []any) {
	if f == nil || tree.IsNull(n) {
		return
	}
	needs := func(want string) { in.add("error", key.Line, path, nil, " 应为"+spaced(want)) }
	isMapping := func() bool {
		if n.Kind != yaml.MappingNode {
			needs("键值映射")
		}
		return n.Kind == yaml.MappingNode
	}
	switch f := f.(type) {
	case block:
		if !isMapping() {
			return
		}
		for key, value := range tree.Pairs(n) {
			if of, known := f.at(n, key.Value); known {
				in.look(of, key, value, behind(path, key.Value))
			} else {
				in.unknown(behind(path, key.Value), key, f)
			}
		}
	case partly:
		if f.block != nil && !isMapping() {
			return
		}
		for key, value := range tree.Pairs(n) {
			in.look(f.at(key.Value), key, value, behind(path, key.Value))
		}
		if n.Kind == yaml.SequenceNode {
			for i, item := range n.Content {
				in.look(f, item, item, behind(path, i))
			}
		}
	case entries:
		if !isMapping() {
			return
		}
		first := map[string]string{}
		for key, value := range tree.Pairs(n) {
			if f.key != nil {
				name, ok := f.key.read(key.Value)
				if same, twice := first[name]; !ok {
					in.add("error", key.Line, path, []any{key.Value}, " 中的“"+key.Value+"”应为"+spaced(f.key.name))
				} else if twice && same != key.Value {
					in.add("error", key.Line, path, []any{key.Value}, " 中的“"+key.Value+"”与“"+same+"”是同一个名称")
				} else {
					first[name] = key.Value
				}
			}
			in.look(f.of, key, value, behind(path, key.Value))
		}
	case list:
		one, single := f.of.(scalar)
		switch {
		case n.Kind != yaml.SequenceNode && f.orOne:
			in.look(f.of, key, n, path)
			return
		case n.Kind != yaml.SequenceNode:
			needs(map[bool]string{true: one.many()}[single] + "列表")
			return
		case f.orOne && len(n.Content) == 0:
			needs(one.is.name)
		}
		for i, item := range n.Content {
			if !single {
				in.look(f.of, item, item, behind(path, i))
			} else if want := one.wants(item, in.loose); want != "" {
				part := " 中的“" + item.Value + "”"
				if item.Kind != yaml.ScalarNode {
					part = " 的第 " + strconv.Itoa(i+1) + " 项"
				}
				in.add(one.level(item), item.Line, path, []any{i}, part+"应为"+spaced(want)+one.or(item))
			}
		}
	case either:
		if n.Kind == yaml.MappingNode {
			in.look(f.block, key, n, path)
		} else {
			in.look(f.text, key, n, path)
		}
	case scalar:
		if want := f.wants(n, in.loose); want != "" {
			in.add(f.level(n), key.Line, path, nil, " 应为"+spaced(want)+f.or(n))
		}
	case gone:
		in.add("warning", key.Line, path, nil, " 不起作用，"+string(f))
	}
}

// wants is what a value has to be, "" for one that is, or that says nothing.
func (s scalar) wants(n *yaml.Node, loose bool) string {
	quoted := ""
	if n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		quoted = "，不加引号"
	}
	switch {
	case tree.IsNull(n), n.Kind == yaml.ScalarNode && n.Value == "":
		return ""
	case s.kind == aSwitch:
		if loose && !slices.Contains([]string{"!!bool", "!!int"}, n.ShortTag()) || !loose && n.Decode(new(bool)) != nil {
			return "true 或 false" + quoted
		}
	case s.kind == aNumber:
		i, ok := integerOf(n, loose)
		if !ok {
			return "整数" + quoted
		}
		if i < s.least || i > s.most {
			return fmt.Sprintf("%d 到 %d 之间的整数", s.least, s.most)
		}
	case n.Kind != yaml.ScalarNode && s.is == nil:
		return "单个值"
	case s.is != nil:
		if _, ok := s.is.read(n.Value); !ok || n.Kind != yaml.ScalarNode {
			return s.is.name
		}
	}
	return ""
}

// integerOf is the whole number a value is.
func integerOf(n *yaml.Node, loose bool) (int, bool) {
	switch tag := n.ShortTag(); {
	case tag == "!!int", tag == "!!float":
		var x float64
		err := n.Decode(&x)
		return int(x), err == nil && x == math.Trunc(x)
	case tag == "!!str" && loose:
		i, err := strconv.ParseInt(n.Value, 0, 64)
		return int(i), err == nil
	}
	return 0, false
}

// many is what a list has several of.
func (s scalar) many() string {
	if s.kind == aNumber {
		return "整数"
	}
	return "文本"
}

// tolerates reports whether Mihomo does without a value it cannot read: only a
// text can be such.
func (s scalar) tolerates(n *yaml.Node) bool { return s.lenient && n.Kind == yaml.ScalarNode }

func (s scalar) level(n *yaml.Node) string {
	if s.tolerates(n) {
		return "warning"
	}
	return "error"
}

// or is what comes of anything else.
func (s scalar) or(n *yaml.Node) string {
	if s.tolerates(n) {
		return "，否则不起作用"
	}
	return ""
}

// spaced puts a space in front of Latin text that follows Chinese.
func spaced(s string) string {
	if s != "" && s[0] < 0x80 {
		return " " + s
	}
	return s
}

// about says something about the setting of that name, where "第 1 项" and the
// Chinese after it are one text.
func about(name, text string) string {
	if strings.HasSuffix(name, "项") {
		text = strings.TrimPrefix(text, " ")
	}
	return name + text
}

// unlike says that something is none of its kind Mio knows, and which one may
// be meant. Mihomo gets it all the same: it may be newer than what Mio knows.
func unlike(it, kind string, known []string) string {
	if meant := spell.Nearest(it, known); meant != "" {
		return "不是已知的" + kind + "，是否应为 " + meant + "？"
	}
	return "不是已知的" + kind + "，会原样交给 Mihomo"
}

// settings checks that each setting is what it should be, and that they fit
// together.
func (d *checker) settings() {
	held := holders(d.c.written)
	in := &inspector{}
	in.unknown = func(path []any, key *yaml.Node, others block) {
		if used, ok := held[key.Value]; !ok || len(path) > 1 {
			in.add("warning", key.Line, path, nil, " "+unlike(key.Value, "设置", slices.Sorted(maps.Keys(others))))
		} else if !used && !strings.HasPrefix(key.Value, spare) {
			in.add("warning", key.Line, path, nil, " 中的锚点没有被使用，不会写进设备的文件")
		}
	}
	for key, value := range tree.Pairs(d.c.root) {
		of, known := settings.at(d.c.root, key.Value)
		switch {
		case !known:
			in.unknown([]any{key.Value}, key, settings)
		case key.Value == geoSetting:
			d.adoptable(key.Line, "GEO 数据库由 Mio 下载，地址在规则库中设置，这里不需要 "+geoSetting, geoSetting)
		default:
			in.loose = key.Value == "listeners"
			in.look(of, key, value, []any{key.Value})
		}
	}
	in.loose = true
	for _, g := range d.c.Groups {
		in.look(groupSettings, g.node, g.node, []any{"proxy-groups", g.Index})
	}
	for _, f := range in.faults {
		d.add(f.level, f.line, about(d.c.called(f.path...), f.text), behind(f.path, f.at...)...)
		if f.level == "error" && f.path[0] == "proxy-groups" && len(f.path) > 2 {
			if _, draws := drawing[fmt.Sprint(f.path[2])]; draws {
				d.undrawn[f.path[1].(int)] = true
			}
		}
	}
	d.ports()
	d.listeners()
	d.hosts()
	d.dns()
	d.tun()
	if n := d.c.setting("sniffer", "sniff"); n != nil && len(n.Content) > 0 {
		for _, old := range []string{"sniffing", "port-whitelist"} {
			if n := d.c.setting("sniffer", old); !empty(n) {
				d.add("warning", n.Line, "sniffer."+old+" 是旧的写法，有 sniff 时不起作用", "sniffer", old)
			}
		}
	}
	if n := d.c.setting("external-ui"); !empty(n) && !filepath.IsLocal(n.Value) {
		d.add("warning", n.Line, "面板目录（external-ui）在 Mihomo 的配置目录之外，设备上的环境变量 SAFE_PATHS 允许它时才能加载这份配置", "external-ui")
	}
}

// listening are the settings that have Mihomo listen for connections.
var listening = [][]string{{"mixed-port"}, {"port"}, {"socks-port"}, {"redir-port"}, {"tproxy-port"},
	{"external-controller"}, {"external-controller-tls"}, {"dns", "listen"}}

// ports checks that everything can listen: when two settings ask for the same
// port, Mihomo leaves one of them out.
func (d *checker) ports() {
	value := func(path ...string) string { return textOf(d.c.setting(path...)) }
	home := "127.0.0.1"
	if isOn(d.c.setting("allow-lan")) {
		home = strings.Trim(value("bind-address"), "[]")
	}
	type address struct{ name, host, port string }
	var taken []address
	take := func(n *yaml.Node, host, port string, path ...any) {
		at := address{d.c.called(path...), host, port}
		i := slices.IndexFunc(taken, func(other address) bool {
			return other.port == at.port && (other.host == at.host || everywhere(other.host) || everywhere(at.host))
		})
		if i < 0 {
			taken = append(taken, at)
			return
		}
		d.add("error", n.Line, fmt.Sprintf("%s 与 %s 使用了同一个端口 %s", at.name, taken[i].name, at.port), path...)
	}
	for _, path := range listening {
		n, place := d.c.setting(path...), []any{}
		for _, key := range path {
			place = append(place, key)
		}
		host, port := home, textOf(n)
		if s, ok := readListen(port); ok {
			host, port, _ = net.SplitHostPort(s)
		} else if !validPort(port, false) {
			continue
		}
		if path[0] == "dns" && !isOn(d.c.setting("dns", "enable")) {
			continue
		}
		take(n, host, port, place...)
		if ip, _ := readAddress(host); strings.HasPrefix(path[0], "external-controller") && !ip.IsLoopback() && value("secret") == "" {
			d.add("warning", n.Line, path[0]+" 允许其他设备访问，请设置密钥（secret）", "secret")
		}
	}
	for i, l := range tree.Items(d.c.setting("listeners")) {
		// The others may only take UDP, or several ports.
		if n := tree.Lookup(l, "port"); slices.Contains([]string{"socks", "http", "mixed", "redir", "tproxy"}, textOf(tree.Lookup(l, "type"))) && validPort(textOf(n), false) {
			take(n, textOf(tree.Lookup(l, "listen")), textOf(n), "listeners", i, "port")
		}
	}
}

// everywhere tells whether a host to listen on stands for every address.
func everywhere(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err != nil || ip.IsUnspecified()
}

// listeners checks what tells the listeners apart.
func (d *checker) listeners() {
	named := map[string]bool{}
	for i, l := range tree.Items(d.c.setting("listeners")) {
		if tree.Mapping(l) == nil {
			continue
		}
		name, typ := textOf(tree.Lookup(l, "name")), textOf(tree.Lookup(l, "type"))
		who := "监听器“" + name + "”"
		if name == "" {
			who = joined("listeners", i)
		}
		if named[name] {
			d.add("error", l.Line, who+"的名称重复，每个监听器需要不同的 name", "listeners", i, "name")
		}
		named[name] = true
		switch {
		case typ == "":
			d.add("error", l.Line, who+"缺少 type", "listeners", i, "type")
		case !slices.Contains(listenerTypes, typ):
			d.add("warning", l.Line, who+"的类型“"+typ+"”"+unlike(typ, "类型", listenerTypes), "listeners", i, "type")
		}
	}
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
			d.add("error", key.Line, "hosts."+key.Value+" 填写多个值时，都应为 IP 地址", "hosts", key.Value)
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
	of := func(key string) *yaml.Node { return d.c.setting("dns", key) }
	for _, key := range []string{"nameserver", "default-nameserver"} {
		if n := of(key); n != nil && n.Kind == yaml.SequenceNode && len(n.Content) == 0 {
			d.add("error", n.Line, "dns."+key+" 至少需要一个服务器", "dns", key)
		}
	}
	if len(tree.Items(of("proxy-server-nameserver"))) == 0 {
		const first = "时需要填写 proxy-server-nameserver：连接节点之前，要先解析它的域名"
		if n := of("respect-rules"); isOn(n) {
			d.add("error", n.Line, "启用 dns.respect-rules "+first, "dns", "proxy-server-nameserver")
		}
		if n := of("proxy-server-nameserver-policy"); n != nil && len(n.Content) > 0 {
			d.add("error", n.Line, "填写 dns.proxy-server-nameserver-policy "+first, "dns", "proxy-server-nameserver")
		}
	}
	if d.c.idle([]any{"dns", "fake-ip-filter"}) {
		return
	}
	if ruled(d.c.setting("dns")) && empty(of("fake-ip-filter")) {
		d.add("error", of("fake-ip-filter-mode").Line, "dns.fake-ip-filter-mode 为 rule 时，需要在 fake-ip-filter 中填写规则", "dns", "fake-ip-filter")
	}
	v6 := d.c.setting("ipv6")
	if n := of("fake-ip-range"); n != nil && textOf(n) == "" && !tree.IsNull(n) && (empty(of("fake-ip-range6")) || !empty(v6) && !isOn(v6)) {
		d.add("error", n.Line, "dns.fake-ip-range 为空时，需要启用 ipv6 并填写 fake-ip-range6", "dns", "fake-ip-range")
	}
}

// servers checks what DNS servers have beside their address: parameters, and
// what they are reached through.
func (d *checker) servers() {
	d.c.eachText(func(path []any, n *yaml.Node, is *syntax) {
		srv, ok := parseDNSServer(n.Value)
		if !ok || is != serverText && is != bootstrapText {
			return
		}
		if srv.Unknown != "" {
			d.add("warning", n.Line, fmt.Sprintf("DNS 服务器“%s”的参数 %s 无法识别，不会生效", n.Value, srv.Unknown), path...)
		}
		if _, known := d.outbounds[srv.Host]; srv.ofNode() && known && !d.c.answers(srv) {
			d.add("error", n.Line, fmt.Sprintf("DNS 服务器“%s”需要一个 %s 节点，“%s”不是", n.Value, node.TypeName(srv.Type), srv.Host), path...)
		} else if srv.ofNode() {
			d.outbound(srv.Host, n.Line, fmt.Sprintf("DNS 服务器“%s”的节点“%s”不存在", n.Value, srv.Host), path...)
		}
		if d.outbounds[srv.Interface] != "" {
			d.add("error", n.Line, fmt.Sprintf("DNS 服务器“%s”的网卡“%s”与%s重名，Mihomo 会使用后者", n.Value, srv.Interface, kindNames[d.outbounds[srv.Interface]]), path...)
		}
		if srv.Outbound != "" && srv.Outbound != byRules {
			msg := fmt.Sprintf("DNS 服务器“%s”的出口“%s”不存在", n.Value, srv.Outbound)
			if len(d.pending) == 0 {
				msg += "。如果这是网卡的名称，请写成 #" + interfaceParam + "=" + srv.Outbound
			}
			d.outbound(srv.Outbound, n.Line, msg, path...)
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
		d.add("warning", name.Line, fmt.Sprintf("网卡名称“%s”不能在 Linux 上使用：最多 15 个字节，不能包含空格、斜杠和冒号", name.Value), "tun", "device")
	}
}
