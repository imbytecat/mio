package node

import (
	"cmp"
	"net/netip"
	"net/url"
)

// What Mihomo asks DNS servers to reach a node.

// IsNetwork reports whether a node is a network the device is in, with a DNS
// server of its own.
func IsNetwork(n Node) bool { return Str(n["type"]) == "tailscale" || Str(n["type"]) == "easytier" }

// Hosts are the names of the servers of a node. One that is given by its
// address has none.
func Hosts(n Node) []string {
	var out []string
	add := func(host string) {
		if _, err := netip.ParseAddr(host); err != nil && host != "" {
			out = append(out, host)
		}
	}
	peers, _ := n["peers"].([]any)
	switch {
	case Str(n["type"]) == "tailscale":
		add(hostOf(cmp.Or(Str(n["control-url"]), "https://controlplane.tailscale.com")))
	case Str(n["type"]) == "easytier":
		for _, peer := range peers {
			add(hostOf(Str(peer)))
		}
	case len(peers) > 0:
		for _, peer := range peers {
			m, _ := peer.(map[string]any)
			add(Str(m["server"]))
		}
	default:
		add(Str(n["server"]))
	}
	return out
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// KeyHost is the name under which DNS has the key to encrypt the first message
// to a node with (ECH); "" for a node that asks for none.
func KeyHost(n Node) string {
	for _, m := range []map[string]any{n, block(n, "plugin-opts")} {
		ech := block(m, "ech-opts")
		if Bool(ech["enable"]) && Str(ech["config"]) == "" && !hidden(m) {
			return cmp.Or(Str(ech["query-server-name"]), Str(m["servername"]), Str(m["sni"]), Str(m["host"]), Str(n["server"]))
		}
	}
	return ""
}

func block(m map[string]any, key string) map[string]any {
	inside, _ := m[key].(map[string]any)
	return inside
}

// hidden reports whether a node goes without TLS of its own, or pretends that
// it is that of another server.
func hidden(m map[string]any) bool {
	typ := Str(m["type"])
	if (typ == "vmess" || typ == "vless") && !Bool(m["tls"]) {
		return true
	}
	for _, d := range disguises {
		if m[d.key] != nil {
			return true
		}
	}
	return false
}
