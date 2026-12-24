package target

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

const singboxID = "sing-box"

// SingBox is for sing-box and its apps, from version 1.14, the first whose
// DNS rules can judge answers.
var SingBox = &Target{
	ID:          singboxID,
	Name:        "sing-box",
	Requires:    "sing-box 1.14 或更新版本",
	Install:     "sing-box://import-remote-profile?url={url}#{name}",
	ContentType: "application/json; charset=utf-8",
	Ext:         ".json",
	Settings: []SettingGroup{
		{"TUN", []Setting{
			toggle("inbounds.tun-in.auto_redirect", "自动重定向（auto_redirect）", "仅限 Linux，性能更好，并避免与 Docker 网络冲突。其他系统的 sing-box 会拒绝启动", false),
			text("inbounds.tun-in.interface_name", "网卡名称", "不同系统对名称的要求不同，例如 macOS 只接受 utun 开头", "自动"),
			choice("inbounds.tun-in.dns_mode", "DNS 接管方式", "劫持会接管所有发往 53 端口的查询", "hijack",
				Option{"hijack", "劫持"}, Option{"native", "仅设置系统 DNS"}, Option{"disabled", "不接管"}),
			text("inbounds.tun-in.udp_timeout", "UDP 会话超时", "空闲多久后结束 UDP 会话", "5m"),
		}},
		{"路由", []Setting{
			toggle("route.override_android_vpn", "接管其他 VPN", "仅限 Android，让流量经过 sing-box 后再进入其他 VPN。其他系统的 sing-box 会拒绝启动", false),
			number("route.default_mark", "路由标记", "仅限 Linux，与自动重定向冲突。其他系统的 sing-box 会拒绝启动", "不使用"),
			toggle("route.find_process", "始终查找进程", "没有进程规则时也在日志中显示发起连接的进程", false),
		}},
		{"DNS", []Setting{
			toggle("dns.optimistic", "乐观缓存", "记录过期后先返回旧结果，同时在后台更新", false),
			number("dns.cache_capacity", "缓存容量", "最多缓存的记录数", "4096"),
			text("dns.client_subnet", "客户端子网（ECS）", "随查询附带的网段，帮助 CDN 选择更近的节点", "不附带"),
			toggle("experimental.cache_file.store_dns", "保存 DNS 缓存", "重启后继续使用之前的解析结果", false),
		}},
		{"其他", []Setting{
			toggle("log.timestamp", "日志显示时间", "", false),
			text("experimental.clash_api.external_ui_download_detour", "面板下载出口", "下载外部控制面板时使用的策略组或节点", "直连"),
			toggle("ntp.enabled", "时间同步（NTP）", "系统时间不准时，部分协议无法连接", false),
			text("ntp.server", "NTP 服务器", "启用时间同步时需要填写", "time.apple.com"),
		}},
	},
	GroupSettings: []Setting{
		toggle("interrupt_exist_connections", "切换时断开连接", "切换节点后断开经过旧节点的连接", false),
		text("idle_timeout", "闲置超时", "超过这个时间没有使用时暂停测速", "30m"),
	},
	generate: func(p *profile.Plan) (*yaml.Node, []Note, error) {
		s := newSingbox(p)
		root, err := s.config()
		return root, s.list, err
	},
	encode: func(root *yaml.Node) ([]byte, error) {
		dropPartial(root)
		return encodeJSON(root)
	},
}

// dropPartial drops the entries that do not say of what type they are. A
// profile's section names the entries it changes, and one of them may not be
// there, like the virtual network card when it is off.
func dropPartial(root *yaml.Node) {
	for _, list := range []*yaml.Node{at(root, "inbounds"), at(root, "outbounds"), at(root, "endpoints"),
		at(root, "services"), at(at(root, "dns"), "servers")} {
		if list != nil && list.Kind == yaml.SequenceNode {
			list.Content = slices.DeleteFunc(list.Content, func(entry *yaml.Node) bool { return at(entry, "type") == nil })
		}
	}
}

