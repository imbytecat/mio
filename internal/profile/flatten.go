package profile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
)

// Devices get a config with nothing left to work out: Mio does what Mihomo
// would do with providers and group filters, and writes down the result. A
// Plan holds it in typed form, and the config's own tree in the form Mihomo
// gets: every node of the sources the config uses is listed in `proxies`, as
// the node library processed it, and every group lists its members by name.

// drawKeys are what a group draws its members with. Devices get the
// members instead.
var drawKeys = []string{"proxies", "use", "include-all", "include-all-proxies", "include-all-providers",
	"filter", "exclude-filter", "exclude-type", "empty-fallback"}

// flatten writes the nodes of the providers into `proxies` and the members
// of every group into the group. It returns both.
func (c *Config) flatten(src Sources) ([]node.Node, map[string]GroupMembers, error) {
	known := map[string][]node.Summary{}
	kept := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		nodes, err := sourceNodes(p, src)
		if err != nil {
			return nil, nil, err
		}
		list := make([]node.Summary, len(nodes))
		for i, n := range nodes {
			list[i] = node.Describe(n, p.Name)
		}
		kept[p.Name], known[p.Name] = nodes, list
	}
	placed := c.Place(known)
	nodes, err := c.placedNodes(kept, placed)
	if err != nil {
		return nil, nil, err
	}
	if err := c.listNodes(nodes); err != nil {
		return nil, nil, err
	}
	members, err := c.reachable(c.Members(placed), placed)
	if err != nil {
		return nil, nil, err
	}
	c.listMembers(members)
	return nodes, members, nil
}

// sourceNodes applies a profile's filters, renames and dialer to the library output.
func sourceNodes(p ProxyProvider, src Sources) ([]node.Node, error) {
	nodes, err := src.ProxyNodes(p)
	if err != nil {
		return nil, fmt.Errorf("「%s」%v", p.Name, err)
	}
	// An empty subscription is far more likely a failing one than the end
	// of the service; devices keep what they have instead.
	if len(nodes) == 0 {
		return nil, fmt.Errorf("「%s」中无可用节点", p.Name)
	}
	if !p.HasNodeRules() {
		return nodes, nil
	}
	outcomes, err := node.Process(nodes, p.NodeRules())
	if err != nil {
		return nil, fmt.Errorf("「%s」：%v", p.Name, err)
	}
	out := node.Kept(outcomes)
	if len(out) == 0 {
		return nil, fmt.Errorf("「%s」在当前配置中无匹配节点，请调整筛选条件", p.Name)
	}
	return out, nil
}

// NodeRules is what the profile does to the nodes of a source of the
// library, which come processed as the library says.
func (p ProxyProvider) NodeRules() node.Rules {
	return node.Rules{
		KeepDuplicates: true, Filter: p.Filter, ExcludeFilter: p.ExcludeFilter, ExcludeType: p.ExcludeType,
		DialerProxy: p.DialerProxy, Override: p.Override,
	}
}

// HasNodeRules reports whether a profile transforms the library output.
func (p ProxyProvider) HasNodeRules() bool {
	return p.DialerProxy != "" || p.Filter != "" || p.ExcludeFilter != "" || p.ExcludeType != "" || len(p.Override) > 0
}

// reachable leaves out of the groups the nodes devices do not get. Sources
// change after a config is published, and a node a group names may have
// left its source; devices get the group without it rather than no config.
// A rule cannot do without its target.
func (c *Config) reachable(members map[string]GroupMembers, placed map[string][]ProviderNode) (map[string]GroupMembers, error) {
	device := c.outbounds()
	for _, list := range placed {
		for _, n := range list {
			device[n.As] = true
		}
	}
	for _, g := range c.Groups {
		m := members[g.Name]
		m.Members = slices.DeleteFunc(slices.Clone(m.Members), func(name string) bool { return !device[name] })
		if len(m.Members) == 0 {
			m.Members = []string{"COMPATIBLE"}
			if g.EmptyFallback != "" && device[g.EmptyFallback] {
				m.Members = []string{g.EmptyFallback}
			}
		}
		members[g.Name] = m
	}
	for _, r := range c.Rules {
		if r.Err == "" && !r.Disabled && !device[r.Target] {
			return nil, fmt.Errorf("规则「%s」的出口「%s」不存在", r.Raw, r.Target)
		}
	}
	return members, nil
}

