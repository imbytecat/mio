package target

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

const daeID = "dae"

// Dae is for dae on Linux, from version 2.1, the first whose groups can be
// switched by hand.
var Dae = &Target{
	ID:          daeID,
	Name:        "dae",
	Requires:    "dae 2.1 或更新版本，只能在 Linux 上使用",
	ContentType: "text/plain; charset=utf-8",
	Ext:         ".dae",
	Settings: []SettingGroup{
		{"接管流量", []Setting{
			text("global.wan_interface", "上网网卡", "接管这台设备自己的流量。auto 会自动检测，多个用逗号分隔", "auto"),
			text("global.lan_interface", "局域网网卡", "用作网关时填写，接管来自局域网设备的流量，多个用逗号分隔", "br-lan"),
			toggle("global.auto_config_kernel_parameter", "自动设置内核参数", "用作网关时建议打开，会打开 IP 转发等内核参数", false),
			toggle("global.disable_waiting_network", "启动时不等待网络", "默认等到网络连通后才开始工作", false),
		}},
		{"连接节点", []Setting{
			choice("global.dial_mode", "目标地址", "连接节点时把域名还是 IP 交给它", "domain",
				Option{"domain", "嗅探到的域名"}, Option{"domain+", "域名，不核对真伪"}, Option{"domain++", "域名，并按它重新分流"}, Option{"ip", "IP"}),
			text("global.sniffing_timeout", "嗅探超时", "等待连接发出第一段数据的时间，延迟高的网络可以加大", "30ms"),
			choice("global.tls_implementation", "TLS 实现", "uTLS 可以模仿浏览器的 TLS 指纹，自动时只在节点要求时使用", "",
				Option{"", "自动"}, Option{"tls", "Go 标准库"}, Option{"utls", "uTLS"}),
			text("global.utls_imitate", "模仿的浏览器", "对所有节点生效，例如 firefox_auto", "节点中最常用的"),
			toggle("global.allow_insecure", "跳过所有证书验证", "对所有节点生效，会让连接失去保护", false),
			toggle("global.mptcp", "多路径 TCP（MPTCP）", "节点也支持时才有效果。有节点要求时会自动打开", false),
		}},
		{"节点测速", []Setting{
			text("global.tcp_check_url", "测速地址", "网址后面用逗号加上它的 IP，可以避免 DNS 污染影响结果", "http://cp.cloudflare.com,1.1.1.1"),
			text("global.check_interval", "测速间隔", "例如 30s", "跟随策略组"),
			text("global.check_tolerance", "切换容差", "新节点至少快这么多时才切换，例如 50ms", "跟随策略组"),
			text("global.udp_check_dns", "UDP 测试服务器", "用一次 DNS 查询检查节点能否转发 UDP", "dns.google:53,8.8.8.8"),
		}},
		{"DNS", []Setting{
			choice("dns.ipversion_prefer", "优先的 IP 版本", "域名有这种地址时，不返回另一种", "",
				Option{"", "不限"}, Option{"4", "IPv4"}, Option{"6", "IPv6"}),
			toggle("dns.optimistic_cache", "乐观缓存", "记录过期后先返回旧结果，同时在后台更新", true),
			text("global.bootstrap_resolver", "引导服务器", "解析 DNS 服务器和节点的域名，只能填写 IP 和端口", "223.5.5.5:53"),
		}},
	},
	GroupSettings: []Setting{
		text("name", "dae 中的名称", "dae 的策略组只能用英文和数字命名，留空时自动生成", "proxy"),
		choice("policy", "选择方式", "按策略组里的所有节点计算", "",
			Option{"", "跟随策略组类型"}, Option{"min_moving_avg", "平均延迟最低"}, Option{"min", "上次延迟最低"},
			Option{"min_avg10", "最近 10 次平均延迟最低"}, Option{"random", "随机"}),
		text("tcp_check_url", "测速地址", "网址后面用逗号加上它的 IP，可以避免 DNS 污染影响结果", "http://cp.cloudflare.com,1.1.1.1"),
	},
	generate: func(p *profile.Plan) (*yaml.Node, []Note, error) {
		d := newDae(p, at(p.Section(daeID), "global"))
		root, err := d.config()
		return root, d.list, err
	},
	encode: encodeDae,
}

