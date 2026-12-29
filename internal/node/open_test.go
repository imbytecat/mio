package node

import (
	"reflect"
	"slices"
	"testing"
)

// Whoever is told of a node learns how it is set up, but not how to connect.
func TestOpen(t *testing.T) {
	n := Node{"name": "甲", "type": "vless", "server": "a.example", "port": 443, "uuid": "secret", "network": "ws", "udp": true, "alpn": []any{"h2"},
		"ws-opts": Node{"path": "/secret", "headers": Node{"Host": "cdn.example"}, "max-early-data": 2048}, "reality-opts": Node{"public-key": "x"}, "own": []any{1},
		"plugin-opts": Node{"version": 3, "password": 1234}, "mtu": "12", "keep": 5}
	open, hidden := Open(n)
	if want := (Node{"network": "ws", "udp": true, "alpn": []any{"h2"}, "ws-opts": Node{"max-early-data": 2048}, "plugin-opts": Node{"version": 3}}); !reflect.DeepEqual(open, want) {
		t.Errorf("open: %v, want %v", open, want)
	}
	if want := []string{"keep", "mtu", "own", "plugin-opts.password", "reality-opts.public-key", "uuid", "ws-opts.headers.Host", "ws-opts.path"}; !slices.Equal(hidden, want) {
		t.Errorf("hidden: %q, want %q", hidden, want)
	}
	if len(n) != 14 {
		t.Errorf("the node lost something: %v", n)
	}
	open, hidden = Open(Node{"name": "乙", "type": "zerotier", "network": "8056c2e21c000001", "mtu": 1400, "udp": true})
	if want := (Node{"mtu": 1400, "udp": true}); !reflect.DeepEqual(open, want) || !slices.Equal(hidden, []string{"network"}) {
		t.Errorf("a network: %v, hidden: %q", open, hidden)
	}
}

// What a node can say to everybody are settings there are.
func TestHarmless(t *testing.T) {
	for _, key := range harmless {
		if !slices.ContainsFunc(slices.Collect(tables), func(settings table) bool {
			return slices.ContainsFunc(settings, func(s setting) bool { return s.key == key })
		}) {
			t.Errorf("no node has a setting %s", key)
		}
	}
	for settings := range tables {
		for _, s := range settings {
			if s.kind == "secret" && (numbers()[s.key] || slices.Contains(harmless, s.key)) {
				t.Errorf("%s is a secret", s.key)
			}
		}
	}
}
