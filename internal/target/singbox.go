package target

import (
	"cmp"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

const (
	singboxID   = "sing-box"
	singboxLink = "sing-box://import-remote-profile?url={url}#{name}"
)

// SingBox is for sing-box and its apps, from version 1.14, the first whose
// DNS rules can judge answers.
var SingBox = &Target{
	ID:          singboxID,
	Name:        "sing-box",
	Clients:     "Android、iOS、macOS 上的官方客户端和命令行版",
	Requires:    "sing-box 1.14 或更新版本",
	Link:        singboxLink,
	Code:        singboxLink,
	ContentType: "application/json; charset=utf-8",
	Ext:         ".json",
	Settings: []SettingGroup{
		{"TUN", []Setting{
			toggle("inbounds.tun-in.auto_redirect", "自动重定向（auto_redirect）", "仅限 Linux，性能更好，并避免与 Docker 网络冲突。其他系统的 sing-box 会拒绝启动", false),
			text("inbounds.tun-in.interface_name", "网卡名称", "不同系统对名称的要求不同，例如 macOS 只接受 utun 开头", "自动"),
			choice("inbounds.tun-in.dns_mode", "DNS 接管方式", "劫持会接管所有发往 53 端口的查询", "hijack",
				Option{"hijack", "劫持"}, Option{"native", "仅设置系统 DNS"}, Option{"disabled", "不接管"}),
			text("inbounds.tun-in.udp_timeout", "UDP 会话超时", "空闲多久后结束 UDP 会话", "5m").is(timeoutForm),
		}},
		{"路由", []Setting{
			toggle("route.override_android_vpn", "接管其他 VPN", "仅限 Android，让流量经过 sing-box 后再进入其他 VPN。其他系统的 sing-box 会拒绝启动", false),
			number("route.default_mark", "路由标记", "仅限 Linux，与自动重定向冲突。其他系统的 sing-box 会拒绝启动", "不使用").is(markForm),
			toggle("route.find_process", "始终查找进程", "没有进程规则时也在日志中显示发起连接的进程", false),
		}},
		{"DNS", []Setting{
			toggle("dns.optimistic", "乐观缓存", "记录过期后先返回旧结果，同时在后台更新", false),
			number("dns.cache_capacity", "缓存容量", "最多缓存的记录数", "4096"),
			text("dns.client_subnet", "客户端子网（ECS）", "随查询附带的网段，帮助 CDN 选择更近的节点", "不附带").is(subnetForm),
			toggle("experimental.cache_file.store_dns", "保存 DNS 缓存", "重启后继续使用之前的解析结果", false),
		}},
		{"其他", []Setting{
			toggle("log.timestamp", "日志显示时间", "", false),
			text("experimental.clash_api.external_ui_download_detour", "面板下载出口", "下载外部控制面板时使用的策略组或节点", "直连"),
			toggle("ntp.enabled", "时间同步（NTP）", "系统时间不准时，部分协议无法连接", false),
			text("ntp.server", "NTP 服务器", "对时用的服务器", "time.apple.com"),
		}},
	},
	GroupSettings: []Setting{
		toggle("interrupt_exist_connections", "切换时断开连接", "切换节点后断开经过旧节点的连接", false),
		text("idle_timeout", "闲置超时", "超过这个时间没有使用时暂停测速，不能小于测速间隔", "30m").is(idleForm).of(automatic...),
	},
	values:      singboxValues,
	groupValues: singboxValues,
	shape: aBlock.only(parts{
		"$schema": aLine, "log": aBlock, "ntp": aBlock, "certificate": aBlock,
		"dns": aBlock.with(parts{
			"servers": aList.having(entryShape{by: "tag", whole: typed}),
			"rules":   aList.of(aBlock),
		}),
		"certificate_providers": aList.having(entryShape{by: "tag", whole: typed, foreign: true}),
		"http_clients":          aList.having(entryShape{by: "tag", named: true}),
		"network_namespaces":    aList.having(entryShape{by: "tag", foreign: true}),
		"endpoints":             aList.having(entryShape{by: "tag", whole: typed, known: true}),
		"inbounds":              aList.having(entryShape{by: "tag", whole: typed}),
		"outbounds":             aList.having(entryShape{by: "tag", whole: typed, known: true}).of(singboxGroup),
		"services":              aList.having(entryShape{by: "tag", whole: typed, foreign: true}),
		"route": aBlock.with(parts{
			"rules":    aList.of(aBlock),
			"rule_set": aList.having(entryShape{by: "tag", named: true, whole: wholeSet}),
		}),
		"experimental": aBlock.only(parts{"cache_file": aBlock, "clash_api": aBlock, "v2ray_api": aBlock, "debug": aBlock}),
	}),
	groupShape: singboxGroup,
	generate: func(t *Target, p *profile.Plan) (*yaml.Node, *notes, error) {
		s := newSingbox(t, p)
		root, err := s.config()
		return root, &s.notes, err
	},
	encode: encodeJSON,
}

var singboxGroup = aBlock.with(parts{"outbounds": aList.of(aLine)})

// singbox puts a sing-box config together.
type singbox struct {
	notes
	plan   *profile.Plan
	byName proxies

	// tags are those of outbounds and endpoints.
	tags                 node.Names
	outbounds, endpoints []*yaml.Node
	// offered are the groups with what sing-box can use of their members, and
	// firsts tells what each uses until told otherwise.
	offered []profile.PlannedGroup
	firsts  map[string]string

	dnsFrom    profile.DNSServers
	serverTags node.Names
	servers    []dnsServer
	dnsRules   []*yaml.Node
	// lists counts the lists of servers whose answers have tags, and raced
	// tells whether several servers were asked at once.
	lists int
	raced bool
	// resolver is the tag of the server that finds nodes, and finders has
	// those that find some of them, by their hosts.
	resolver string
	finders  map[string]string
	hosts    hosts

	setTags node.Names
	sets    map[side]*ruleSet
	// ownSets are the rule sets the section brings.
	ownSets map[string]bool
	// geoSets are the tags of categories by the files they come from.
	geoSets        map[string]string
	inline, remote []*yaml.Node
}

func newSingbox(t *Target, p *profile.Plan) *singbox {
	s := &singbox{notes: notes{target: t}, plan: p, byName: proxiesOf(p),
		tags: node.Names{}, firsts: map[string]string{}, serverTags: node.Names{}, setTags: node.Names{},
		finders: map[string]string{}, sets: map[side]*ruleSet{}, ownSets: map[string]bool{}, geoSets: map[string]string{}}
	s.hosts = hosts{tag: s.serverTags.Own("hosts"), addresses: p.HostAddresses(), has: map[string]bool{}, names: obj()}
	s.dnsFrom = p.Settings.DNS.Servers(s.cannotAsk)
	return s
}

// cannotAsk tells the DNS servers that are not for sing-box. That of a network
// is, when the node for it is there.
func (s *singbox) cannotAsk(srv profile.DNSServer) bool {
	return srv.OnlyMihomo() && (endpoints[srv.Type] == nil || s.byName[srv.Host].str("type") != srv.Type)
}

func (s *singbox) config() (*yaml.Node, error) {
	set := s.plan.Settings
	for _, g := range s.plan.Groups {
		s.tags.Take(g.Name)
	}
	section, err := s.own()
	if err != nil {
		return nil, err
	}
	if err := s.nodes(); err != nil {
		return nil, err
	}
	// Without a node, its network cannot be asked either.
	s.dnsFrom = set.DNS.Servers(func(srv profile.DNSServer) bool {
		return s.cannotAsk(srv) || srv.OfNode() && !s.isEndpoint(srv.Host)
	})
	s.groups()
	inbounds, tun := s.inbounds()
	dns, err := s.dns()
	if err != nil {
		return nil, err
	}
	route, err := s.route(tun)
	if err != nil {
		return nil, err
	}
	if set.InterfaceName != "" {
		put(route, "default_interface", set.InterfaceName)
	} else {
		put(route, "auto_detect_interface", when(tun && profile.On(set.Tun.AutoDetectInterface, true), true))
	}
	if set.RoutingMark != 0 {
		s.lost("路由标记（routing-mark）只能在 Linux 上使用，其他系统的 sing-box 会拒绝启动，因此没有写入。需要时可以在 sing-box 的设置里填写", "routing-mark")
	}
	put(route, "default_domain_resolver", s.resolver)
	var clients []*yaml.Node
	if len(s.remote) > 0 {
		// Rule sets come from Mio, like this file.
		clients = []*yaml.Node{obj("tag", "mio")}
	}
	root := obj("log", s.log(), "dns", dns, "http_clients", clients, "endpoints", s.endpoints, "inbounds", inbounds,
		"outbounds", s.outbounds, "route", route, "experimental", s.experimental(section))
	return root, s.finish(root, section)
}

func (s *singbox) log() *yaml.Node {
	switch level := s.plan.Settings.LogLevel; level {
	case "silent":
		return obj("disabled", true)
	case "warning":
		return obj("level", "warn")
	default:
		return obj("level", cmp.Or(level, "info"))
	}
}

// nodes turns the nodes into outbounds, without those sing-box cannot use
// or that connect through one of them.
func (s *singbox) nodes() error {
	for _, n := range s.plan.Nodes {
		s.tags.Take(node.Str(n["name"]))
	}
	s.tags.Take(direct)
	s.tags.Take(reject)
	s.resolver = s.finder(s.dnsFrom.Nodes)
	made := map[string][]*yaml.Node{}
	lost := s.refused()
	drop := func(name string, err error) {
		lost.add(name, err, "proxies")
		delete(s.tags, name)
		delete(made, name)
	}
	for _, n := range s.plan.Nodes {
		name := node.Str(n["name"])
		if outs, err := s.outbound(proxy{n}); err != nil {
			drop(name, err)
		} else {
			made[name] = outs
		}
	}
	for again := true; again; {
		again = false
		for _, n := range s.plan.Nodes {
			name, dialer := node.Str(n["name"]), node.Str(n["dialer-proxy"])
			if s.tags.Has(name) && !straight(dialer) && !s.tags.Has(dialer) {
				drop(name, lacking("前置代理在 sing-box 里不可用"))
				again = true
			}
		}
	}
	for _, n := range s.plan.Nodes {
		if outs := made[node.Str(n["name"])]; endpoints[node.Str(n["type"])] != nil {
			s.endpoints = append(s.endpoints, outs...)
		} else {
			s.outbounds = append(s.outbounds, outs...)
		}
	}
	lost.report("", "个节点")
	if len(made) == 0 && len(s.plan.Nodes) > 0 {
		return errNoNodes
	}
	return nil
}

// groups puts the groups in front of the nodes, where apps list them.
func (s *singbox) groups() {
	through := s.through()
	s.offered = s.plan.Narrow(func(g profile.PlannedGroup, member string) bool {
		path := []any{"proxy-groups", g.Index}
		switch {
		case canonical(member) == pass:
			s.ofGroup(g.Name, Lost, "sing-box 没有 PASS，已从策略组里去掉", path...)
		case !s.tags.Has(canonical(member)):
			// Nodes sing-box cannot use have notes of their own.
		case through(member)[g.Name]:
			// It would refuse the whole file, whatever the group uses.
			s.ofGroup(g.Name, Lost, "以策略组为前置代理的节点不能又在这个组里，否则 sing-box 无法启动，已从组里去掉", path...)
		default:
			return true
		}
		return false
	})
	own := false
	var groups []*yaml.Node
	names := make([]string, 0, len(s.tags))
	for _, g := range s.offered {
		own = own || g.Name == global
		groups, names = append(groups, s.group(g)), append(names, g.Name)
	}
	for _, n := range s.plan.Nodes {
		if name := node.Str(n["name"]); s.tags.Has(name) {
			names = append(names, name)
		}
	}
	if !own {
		// What the global mode uses. As on Mihomo, that is DIRECT until
		// another member is chosen.
		s.tags.Take(global)
		groups = append(groups, obj("type", "selector", "tag", global, "outbounds", append(names, direct), "default", direct))
	}
	resolver := s.finderOfDirect()
	s.outbounds = slices.Concat(groups, s.outbounds, []*yaml.Node{
		obj("type", "direct", "tag", direct, "domain_resolver", when(resolver != s.resolver, resolver)),
		obj("type", "block", "tag", reject)})
}

func (s *singbox) group(g profile.PlannedGroup) *yaml.Node {
	path := []any{"proxy-groups", g.Index}
	members := make([]string, 0, len(g.Members))
	seen := make(map[string]bool, len(g.Members))
	for _, m := range g.Members {
		if out := canonical(m); !seen[out] {
			seen[out], members = true, append(members, out)
		}
	}
	if len(members) == 0 {
		s.ofGroup(g.Name, Lost, "没有 sing-box 能用的成员，经过这些策略组的连接会被拒绝", path...)
		members = []string{reject}
	}
	s.firsts[g.Name] = members[0]
	out := obj("type", "selector", "tag", g.Name, "outbounds", members)
	if g.Type == "select" {
		if first := canonical(g.Selected); seen[first] {
			s.firsts[g.Name] = first
			put(out, "default", when(first != members[0], first))
		}
	} else {
		tree.Lookup(out, "type").Value = "urltest"
		put(out, "url", g.URL, "interval", seconds(g.Interval))
		switch g.Type {
		case "fallback":
			// Never better by enough to leave a member that works.
			put(out, "tolerance", 50000)
			s.ofGroup(g.Name, Changed, "sing-box 没有故障转移组：改用自动选择组，按顺序选第一个可用的成员，但它恢复后不会自动切回", path...)
		case "load-balance":
			s.ofGroup(g.Name, Changed, "sing-box 没有负载均衡组，已改用自动选择组", path...)
			fallthrough
		default:
			put(out, "tolerance", positive(min(g.Tolerance, 50000)))
		}
	}
	if section := s.section(g); section != nil {
		s.target.groupShape.change(out, section)
	}
	return out
}

// through finds the groups that a node may connect through, be it by way of
// other groups and nodes.
func (s *singbox) through() func(name string) map[string]bool {
	dialers, members := map[string]string{}, map[string][]string{}
	for _, n := range s.plan.Nodes {
		if dialer := node.Str(n["dialer-proxy"]); dialer != "" {
			dialers[node.Str(n["name"])] = dialer
		}
	}
	for _, g := range s.plan.Groups {
		members[g.Name] = g.Members
	}
	// Whole sources go through the same few.
	known := map[string]map[string]bool{}
	return func(name string) map[string]bool {
		dialer := dialers[name]
		if dialer == "" || known[dialer] != nil {
			return known[dialer]
		}
		out, seen := map[string]bool{}, map[string]bool{}
		for next := []string{dialer}; len(next) > 0; {
			at := next[len(next)-1]
			next = next[:len(next)-1]
			if seen[at] || at == "" {
				continue
			}
			seen[at] = true
			if group, ok := members[at]; ok {
				out[at], next = true, append(next, group...)
			} else {
				next = append(next, dialers[at])
			}
		}
		known[dialer] = out
		return out
	}
}

// lands follows the first choices of groups to what a connection to an
// outbound ends up with.
func (s *singbox) lands(name string) string {
	for range s.offered {
		next, ok := s.firsts[name]
		if !ok {
			break
		}
		name = next
	}
	return name
}

// addressed reports whether connections to an outbound need the address
// first: those without a proxy resolve names by the rules for DNS, and an
// endpoint takes packets.
func (s *singbox) addressed(outbound string) bool {
	last, from := s.lands(outbound), s.dnsFrom
	switch {
	case !s.unproxied(last):
		return s.isEndpoint(last)
	case strategies[strings.ToLower(s.byName[last].str("ip-version"))] != "":
		// It only takes some addresses, and sees to that itself.
		return false
	}
	return len(from.Direct) == 0 && len(from.Main)+len(from.Policy)+len(from.Fallback) > 1
}

// inbounds are the ways into sing-box. The second result tells whether
// there is a virtual network card.
func (s *singbox) inbounds() ([]*yaml.Node, bool) {
	set := s.plan.Settings
	listen := "127.0.0.1"
	if set.AllowLAN {
		listen = "::"
		if b := set.BindAddress; b != "" && b != "*" {
			listen = strings.Trim(b, "[]")
			s.only(listen, "bind-address")
		}
	}
	var users []*yaml.Node
	for _, a := range set.Authentication {
		if name, password, ok := strings.Cut(a, ":"); ok {
			users = append(users, obj("username", name, "password", password))
		}
	}
	var out []*yaml.Node
	tun := profile.On(set.Tun.Enable, true)
	if tun {
		out = append(out, s.tun())
		if set.Tun.Enable == nil {
			s.changed("配置里没有 TUN 设置：sing-box 的客户端要靠它接管流量，已自动加上。不需要时可在「通用设置」里关闭 TUN", "tun")
		}
	} else {
		s.changed("TUN 已关闭：手机等设备上的 sing-box 客户端将无法接管流量，只提供代理端口", "tun")
	}
	for _, in := range []struct {
		typ   string
		port  int
		users bool
	}{{"mixed", set.MixedPort, true}, {"http", set.Port, true}, {"socks", set.SocksPort, true}, {"redirect", set.RedirPort, false}} {
		if in.port > 0 {
			out = append(out, obj("type", in.typ, "tag", in.typ+"-in", "listen", listen, "listen_port", in.port, "users", when(in.users, users)))
		}
	}
	if set.TProxyPort > 0 {
		s.lost("透明代理端口（tproxy-port）只能在 Linux 上使用，其他系统的 sing-box 会拒绝启动，因此没有写入。需要时可以在 YAML 的 sing-box 部分加上 tproxy 入站", "tproxy-port")
	}
	if host, port, err := net.SplitHostPort(set.DNS.Listen); set.DNS.Enable && err == nil {
		if n, err := strconv.Atoi(port); err == nil {
			out = append(out, obj("type", "direct", "tag", dnsIn, "listen", cmp.Or(host, "::"), "listen_port", n))
			s.only(host, "dns", "listen")
		}
	}
	return out, tun
}

// only notes that sing-box does not start where a device does not have the
// address to listen on. Mihomo does without the listener there.
func (s *singbox) only(host string, path ...any) {
	if ip, err := netip.ParseAddr(host); err == nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		s.changed("监听地址是 "+host+"：在没有这个地址的设备上，sing-box 会拒绝启动", path...)
	}
}