// dae puts a dae config together.
type dae struct {
	notes
	plan *profile.Plan
	// own are the global settings the profile has for dae itself, and
	// insecure whether these skip the check of all certificates.
	own      *yaml.Node
	insecure bool

	// labels are the names of the usable nodes in the file, by those in the
	// profile, and order and links these nodes in the order of the file.
	labels       map[string]string
	order, links []string
	// What nodes want that dae has one setting for.
	browsers map[string]int
	mptcp    bool
	hop      string
	skipped  []string

	byName map[string]*profile.PlannedGroup
	// exits are what the names of groups, and of nodes rules use directly,
	// come down to.
	exits map[string]string
	taken map[string]bool
	tree  *yaml.Node
	// interval and tolerance are those of the first group that tests its
	// nodes.
	interval, tolerance int

	servers   []dnsServer
	serverIDs map[string]bool
	bootstrap string

	sets    map[string]*ruleList
	geoSets map[string]condition
}

func newDae(p *profile.Plan, own *yaml.Node) *dae {
	d := &dae{notes: notes{client: daeID}, plan: p, own: own, labels: map[string]string{}, browsers: map[string]int{},
		byName: map[string]*profile.PlannedGroup{}, exits: map[string]string{}, taken: map[string]bool{},
		serverIDs: map[string]bool{}, sets: map[string]*ruleList{}, geoSets: map[string]condition{}}
	d.insecure = d.says("allow_insecure") == "true"
	for i := range p.Groups {
		d.byName[p.Groups[i].Name] = &p.Groups[i]
	}
	return d
}

// dae's own outbounds, and what they are to a profile.
const (
	daeDirect = "direct"
	daeBlock  = "block"
)

var daeExits = map[string]string{direct: daeDirect, reject: daeBlock}

func (d *dae) config() (*yaml.Node, error) {
	if err := d.nodes(); err != nil {
		return nil, err
	}
	d.groups()
	dns, err := d.dns()
	if err != nil {
		return nil, err
	}
	routing, err := d.routing()
	if err != nil {
		return nil, err
	}
	d.takeover()
	root := obj("global", d.global(), "node", d.links, "group", d.tree, "dns", dns, "routing", routing, "api", d.api())
	if size := textSize(root); size >= daeLarge {
		d.changed(fmt.Sprintf("Geo 分类和规则集逐条写进了文件，约 %.0f MB，dae 读取时需要约 %d MB 内存。内存小的路由器可以换用较小的分类，例如用 geolocation-cn 代替 cn",
			float64(size)/(1<<20), size*10>>20*10), "rules")
	}
	return root, nil
}

// daeLarge is how much text is worth a word: reading it takes dae about a
// hundred times the memory, and it often runs on routers.
const daeLarge = 1 << 20

func textSize(n *yaml.Node) int {
	total := len(n.Value)
	for _, child := range n.Content {
		total += textSize(child)
	}
	return total
}

// says is a global setting the profile has for dae itself.
func (d *dae) says(key string) string {
	if n := at(d.own, key); n != nil {
		return n.Value
	}
	return ""
}

// takeover notes what is different about the traffic dae handles.
func (d *dae) takeover() {
	set := d.plan.Settings
	for _, port := range []struct {
		key string
		n   int
	}{{"mixed-port", set.MixedPort}, {"port", set.Port}, {"socks-port", set.SocksPort}, {"redir-port", set.RedirPort}, {"tproxy-port", set.TProxyPort}} {
		if port.n > 0 {
			d.lost("dae 直接接管流量，没有代理端口", port.key)
		}
	}
	if !profile.On(set.Tun.Enable, true) {
		d.changed("dae 总会接管流量，关闭 TUN 对它没有作用", "tun", "enable")
	}
	if len(set.Tun.IncludeInterface) == 0 && d.says("lan_interface") == "" {
		d.changed("现在只接管这台设备自己的流量。用作网关时，请在 dae 的设置里填写局域网网卡（lan_interface）", daeID, "global", "lan_interface")
	}
	t := set.Tun
	var limits []string
	for _, l := range []struct {
		key string
		n   int
	}{{"route-address", len(t.RouteAddress)}, {"exclude-interface", len(t.ExcludeInterface)}, {"include-uid", len(t.IncludeUID)}, {"exclude-uid", len(t.ExcludeUID)},
		{"include-android-user", len(t.IncludeAndroidUser)}, {"include-package", len(t.IncludePackage)}, {"exclude-package", len(t.ExcludePackage)}} {
		if l.n > 0 {
			limits = append(limits, l.key)
		}
	}
	if len(limits) > 0 {
		d.lost("dae 没有这些限制接管范围的设置，已忽略："+strings.Join(limits, "、"), "tun")
	}
	if set.DNS.Enable && hijacked(t.DNSHijack) != "53" {
		d.changed("dae 接管发往 53 端口的所有 DNS 查询，不能改为其他端口", "tun", "dns-hijack")
	}
	if profile.On(set.DNS.UseHosts, true) && len(set.Hosts) > 0 {
		d.lost(fmt.Sprintf("dae 没有自定义 Hosts（hosts），已忽略 %d 条", len(set.Hosts)), "hosts")
	}
	if set.Mode == "global" || set.Mode == "direct" {
		d.changed("dae 没有全局和直连模式，总是按规则分流", "mode")
	}
}

