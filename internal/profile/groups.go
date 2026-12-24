package profile

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/node"
)

// ProviderNode is a node of a proxy-provider, after the provider's own
// filters and override.
type ProviderNode struct {
	node.Summary
	// As is the node's name on devices. Devices get every node in
	// `proxies`, where names are unique, so a node named like a group, a
	// node of `proxies` or a node of an earlier provider gets a number.
	As string
	// Via is the outbound it connects through, as devices call it; "" when
	// it connects directly.
	Via string
}

// reserved are the names Mihomo gives outbounds of its own.
var reserved = append(slices.Clone(Builtins), "PASS-RULE", "GLOBAL")

// Place names every node of the providers as devices get it, providers in
// the config's order. Providers missing from nodes are not known yet and
// get nothing.
func (c *Config) Place(nodes map[string][]node.Summary) map[string][]ProviderNode {
	fixed := c.outbounds()
	taken := maps.Clone(fixed)
	out := map[string][]ProviderNode{}
	for _, p := range c.ProxyProviders {
		list, ok := nodes[p.Name]
		if !ok {
			continue
		}
		placed := make([]ProviderNode, len(list))
		for i, n := range list {
			as := n.Name
			for k := 2; taken[as]; k++ {
				as = fmt.Sprintf("%s (%d)", n.Name, k)
			}
			taken[as] = true
			placed[i] = ProviderNode{Summary: n, As: as}
		}
		out[p.Name] = placed
	}
	// Names mean the same whatever the providers hold when they are those of
	// builtins, nodes of `proxies` or groups. Any other is first that of a
	// node of the same provider, whatever devices call it.
	for _, p := range c.ProxyProviders {
		own := map[string]string{}
		for _, n := range out[p.Name] {
			if _, ok := own[n.Name]; !ok && !fixed[n.Name] {
				own[n.Name] = n.As
			}
		}
		for i, n := range out[p.Name] {
			via := cmp.Or(p.DialerProxy, n.Dialer)
			out[p.Name][i].Via = cmp.Or(own[via], via)
		}
	}
	return out
}

// GroupMembers is what a group offers on the device, in Mihomo's order.
type GroupMembers struct {
	Members []string
	// Pending lists providers whose nodes are not known yet.
	Pending []string
	// Through lists the nodes the group leaves out because they connect
	// through it: picked, they would connect through themselves.
	Through []string
}

// adapterTypes maps config types to the adapter names that a group's
// exclude-type is compared with. A provider's exclude-type compares the
// config type instead.
var adapterTypes = map[string]string{
	"ss": "Shadowsocks", "ssr": "ShadowsocksR", "socks5": "Socks5", "http": "Http", "vmess": "Vmess",
	"vless": "Vless", "snell": "Snell", "trojan": "Trojan", "hysteria": "Hysteria", "hysteria2": "Hysteria2",
	"wireguard": "WireGuard", "tuic": "Tuic", "shadowquic": "ShadowQuic", "gost-relay": "GostRelay",
	"direct": "Direct", "dns": "Dns", "reject": "Reject", "rematch": "Rematch", "ssh": "Ssh", "mieru": "Mieru",
	"anytls": "AnyTLS", "sudoku": "Sudoku", "masque": "Masque", "trusttunnel": "TrustTunnel", "openvpn": "OpenVPN",
	"tailscale": "Tailscale", "zerotier": "ZeroTier", "easytier": "EasyTier",
	"select": "Selector", "url-test": "URLTest", "fallback": "Fallback", "load-balance": "LoadBalance",
	"reject-drop": "RejectDrop", "pass": "Pass", "compatible": "Compatible",
}

// Members resolves every group to the names devices see. providerNodes is
// what Place gives; a missing entry means the provider's content is not
// known yet. Filters match the names nodes have in their provider, as they
// do on Mihomo.
func (c *Config) Members(providerNodes map[string][]ProviderNode) map[string]GroupMembers {
	types := map[string]string{}
	for _, b := range Builtins {
		types[b] = strings.ToLower(b)
	}
	var allProxies []string
	for _, p := range c.Proxies {
		types[p.Name] = p.Type
		allProxies = append(allProxies, p.Name)
	}
	for _, g := range c.Groups {
		types[g.Name] = g.Type
	}
	var allProviders []string
	// What a node renamed for devices is called on Mihomo, which matches
	// filters against it.
	original := map[string]string{}
	for _, p := range c.ProxyProviders {
		allProviders = append(allProviders, p.Name)
		for _, n := range providerNodes[p.Name] {
			types[n.As] = n.Type
			original[n.As] = n.Name
		}
	}
	// Mihomo sorts both lists before handing them to include-all.
	slices.Sort(allProxies)
	slices.Sort(allProviders)

	through := c.through(providerNodes)
	out := make(map[string]GroupMembers, len(c.Groups))
	for _, g := range c.Groups {
		out[g.Name] = c.members(g, providerNodes, types, original, allProxies, allProviders, through)
	}
	return out
}

