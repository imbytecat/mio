package profile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/node"
	"go.yaml.in/yaml/v3"
)

// Devices get a config with nothing left to work out: Mio does what Mihomo
// would do with providers and group filters, and writes down the result.
// Every node of the sources the config uses is listed in `proxies`, as the
// node library processed it, and every group lists its members by name.
// Aliases and merge keys are written out too.

// drawKeys are what a group draws its members with. Devices get the
// members instead.
var drawKeys = []string{"proxies", "use", "include-all", "include-all-proxies", "include-all-providers",
	"filter", "exclude-filter", "exclude-type", "empty-fallback"}

// mihomoKeys are the top-level keys Mihomo reads (RawConfig of v1.19.35).
// Any other top-level key that holds anchors is only there to be aliased.
var mihomoKeys = strings.Fields(`port socks-port redir-port tproxy-port mixed-port ss-config vmess-config
	inbound-tfo inbound-mptcp authentication skip-auth-prefixes lan-allowed-ips lan-disallowed-ips allow-lan
	bind-address mode unified-delay log-level ipv6 external-controller external-controller-routing-mark
	external-controller-pipe external-controller-unix external-controller-tls external-controller-cors
	external-ui external-ui-url external-ui-name external-doh-server secret interface-name routing-mark tunnels
	geo-auto-update geo-update-interval geodata-mode geodata-loader geosite-matcher tcp-concurrent
	find-process-mode global-client-fingerprint global-ua etag-support keep-alive-idle keep-alive-interval
	disable-keep-alive proxy-providers rule-providers proxies proxy-groups rules sub-rules listeners hosts dns
	ntp tun tuic-server iptables experimental profile geox-url sniffer tls clash-for-android`)

// flatten writes the nodes of the providers into `proxies` and the members
// of every group into the group.
func (c *Config) flatten(src Sources) error {
	if err := c.unalias(); err != nil {
		return err
	}
	known := map[string][]node.Summary{}
	kept := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		nodes, err := sourceNodes(p, src)
		if err != nil {
			return err
		}
		list := make([]node.Summary, len(nodes))
		for i, n := range nodes {
			list[i] = node.Describe(n, p.Name)
		}
		kept[p.Name], known[p.Name] = nodes, list
	}
	placed := c.Place(known)
	if err := c.listNodes(kept, placed); err != nil {
		return err
	}
	members, err := c.reachable(c.Members(placed), placed)
	if err != nil {
		return err
	}
	c.listMembers(members)
	return nil
}