// dnsIn answers DNS queries.
const dnsIn = "dns-in"

func (s *singbox) tun() *yaml.Node {
	t := s.plan.Settings.Tun
	addresses := t.Inet4Address
	if len(addresses) == 0 {
		addresses = []string{"172.19.0.1/30"}
	}
	if profile.On(s.plan.Settings.IPv6, true) {
		v6 := t.Inet6Address
		if len(v6) == 0 {
			v6 = []string{"fdfe:dcba:9876::1/126"}
		}
		addresses = append(slices.Clone(addresses), v6...)
	}
	if t.AutoRedirect {
		s.lost("自动重定向（auto-redirect）只能在 Linux 上使用，其他系统的 sing-box 会拒绝启动，因此没有写入。需要时可以在 sing-box 的设置里打开", "tun", "auto-redirect")
	}
	if t.Device != "" {
		s.lost("没有写入 TUN 的网卡名称（device）：名称不合要求时 sing-box 会拒绝启动，例如 macOS 只接受 utun 开头。需要时可以在 sing-box 的设置里填写", "tun", "device")
	}
	stack := t.Stack
	if stack == "mips" {
		s.changed("sing-box 没有 mips 协议栈，由它自动选择", "tun", "stack")
		stack = ""
	}
	return obj("type", "tun", "tag", "tun-in", "address", addresses, "mtu", positive(t.MTU),
		"auto_route", when(profile.On(t.AutoRoute, true), true), "strict_route", when(t.StrictRoute, true), "stack", stack,
		// Queries to other servers go through like anything else.
		"dns_mode", when(t.DNSHijack != nil && len(t.DNSHijack) == 0, "native"),
		"route_address", t.RouteAddress, "route_exclude_address", t.RouteExclude,
		"include_interface", t.IncludeInterface, "exclude_interface", t.ExcludeInterface,
		"include_uid", t.IncludeUID, "exclude_uid", t.ExcludeUID, "include_android_user", t.IncludeAndroidUser,
		"include_package", t.IncludePackage, "exclude_package", t.ExcludePackage)
}

