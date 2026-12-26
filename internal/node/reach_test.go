package node

import (
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestReach(t *testing.T) {
	for _, c := range []struct {
		node  string
		hosts []string
		key   string
	}{
		{"type: ss, server: a.example.com", []string{"a.example.com"}, ""},
		{"type: ss, server: 192.0.2.1", nil, ""},
		{"type: ss, server: '2001:db8::1'", nil, ""},
		{"type: tailscale", []string{"controlplane.tailscale.com"}, ""},
		{"type: tailscale, control-url: 'https://ts.example.com:8443/x'", []string{"ts.example.com"}, ""},
		{"type: easytier, peers: ['tcp://a.example.com:11010', 'udp://192.0.2.1:11010', 'wss://b.example.com']", []string{"a.example.com", "b.example.com"}, ""},
		{"type: wireguard, server: ignored.example.com, peers: [{server: a.example.com}, {server: 192.0.2.1}, {server: b.example.com}]", []string{"a.example.com", "b.example.com"}, ""},

		{"type: trojan, server: a.example.com, ech-opts: {enable: true}", []string{"a.example.com"}, "a.example.com"},
		{"type: trojan, server: a.example.com, sni: b.example.com, ech-opts: {enable: true}", []string{"a.example.com"}, "b.example.com"},
		{"type: trojan, server: a.example.com, sni: b.example.com, ech-opts: {enable: true, query-server-name: c.example.com}", []string{"a.example.com"}, "c.example.com"},
		{"type: trojan, server: a.example.com, ech-opts: {enable: false}", []string{"a.example.com"}, ""},
		// It has the key already.
		{"type: trojan, server: a.example.com, ech-opts: {enable: true, config: AEX+DQBB}", []string{"a.example.com"}, ""},
		{"type: vless, server: a.example.com, tls: true, servername: b.example.com, ech-opts: {enable: true}", []string{"a.example.com"}, "b.example.com"},
		{"type: vless, server: a.example.com, servername: b.example.com, ech-opts: {enable: true}", []string{"a.example.com"}, ""},
		{"type: vless, server: a.example.com, tls: true, servername: b.example.com, ech-opts: {enable: true}, reality-opts: {public-key: x}", []string{"a.example.com"}, ""},
		{"type: ss, server: a.example.com, plugin: v2ray-plugin, plugin-opts: {tls: true, host: b.example.com, ech-opts: {enable: true}}", []string{"a.example.com"}, "b.example.com"},
	} {
		var n Node
		if err := yaml.Unmarshal([]byte("{"+c.node+"}"), &n); err != nil {
			t.Fatalf("%s: %v", c.node, err)
		}
		if got := Hosts(n); !slices.Equal(got, c.hosts) {
			t.Errorf("%s is at %q, want %q", c.node, got, c.hosts)
		}
		if got := KeyHost(n); got != c.key {
			t.Errorf("%s has its key at %q, want %q", c.node, got, c.key)
		}
	}
	for typ, want := range map[string]bool{"tailscale": true, "easytier": true, "wireguard": false, "ss": false} {
		if got := IsNetwork(Node{"type": typ}); got != want {
			t.Errorf("%s is a network: %v", typ, got)
		}
	}
}
