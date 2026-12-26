package node

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
)

// wireguardConfig is a config of WireGuard's own apps, which is about one
// connection. Some settings can be there more than once.
type wireguardConfig struct {
	line  int
	own   map[string]any
	peers []map[string]any
}

// parseWireGuard reads such configs, each of which becomes a node:
//
//	[Interface]
//	PrivateKey = …
//	Address = 10.0.0.2/32, fd00::2/128
//
//	[Peer]
//	PublicKey = …
//	AllowedIPs = 0.0.0.0/0, ::/0
//	Endpoint = vpn.example.com:51820
func parseWireGuard(text string) (Result, bool) {
	r := Result{Format: WireGuard, Nodes: []Node{}}
	var configs []*wireguardConfig
	var in map[string]any
	for i, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if s, ok := sectionName(line); ok {
			in = map[string]any{}
			switch {
			case s == "interface":
				configs = append(configs, &wireguardConfig{line: i + 1, own: in})
			case s == "peer" && len(configs) > 0:
				last := configs[len(configs)-1]
				last.peers = append(last.peers, in)
			}
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		if in == nil {
			continue
		}
		key, value = settingKey(key), strings.TrimSpace(value)
		if more, ok := in[key].(string); ok {
			value = more + "," + value
		}
		in[key] = value
	}
	for _, c := range configs {
		if n, err := c.node(); err != nil {
			r.skip(c.line, "[Interface]", err.Error())
		} else {
			r.take(n, c.line, "[Interface]")
		}
	}
	return r, len(configs) > 0
}

func (c *wireguardConfig) node() (Node, error) {
	f := newFields(c.own)
	n, disguise := Node{}, map[string]any{}
	f.copy(n, "privatekey>private-key mtu:int")
	// AmneziaWG has settings of its own, and version 3 of it some more, which
	// only work when it is told to be that.
	f.copy(disguise, `headerprotectionkey>header-protection-key contentpaddingaddition>content-padding-addition
		rekeyaftertime>rekey-after-time rekeytimeout>rekey-timeout rejectaftertime>reject-after-time
		keepalivetimeout>keepalive-timeout maxhandshakeattempts>max-handshake-attempts
		randomtrailers:bool>random-trailers disablecookies:bool>disable-cookies`)
	if len(disguise) > 0 {
		disguise["version"] = 3
	}
	f.copy(disguise, "jc:int jmin:int jmax:int s1:int s2:int s3:int s4:int h1 h2 h3 h4 i1 i2 i3 i4 i5 j1 j2 j3 itime:int")
	if len(disguise) > 0 {
		n["amnezia-wg-option"] = disguise
	}
	var peers []Node
	for _, m := range c.peers {
		f := newFields(m)
		server, port, ok := hostPort(f.str("endpoint"))
		if !ok {
			return nil, errors.New("WireGuard 对端缺少 Endpoint")
		}
		p := Node{"server": server, "port": port}
		f.copy(p, "publickey>public-key presharedkey>pre-shared-key allowedips>allowed-ips reserved")
		// There may be a range to choose from.
		if least, _, _ := strings.Cut(f.str("persistentkeepalive"), "-"); Int(least) > 0 {
			n["persistent-keepalive"] = Int(least)
		}
		peers = append(peers, p)
	}
	// Names among the DNS servers are domains to search in.
	dns := slices.DeleteFunc(f.list(",", "dns"), func(s string) bool { _, err := netip.ParseAddr(s); return err != nil })
	return n, wireguard(n, f.list(",", "address"), dns, peers)
}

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
