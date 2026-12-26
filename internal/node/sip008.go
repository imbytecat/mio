package node

import (
	"cmp"
	"strings"
)

// sip008 reads the servers of an online configuration delivery document
// (https://shadowsocks.org/doc/sip008.html), or the same objects alone.
func sip008(servers []any) Result {
	r := Result{Format: SIP008, Nodes: []Node{}}
	for _, item := range servers {
		m, ok := item.(map[string]any)
		if !ok {
			r.skip(0, Str(item), notNode)
			continue
		}
		text := cmp.Or(Str(m["remarks"]), Str(m["server"]))
		n, err := sip008Server(m)
		if err != nil {
			r.skip(0, text, err.Error())
			continue
		}
		r.take(n, 0, text)
	}
	return r
}

func sip008Server(m map[string]any) (Node, error) {
	f := newFields(m)
	n := baseNode("ss", f.str("remarks"), f.str("server"), f.num("server_port"))
	n["cipher"], n["password"] = f.str("method"), f.secret("password")
	// Servers of Shadowsocks relay it, and there is no setting for it.
	n["udp"] = true
	// Some tools write `plugin;options` in one field.
	plugin, options, _ := strings.Cut(f.str("plugin"), ";")
	if plugin == "" {
		return n, nil
	}
	return n, ssPlugin(n, plugin, pluginOptions(cmp.Or(f.str("plugin_opts"), options)))
}