func (d *dae) global() *yaml.Node {
	set := d.plan.Settings
	level := set.LogLevel
	switch level {
	case "silent":
		level = "error"
	case "warning":
		level = "warn"
	}
	browser := ""
	for _, name := range slices.Sorted(maps.Keys(d.browsers)) {
		if browser == "" || d.browsers[name] > d.browsers[browser] {
			browser = name
		}
	}
	hop, _, _ := strings.Cut(d.hop, "-")
	n, _ := strconv.Atoi(hop)
	return obj("log_level", level, "wan_interface", cmp.Or(set.InterfaceName, "auto"), "lan_interface", set.Tun.IncludeInterface,
		"so_mark_from_dae", positive(set.RoutingMark), "check_interval", seconds(d.interval),
		"check_tolerance", milliseconds(d.tolerance), "tls_implementation", when(browser != "", "utls"), "utls_imitate", browser,
		"mptcp", when(d.mptcp, true), "udphop_interval", seconds(n), "bootstrap_resolver", d.bootstrap)
}

// groups works out what each group of the profile comes down to. Those of
// dae only have nodes, so a group for choosing between groups can only be
// what is chosen without a choice.
func (d *dae) groups() {
	d.tree = obj()
	type made struct {
		*profile.PlannedGroup
		section *yaml.Node
		nodes   []string
	}
	var own []made
	aliases := map[string]string{}
	var fixed, thinned, opened, emptied, numbered []string
	for i := range d.plan.Groups {
		g := &d.plan.Groups[i]
		section := g.Section(daeID)
		chosen := at(section, daePolicy) != nil || at(section, daeFilter) != nil
		first := ""
		var nodes []string
		groups, exits := false, false
		for _, m := range g.ByChoice() {
			switch {
			case d.labels[m] != "":
				nodes = append(nodes, m)
			case d.byName[m] != nil:
				groups = true
			case slices.Contains(profile.Builtins, m):
				if exits = true; daeExits[canonical(m)] == "" {
					continue
				}
			default:
				// Nodes dae cannot use have notes of their own.
				continue
			}
			first = cmp.Or(first, m)
		}
		pick := g.Type == "select" && !chosen
		if groups && !pick {
			nodes = d.nodesOf(g, map[string]bool{})
		}
		if own := at(section, daeFilter) != nil; pick && first != "" && d.labels[first] == "" || len(nodes) == 0 && !own {
			aliases[g.Name] = cmp.Or(first, reject)
			if first != "" {
				fixed = append(fixed, g.Name)
			} else {
				emptied = append(emptied, g.Name)
			}
			continue
		}
		if groups && !pick {
			opened = append(opened, g.Name)
		}
		if exits || groups && pick {
			thinned = append(thinned, g.Name)
		}
		own = append(own, made{g, section, nodes})
	}
	for _, g := range own {
		name := g.Name
		if n := at(g.section, "name"); n != nil {
			name = n.Value
		}
		id := slug(name, "group", d.taken)
		if d.exits[g.Name] = id; !strings.ContainsFunc(name, isLatin) {
			numbered = append(numbered, g.Name+"（"+id+"）")
		}
	}
	for _, g := range d.plan.Groups {
		name := g.Name
		for range len(d.plan.Groups) {
			next, ok := aliases[name]
			if !ok {
				break
			}
			name = next
		}
		d.exits[g.Name] = cmp.Or(d.exits[name], daeExits[canonical(name)], daeBlock)
	}
	for _, g := range own {
		out := d.nodeGroup(g.PlannedGroup, g.nodes)
		overlay(out, g.section)
		if i := indexOf(out, "name"); i >= 0 {
			out.Content = slices.Delete(out.Content, i, i+2)
		}
		put(d.tree, d.exits[g.Name], out)
	}
	for _, note := range []struct {
		message string
		names   []string
	}{
		{"dae 的策略组只能包含节点，不能切换到其他策略组或 DIRECT：默认成员不是节点时，会固定使用它。涉及 ", fixed},
		{"dae 的策略组只能包含节点，已去掉其他策略组和 DIRECT 这样的成员。涉及 ", thinned},
		{"dae 的策略组只能包含节点，嵌套的策略组已换成其中的节点。涉及 ", opened},
		{"没有 dae 能用的节点，经过这些策略组的连接会被拒绝：", emptied},
	} {
		if len(note.names) > 0 {
			d.changed(note.message+counted(note.names, "个策略组"), "proxy-groups", d.byName[note.names[0]].Index)
		}
	}
	if len(numbered) > 0 {
		// All of them, as nothing else tells which is which.
		d.changed("dae 的策略组只能用英文和数字命名，其他名称已改用编号："+strings.Join(numbered, "、")+"。可以在策略组的 dae 设置里指定名称", "proxy-groups")
	}
}