// sourceNodes are the nodes a provider gives devices: the ones of its
// source, through the provider's dialer.
func sourceNodes(p ProxyProvider, src Sources) ([]node.Node, error) {
	if p.Slot() {
		return nil, fmt.Errorf("「%s」尚未关联节点来源", p.Name)
	}
	if _, ok := p.Library(); !ok {
		return nil, fmt.Errorf("节点来源「%s」为内联定义，请先导入节点库", p.Name)
	}
	nodes, err := src.ProxyNodes(p)
	if err != nil {
		return nil, fmt.Errorf("「%s」%v", p.Name, err)
	}
	// An empty subscription is far more likely a failing one than the end
	// of the service; devices keep what they have instead.
	if len(nodes) == 0 {
		return nil, fmt.Errorf("「%s」中无可用节点", p.Name)
	}
	out, err := p.Refine(nodes)
	if err != nil {
		return nil, fmt.Errorf("「%s」：%v", p.Name, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("「%s」在当前配置中无匹配节点，请调整筛选条件", p.Name)
	}
	return out, nil
}

// NodeRules applies profile settings after shared source settings. Inspection
// retains dropped rows for comparison, compilation retains only active nodes.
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

// Refine applies only this profile's changes to already processed library
// nodes. Both inspection and compilation must see exactly the same names.
func (p ProxyProvider) Refine(nodes []node.Node) ([]node.Node, error) {
	if !p.HasNodeRules() {
		return nodes, nil
	}
	outcomes, err := node.Process(nodes, p.NodeRules())
	if err != nil {
		return nil, err
	}
	out := make([]node.Node, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Node != nil {
			out = append(out, o.Node)
		}
	}
	return out, nil
}

// reachable leaves out of the groups the nodes devices do not get. Sources
// change after a config is published, and a node a group names may have
// left its source; devices get the group without it rather than no config.
// A rule cannot do without its target.
func (c *Config) reachable(members map[string]GroupMembers, placed map[string][]ProviderNode) (map[string]GroupMembers, error) {
	device := map[string]bool{}
	for _, name := range reserved {
		device[name] = true
	}
	for _, p := range c.Proxies {
		device[p.Name] = true
	}
	for _, list := range placed {
		for _, n := range list {
			device[n.As] = true
		}
	}
	for _, g := range c.Groups {
		device[g.Name] = true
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
		if r.Err == "" && r.Target != "" && !device[r.Target] {
			return nil, fmt.Errorf("规则「%s」的出口「%s」不存在", r.Raw, r.Target)
		}
	}
	return members, nil
}

// listNodes moves the nodes of the providers into `proxies`, under the
// names devices see.
func (c *Config) listNodes(kept map[string][]node.Node, placed map[string][]ProviderNode) error {
	// Names that meant the same before: Mihomo looks dialer-proxy up among
	// builtins, proxies and groups.
	outbound := map[string]bool{}
	for _, name := range reserved {
		outbound[name] = true
	}
	for _, p := range c.Proxies {
		outbound[p.Name] = true
	}
	for _, g := range c.Groups {
		outbound[g.Name] = true
	}
	known := maps.Clone(outbound)
	type chained struct{ name, dialer, provider string }
	var chains []chained
	for _, p := range c.Proxies {
		if d := str(p.Spec["dialer-proxy"]); d != "" {
			chains = append(chains, chained{p.Name, d, ""})
		}
	}

	var items []*yaml.Node
	for _, p := range c.ProxyProviders {
		// What a node is called on devices, by its name in the provider.
		as := map[string]string{}
		for _, n := range placed[p.Name] {
			known[n.As] = true
			if _, ok := as[n.Name]; !ok {
				as[n.Name] = n.As
			}
		}
		for i, n := range kept[p.Name] {
			m := maps.Clone(n)
			m["name"] = placed[p.Name][i].As
			// A chain inside a provider goes through the provider's own node,
			// whatever devices call it.
			if d := node.Str(m["dialer-proxy"]); d != "" {
				if renamed, ok := as[d]; ok && !outbound[d] {
					m["dialer-proxy"] = renamed
				}
				chains = append(chains, chained{placed[p.Name][i].As, node.Str(m["dialer-proxy"]), p.Name})
			}
			items = append(items, proxyNode(m))
		}
	}

	// Devices refuse the whole file for one chain that goes nowhere or
	// round in a circle.
	next := map[string]string{}
	for _, ch := range chains {
		if !known[ch.dialer] {
			if ch.provider != "" {
				return fmt.Errorf("「%s」的节点「%s」的前置代理「%s」不存在", ch.provider, ch.name, ch.dialer)
			}
			return fmt.Errorf("节点「%s」的前置代理「%s」不存在", ch.name, ch.dialer)
		}
		next[ch.name] = ch.dialer
	}
	for _, ch := range chains {
		chain := []string{ch.name}
		for at, ok := next[ch.name]; ok; at, ok = next[at] {
			chain = append(chain, at)
			if at == ch.name {
				return errors.New("前置代理循环：" + strings.Join(chain, " → "))
			}
			if len(chain) > len(next)+1 {
				break // a circle further along, reported from one of its nodes
			}
		}
	}

	i := keyIndex(c.root, "proxy-providers")
	if i < 0 {
		return nil
	}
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
	seq := lookup(c.root, "proxy-groups")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return
	}
	for i, item := range seq.Content {
		m, ok := members[str(valueOf(lookup(item, "name")))]
		if !ok || item.Kind != yaml.MappingNode {
			continue
		}
		seq.Content[i] = explicit(item, m.Members)
	}
}