// routing is what becomes of the profile's rules.
type routing struct {
	rules []*yaml.Node
	// final is where everything goes that no rule is for.
	final string
	// dead are the rules whose outbound sing-box does not have, and blind those
	// that would need the address behind a name.
	dead, blind []string
	// outbounds are where rules send connections to.
	outbounds []string
	// unresolved tells whether any rule wants an address looked up.
	unresolved bool
}

func (r *routing) add(c clause, action ...any) { r.rules = append(r.rules, put(c.node(), action...)) }

// route sends connections where the profile's rules say.
func (s *singbox) route(tun bool) (*yaml.Node, error) {
	set := s.plan.Settings
	r := routing{rules: s.prelude(tun), final: direct}
	if err := s.follow(&r); err != nil {
		return nil, err
	}
	if len(r.dead) > 0 {
		s.changed("规则指定的节点在 sing-box 里不可用，匹配的连接会被拒绝："+counted(r.dead, "条规则"), "rules")
	}
	fakes := tun && set.DNS.FakeIP()
	if fakes {
		for _, outbound := range r.outbounds {
			s.late(outbound)
		}
	}
	s.unaware(r.outbounds)
	if fakes && len(r.blind) > 0 {
		s.changed("使用 fake-ip 的连接只有域名：规则在 IP 之外还有端口、协议等条件时，sing-box 不会为它解析域名，结果可能不同。"+
			"可以改用域名条件，例如 GEOSITE。涉及 "+counted(r.blind, "条规则"), "rules")
	}
	if tun && !fakes && (set.Sniffer.Enable || set.DNS.Enable && set.DNS.EnhancedMode != "normal") {
		s.changed("没有使用 fake-ip 时，sing-box 交给节点的是 DNS 查到的 IP，Mihomo 交给节点的是域名。查到的 IP 不可靠时，网站会打不开，可以改用 fake-ip", "dns", "enhanced-mode")
	}
	if r.unresolved && set.MixedPort+set.Port+set.SocksPort > 0 {
		s.changed("经过代理端口的连接只有域名：sing-box 不会为了匹配 IP 规则而解析它，IP 条件都视为不匹配，NOT 里的则视为匹配。经过 TUN 的连接不受影响", "rules")
	}
	// Every rule set of the profile is there under its name, for the
	// profile's own section to use as well.
	for _, set := range s.plan.Sets {
		if _, err := s.set(set.Name, false, false); err != nil && !errors.As(err, new(errUnable)) {
			return nil, err
		}
	}
	return obj("rules", r.rules, "rule_set", append(s.inline, s.remote...), "final", r.final), nil
}

