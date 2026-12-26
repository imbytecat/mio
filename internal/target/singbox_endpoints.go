package target

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
)

// Some nodes are networks a device joins, which sing-box calls endpoints. They
// take packets, so whatever goes to a name needs an address first. And those
// on the other side can connect to the device, see prelude.

// endpoints write such nodes, by their types.
var endpoints = map[string]func(*singbox, proxy) (*yaml.Node, error){
	"wireguard": (*singbox).wireguard,
	"tailscale": (*singbox).tailscale,
	"openvpn":   (*singbox).openVPN,
}

func (s *singbox) isEndpoint(name string) bool {
	return endpoints[s.byName[name].str("type")] != nil && s.tags.Has(name)
}

// ownServers are the DNS servers of the network a node is in, asked through the
// node.
func (s *singbox) ownServers(name string) (servers []profile.DNSServer) {
	p := s.byName[name]
	switch {
	case !s.isEndpoint(name):
	case p.str("type") == "tailscale":
		servers = []profile.DNSServer{{Type: "tailscale", Host: name}}
	case p.on("remote-dns-resolve"):
		for _, raw := range p.strs("dns") {
			if srv, ok := profile.ParseDNSServer(raw); ok && !srv.OnlyMihomo() {
				srv.Outbound = name
				servers = append(servers, srv)
			}
		}
	}
	return servers
}

// finderBehind is the server to ask where a name is that goes to an outbound:
// that of the network behind it; "" for whoever answers for the name. A group
// can use another node at any time, so its server has to answer behind each of
// them, and is asked through the one in use.
func (s *singbox) finderBehind(outbound string) string {
	first := s.lands(outbound)
	servers := s.ownServers(first)
	if len(servers) == 0 {
		return ""
	}
	srv := servers[0]
	for _, name := range s.reaches(outbound) {
		if name == first {
			continue
		}
		same := func(own profile.DNSServer) bool { return own.Raw == srv.Raw }
		if srv.OfNode() || !everywhere(srv) && !slices.ContainsFunc(s.ownServers(name), same) {
			return ""
		}
		srv.Outbound = outbound
		if srv.Type == "udp" && !node.TakesUDP(s.byName[name].Node) {
			_, at, _ := strings.Cut("//"+srv.Raw, "//")
			srv.Type, srv.Raw = "tcp", "tcp://"+strings.TrimPrefix(at, "udp://")
		}
	}
	if len(servers) > 1 {
		s.changed("sing-box 只向一个 DNS 服务器查询经过节点的域名：节点的 dns 填写了多个时，只使用第一个", "proxies")
	}
	return s.server(srv)
}

// everywhere reports whether a server is no matter of one network.
func everywhere(srv profile.DNSServer) bool {
	ip, err := netip.ParseAddr(srv.Host)
	return err != nil || !slices.ContainsFunc(geo.Local("private"), func(p netip.Prefix) bool { return p.Contains(ip) })
}

// groupsIn lists the groups an outbound can lead through, each once.
func (s *singbox) groupsIn(outbound string) (groups []profile.PlannedGroup) {
	seen := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		i := slices.IndexFunc(s.offered, func(g profile.PlannedGroup) bool { return g.Name == name })
		if i < 0 || seen[name] {
			return
		}
		seen[name] = true
		groups = append(groups, s.offered[i])
		for _, m := range s.offered[i].Members {
			visit(m)
		}
	}
	visit(outbound)
	return groups
}

// reaches lists what an outbound can end at.
func (s *singbox) reaches(outbound string) (ends []string) {
	groups := s.groupsIn(outbound)
	if len(groups) == 0 {
		return []string{outbound}
	}
	isGroup := map[string]bool{}
	for _, g := range groups {
		isGroup[g.Name] = true
	}
	for _, g := range groups {
		for _, m := range g.Members {
			if !isGroup[m] && !slices.Contains(ends, m) {
				ends = append(ends, m)
			}
		}
	}
	return ends
}