// singbox puts a sing-box config together.
type singbox struct {
	notes
	plan *profile.Plan

	// tags are those of outbounds and endpoints.
	tags                 map[string]bool
	outbounds, endpoints []*yaml.Node
	// firsts tells what a group uses until told otherwise.
	firsts map[string]string

	dnsFrom    profile.DNSServers
	serverTags map[string]bool
	servers    []dnsServer
	dnsRules   []*yaml.Node
	// lists counts the lists of servers whose answers have tags, and raced
	// tells whether several servers were asked at once.
	lists int
	raced bool
	// resolver is the tag of the server that finds proxies.
	resolver    string
	hostsServer *yaml.Node
	hostNames   []clause

	setTags map[string]bool
	sets    map[string]*ruleSet
	// geoSets are the tags of categories by the files they come from.
	geoSets        map[string]string
	inline, remote []*yaml.Node
}

func newSingbox(p *profile.Plan) *singbox {
	return &singbox{notes: notes{client: singboxID}, plan: p, dnsFrom: p.Settings.DNS.Servers(), tags: map[string]bool{},
		firsts: map[string]string{}, serverTags: map[string]bool{}, setTags: map[string]bool{}, sets: map[string]*ruleSet{},
		geoSets: map[string]string{}}
}

func (s *singbox) config() (*yaml.Node, error) {
	set := s.plan.Settings
	for _, g := range s.plan.Groups {
		s.tags[g.Name] = true
	}
	s.resolver = s.server(s.direct(s.dnsFrom.Nodes, s.dnsFrom.Main, s.dnsFrom.Bootstrap))
	if err := s.nodes(); err != nil {
		return nil, err
	}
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
		"outbounds", s.outbounds, "route", route, "experimental", s.experimental())
	if len(inbounds) == 0 {
		// Still a list, for the profile's section to go over.
		root.Content = append(root.Content, tree("inbounds"), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
	}
	return root, nil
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
		s.tags[node.Str(n["name"])] = true
	}
	s.tags[direct], s.tags[reject] = true, true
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
			if s.tags[name] && !straight(dialer) && !s.tags[dialer] {
				drop(name, lacking("前置代理在 sing-box 里不可用"))
				again = true
			}
		}
	}
	for _, n := range s.plan.Nodes {
		for _, out := range made[node.Str(n["name"])] {
			if at(out, "type").Value == "wireguard" {
				s.endpoints = append(s.endpoints, out)
			} else {
				s.outbounds = append(s.outbounds, out)
			}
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
	own := false
	var groups []*yaml.Node
	for _, g := range s.plan.Groups {
		own = own || g.Name == global
		groups = append(groups, s.group(g))
	}
	names := make([]string, 0, len(s.tags))
	for _, g := range s.plan.Groups {
		names = append(names, g.Name)
	}
	for _, n := range s.plan.Nodes {
		if name := node.Str(n["name"]); s.tags[name] {
			names = append(names, name)
		}
	}
	if !own {
		// What the global mode uses. As on Mihomo, that is DIRECT until
		// another member is chosen.
		s.tags[global] = true
		groups = append(groups, obj("type", "selector", "tag", global, "outbounds", append(names, direct), "default", direct))
	}
	servers := s.dnsFrom.Direct
	if len(servers) == 0 {
		servers = s.dnsFrom.Main
	}
	resolver := s.first(servers)
	s.outbounds = slices.Concat(groups, s.outbounds, []*yaml.Node{
		obj("type", "direct", "tag", direct, "domain_resolver", when(resolver != s.resolver, resolver)),
		obj("type", "block", "tag", reject)})
}

func (s *singbox) group(g profile.PlannedGroup) *yaml.Node {
	path := []any{"proxy-groups", g.Index}
	back := s.behind(g.Name)
	var members []string
	for _, m := range g.Members {
		out := canonical(m)
		if out == pass {
			s.lost("sing-box 没有 PASS，已从策略组里去掉", path...)
			continue
		}
		if !s.tags[out] || slices.Contains(members, out) {
			continue
		}
		if back[out] {
			s.lost("以策略组为前置代理的节点不能又在这个组里，否则 sing-box 无法启动，已从组里去掉", path...)
			continue
		}
		members = append(members, out)
	}
	if len(members) == 0 {
		s.lost(fmt.Sprintf("策略组「%s」没有 sing-box 能用的成员，经过它的连接会被拒绝", g.Name), path...)
		members = []string{reject}
	}
	s.firsts[g.Name] = members[0]
	out := obj("type", "selector", "tag", g.Name, "outbounds", members)
	if g.Type == "select" {
		if first := canonical(g.Selected); slices.Contains(members, first) {
			s.firsts[g.Name] = first
			put(out, "default", when(first != members[0], first))
		}
	} else {
		at(out, "type").Value = "urltest"
		interval := cmp.Or(g.Interval, 300)
		put(out, "url", g.URL, "interval", seconds(interval), "idle_timeout", when(interval > 1800, seconds(interval)))
		switch g.Type {
		case "fallback":
			// Never better by enough to leave a member that works.
			put(out, "tolerance", 50000)
			s.changed("sing-box 没有故障转移组：改用自动选择组，按顺序选第一个可用的成员，但它恢复后不会自动切回", path...)
		case "load-balance":
			s.changed("sing-box 没有负载均衡组，已改用自动选择组", path...)
			fallthrough
		default:
			put(out, "tolerance", positive(min(g.Tolerance, 50000)))
		}
	}
	overlay(out, g.Section(singboxID))
	return out
}

// behind lists the nodes that connect through a group, be it by way of
// other groups and nodes. sing-box refuses the whole file for one of them in
// the group, whatever the group uses.
func (s *singbox) behind(group string) map[string]bool {
	out := map[string]bool{group: true}
	for more := true; more; {
		more = false
		for _, n := range s.plan.Nodes {
			if name := node.Str(n["name"]); !out[name] && out[node.Str(n["dialer-proxy"])] {
				out[name], more = true, true
			}
		}
		for _, g := range s.plan.Groups {
			if !out[g.Name] && slices.ContainsFunc(g.Members, func(m string) bool { return out[m] }) {
				out[g.Name], more = true, true
			}
		}
	}
	for _, g := range s.plan.Groups {
		delete(out, g.Name)
	}
	return out
}

// lands follows the first choices of groups to what a connection to an
// outbound ends up with.
func (s *singbox) lands(name string) string {
	for range s.plan.Groups {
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
	last := s.lands(outbound)
	if last == direct {
		from := s.dnsFrom
		return len(from.Direct) == 0 && len(from.Main)+len(from.Policy)+len(from.Fallback) > 1
	}
	return s.isEndpoint(last)
}

func (s *singbox) isEndpoint(name string) bool {
	return slices.ContainsFunc(s.endpoints, func(e *yaml.Node) bool { return at(e, "tag").Value == name })
}

// late lists the groups that can be switched to an endpoint although
// connections to them do not get the address first.
func (s *singbox) late(outbound string) []string {
	if len(s.endpoints) == 0 || s.addressed(outbound) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		i := slices.IndexFunc(s.plan.Groups, func(g profile.PlannedGroup) bool { return g.Name == name })
		if i < 0 || seen[name] {
			return
		}
		seen[name] = true
		members := s.plan.Groups[i].Members
		if slices.ContainsFunc(members, s.isEndpoint) {
			out = append(out, name)
		}
		for _, m := range members {
			visit(m)
		}
	}
	visit(outbound)
	return out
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
	return obj("type", "tun", "tag", "tun-in", "address", addresses, "mtu", positive(t.MTU),
		"auto_route", when(profile.On(t.AutoRoute, true), true), "strict_route", when(t.StrictRoute, true), "stack", t.Stack,
		// Queries to other servers go through like anything else.
		"dns_mode", when(t.DNSHijack != nil && len(t.DNSHijack) == 0, "native"),
		"route_address", t.RouteAddress, "route_exclude_address", t.RouteExclude,
		"include_interface", t.IncludeInterface, "exclude_interface", t.ExcludeInterface,
		"include_uid", t.IncludeUID, "exclude_uid", t.ExcludeUID, "include_android_user", t.IncludeAndroidUser,
		"include_package", t.IncludePackage, "exclude_package", t.ExcludePackage)
}

// route sends connections where the profile's rules say.
func (s *singbox) route(tun bool) (*yaml.Node, error) {
	set := s.plan.Settings
	var rules []*yaml.Node
	add := func(c clause, action ...any) { rules = append(rules, put(c.node(), action...)) }
	// What a connection is about comes first.
	var asks []clause
	if list := hijacked(set.Tun.DNSHijack); tun && list != "" {
		asks = append(asks, ports("port", list))
	}
	if set.Sniffer.Enable {
		var sniffers []string
		for _, e := range set.Sniffer.Sniff {
			sniffers = append(sniffers, strings.ToLower(e.Key))
		}
		if len(sniffers) > 0 {
			sniffers = append(sniffers, "dns")
			add(clause{}, "action", "sniff", "sniffer", sniffers)
		}
		if tun && len(sniffers) > 0 {
			asks = append([]clause{has(seesOther, "protocol", "dns")}, asks...)
		}
	}
	if set.DNS.Enable && set.DNS.Listen != "" {
		asks = append([]clause{has(seesOther, "inbound", dnsIn)}, asks...)
	}
	if len(asks) > 0 {
		add(anyOf(asks...), "action", "hijack-dns")
	}
	for _, mode := range []struct{ name, outbound string }{{"Direct", direct}, {"Global", global}} {
		rules = append(rules, obj("clash_mode", mode.name, "outbound", mode.outbound))
	}
	if len(s.hostNames) > 0 {
		add(anyOf(s.hostNames...), "action", "resolve")
	}
	final := direct
	lost := s.refused()
	var dead, late, blind []string
	unresolved := false
	for _, r := range s.plan.Rules {
		out := canonical(r.Outbound)
		if out == pass {
			s.lost("sing-box 没有 PASS，已跳过使用它的规则", r.Path...)
			continue
		}
		if !s.tags[out] {
			dead = append(dead, r.Line)
			out = reject
		}
		if r.Type == rule.Match {
			final = out
			break
		}
		list, err := s.clauses(r.Rule, false)
		if errors.As(err, new(errUnable)) {
			lost.add(r.Line, err, r.Path...)
			continue
		}
		if err != nil {
			return nil, err
		}
		late = append(late, s.late(out)...)
		names := slices.DeleteFunc(slices.Clone(list), func(c clause) bool { return c.sees&seesAddress != 0 })
		if len(names) > 0 && s.addressed(out) {
			add(anyOf(names...), "action", "resolve")
		}
		if len(names) < len(list) && s.plan.Resolves(r.Rule) {
			unresolved = true
			if slices.ContainsFunc(list, func(c clause) bool { return c.sees&seesAddress != 0 && c.sees&seesOther != 0 }) {
				blind = append(blind, r.Line)
			}
		}
		if c := anyOf(list...); out == reject {
			add(c, "action", "reject", "method", when(r.Outbound == "REJECT-DROP", "drop"))
		} else {
			add(c, "outbound", out)
		}
	}
	lost.report("", "条规则")
	if len(dead) > 0 {
		s.changed("规则指定的节点在 sing-box 里不可用，匹配的连接会被拒绝："+counted(dead, "条规则"), "rules")
	}
	if s.addressed(final) {
		add(clause{}, "action", "resolve")
	}
	fakes := tun && set.DNS.FakeIP()
	if late = append(late, s.late(final)...); fakes && len(late) > 0 {
		slices.Sort(late)
		s.changed("sing-box 只为默认成员提前解析域名：把策略组切换到 WireGuard 节点后，使用 fake-ip 的 UDP 连接会失败。"+
			"把 WireGuard 节点设为默认成员可以避免。涉及 "+counted(slices.Compact(late), "个策略组"), "proxy-groups")
	}
	if fakes && len(blind) > 0 {
		s.changed("使用 fake-ip 的连接只有域名：规则在 IP 之外还有端口、协议等条件时，sing-box 不会为它解析域名，结果可能不同。"+
			"可以改用域名条件，例如 GEOSITE。涉及 "+counted(blind, "条规则"), "rules")
	}
	if tun && set.Sniffer.Enable && !fakes {
		s.changed("没有使用 fake-ip 时，sing-box 嗅探到的域名只用来匹配规则，连接节点时仍使用原来的 IP", "dns", "enhanced-mode")
	}
	if unresolved && set.MixedPort+set.Port+set.SocksPort > 0 {
		s.changed("经过代理端口的连接只有域名：sing-box 不会为了匹配 IP 规则而解析它，IP 条件都视为不匹配，NOT 里的则视为匹配。经过 TUN 的连接不受影响", "rules")
	}
	// Every rule set of the profile is there under its name, for the
	// profile's own section to use as well.
	for _, set := range s.plan.Sets {
		if _, err := s.set(set.Name, false, false); err != nil && !errors.As(err, new(errUnable)) {
			return nil, err
		}
	}
	return obj("rules", rules, "rule_set", append(s.inline, s.remote...), "final", final), nil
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

func (s *singbox) experimental() *yaml.Node {
	set := s.plan.Settings
	out := obj()
	if profile.On(set.Cache.Selected, true) || set.Cache.FakeIP || len(s.remote) > 0 {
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