// prelude is what comes before the rules of the profile: finding out what a
// connection is about, answering queries, and the modes.
func (s *singbox) prelude(tun bool) []*yaml.Node {
	set := s.plan.Settings
	var r routing
	if len(s.endpoints) > 0 {
		// Nodes are for going out. Whoever is on the other side would get at
		// everything on the device, and through it at more.
		var tags []string
		for _, e := range s.endpoints {
			tags = append(tags, textAt(e, "tag"))
		}
		r.add(has(seesOther, "inbound", tags...), "action", "reject")
	}
	var asks []clause
	queries := hijacked(set.Tun.DNSHijack)
	if tun && queries != "" {
		asks = append(asks, ports("port", queries))
	}
	if set.Sniffer.Enable {
		var sniffers []string
		for _, e := range set.Sniffer.Sniff {
			sniffers = append(sniffers, strings.ToLower(e.Key))
		}
		if len(sniffers) > 0 {
			sniffers = append(sniffers, "dns")
			r.add(clause{}, "action", "sniff", "sniffer", sniffers)
		}
		if tun && queries != "" && len(sniffers) > 0 {
			asks = append([]clause{has(seesOther, "protocol", "dns")}, asks...)
		}
	}
	if set.DNS.Enable && set.DNS.Listen != "" {
		asks = append([]clause{has(seesOther, "inbound", dnsIn)}, asks...)
	}
	if len(asks) > 0 {
		r.add(anyOf(asks...), "action", "hijack-dns")
	}
	for _, mode := range []struct{ name, outbound string }{{"Direct", direct}, {"Global", global}} {
		r.rules = append(r.rules, obj("clash_mode", mode.name, "outbound", mode.outbound))
	}
	if len(s.hosts.asked) > 0 {
		r.add(anyOf(s.hosts.asked...), "action", "resolve")
	}
	// Rules of the profile's section need all that as much as its others.
	for _, rule := range r.rules {
		rule.Line = ahead
	}
	return r.rules
}

