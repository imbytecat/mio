package node

import (
	"fmt"
	"strings"
)

// sip008 reads the servers of an online configuration delivery document
// (https://shadowsocks.org/doc/sip008.html), or the same objects alone.
func sip008(servers []any) Result {
	r := Result{Format: SIP008, Nodes: []Node{}}
	for _, item := range servers {
		m, ok := item.(map[string]any)
		if !ok {
			r.Skipped = append(r.Skipped, Skipped{Text: Str(item), Reason: "不是节点"})
			continue
		}
		n, err := sip008Server(m)
		if err != nil {
			text := orDefault(Str(m["remarks"]), Str(m["server"]))
			r.Skipped = append(r.Skipped, Skipped{Text: text, Reason: err.Error()})
			continue
		}
		r.Nodes = append(r.Nodes, n)
	}
	uniqueNames(r.Nodes)
	return r
}

func sip008Server(m map[string]any) (Node, error) {
	f := newFields(m)
	server, port := stripBrackets(f.str("server")), f.num("server_port")
	if server == "" || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("缺少服务器地址或端口")
	}
	method, password := f.str("method"), f.str("password")
	if method == "" {
		return nil, fmt.Errorf("缺少加密方式")
	}
	if password == "" && method != "none" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("ss", orDefault(f.str("remarks"), defaultName(server, port)), server, port)
	n["cipher"], n["password"] = method, password
	plugin, options := f.str("plugin"), f.str("plugin_opts")
	if i := strings.Index(plugin, ";"); i >= 0 && options == "" {
		// Some tools write `plugin;options` in one field.
		plugin, options = plugin[:i], plugin[i+1:]
	}
	if plugin != "" {
		p, o, err := ssPlugin(plugin, options, server)
		if err != nil {
			return nil, err
		}
		n["plugin"], n["plugin-opts"] = p, o
	}
	return n, nil
}
