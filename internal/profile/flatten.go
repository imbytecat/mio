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
// Every node of the proxy-providers is listed in `proxies`, with the
// provider's filters and override applied, and every group lists its
// members by name. Aliases and merge keys are written out too.

// drawKeys are what a group draws its members with. Devices get the
// members instead.
var drawKeys = []string{"proxies", "use", "include-all", "include-all-proxies", "include-all-providers",
	"filter", "exclude-filter", "exclude-type", "empty-fallback"}

// testKeys are how a group tests its members, in the order they are written.
var testKeys = []string{"url", "interval", "timeout", "lazy", "expected-status"}

// Mihomo's defaults for a group that lists its members.
const (
	defaultTestURL  = "https://www.gstatic.com/generate_204"
	defaultInterval = 300
)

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
		raw, err := rawNodes(p, src)
		if err != nil {
			return err
		}
		outcomes, err := node.Process(raw, p.Rules())
		if err != nil {
			return fmt.Errorf("代理集合「%s」：%v", p.Name, err)
		}
		list := []node.Summary{}
		for _, o := range outcomes {
			if o.Node != nil {
				kept[p.Name] = append(kept[p.Name], o.Node)
				list = append(list, node.Describe(o.Node, p.Name))
			}
		}
		known[p.Name] = list
	}
	placed := c.Place(known)
	if err := c.listNodes(kept, placed); err != nil {
		return err
	}
	c.listMembers(c.Members(placed))
	return nil
}

// rawNodes are the nodes a provider starts from.
func rawNodes(p ProxyProvider, src Sources) ([]node.Node, error) {
	switch p.Type {
	case "inline":
		return p.Payload, nil
	case "http":
		nodes, err := src.ProxyNodes(p)
		if err != nil {
			return nil, fmt.Errorf("代理集合「%s」%v", p.Name, err)
		}
		// An empty subscription is far more likely a failing one than the
		// end of the service; devices keep what they have instead.
		if len(nodes) == 0 {
			return nil, fmt.Errorf("代理集合「%s」里没有节点", p.Name)
		}
		return nodes, nil
	}
	return nil, fmt.Errorf("代理集合「%s」的 type 只能是 http 或 inline", p.Name)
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
			item := proxyNode(m)
			if i == 0 {
				item.HeadComment = "来自「" + p.Name + "」"
			}
			items = append(items, item)
		}
	}

	// Devices refuse the whole file for one chain that goes nowhere or
	// round in a circle.
	next := map[string]string{}
	for _, ch := range chains {
		if !known[ch.dialer] {
			if ch.provider != "" {
				return fmt.Errorf("代理集合「%s」的节点「%s」的前置代理「%s」不存在", ch.provider, ch.name, ch.dialer)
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
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items}
		key := scalar("proxies")
		if i == 0 {
			key.HeadComment = c.root.Content[i].HeadComment
		}
		c.root.Content[i], c.root.Content[i+1] = key, list
		return nil
	case isNull(list):
		setKey(c.root, "proxies", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items})
	case list.Kind != yaml.SequenceNode:
		return errors.New("proxies 需要是列表")
	default:
		list.Content = append(list.Content, items...)
	}
	dropKey(c.root, i)
	return nil
}

// dropKey deletes the key at i of a mapping. A comment heading the file
// sits on its first key, which leaves it to the next.
func dropKey(m *yaml.Node, i int) {
	head := m.Content[i].HeadComment
	m.Content = slices.Delete(m.Content, i, i+2)
	if i == 0 && head != "" && len(m.Content) > 0 {
		m.Content[0].HeadComment = joinComments(head, m.Content[0].HeadComment)
	}
}

