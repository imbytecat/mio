package target

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

const mihomoID = "mihomo"

// Mihomo reads the dialect profiles are written in, so its file is the
// profile with everything worked out, and nothing is lost on the way.
var Mihomo = &Target{
	ID:          mihomoID,
	Name:        "Mihomo",
	Clients:     "Clash Verge Rev、FlClash、Clash Meta for Android、OpenClash 等",
	Link:        "clash://install-config?url={url}&name={name}",
	Code:        "{address}",
	ContentType: "text/yaml; charset=utf-8",
	Ext:         ".yaml",
	Settings: []SettingGroup{
		{"连接", []Setting{
			toggle("unified-delay", "统一延迟", "测速时排除握手耗时，便于比较不同协议的延迟", false),
			toggle("tcp-concurrent", "TCP 并发", "并发连接多个 IP，采用首个成功的连接", false),
			choice("find-process-mode", "进程匹配模式", "用于匹配 PROCESS-NAME 等进程规则", "strict",
				Option{"strict", "按需"}, Option{"always", "始终"}, Option{"off", "关闭"}).inAnyCase(),
			number("keep-alive-interval", "Keep-Alive 间隔", "TCP 保活探测的间隔，单位秒", "系统默认"),
			number("keep-alive-idle", "Keep-Alive 空闲时间", "连接空闲多久后开始保活探测，单位秒", "系统默认"),
			toggle("disable-keep-alive", "关闭 TCP Keep-Alive", "Android 上始终关闭", false),
		}},
		{"局域网访问", []Setting{
			items("lan-allowed-ips", "允许的设备", "只接受这些网段的设备连接，默认不限制", "192.168.0.0/16").is(networkForm),
			items("lan-disallowed-ips", "拒绝的设备", "优先于允许的设备", "192.168.1.100/32").is(networkForm),
			items("skip-auth-prefixes", "免认证的设备", "这些网段不需要用户名和密码", "127.0.0.1/8").is(networkForm),
		}},
		{"外部控制器", []Setting{
			text("external-ui-name", "面板子目录", "面板文件的安装子目录", "不使用").is(folderForm),
		}},
		{"域名嗅探", []Setting{
			items("sniffer.sniff.HTTP.ports", "HTTP 端口", "默认是 80。填写后总会嗅探 HTTP", "8080-8880").is(portsForm),
			items("sniffer.sniff.TLS.ports", "TLS 端口", "默认是 443。填写后总会嗅探 TLS", "8443").is(portsForm),
			items("sniffer.sniff.QUIC.ports", "QUIC 端口", "默认是 443。填写后总会嗅探 QUIC", "8443").is(portsForm),
			toggle("sniffer.override-destination", "改写目标地址", "使用嗅探到的域名替换原始目标 IP", true),
			toggle("sniffer.force-dns-mapping", "嗅探 DNS 映射的连接", "对已有 DNS 映射的连接再次嗅探", true),
			toggle("sniffer.parse-pure-ip", "嗅探纯 IP 连接", "尝试嗅探无域名映射的连接", true),
			items("sniffer.force-domain", "强制嗅探域名", "", "+.v2ex.com").is(namesForm),
			items("sniffer.skip-domain", "跳过嗅探域名", "无需嗅探的域名，例如 Apple 推送服务", "+.push.apple.com").is(namesForm),
		}},
		{"DNS", []Setting{
			toggle("dns.direct-nameserver-follow-policy", "直连 DNS 遵循解析策略", "直连查询优先匹配「域名解析策略」", false),
			choice("dns.cache-algorithm", "缓存算法", "ARC 命中率更高，LRU 优先移除最久未访问的记录", "lru",
				Option{"lru", "LRU"}, Option{"arc", "ARC"}),
		}},
		{"GEO 数据库", []Setting{
			toggle("geodata-mode", "使用 GeoIP DAT 格式", "关闭时使用 MMDB 格式", false),
			choice("geodata-loader", "加载方式", "低内存模式按需读取，标准模式一次读入整个文件", "memconservative",
				Option{"memconservative", "低内存"}, Option{"standard", "标准"}).also(map[string]string{"memc": "memconservative"}),
			choice("geosite-matcher", "GeoSite 匹配方式", "mph 匹配更快，占用更多内存", "succinct",
				Option{"succinct", "succinct"}, Option{"mph", "mph"}).also(map[string]string{"hybrid": "mph"}),
			toggle("geo-auto-update", "自动更新", "设备定期从 Mio 下载最新的数据库", false),
			number("geo-update-interval", "更新间隔", "单位小时", "24"),
		}},
	},
	GroupSettings: []Setting{
		number("timeout", "测速超时", "超时视为失败，单位毫秒", "5000"),
		text("expected-status", "期望状态码", "例如 204、200/204 或 200-299，留空接受所有状态码", "*").is(statusForm),
		number("max-failed-times", "连续失败阈值", "连续失败达到指定次数时立即测速", "5").of(automatic...),
		toggle("lazy", "闲置时暂停测速", "测速间隔内没有连接时跳过本次测速", true),
		toggle("disable-udp", "禁用 UDP", "UDP 连接跳过指向此策略组的规则，继续匹配后续规则", false),
		choice("hash-key", "负载均衡依据", "按登录用户分配时，同一用户固定使用同一成员", "",
			Option{"", "目标地址"}, Option{"in-user", "登录用户"}).of("consistent-hashing", "sticky-sessions"),
		toggle("hidden", "在面板中隐藏", "在客户端隐藏此策略组，不影响规则引用", false),
		text("icon", "图标", "客户端显示的图标地址", "https://…"),
	},
	values:      mihomoValues,
	groupValues: mihomoGroupValues,
	shape: aBlock.with(parts{
		"proxies":         aList.having(entryShape{by: "name", named: true, whole: typed, known: true}),
		"proxy-groups":    aList.having(entryShape{by: "name", named: true, whole: typed, known: true}).of(mihomoGroup),
		"listeners":       aList.having(entryShape{by: "name", named: true, whole: typed, foreign: true}),
		"proxy-providers": aBlock.having(entryShape{whole: typed, foreign: true}),
		"rule-providers":  aBlock.having(entryShape{whole: typed}).of(blockOf("payload")),
		"rules":           aList.of(aLine), "sub-rules": aBlock.of(aList.of(aLine)), "tunnels": aList,
		"dns": blockOf("nameserver", "fallback", "default-nameserver", "proxy-server-nameserver", "direct-nameserver", "fake-ip-filter").and(parts{
			"nameserver-policy": aBlock, "proxy-server-nameserver-policy": aBlock, "fallback-filter": blockOf("geosite", "ipcidr", "domain"),
		}),
		"sniffer": blockOf("force-domain", "skip-domain", "skip-src-address", "skip-dst-address", "port-whitelist", "sniffing").and(parts{
			"sniff": aBlock.of(blockOf("ports")),
		}),
		"tun": blockOf("dns-hijack", "loopback-address", "route-address", "route-address-set", "route-exclude-address", "route-exclude-address-set",
			"include-interface", "exclude-interface", "include-uid", "include-uid-range", "exclude-uid", "exclude-uid-range",
			"exclude-src-port", "exclude-src-port-range", "exclude-dst-port", "exclude-dst-port-range",
			"include-android-user", "include-package", "exclude-package", "include-mac-address", "exclude-mac-address", "inet6-address",
			"inet4-route-address", "inet6-route-address", "inet4-route-exclude-address", "inet6-route-exclude-address"),
		"authentication": aList, "skip-auth-prefixes": aList, "lan-allowed-ips": aList, "lan-disallowed-ips": aList,
		"hosts": aBlock, "ntp": aBlock, "profile": aBlock, "geox-url": aBlock, "clash-for-android": aBlock,
		"external-controller-cors": blockOf("allow-origins"), "tls": blockOf("custom-certifactes"), "experimental": blockOf("fingerprints"),
		"iptables": blockOf("bypass"), "tuic-server": blockOf("token", "alpn").and(parts{"users": aBlock}),
	}),
	groupShape: mihomoGroup,
	generate:   mihomo,
	encode:     profile.EncodeYAML,
}

