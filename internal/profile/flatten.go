package profile

import (
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Devices get a config with nothing left to work out: Mio does what Mihomo
// would do with providers and group filters, and writes down the result. A
// Plan holds it in typed form, and the config's own tree in the form Mihomo
// gets: every node of the sources the config uses is listed in `proxies`, as
// the node library processed it, and every group lists its members by name.

// nodes are the ones devices get, under the names they know them by.
func (p *Placed) nodes() []node.Node {
	var out []node.Node
	for _, own := range p.Proxies {
		// Something else can have the name of one that nobody can use.
		if own.Err == "" && p.exists(own.Name) {
			out = append(out, own.Spec)
		}
	}
	for _, provider := range p.ProxyProviders {
		for _, n := range p.Nodes[provider.Name] {
			if !p.exists(n.As) {
				continue
			}
			m := maps.Clone(n.node)
			if m["name"] = n.As; n.Via != "" {
				m["dialer-proxy"] = n.Via
			}
			out = append(out, m)
		}
	}
	return out
}

// listNodes writes nodes into `proxies`, where those of the config and its
// providers were.
func listNodes(root *yaml.Node, nodes []node.Node) {
	at := len(root.Content)
	for _, key := range []string{"proxies", "proxy-providers"} {
		if i := tree.Index(root, key); i >= 0 {
			root.Content = slices.Delete(root.Content, i, i+2)
			at = min(at, i)
		}
	}
	if len(nodes) > 0 {
		list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, n := range nodes {
			list.Content = append(list.Content, node.ToYAML(n))
		}
		root.Content = slices.Insert(root.Content, at, tree.Text("proxies"), list)
	}
}

// explicit rewrites a group to list members, in place of what drew them.
func explicit(m *yaml.Node, name string, members []string) *yaml.Node {
	list := tree.Texts(members)
	// A list written one name per line stays so.
	if was := tree.Lookup(m, "proxies"); was == nil || was.Kind != yaml.SequenceNode || was.Style&yaml.FlowStyle != 0 {
		list.Style = yaml.FlowStyle
	}
	out := *m
	out.Content = nil
	for key, value := range tree.Pairs(m) {
		switch {
		case drawing[key.Value] != nil:
			tree.Set(&out, "proxies", list)
		case key.Value == "name":
			// Merge keys can leave it anywhere; it reads best first. It is
			// text, whatever it looks like.
			out.Content = slices.Insert(out.Content, 0, key, tree.Text(name))
		default:
			out.Content = append(out.Content, key, value)
		}
	}
	tree.Set(&out, "proxies", list)
	return &out
}