// follow adds the rules of the profile, in their order.
func (s *singbox) follow(r *routing) error {
	lost := s.refused()
	for _, planned := range s.plan.Rules {
		out := canonical(planned.Outbound)
		if out == pass {
			continue
		}
		if !s.tags.Has(out) {
			r.dead = append(r.dead, planned.Line)
			out = reject
		}
		if planned.Type == rule.Match {
			r.final = out
			break
		}
		list, err := s.clauses(planned.Rule, false)
		if errors.As(err, new(errUnable)) {
			lost.add(planned.Line, err, planned.Path...)
			continue
		}
		if err != nil {
			return err
		}
		r.outbounds = append(r.outbounds, out)
		names := slices.DeleteFunc(slices.Clone(list), func(c clause) bool { return c.sees&seesAddress != 0 })
		if len(names) > 0 {
			s.resolve(r, anyOf(names...), out)
		}
		if len(names) < len(list) && s.plan.Resolves(planned.Rule) {
			r.unresolved = true
			if slices.ContainsFunc(list, func(c clause) bool { return c.sees&seesAddress != 0 && c.sees&seesOther != 0 }) {
				r.blind = append(r.blind, planned.Line)
			}
		}
		if c := anyOf(list...); out == reject {
			r.add(c, "action", "reject", "method", when(planned.Outbound == "REJECT-DROP", "drop"))
		} else {
			r.add(c, "outbound", out)
		}
	}
	lost.report("", "条规则")
	r.outbounds = append(r.outbounds, r.final)
	s.resolve(r, clause{}, r.final)
	return nil
}