var mihomoGroup = aBlock.with(parts{"proxies": aList.of(aLine), "use": aList.of(aLine)})

func mihomo(t *Target, p *profile.Plan) (*yaml.Node, *notes, error) {
	root, section := p.Document(), t.shape.own(p.Section(t.ID))
	sets := newMihomoSets(t, p, root, section)
	groups := tree.Lookup(root, "proxy-groups")
	for i, g := range p.Groups {
		if own := sets.section(g); own != nil {
			t.groupShape.change(groups.Content[i], own)
		}
	}
	// What stands behind the rule for all connections never gets one.
	if rules := tree.Items(tree.Lookup(root, "rules")); len(rules) > 0 && p.Rules[len(rules)-1].Type == rule.Match {
		rules[len(rules)-1].Line = behind
	}
	finders(&sets.notes, p, root, section)
	newest(&sets.notes, p.Nodes)
	if last, reason, off := p.WithoutUDP(); last != nil {
		remedy := "可以在这条规则前添加 NETWORK,udp,REJECT"
		if off {
			remedy = "可以在节点来源中开启 UDP，或在这条规则前添加 NETWORK,udp,REJECT"
		}
		sets.changed(reason+"，Mihomo 会让 UDP 连接（例如 QUIC）跳过这条规则，直接连接。"+remedy, last.Path...)
	}
	if ui := p.Settings.UI; ui != "" && !filepath.IsLocal(ui) {
		sets.changed("面板目录（external-ui）在 Mihomo 的配置目录之外时，Mihomo 会拒绝加载这份配置，除非在设备上用环境变量 SAFE_PATHS 允许这个目录", "external-ui")
	}
	sets.lay(root, section)
	sets.refer()
	settingsFirst(root)
	return root, &sets.notes, sets.whole()
}

