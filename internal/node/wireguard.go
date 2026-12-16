package node

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// wgPeer is one WireGuard peer, whichever format wrote it.
type wgPeer struct {
	server       string
	port         int
	publicKey    string
	preSharedKey string
	allowedIPs   []string
	reserved     []int
	keepalive    int
}

// wgConfig is a WireGuard node in neutral terms.
type wgConfig struct {
	name       string
	privateKey string
	// addresses are the tunnel's own addresses, with or without prefix.
	addresses []string
	dns       []string
	mtu       int
	peers     []wgPeer
}

// keyBase64 writes a WireGuard key as Base64, which Mihomo wants; Surge also
// allows 64 hex digits.
func keyBase64(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil {
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	return s
}

// reservedFrom reads the three reserved bytes some services (Cloudflare
// WARP) need, written `1/2/3` or as the Base64 of the three bytes.
func reservedFrom(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	var out []int
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == ',' }) {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 || v > 255 {
			out = nil
			break
		}
		out = append(out, v)
	}
	if len(out) != 3 {
		out = nil
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if b, err := enc.DecodeString(s); err == nil && len(b) == 3 {
				for _, c := range b {
					out = append(out, int(c))
				}
				break
			}
		}
	}
	if len(out) != 3 {
		return nil, fmt.Errorf("WireGuard 的 reserved %q 需要是三个字节", s)
	}
	return out, nil
}

// node writes the config as a Mihomo wireguard proxy.
func (w wgConfig) node() (Node, error) {
	if w.privateKey == "" {
		return nil, fmt.Errorf("缺少私钥")
	}
	if len(w.peers) == 0 {
		return nil, fmt.Errorf("缺少对端（peer）")
	}
	n := Node{"name": w.name, "type": "wireguard", "private-key": keyBase64(w.privateKey), "udp": true}
	for _, a := range w.addresses {
		addr, err := netip.ParseAddr(strings.TrimSpace(strings.SplitN(a, "/", 2)[0]))
		if err != nil {
			return nil, fmt.Errorf("本机地址 %q 无效", a)
		}
		key := "ip"
		if addr.Is6() {
			key = "ipv6"
		}
		if _, dup := n[key]; dup {
			return nil, unsupported("WireGuard 同一类型的多个本机地址")
		}
		n[key] = addr.String()
	}
	if n["ip"] == nil && n["ipv6"] == nil {
		return nil, fmt.Errorf("缺少本机地址")
	}
	if w.mtu > 0 {
		n["mtu"] = w.mtu
	}
	if len(w.dns) > 0 {
		n["remote-dns-resolve"], n["dns"] = true, w.dns
	}
	var list []Node
	for _, p := range w.peers {
		if p.publicKey == "" {
			return nil, fmt.Errorf("WireGuard 对端缺少公钥")
		}
		if len(p.allowedIPs) == 0 {
			return nil, fmt.Errorf("WireGuard 对端缺少 allowed-ips")
		}
		m := Node{"server": p.server, "port": p.port, "public-key": p.publicKey, "allowed-ips": p.allowedIPs}
		if p.preSharedKey != "" {
			m["pre-shared-key"] = p.preSharedKey
		}
		if len(p.reserved) > 0 {
			m["reserved"] = p.reserved
		}
		list = append(list, m)
		if p.keepalive > 0 {
			n["persistent-keepalive"] = p.keepalive
		}
	}
	first := w.peers[0]
	n["server"], n["port"] = first.server, first.port
	if len(list) == 1 {
		// One peer reads like a hand-written node: its fields sit on the node.
		for k, v := range list[0] {
			n[k] = v
		}
	} else {
		n["peers"] = list
	}
	return n, nil
}