// explicit rewrites a group to list members, in place of what drew them.
func explicit(m *yaml.Node, members []string) *yaml.Node {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: m.Tag, Style: m.Style, Line: m.Line}
	list := stringList(members)
	list.Style = yaml.FlowStyle
	at := -1
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if !slices.Contains(drawKeys, k.Value) {
			out.Content = append(out.Content, k, v)
			continue
		}
		// A list written one name per line stays so.
		if k.Value == "proxies" && v.Kind == yaml.SequenceNode && v.Style&yaml.FlowStyle == 0 {
			list.Style = 0
		}
		if at < 0 {
			at = len(out.Content)
			out.Content = append(out.Content, scalar("proxies"), list)
		}
	}
	if at < 0 {
		out.Content = append(out.Content, scalar("proxies"), list)
	}
	// Merge keys can leave the name anywhere; it reads best first.
	if i := keyIndex(out, "name"); i > 0 {
		pair := slices.Clone(out.Content[i : i+2])
		out.Content = slices.Insert(slices.Delete(out.Content, i, i+2), 0, pair...)
	}
	return out
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// unalias writes out every alias and merge key of the document, and drops
// the top-level keys Mihomo does not read that only held what they named.
func (c *Config) unalias() error {
	// Room for what aliases add to the document, against alias bombs.
	u := unaliaser{left: size(c.root) + 1<<18, used: map[*yaml.Node]bool{}}
	root, err := u.copy(c.root)
	if err != nil {
		return err
	}
	drop := map[string]bool{}
	for i := 0; i+1 < len(c.root.Content); i += 2 {
		if key := c.root.Content[i].Value; !slices.Contains(mihomoKeys, key) && u.holds(c.root.Content[i+1]) {
			drop[key] = true
		}
	}
	for i := len(root.Content) - 2; i >= 0; i -= 2 {
		if drop[root.Content[i].Value] {
			root.Content = slices.Delete(root.Content, i, i+2)
		}
	}
	c.root = root
	c.doc.Content[0] = root
	return nil
}

// size counts the nodes of a tree, aliases as one.
func size(n *yaml.Node) int {
	total := 1
	for _, child := range n.Content {
		total += size(child)
	}
	return total
}

type unaliaser struct {
	// left is how many more nodes the copy may have.
	left int
	// used holds the anchored nodes that aliases name.
	used map[*yaml.Node]bool
}

func (u *unaliaser) copy(n *yaml.Node) (*yaml.Node, error) {
	if u.left--; u.left < 0 {
		return nil, errors.New("配置中的锚点（&）展开后超出大小限制")
	}
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		u.used[n.Alias] = true
		return u.copy(n.Alias)
	}
	out := *n
	out.Anchor, out.Content = "", nil
	if n.Kind != yaml.MappingNode {
		for _, child := range n.Content {
			copied, err := u.copy(child)
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, copied)
		}
		return &out, nil
	}
	// A mapping's own keys win over merged ones, and earlier merges over
	// later ones.
	own := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if !isMerge(n.Content[i]) {
			own[n.Content[i].Value] = true
		}
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if !isMerge(n.Content[i]) {
			k, err := u.copy(n.Content[i])
			if err != nil {
				return nil, err
			}
			v, err := u.copy(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out.Content = append(out.Content, k, v)
			continue
		}
		merged, err := u.copy(n.Content[i+1])
		if err != nil {
			return nil, err
		}
		from := []*yaml.Node{merged}
		if merged.Kind == yaml.SequenceNode {
			from = merged.Content
		}
		for _, m := range from {
			if m.Kind != yaml.MappingNode {
				return nil, errors.New("合并键 << 只能合并键值映射")
			}
			for j := 0; j+1 < len(m.Content); j += 2 {
				if key := m.Content[j].Value; !own[key] {
					own[key] = true
					out.Content = append(out.Content, m.Content[j], m.Content[j+1])
				}
			}
		}
	}
	return &out, nil
}

// holds reports whether n or a node inside it is named by an alias.
func (u *unaliaser) holds(n *yaml.Node) bool {
	return u.used[n] || slices.ContainsFunc(n.Content, u.holds)
}

func isMerge(k *yaml.Node) bool {
	return k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge"
}
