package profile

import (
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/node"
)

// GroupMembers is what a group offers on the device, in Mihomo's order.
type GroupMembers struct {
	Members []string `json:"members"`
	// Pending lists providers whose nodes are not known yet.
	Pending []string `json:"pending,omitempty"`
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

// Members resolves every group. providerNodes holds the nodes of each
// proxy-provider after its own filter and override; a missing entry means
// the provider's content is not known yet.
func (c *Config) Members(providerNodes map[string][]node.Summary) map[string]GroupMembers {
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
	for _, p := range c.ProxyProviders {
		allProviders = append(allProviders, p.Name)
		for _, n := range providerNodes[p.Name] {
			types[n.Name] = n.Type
		}
	}
	// Mihomo sorts both lists before handing them to include-all.
	slices.Sort(allProxies)
	slices.Sort(allProviders)

	out := make(map[string]GroupMembers, len(c.Groups))
	for _, g := range c.Groups {
		out[g.Name] = c.members(g, providerNodes, types, allProxies, allProviders)
	}
	return out
}

func (c *Config) members(g Group, providerNodes map[string][]node.Summary, types map[string]string, allProxies, allProviders []string) GroupMembers {
	var result GroupMembers
	filters, _ := node.ParsePatterns(g.Filter)
	excludes, _ := node.ParsePatterns(g.ExcludeFilter)
	fallback := g.EmptyFallback
	if fallback == "" {
		fallback = "COMPATIBLE"
	}
	listed := slices.Clone(g.Proxies)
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
				members = append(members, n.Name)
			}
			continue
		}
		seen := map[string]bool{}
		for _, re := range filters {
			for _, n := range nodes {
				if ok, _ := re.MatchString(n.Name); ok && !seen[n.Name] {
					seen[n.Name] = true
					members = append(members, n.Name)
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
				if ok, _ := re.MatchString(m); ok && !seen[m] {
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
		if seen[m] || excludes.MatchAny(m) || excludedType(types[m], excludeTypes) {
			continue
		}
		seen[m] = true
		result.Members = append(result.Members, m)
	}
	if len(result.Members) == 0 && len(result.Pending) == 0 {
		result.Members = []string{fallback}
	}
	if result.Members == nil {
		result.Members = []string{}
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
