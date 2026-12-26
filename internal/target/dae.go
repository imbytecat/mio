package target

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

const daeID = "dae"

// Dae is for dae on Linux, from version 2.1, the first whose groups can be
// switched by hand.
var Dae = &Target{
	ID:       daeID,
	Name:     "dae",
	Clients:  "Linux 上的透明代理，常用于路由器和网关",
	Requires: "dae 2.1 或更新版本",
	// dae refuses a config that others can read, and one that is not valid
	// must not take the place of one that is.
	Command: "(umask 077; curl -fsSL '{address}' -o /etc/dae/new.dae && dae validate -c /etc/dae/new.dae && " +
		"mv /etc/dae/new.dae /etc/dae/config.dae && dae reload)",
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
			text("global.sniffing_timeout", "嗅探超时", "等待连接发出第一段数据的时间，延迟高的网络可以加大", "30ms").is(durationForm),
			choice("global.tls_implementation", "TLS 实现", "uTLS 可以模仿浏览器的 TLS 指纹，自动时只在节点要求时使用", "",
				Option{"", "自动"}, Option{"tls", "Go 标准库"}, Option{"utls", "uTLS"}),
			choice("global.utls_imitate", "模仿的浏览器", "使用 uTLS 时对所有节点生效", "",
				Option{"", "节点中最常用的"}, Option{"chrome_auto", "Chrome"}, Option{"firefox_auto", "Firefox"}, Option{"safari_auto", "Safari"},
				Option{"ios_auto", "iOS"}, Option{"edge_auto", "Edge"}, Option{"360_auto", "360"}, Option{"qq_auto", "QQ"}, Option{"random", "随机"}).
				or(`(chrome|firefox|safari|ios|android|edge|360|qq)(_\w+)?|randomized\w*`),
			toggle("global.allow_insecure", "跳过所有证书验证", "对所有节点生效，会让连接失去保护", false),
			toggle("global.mptcp", "多路径 TCP（MPTCP）", "节点也支持时才有效果。有节点要求时会自动打开", false),
		}},
		{"节点测速", []Setting{
			text("global.tcp_check_url", "测速地址", "网址后面用逗号加上它的 IP，可以避免 DNS 污染影响结果", "http://cp.cloudflare.com,1.1.1.1").is(checkURLForm),
			text("global.check_interval", "测速间隔", "例如 30s", "跟随策略组").is(intervalForm),
			text("global.check_tolerance", "切换容差", "新节点至少快这么多时才切换，例如 50ms", "跟随策略组").is(durationForm),
			text("global.udp_check_dns", "UDP 测试服务器", "用一次 DNS 查询检查节点能否转发 UDP", "dns.google:53,8.8.8.8").is(checkDNSForm),
		}},
		{"DNS", []Setting{
			choice("dns.ipversion_prefer", "优先的 IP 版本", "域名有这种地址时，不返回另一种", "",
				Option{"", "不限"}, Option{"4", "IPv4"}, Option{"6", "IPv6"}).is(versionForm),
			toggle("dns.optimistic_cache", "乐观缓存", "记录过期后先返回旧结果，同时在后台更新", true),
			text("global.bootstrap_resolver", "引导服务器", "解析 DNS 服务器和节点的域名，只能填写 IP 和端口", "223.5.5.5:53").is(resolverForm),
		}},
	},
	GroupSettings: []Setting{
		text("name", "dae 中的名称", "dae 的策略组只能用英文和数字命名，留空时自动生成", "proxy").is(nameForm),
		choice("policy", "选择方式", "按策略组里的所有节点计算", "",
			Option{"", "跟随策略组类型"}, Option{"min_moving_avg", "平均延迟最低"}, Option{"min", "上次延迟最低"},
			Option{"min_avg10", "最近 10 次平均延迟最低"}, Option{"random", "随机"}).or(`(fixed|select)\(\d+\)|select`).is(policyForm),
		text("tcp_check_url", "测速地址", "网址后面用逗号加上它的 IP，可以避免 DNS 污染影响结果", "http://cp.cloudflare.com,1.1.1.1").is(checkURLForm),
	},
	values:      daeValues,
	groupValues: daeValues,
	shape: aBlock.only(parts{
		"global": aBlock, "node": lineBlock, "subscription": lineBlock, "include": lineBlock, "api": aBlock,
		"dns":     aBlock.with(parts{"upstream": aBlock, "routing": aBlock.of(ruleBlock)}),
		"group":   aBlock.of(aBlock),
		"routing": ruleBlock,
	}),
	generate: func(t *Target, p *profile.Plan) (*yaml.Node, *notes, error) {
		d := newDae(t, p, t.shape.own(p.Section(t.ID)))
		root, err := d.config()
		return root, &d.notes, err
	},
	encode: encodeDae,
}