// nodesOf lists the usable nodes of a group and of the groups in it.
func (d *dae) nodesOf(g *profile.PlannedGroup, seen map[string]bool) []string {
	seen[g.Name] = true
	var out []string
	for _, m := range g.Members {
		if inner := d.byName[m]; inner != nil && !seen[m] {
			out = append(out, d.nodesOf(inner, seen)...)
		} else if d.labels[m] != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// nodeGroup writes a group of nodes.
func (d *dae) nodeGroup(g *profile.PlannedGroup, nodes []string) *yaml.Node {
	out := obj()
	switch {
	case g.Type == "fallback":
		// Far enough apart that the first one that works always wins.
		var filters []string
		for i, name := range nodes {
			filter := d.named(name)
			if i > 0 {
				filter += fmt.Sprintf(" [add_latency: %ds]", i*10)
			}
			filters = append(filters, filter)
		}
		put(out, daeFilter, filters)
	case len(nodes) < len(d.order) || d.guests():
		put(out, daeFilter, d.named(nodes...))
	}
	switch g.Type {
	case "select":
		// Members are in the order of the nodes, not of the group.
		in := map[string]bool{}
		for _, name := range nodes {
			in[name] = true
		}
		n := 0
		for _, name := range d.order {
			if len(nodes) > 0 && name == nodes[0] {
				break
			}
			if in[name] {
				n++
			}
		}
		policy := "select"
		if n > 0 {
			policy = fmt.Sprintf("select(%d)", n)
		}
		return put(out, daePolicy, policy)
	case "load-balance":
		put(out, daePolicy, "random")
		if g.Strategy != "" && g.Strategy != "round-robin" {
			d.changed("dae 的负载均衡组只能随机选择节点", "proxy-groups", g.Index)
		}
	default:
		put(out, daePolicy, "min_moving_avg")
	}
	if u, err := url.Parse(g.URL); err == nil && g.URL != "" && u.Hostname() != "cp.cloudflare.com" && d.says("tcp_check_url") == "" {
		d.changed("dae 用自带的 cp.cloudflare.com 测速，没有使用策略组的测速地址：它由设备自己解析这个地址，DNS 被污染时所有节点都会显示不可用。需要时可以在 dae 的设置里修改",
			"proxy-groups", g.Index, "url")
	}
	if d.interval == 0 {
		d.interval, d.tolerance = g.Interval, g.Tolerance
	}
	return put(out, "check_interval", when(g.Interval != d.interval, seconds(g.Interval)),
		"check_tolerance", when(g.Tolerance != d.tolerance, milliseconds(g.Tolerance)))
}

// guests reports whether the profile's section brings nodes of its own. A
// group without a filter would take them in.
func (d *dae) guests() bool {
	section := d.plan.Section(daeID)
	for i := 0; section != nil && i+1 < len(section.Content); i += 2 {
		if key, _ := operator(section.Content[i].Value); slices.Contains(daeLists, key) && !empty(section.Content[i+1]) {
			return true
		}
	}
	return false
}

// named is a filter for nodes by their names.
func (d *dae) named(nodes ...string) string {
	t := term{fn: "name"}
	for _, name := range nodes {
		t.params = append(t.params, param{value: d.labels[name]})
	}
	return t.call()
}

// outbound is what the connections for a name of the profile go to; "" for
// one that says nothing about them. Nodes get a group of their own, as rules
// can only name groups.
func (d *dae) outbound(name string) string {
	if out := cmp.Or(d.exits[name], daeExits[canonical(name)]); out != "" {
		return out
	}
	if canonical(name) == pass {
		return ""
	}
	if d.labels[name] == "" {
		return daeBlock
	}
	id := slug(name, "node", d.taken)
	d.exits[name] = id
	put(d.tree, id, obj(daeFilter, d.named(name), daePolicy, "fixed(0)"))
	return id
}

// daeLines are the lines of a list of rules.
type daeLines struct {
	list     []*yaml.Node
	fallback string
	weight
}

// add writes a line for each alternative of a condition.
func (l *daeLines) add(c condition, outbound string) {
	for _, terms := range c {
		l.list = append(l.list, tree(line(terms, outbound)))
		l.weight.add(terms, outbound)
	}
}

// routing sends connections where the profile's rules say.
func (d *dae) routing() (*yaml.Node, error) {
	var lines daeLines
	// What tests the network must see it as it is, and nothing else can
	// deliver multicast and broadcast.
	lines.add(among("pname", "NetworkManager"), daeDirect)
	lines.add(among("dip", "224.0.0.0/3", "ff00::/8"), daeDirect)
	if exclude := d.plan.Settings.Tun.RouteExclude; len(exclude) > 0 {
		lines.add(among("dip", exclude...), "must_direct")
	}
	d.pins(&lines)
	lines.fallback = daeDirect
	lost := d.refused()
	var dead []string
	for _, r := range d.plan.Rules {
		out := d.outbound(r.Outbound)
		if out == "" {
			d.lost("dae 没有 PASS，已跳过使用它的规则", r.Path...)
			continue
		}
		if out == daeBlock && d.byName[r.Outbound] == nil && canonical(r.Outbound) != reject {
			dead = append(dead, r.Line)
		}
		if r.Type == rule.Match {
			lines.fallback = out
			break
		}
		c, err := d.condition(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			lost.add(r.Line, err, r.Path...)
			continue
		}
		if err != nil {
			return nil, err
		}
		lines.add(c, out)
	}
	lost.report("", "条规则")
	if len(dead) > 0 {
		d.changed("规则指定的节点在 dae 里不可用，匹配的连接会被拒绝："+counted(dead, "条规则"), "rules")
	}
	if lines.total >= daeEntries {
		d.lost(fmt.Sprintf("规则太多：dae 最多接受 %d 组条件，这份配置有 %d 组，dae 会拒绝加载。同类且出口相同的规则放在一起可以减少数量", daeEntries, lines.total+1), "rules")
	}
	return obj(daeRules, lines.list, daeFallback, lines.fallback), nil
}

// api is dae's own way to look at it and to switch groups.
func (d *dae) api() *yaml.Node {
	set := d.plan.Settings
	host, port, err := net.SplitHostPort(set.Controller)
	if err != nil {
		return nil
	}
	host = cmp.Or(host, "0.0.0.0")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	visible := !strings.ContainsFunc(set.Secret, func(r rune) bool { return r <= ' ' || r >= 0x7f || r == ',' })
	switch {
	case !visible:
		d.lost("没有写入 dae 的控制接口：它的密钥只能包含英文、数字和除逗号以外的符号", "secret")
		return nil
	case set.Secret == "" && !addr.IsLoopback():
		d.lost("没有写入 dae 的控制接口：允许其他设备访问时，必须设置密钥（secret）", "external-controller")
		return nil
	}
	d.changed("控制接口（external-controller）换成了 dae 自己的接口，Clash 面板不能使用", "external-controller")
	origins := slices.DeleteFunc(slices.Clone(set.CORS.Origins), func(o string) bool {
		return !strings.HasPrefix(o, "http://") && !strings.HasPrefix(o, "https://") || strings.Contains(o, "*")
	})
	return obj("enabled", true, "listen", net.JoinHostPort(host, port), "secret", set.Secret,
		"allow_anonymous_loopback", when(set.Secret == "", true), "allow_origins", origins)
}
