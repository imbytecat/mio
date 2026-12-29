package node

import (
	"maps"
	"slices"
	"strings"
	"sync"
)

// harmless are the texts among the settings of nodes that do not help anybody
// to connect to one.
var harmless = strings.Fields(`network flow cipher alpn sni servername host query-server-name client-fingerprint ip-version interface-name
	dialer-proxy plugin mode protocol transport multiplexing congestion-controller udp-relay-mode packet-encoding ports port-range up down`)

// numbers are the settings that hold one. Any other number may be a password
// that looks like one.
var numbers = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for t := range tables {
		for _, s := range t {
			out[s.key] = out[s.key] || slices.Contains([]string{"int", "float", "port"}, s.kind)
		}
	}
	return out
})

// tables are all there are.
func tables(yield func(table) bool) {
	for _, t := range blocks {
		if !yield(t) {
			return
		}
	}
	for _, typ := range types {
		if !yield(typ.settings) {
			return
		}
	}
	yield(common)
}

// Open are the settings of a node, besides what it is and where, that are no
// secret, and the names of the others, as in ws-opts.path. Whatever is not known
// to be harmless may be one.
func Open(n Node) (open map[string]any, hidden []string) {
	settings := maps.Clone(n)
	for _, key := range leadingKeys {
		delete(settings, key)
	}
	open, hidden = openIn(settings, "")
	if n["type"] == "zerotier" {
		// It is no kind of transport there: who knows a network may get into it.
		delete(open, "network")
		hidden = slices.Sorted(slices.Values(append(hidden, "network")))
	}
	return open, hidden
}

func openIn(m map[string]any, path string) (open map[string]any, hidden []string) {
	open = map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		known := slices.Contains(harmless, key)
		switch v := m[key].(type) {
		case map[string]any:
			inner, more := openIn(v, path+key+".")
			if len(inner) > 0 {
				open[key] = inner
			}
			hidden = append(hidden, more...)
			continue
		case bool:
			known = true
		case int, int64, uint64, float64:
			known = known || numbers()[key]
		}
		if known {
			open[key] = m[key]
		} else {
			hidden = append(hidden, path+key)
		}
	}
	return open, hidden
}