// listedGroups are the other groups that each group lists as members.
func (c *Config) listedGroups() map[string][]string {
	lists := map[string][]string{}
	for _, g := range c.Groups {
		lists[g.Name] = nil
	}
	for _, g := range c.Groups {
		for _, m := range g.Proxies {
			if _, ok := lists[m]; ok && m != g.Name {
				lists[g.Name] = append(lists[g.Name], m)
			}
		}
	}
	return lists
}

// through tells which group a node connects through when that can pick the
// given group, itself or through groups it lists: its dialer, or the dialer
// of the node it connects through, and so on. There is none, "", for a node
// the group can have as a member.
func (c *Config) through(providerNodes map[string][]ProviderNode) func(group, node string) string {
	lists := c.listedGroups()
	dialer := map[string]string{}
	for _, p := range c.ProxyProviders {
		for _, n := range providerNodes[p.Name] {
			dialer[n.As] = n.Via
		}
	}
	reach := map[string]map[string]bool{}
	picks := func(from string) map[string]bool {
		if r, ok := reach[from]; ok {
			return r
		}
		r := map[string]bool{from: true}
		for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
			for _, next := range lists[queue[0]] {
				if !r[next] {
					r[next] = true
					queue = append(queue, next)
				}
			}
		}
		reach[from] = r
		return r
	}
	return func(group, node string) string {
		seen := map[string]bool{node: true}
		for d := dialer[node]; d != "" && !seen[d]; d = dialer[d] {
			if _, ok := lists[d]; ok {
				if picks(d)[group] {
					return d
				}
				return ""
			}
			seen[d] = true
		}
		return ""
	}
}

func (c *Config) members(g Group, providerNodes map[string][]ProviderNode, types, original map[string]string, allProxies, allProviders []string, through func(group, node string) string) GroupMembers {
	var result GroupMembers
	// Nodes that connect through the group stay out of it.
	take := func(name string) bool {
		if through(g.Name, name) == "" {
			return true
		}
		if !slices.Contains(result.Through, name) {
			result.Through = append(result.Through, name)
		}
		return false
	}
	nameOf := func(m string) string { return cmp.Or(original[m], m) }
	filters, _ := node.ParsePatterns(g.Filter)
	excludes, _ := node.ParsePatterns(g.ExcludeFilter)
	fallback := g.EmptyFallback
	if fallback == "" || !take(fallback) {
		fallback = "COMPATIBLE"
	}
	var listed []string
	for _, name := range g.Proxies {
		if take(name) {
			listed = append(listed, name)
		}
	}
	use := g.Use
	if g.IncludeAll || g.IncludeAllProviders {
		use = allProviders
	}
	if g.IncludeAll || g.IncludeAllProxies {
		if filters != nil {
			for _, p := range allProxies {
				for _, re := range filters {
					if ok, _ := re.MatchString(p); ok {
						listed = append(listed, p)
					}
				}
			}
		} else {
			listed = append(listed, allProxies...)
		}
		if len(listed) == 0 && len(use) == 0 {
			listed = []string{fallback}
		}
	}

	// Explicit proxies form a compatible provider that the filter skips.
	members := listed
	providers := 0
	for _, name := range use {
		if c.ProxyProvider(name) == nil {
			continue // check.go reports the missing provider
		}
		nodes, known := providerNodes[name]
		if !known {
			result.Pending = append(result.Pending, name)
			continue
		}
		providers++
		if filters == nil {
			for _, n := range nodes {
				if take(n.As) {
					members = append(members, n.As)
				}
			}
			continue
		}
		seen := map[string]bool{}
		for _, re := range filters {
			for _, n := range nodes {
				if ok, _ := re.MatchString(n.Name); ok && !seen[n.Name] {
					seen[n.Name] = true
					if take(n.As) {
						members = append(members, n.As)
					}
				}
			}
		}
	}
	// With several providers and filters, Mihomo reorders the whole list by
	// filter, leaving unmatched entries at the end.
	if len(listed) > 0 {
		providers++
	}
	if providers > 1 && len(filters) > 1 {
		seen := map[string]bool{}
		var ordered []string
		for _, re := range filters {
			for _, m := range members {
				if ok, _ := re.MatchString(nameOf(m)); ok && !seen[m] {
					seen[m] = true
					ordered = append(ordered, m)
				}
			}
		}
		for _, m := range members {
			if !seen[m] {
				seen[m] = true
				ordered = append(ordered, m)
			}
		}
		members = ordered
	}
	var excludeTypes []string
	if g.ExcludeType != "" {
		excludeTypes = strings.Split(g.ExcludeType, "|")
	}
	seen := map[string]bool{}
	for _, m := range members {
		if seen[m] || excludes.MatchAny(nameOf(m)) || excludedType(types[m], excludeTypes) {
			continue
		}
		seen[m] = true
		result.Members = append(result.Members, m)
	}
	if len(result.Members) == 0 && len(result.Pending) == 0 {
		result.Members = []string{fallback}
	}
	return result
}

func excludedType(kind string, excluded []string) bool {
	name, ok := adapterTypes[strings.ToLower(kind)]
	if !ok {
		name = kind
	}
	for _, t := range excluded {
		if name != "" && strings.EqualFold(t, name) {
			return true
		}
	}
	return false
}
