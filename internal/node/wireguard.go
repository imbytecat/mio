package node

import (
	"errors"
	"maps"
	"strings"
)

// wireguard adds to a WireGuard node what is not just a setting: the addresses
// it has in the tunnel, with or without a prefix, its DNS servers and peers.
func wireguard(n Node, addresses, dns []string, peers []Node) error {
	if len(peers) == 0 {
		return errors.New("缺少对端（peer）")
	}
	n["type"], n["udp"] = "wireguard", true
	for _, a := range addresses {
		key, alone := "ip", "/32"
		if strings.Contains(a, ":") {
			key, alone = "ipv6", "/128"
		}
		if n[key] != nil && a != "" {
			return unsupported("WireGuard 同一类型的多个本机地址")
		}
		set(n, key, strings.TrimSuffix(a, alone))
	}
	if len(dns) > 0 {
		n["remote-dns-resolve"], n["dns"] = true, dns
	}
	if len(peers) == 1 {
		// One peer reads like a hand-written node: its fields sit on the node.
		maps.Copy(n, peers[0])
		return nil
	}
	n["server"], n["port"], n["peers"] = peers[0]["server"], peers[0]["port"], peers
	return nil
}