// listMembers has every group list its members by name.
func (c *Config) listMembers(members map[string]GroupMembers) {
	seq := lookup(c.root, "proxy-groups")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return
	}
	var providers []string
	for _, p := range c.ProxyProviders {
		providers = append(providers, p.Name)
	}
	slices.Sort(providers)
	for i, item := range seq.Content {
		name := str(valueOf(lookup(item, "name")))
		m, ok := members[name]
		j := slices.IndexFunc(c.Groups, func(g Group) bool { return g.Name == name })
		if !ok || j < 0 || item.Kind != yaml.MappingNode {
			continue
		}
		seq.Content[i] = c.explicit(item, c.Groups[j], m.Members, providers)
	}
}

// explicit rewrites a group to list members, in place of what drew them.
func (c *Config) explicit(m *yaml.Node, g Group, members, providers []string) *yaml.Node {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: m.Tag, Style: m.Style, Line: m.Line,
		HeadComment: m.HeadComment, LineComment: m.LineComment, FootComment: m.FootComment}
	list := stringList(members)
	list.Style = yaml.FlowStyle
	at := -1
	var comments []string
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
		if k.HeadComment != "" {
			comments = append(comments, k.HeadComment)
		}
		if at < 0 {
			at = len(out.Content)
			out.Content = append(out.Content, scalar("proxies"), list)
		}
	}
	if at < 0 {
		at = len(out.Content)
		out.Content = append(out.Content, scalar("proxies"), list)
	}
	out.Content[at].HeadComment = strings.Join(comments, "\n")

	testing := c.testing(g, providers)
	var add []*yaml.Node
	for _, key := range testKeys {
		v, ok := testing[key]
		if !ok || lookup(out, key) != nil {
			continue
		}
		// A status goes with the url it was expected from.
		if key == "expected-status" && lookup(out, "url") != nil {
			continue
		}
		var value yaml.Node
		if value.Encode(v) == nil {
			add = append(add, scalar(key), &value)
		}
	}
	out.Content = slices.Insert(out.Content, at+2, add...)
	// Merge keys can leave the name anywhere; it reads best first.
	if i := keyIndex(out, "name"); i > 0 {
		pair := slices.Clone(out.Content[i : i+2])
		out.Content = slices.Insert(slices.Delete(out.Content, i, i+2), 0, pair...)
	}
	return out
}

// testing is how the providers of a group tested its nodes, which the
// group now does itself. Mihomo has a group without url go by the first of
// its providers that has a health-check url, and a provider tested its
// nodes only with its health check on. Settings that are the group's
// defaults anyway are left out.
func (c *Config) testing(g Group, providers []string) map[string]any {
	use := g.Use
	if g.IncludeAll || g.IncludeAllProviders {
		use = providers
	}
	out := map[string]any{}
	for _, name := range use {
		if p := c.ProxyProvider(name); p != nil && str(p.HealthCheck["url"]) != "" {
			if u := str(p.HealthCheck["url"]); u != defaultTestURL {
				out["url"] = u
			}
			break
		}
	}
	// Mihomo tests the members of a select group only when asked to. Given
	// the providers' interval, every such group in use would test every
	// node it lists, where a provider tested each once.
	if g.Type == "select" || g.Type == "relay" {
		return out
	}
	for _, name := range use {
		p := c.ProxyProvider(name)
		if p == nil || !boolean(p.HealthCheck["enable"]) || str(p.HealthCheck["url"]) == "" {
			continue
		}
		hc := p.HealthCheck
		if v := integer(hc["interval"]); v > 0 && v != defaultInterval {
			out["interval"] = v
		}
		if v := integer(hc["timeout"]); v > 0 {
			out["timeout"] = v
		}
		if v, ok := hc["lazy"]; ok && !boolean(v) {
			out["lazy"] = false
		}
		if v := hc["expected-status"]; str(v) != "" {
			out["expected-status"] = v
		}
		break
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
			dropKey(root, i)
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
		return nil, errors.New("配置里的锚点（&）展开后太大")
	}
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		u.used[n.Alias] = true
		out, err := u.copy(n.Alias)
		if err != nil {
			return nil, err
		}
		out.HeadComment, out.LineComment, out.FootComment = n.HeadComment, n.LineComment, n.FootComment
		return out, nil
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