// resolve has names looked up before they go to an outbound that needs the
// address.
func (s *singbox) resolve(r *routing, names clause, outbound string) {
	if !s.addressed(outbound) {
		return
	}
	finder := s.finderBehind(outbound)
	if finder != "" {
		// What the profile has an address for keeps it.
		names = allOf(names, except(s.hosts.asked))
	}
	r.add(names, "action", "resolve", "server", finder)
}

// hijacked are the ports whose traffic is taken for DNS queries, as
// "53/5353"; "" when the profile wants none.
func hijacked(list []string) string {
	if list == nil {
		return "53"
	}
	var ports []string
	for _, h := range list {
		if _, port, _ := strings.CutLast(h, ":"); !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return strings.Join(ports, "/")
}

func (s *singbox) experimental(section *yaml.Node) *yaml.Node {
	set := s.plan.Settings
	out := obj()
	// What the section wants kept needs the file as well.
	more := false
	for name, value := range tree.Pairs(s.target.shape.in("experimental").wants(s.target.shape.wants(section, "experimental"), "cache_file")) {
		more = more || strings.HasPrefix(name.Value, "store_") && strings.EqualFold(value.Value, "true")
	}
	if selected := profile.On(set.Cache.Selected, true); selected || set.Cache.FakeIP || len(s.remote) > 0 || more {
		if !selected {
			s.changed("sing-box 保存规则集、fake-ip 或 DNS 缓存时，也会记住策略组的选择，不能单独关闭", "profile", "store-selected")
		}
		put(out, "cache_file", obj("enabled", true, "store_fakeip", when(set.Cache.FakeIP, true)))
	}
	api := obj()
	if set.Controller != "" {
		if host, _, err := net.SplitHostPort(set.Controller); err == nil {
			s.only(host, "external-controller")
		}
		put(api, "external_controller", set.Controller, "external_ui", set.UI, "external_ui_download_url", when(set.UI != "", set.UIURL),
			"secret", set.Secret, "access_control_allow_origin", set.CORS.Origins,
			"access_control_allow_private_network", when(profile.On(set.CORS.PrivateNetwork, true), true))
	}
	put(api, "default_mode", map[string]string{"global": "Global", "direct": "Direct"}[set.Mode])
	return put(out, "clash_api", api)
}