// kindsOf are the types of nodes for people.
func (s *singbox) kindsOf(names []string) string {
	var kinds []string
	for _, name := range names {
		if kind := node.TypeName(s.byName[name].str("type")); !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	return strings.Join(kinds, "、")
}

// late notes the groups of an outbound that can be switched to an endpoint
// although connections to them do not get the address first.
func (s *singbox) late(outbound string) {
	if s.addressed(outbound) {
		return
	}
	for _, g := range s.groupsIn(outbound) {
		members := slices.DeleteFunc(slices.Clone(g.Members), func(m string) bool { return !s.isEndpoint(m) })
		if len(members) > 0 {
			s.ofGroup(g.Name, Changed, "sing-box 只为默认成员提前解析域名：把策略组切换到 "+s.kindsOf(members)+
				" 节点后，使用 fake-ip 的 UDP 连接会失败。把这样的节点设为默认成员可以避免", "proxy-groups")
		}
	}
}

// unaware notes the groups behind which the servers of a network are not asked,
// although nodes in there have some.
func (s *singbox) unaware(outbounds []string) {
	var groups, members []string
	for _, outbound := range outbounds {
		own := slices.DeleteFunc(s.reaches(outbound), func(name string) bool { return len(s.ownServers(name)) == 0 })
		if len(own) > 0 && s.finderBehind(outbound) == "" {
			groups, members = append(groups, outbound), append(members, own...)
		}
	}
	if len(groups) == 0 {
		return
	}
	srv := s.ownServers(members[0])[0]
	example := srv.Raw + "#" + srv.Outbound
	if srv.OfNode() {
		example = "ts://" + srv.Host
	}
	for _, g := range groups {
		s.ofGroup(g, Changed, "经过策略组的域名，sing-box 按 DNS 设置解析，不使用 "+s.kindsOf(members)+
			" 节点自己的 DNS。只有它才认识的域名，要在「DNS 策略」中指定服务器，例如 "+example, "proxy-groups")
	}
}

func (s *singbox) wireguard(p proxy) (*yaml.Node, error) {
	if p.set("amnezia-wg-option") {
		return nil, unable("AmneziaWG")
	}
	var addresses []string
	for _, key := range [][2]string{{"ip", "/32"}, {"ipv6", "/128"}} {
		v := p.str(key[0])
		if v == "" {
			continue
		}
		if !strings.Contains(v, "/") {
			v += key[1]
		}
		addresses = append(addresses, v)
	}
	peers := p.peers()
	nodes := make([]*yaml.Node, 0, len(peers))
	for _, peer := range peers {
		allowed := peer.strs("allowed-ips")
		if len(allowed) == 0 {
			allowed = []string{"0.0.0.0/0", "::/0"}
		}
		var reserved []int
		bytes, _ := peer.Node["reserved"].([]any)
		if len(bytes) == 0 {
			// Those of the node are for each of its peers.
			bytes, _ = p.Node["reserved"].([]any)
		}
		for _, b := range bytes {
			reserved = append(reserved, node.Int(b))
		}
		nodes = append(nodes, obj("address", peer.str("server"), "port", peer.num("port"), "public_key", peer.str("public-key"),
			"pre_shared_key", peer.str("pre-shared-key"), "allowed_ips", allowed,
			"persistent_keepalive_interval", positive(p.num("persistent-keepalive")), "reserved", reserved))
	}
	return obj("type", "wireguard", "tag", p.str("name"), "address", addresses, "private_key", p.str("private-key"),
		"mtu", positive(p.num("mtu")), "workers", positive(p.num("workers")), "peers", nodes), nil
}

func (s *singbox) tailscale(p proxy) (*yaml.Node, error) {
	if strings.HasPrefix(p.str("exit-node"), "auto:") {
		return nil, unable("由 Tailscale 自动选择出口节点（exit-node: auto）")
	}
	if _, said := p.Node["accept-routes"]; !said {
		s.changed("没有写明 accept-routes 的 Tailscale 节点，在 sing-box 中不接受其他设备提供的子网路由，在 Mihomo 中由系统决定", "proxies")
	}
	return obj("type", "tailscale", "tag", p.str("name"), "state_directory", p.str("state-dir"), "auth_key", p.str("auth-key"),
		"control_url", p.str("control-url"), "ephemeral", when(p.on("ephemeral"), true), "hostname", p.str("hostname"),
		"accept_routes", when(p.on("accept-routes"), true), "exit_node", p.str("exit-node"),
		"exit_node_allow_lan_access", when(p.on("exit-node-allow-lan-access"), true), "advertise_tags", p.strs("advertise-tags")), nil
}

// openVPNCiphers are those sing-box has. It refuses the file for any other.
var openVPNCiphers = strings.Fields("AES-128-GCM AES-192-GCM AES-256-GCM AES-128-CBC AES-192-CBC AES-256-CBC CHACHA20-POLY1305")

// cipherName is a cipher by the name OpenVPN has for it; "" for one that is not
// in sing-box.
func cipherName(name string) string {
	name = strings.ToUpper(name)
	if name == "AES-CBC" {
		return "AES-128-CBC"
	}
	if !slices.Contains(openVPNCiphers, name) {
		return ""
	}
	return name
}

func (s *singbox) openVPN(p proxy) (*yaml.Node, error) {
	if p.set("peer-info") {
		s.lost("sing-box 不能向 OpenVPN 服务器发送自定义的 peer-info", "proxies")
	}
	var offered []string
	for _, name := range p.strs("data-ciphers") {
		if name = cipherName(name); name != "" && !slices.Contains(offered, name) {
			offered = append(offered, name)
		}
	}
	// A server that does not negotiate says what it has. Only what is on offer
	// is taken from it.
	own := cipherName(p.str("cipher"))
	if own == "" && len(offered) == 0 {
		own = "AES-128-GCM"
	}
	if own != "" && !slices.Contains(offered, own) {
		offered = append(offered, own)
	}
	tls := obj()
	pem(tls, "certificate", p.str("ca"))
	pem(tls, "client_certificate", p.str("cert"))
	pem(tls, "client_key", p.str("key"))
	for _, wrap := range []string{"tls-auth", "tls-crypt", "tls-crypt-v2"} {
		if key := p.str(wrap); key != "" {
			wrapped := obj("type", strings.ReplaceAll(wrap, "-", "_"))
			pem(wrapped, "key", key)
			direction := map[string]string{"0": "server", "1": "client"}[p.str("key-direction")]
			put(tls, "control_wrap", put(wrapped, "direction", when(wrap == "tls-auth", direction)))
		}
	}
	network, lzo := strings.TrimSuffix(p.str("proto"), "-client"), strings.ToLower(p.str("comp-lzo"))
	return obj("type", "openvpn-client", "tag", p.str("name"), "server", p.str("server"), "server_port", p.num("port"),
		"network", when(network != "udp", network),
		"username", p.str("username"), "password", p.str("password"), "tls", tls, "data_ciphers", offered,
		"data_ciphers_fallback", cmp.Or(cipherName(p.str("data-ciphers-fallback")), own),
		"auth", cmp.Or(strings.ReplaceAll(strings.ToUpper(p.str("auth")), "-", ""), "SHA256"),
		"mtu", positive(p.num("mtu")), "compression_lzo", when(lzo == "yes" || lzo == "adaptive", "yes"),
		"ping_interval", seconds(p.num("ping")), "ping_restart", seconds(p.num("ping-restart")),
		"handshake_window", seconds(p.num("handshake-timeout"))), nil
}