// placedNodes are the nodes of the providers under the names devices see.
func (c *Config) placedNodes(kept map[string][]node.Node, placed map[string][]ProviderNode) ([]node.Node, error) {
	known := c.outbounds()
	next := map[string]string{}
	var names []string
	for _, p := range c.Proxies {
		if d := node.Str(p.Spec["dialer-proxy"]); d != "" {
			names, next[p.Name] = append(names, p.Name), d
		}
	}
	var out []node.Node
	for _, p := range c.ProxyProviders {
		for i, n := range kept[p.Name] {
			m, as := maps.Clone(n), placed[p.Name][i]
			m["name"] = as.As
			known[as.As] = true
			if as.Via != "" {
				m["dialer-proxy"] = as.Via
				names, next[as.As] = append(names, as.As), as.Via
			}
			out = append(out, m)
		}
	}
	// Devices refuse the whole file for a chain that goes nowhere or round
	// in a circle.
	for _, name := range names {
		if !known[next[name]] {
			return nil, fmt.Errorf("节点「%s」的前置代理「%s」不存在", name, next[name])
		}
		if way := circle(next, name); way != nil {
			return nil, errors.New("前置代理循环：" + strings.Join(way, " → "))
		}
	}
	return out, nil
}

// outbounds are the names that mean the same whatever the providers hold:
// Mihomo looks dialer-proxy up among builtins, proxies and groups.
func (c *Config) outbounds() map[string]bool {
	out := map[string]bool{}
	for _, name := range reserved {
		out[name] = true
	}
	for _, p := range c.Proxies {
		out[p.Name] = true
	}
	for _, g := range c.Groups {
		out[g.Name] = true
	}
	return out
}

// circle follows links from a name and returns the way back to it; nil when
// there is none.
func circle(next map[string]string, from string) []string {
	way := []string{from}
	for at, ok := next[from]; ok && len(way) <= len(next); at, ok = next[at] {
		if way = append(way, at); at == from {
			return way
		}
	}
	return nil
}

// listNodes writes the nodes of the providers into `proxies`.
func (c *Config) listNodes(nodes []node.Node) error {
	i := keyIndex(c.root, "proxy-providers")
	if i < 0 {
		return nil
	}
	items := ProxyYAML(nodes)
	list := lookup(c.root, "proxies")
	switch {
	case len(items) == 0:
	case list == nil:
		// Where the providers were.
		c.root.Content[i], c.root.Content[i+1] = scalar("proxies"), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items}
		return nil
	case isNull(list):
		setKey(c.root, "proxies", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items})
	case list.Kind != yaml.SequenceNode:
		return errors.New("proxies 需要是列表")
	default:
		list.Content = append(list.Content, items...)
	}
	c.root.Content = slices.Delete(c.root.Content, i, i+2)
	return nil
}

// listMembers has every group list its members by name.
func (c *Config) listMembers(members map[string]GroupMembers) {
	groups := lookup(c.root, "proxy-groups")
	for _, g := range c.Groups {
		groups.Content[g.index] = explicit(groups.Content[g.index], members[g.Name].Members)
	}
}

// explicit rewrites a group to list members, in place of what drew them.
func explicit(m *yaml.Node, members []string) *yaml.Node {
	list := stringList(members)
	// A list written one name per line stays so.
	if was := lookup(m, "proxies"); was == nil || was.Kind != yaml.SequenceNode || was.Style&yaml.FlowStyle != 0 {
		list.Style = yaml.FlowStyle
	}
	out := *m
	out.Content = nil
	for key, value := range pairs(m) {
		switch {
		case slices.Contains(drawKeys, key.Value):
			setKey(&out, "proxies", list)
		case key.Value == "name":
			// Merge keys can leave it anywhere; it reads best first.
			out.Content = slices.Insert(out.Content, 0, key, value)
		default:
			out.Content = append(out.Content, key, value)
		}
	}
	setKey(&out, "proxies", list)
	return &out
}