// since are the types of nodes that came last, with the version of Mihomo that
// brought them, the latest first. Those before it refuse the whole file for a
// type they do not know.
var since = [][2]string{{"naive", "1.19.36"}, {"easytier", "1.19.31"}, {"zerotier", "1.19.30"}, {"shadowquic", "1.19.29"},
	{"rematch", "1.19.28"}, {"openvpn", "1.19.25"}, {"tailscale", "1.19.25"}, {"gost-relay", "1.19.25"}}

// newest notes what the nodes ask of Mihomo.
func newest(n *notes, nodes []node.Node) {
	has := map[string]bool{}
	for _, p := range nodes {
		typ := node.Str(p["type"])
		has[typ] = true
		if typ == "naive" && node.Bool(p["skip-cert-verify"]) {
			n.changed(naiveVerifies, "proxies")
		}
	}
	for _, s := range since {
		if has[s[0]] {
			n.changed(node.TypeName(s[0])+" 节点需要 Mihomo "+s[1]+" 或更新版本，更早的版本会拒绝整份配置", "proxies")
			return
		}
	}
}

// finders sees to it that Mihomo can find the nodes. It asks whoever answers
// for their hosts like for any other. Where that takes a node, it would have
// to be found first, and Mihomo never connects.
func finders(n *notes, plan *profile.Plan, root, section *yaml.Node) {
	// The section may have servers of its own.
	own := n.target.shape.wants(section, "dns")
	if tree.Lookup(own, "nameserver") != nil || tree.Lookup(own, "proxy-server-nameserver") != nil {
		return
	}
	from, nodes, addresses := plan.Settings.DNS.Servers(nil), proxiesOf(plan), plan.HostAddresses()
	if tree.Lookup(own, "fallback") != nil {
		from.Fallback = nil
	}
	near := func(srv profile.DNSServer) bool {
		out := srv.Outbound
		if out == profile.ByRules {
			out, _ = plan.Route(srv)
		}
		return srv.Type != "rcode" && !srv.OfNode() && straight(nodes.past(out, nil))
	}
	// lost tells why a node cannot be reached, if so.
	lost := func(p proxy) string {
		// The server of a network answers once the device is in it.
		network := p.joins()
		near := func(srv profile.DNSServer) bool { return near(srv) || srv.OfNode() && !network }
		if t, _ := p.security(); t.asksDNS() {
			if servers, _ := plan.NodeServers(from, cmp.Or(t.echName, t.sni, p.str("server"))); !slices.ContainsFunc(servers, near) {
				return behindNodes
			}
		}
		if !network && !straight(nodes.past(p.str("dialer-proxy"), nil)) {
			return ""
		}
		for _, host := range p.hosts() {
			if len(addresses(host)) > 0 {
				continue
			}
			servers, after := plan.NodeServers(from, host)
			switch {
			case !slices.ContainsFunc(servers, near):
				return behindNodes
			case len(after) > 0 && !slices.ContainsFunc(after, near):
				return fallbackBehindNodes
			}
		}
		return ""
	}
	reason := ""
	for _, n := range plan.Nodes {
		if reason = lost(proxy{n}); reason != "" {
			break
		}
	}
	if reason == "" {
		return
	}
	var servers, names []string
	for _, list := range [][]profile.DNSServer{from.Main, from.Bootstrap, {{Raw: "system"}}} {
		for _, srv := range list {
			if near(srv) {
				servers, names = append(servers, srv.Raw), append(names, called(srv))
			}
		}
		if len(servers) > 0 {
			break
		}
	}
	dns := tree.Lookup(root, "dns")
	if len(from.Nodes) == 0 {
		// Those that answer for some of the hosts still do, but for the hosts of
		// their own network.
		own, policy, first := obj(), obj(), 0
		for _, n := range plan.Nodes {
			p := proxy{n}
			if !p.joins() {
				continue
			}
			for _, host := range p.hosts() {
				asked, _ := plan.NodeServers(profile.DNSServers{Policy: from.Policy}, host)
				if len(asked) > 0 && !slices.ContainsFunc(asked, near) {
					set(own, host, servers)
				}
			}
		}
		for _, e := range plan.Settings.DNS.Policy {
			if tree.Lookup(own, e.Key) != nil || !slices.ContainsFunc(e.Values, func(raw string) bool {
				srv, ok := profile.ParseDNSServer(raw)
				return ok && (near(srv) || srv.OfNode())
			}) {
				continue
			}
			put(policy, e.Key, e.Values)
			if first == len(policy.Content)-2 && !strings.Contains(e.Key, ":") {
				first += 2
			}
		}
		// A name belongs to the last entry it is in, but to one before the first
		// category at any rate.
		policy.Content = slices.Insert(policy.Content, first, own.Content...)
		put(dns, "proxy-server-nameserver-policy", policy)
	}
	set(dns, "proxy-server-nameserver", servers)
	n.finds(strings.Join(names, "、"), reason)
}

// settingsFirst moves the long lists behind the settings, in the order a
// config is read in.
func settingsFirst(root *yaml.Node) {
	long := map[string][]*yaml.Node{}
	out := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i+1 < len(root.Content); i += 2 {
		if pair := root.Content[i : i+2]; slices.Contains(profile.EntryKeys, pair[0].Value) {
			long[pair[0].Value] = pair
		} else {
			out = append(out, pair...)
		}
	}
	for _, key := range profile.EntryKeys {
		out = append(out, long[key]...)
	}
	root.Content = out
}