// dae puts a dae config together.
type dae struct {
	notes
	plan *profile.Plan
	// own is what the profile says for dae itself, globals the settings there
	// for all of it, and insecure whether these skip the check of all
	// certificates.
	own, globals *yaml.Node
	insecure     bool

	// labels are the names of the usable nodes in the file, by those in the
	// profile, and order and links these nodes in the order of the file.
	labels       map[string]string
	order, links []string
	// hosts are the names of the servers these nodes are reached at first,
	// by the nodes that need one looked up.
	hosts map[string]string
	// straights are the nodes that connect directly, which dae has no
	// need of.
	straights map[string]bool
	// fine tells the nodes others can go through, as far as that is known.
	fine map[string]bool
	// What nodes want that dae has one setting for.
	browsers map[string]int
	hops     map[int]int
	mptcp    bool
	skipped  []string

	byName map[string]*profile.PlannedGroup
	// more is what the profile's section for dae says about its groups.
	more map[string][]*yaml.Node
	// exits are what the names of groups, and of nodes rules use directly,
	// come down to.
	exits map[string]string
	taken map[string]bool
	tree  *yaml.Node
	// interval and tolerance are what groups test their nodes with that do
	// not say otherwise.
	interval, tolerance int

	servers   []dnsServer
	serverIDs map[string]bool
	bootstrap string

	sets    map[side]*ruleList
	geoSets map[string]condition
	// lines are the rules of the profile.
	lines daeLines
}

func newDae(t *Target, p *profile.Plan, own *yaml.Node) *dae {
	d := &dae{notes: notes{target: t}, plan: p, own: own, globals: t.shape.wants(own, "global"), labels: map[string]string{}, hosts: map[string]string{},
		straights: map[string]bool{}, fine: map[string]bool{}, browsers: map[string]int{}, hops: map[int]int{},
		byName: map[string]*profile.PlannedGroup{}, more: map[string][]*yaml.Node{}, exits: map[string]string{}, taken: map[string]bool{},
		serverIDs: map[string]bool{}, sets: map[side]*ruleList{}, geoSets: map[string]condition{}}
	d.insecure, _ = daeSwitch(d.says("allow_insecure"))
	for i := range p.Groups {
		d.byName[p.Groups[i].Name] = &p.Groups[i]
	}
	d.share()
	return d
}

// dae's own outbounds.
const (
	daeDirect = "direct"
	daeBlock  = "block"
)

// builtin is the outbound of dae's own that does what one of the profile
// does; "" for any other.
func (d *dae) builtin(name string) string {
	switch {
	case d.straights[name], canonical(name) == direct:
		return daeDirect
	case canonical(name) == reject:
		return daeBlock
	}
	return ""
}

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
	d.translate()
	root := obj("global", d.global(), "node", d.links, "group", d.tree, "dns", dns, "routing", routing, "api", d.api())
	d.lay(root, d.own)
	// The section may have rules in the place of these.
	if n := d.lines.total + 1; n > daeEntries && slices.Contains(tree.Items(tree.Lookup(tree.Lookup(root, "routing"), daeRules)), d.lines.list[0]) {
		return nil, fmt.Errorf("规则太多：dae 最多接受 %d 组条件，这份配置有 %d 组。同类且出口相同的规则放在一起可以减少数量", daeEntries, n)
	}
	if size := textSize(root); size >= daeLarge {
		d.changed(fmt.Sprintf("Geo 分类和规则集逐条写进了文件，约 %.0f MB，dae 读取时需要约 %d MB 内存。内存小的路由器可以换用较小的分类，例如用 geolocation-cn 代替 cn",
			float64(size)/(1<<20), size*10>>20*10), "rules")
	}
	return root, d.whole(root)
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
	text, _ := joinedText(tree.Lookup(d.globals, key))
	return text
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
	if len(set.Hosts) > 0 {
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
	browser, hop := majority(d.browsers), majority(d.hops)
	return obj("log_level", level, "wan_interface", cmp.Or(set.InterfaceName, "auto"), "lan_interface", set.Tun.IncludeInterface,
		"so_mark_from_dae", positive(set.RoutingMark), "check_interval", seconds(d.interval),
		"check_tolerance", milliseconds(d.tolerance), "tls_implementation", when(browser != "", "utls"), "utls_imitate", browser,
		"mptcp", when(d.mptcp, true), "udphop_interval", when(hop != usualHop, seconds(hop)), "bootstrap_resolver", d.bootstrap)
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
		l.list = append(l.list, asNode(line(terms, outbound)))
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
	d.lines = lines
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
	_, err = daeQuoted(set.Secret)
	switch {
	case !visible || err != nil:
		d.lost("没有写入 dae 的控制接口：它的密钥只能包含英文、数字和除逗号以外的符号，不能同时有单引号和双引号，也不能以反斜杠结尾", "secret")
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
