package profile

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
)

// Profiles take their nodes from the node library, so what a config writes
// itself moves there: proxy-providers that download a subscription or list
// nodes inline, and the nodes of `proxies`, which become a set of their own.
// The config keeps naming those nodes as before: the nodes of the sources a
// profile uses are outbounds of the profile.

// defaultNodes names the set the nodes of a config become when nothing else
// does.
const defaultNodes = "自己的节点"

// adoptedSource is a proxy-provider of the adopted config.
type adoptedSource struct {
	name string
	// The entry as written; nil for one the adoption adds.
	key, value *yaml.Node
	// id is the source of the library it uses, dialer its dialer-proxy;
	// "" for an entry kept as written.
	id, dialer string
}

// overrideSettings are the override keys a source of the library forces on
// its nodes; proxy-name, additional-prefix, additional-suffix and
// dialer-proxy are taken apart.
var overrideSettings = source.Settable

// unadoptableProvider says why a proxy-provider written into the config
// cannot move into the library; "" when it can.
func unadoptableProvider(p ProxyProvider) string {
	switch p.Type {
	case "http":
		if strings.HasPrefix(p.URL, source.Scheme) {
			return "的地址不是节点库里的订阅或节点"
		}
		if !validURL(p.URL) {
			return "需要完整的 http(s) 订阅地址"
		}
	case "inline":
		if len(p.Payload) == 0 {
			return "里没有节点"
		}
		if why := unadoptableList(p.Payload); why != "" {
			return "里" + why
		}
	case "file":
		return "是设备上的文件，Mio 读不到"
	case "":
		return "缺少 type（http 或 inline）"
	default:
		return "的 type 只能是 http 或 inline"
	}
	for _, key := range []struct{ value, label string }{{p.Filter, "filter"}, {p.ExcludeFilter, "exclude-filter"}} {
		if _, err := node.ParsePatterns(key.value); err != nil {
			return fmt.Sprintf("的 %s 有误：%s", key.label, err.Error())
		}
	}
	if err := node.CheckOverride(p.Override); err != nil {
		return "的 " + err.Error()
	}
	var unknown []string
	for _, k := range slices.Sorted(maps.Keys(p.Override)) {
		switch {
		case slices.Contains(overrideSettings, k), k == "proxy-name", k == "additional-prefix", k == "additional-suffix", k == "dialer-proxy":
		default:
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		return "的 override 里的 " + strings.Join(unknown, "、") + " 节点库不支持"
	}
	return ""
}

// unadoptableProxies says why the nodes of `proxies` cannot move into the
// library; "" when they can.
func unadoptableProxies(proxies []Proxy) string {
	list := make([]map[string]any, len(proxies))
	for i, p := range proxies {
		if slices.Contains(Builtins, p.Name) {
			return "节点不能命名为内置出口 " + p.Name
		}
		list[i] = p.Spec
	}
	return unadoptableList(list)
}

// unadoptableList says why nodes cannot be a set of the library.
func unadoptableList(nodes []map[string]any) string {
	seen := map[string]bool{}
	for _, n := range nodes {
		name := str(n["name"])
		switch {
		case name == "":
			return "有节点缺少 name"
		case str(n["type"]) == "":
			return fmt.Sprintf("节点 %s 缺少 type", name)
		case seen[name]:
			return "有多个节点叫 " + name
		}
		seen[name] = true
	}
	return ""
}

// sourceSpec is what the library keeps of a proxy-provider written into the
// config: a subscription for one that downloads, the nodes for an inline
// one, with what the provider does to its nodes. A comment above it names
// it.
func sourceSpec(p ProxyProvider, k, v *yaml.Node) (source.Spec, error) {
	name, _ := titled(k.HeadComment, p.Name)
	spec := source.Spec{Name: name, Filter: p.Filter, ExcludeFilter: p.ExcludeFilter, ExcludeType: p.ExcludeType,
		Prefix: str(p.Override["additional-prefix"]), Suffix: str(p.Override["additional-suffix"])}
	for _, k := range overrideSettings {
		if v, ok := p.Override[k]; ok {
			if spec.Set == nil {
				spec.Set = map[string]bool{}
			}
			spec.Set[k] = boolean(v)
		}
	}
	list, _ := p.Override["proxy-name"].([]any)
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			spec.Rename = append(spec.Rename, source.Rename{Pattern: str(m["pattern"]), Target: str(m["target"])})
		}
	}
	if p.Type == "http" {
		spec.Kind, spec.URL, spec.Header, spec.Interval = source.Subscription, p.URL, p.Header, max(p.Interval, 0)
		return spec, nil
	}
	if v.Kind == yaml.AliasNode && v.Alias != nil {
		v = v.Alias
	}
	text, err := listText(lookup(v, "payload"))
	spec.Kind, spec.Nodes = source.Nodes, text
	return spec, err
}

// dialerOf is the dialer a provider gives its nodes.
func dialerOf(p ProxyProvider) string {
	return cmp.Or(p.DialerProxy, str(p.Override["dialer-proxy"]))
}

// listText writes a list of nodes as a set of the library keeps it: one
// node a line, comments included and aliases written out.
func listText(seq *yaml.Node) (string, error) {
	u := unaliaser{left: size(seq) + 1<<18, used: map[*yaml.Node]bool{}}
	list, err := u.copy(seq)
	if err != nil {
		return "", err
	}
	list.Style = 0
	for _, item := range list.Content {
		if item.Kind == yaml.MappingNode && !commented(item) {
			item.Style = yaml.FlowStyle
		}
	}
	out, err := encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{list}})
	return strings.TrimRight(string(out), "\n"), err
}

// commented reports whether comments sit inside a collection, where a line
// of its own would lose them.
func commented(n *yaml.Node) bool {
	return slices.ContainsFunc(n.Content, func(c *yaml.Node) bool {
		return c.HeadComment != "" || c.LineComment != "" || c.FootComment != "" || commented(c)
	})
}

// readSources lists the proxy-providers of the config, moving the ones it
// writes itself into the library when move is set.
func (a *adopter) readSources(move bool) error {
	m := lookup(a.c.root, "proxy-providers")
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		entry := adoptedSource{name: k.Value, key: k, value: v}
		if p := a.c.ProxyProvider(k.Value); move && p != nil && !p.Slot() {
			if _, ok := p.Library(); !ok && unadoptableProvider(*p) == "" {
				spec, err := sourceSpec(*p, k, v)
				if err != nil {
					return err
				}
				id, _, err := a.lib.AddSource(spec)
				if err != nil {
					return err
				}
				entry.id, entry.dialer = id, dialerOf(*p)
				a.movedNodes = true
			}
		}
		a.sources = append(a.sources, entry)
	}
	return nil
}

// moveNodes moves the proxy-providers the config writes itself and the
// nodes of `proxies` into the library. Groups that drew every node of
// `proxies` use the set they became instead.
func (a *adopter) moveNodes() error {
	if err := a.readSources(true); err != nil {
		return err
	}
	if len(a.c.Proxies) == 0 || unadoptableProxies(a.c.Proxies) != "" {
		return nil
	}
	at := keyIndex(a.c.root, "proxies")
	name, _ := titled(a.c.root.Content[at].HeadComment, cmp.Or(a.lib.Nodes, defaultNodes))
	text, err := listText(a.c.root.Content[at+1])
	if err != nil {
		return err
	}
	id, got, err := a.lib.AddSource(source.Spec{Name: name, Kind: source.Nodes, Nodes: text})
	if err != nil {
		return err
	}
	a.own = a.sourceKey(got)
	a.sources = append(a.sources, adoptedSource{name: a.own, id: id})
	a.movedNodes = true
	for _, g := range a.c.Groups {
		if g.IncludeAllProxies && !g.IncludeAll && !g.IncludeAllProviders {
			a.regroup = append(a.regroup, g.Name)
		}
	}
	return nil
}

// sourceKey is a key for a new proxy-provider: name, unless a provider or a
// group has it.
func (a *adopter) sourceKey(name string) string {
	return uniqueName(setName(name), func(s string) bool {
		return slices.ContainsFunc(a.sources, func(e adoptedSource) bool { return e.name == s }) ||
			slices.ContainsFunc(a.c.Groups, func(g Group) bool { return g.Name == s })
	})
}

// SourceRef names a source of the node library.
type SourceRef struct{ ID, Name string }

// UseSources has a config use sources of the node library it does not use
// yet, each under a key of its own, after the ones it uses.
func UseSources(text []byte, refs []SourceRef) ([]byte, error) {
	text = []byte(strings.ReplaceAll(string(text), "\r\n", "\n"))
	c, err := Parse(text)
	if err != nil {
		return nil, err
	}
	a := newAdopter(c, Library{})
	if err := a.readSources(false); err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if slices.ContainsFunc(c.ProxyProviders, func(p ProxyProvider) bool { id, _ := p.Library(); return id == ref.ID }) {
			continue
		}
		a.sources = append(a.sources, adoptedSource{name: a.sourceKey(ref.Name), id: ref.ID})
		a.movedNodes = true
	}
	return a.write(text)
}

// sourceLines writes a proxy-provider of the adopted config: as written
// when kept, its own lines included.
func (a *adopter) sourceLines(lines []string, i int, indent string) ([]string, bool) {
	s := a.sources[i]
	if s.id == "" {
		if own, ok := entryText(lines, lookup(a.c.root, "proxy-providers"), s.key, a.c.root); ok {
			return own, true
		}
		return keptLines(s.key, s.value, indent)
	}
	entries := "type: http, url: " + source.Ref(s.id)
	if s.dialer != "" {
		entries += ", dialer-proxy: " + scalarText(s.dialer)
	}
	return []string{indent + scalarText(s.name) + ": " + a.flow(entries)}, true
}

// sourceNode is a proxy-provider of the adopted config, for the node tree.
func sourceNode(s adoptedSource) (*yaml.Node, *yaml.Node) {
	if s.id == "" {
		return s.key, s.value
	}
	ref := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle,
		Content: []*yaml.Node{scalar("type"), scalar("http"), scalar("url"), scalar(source.Ref(s.id))}}
	if s.dialer != "" {
		ref.Content = append(ref.Content, scalar("dialer-proxy"), scalar(s.dialer))
	}
	return scalar(s.name), ref
}

// entryText is the lines an entry of a top-level block mapping takes, the
// comment above it included and the blank lines after it left out. False
// when the entry does not have lines of its own.
func entryText(lines []string, m, key, root *yaml.Node) ([]string, bool) {
	if m == nil || m.Kind != yaml.MappingNode || m.Style&yaml.FlowStyle != 0 {
		return nil, false
	}
	i := slices.Index(m.Content, key)
	if i < 0 || key.Line < 1 {
		return nil, false
	}
	above := func(n *yaml.Node) int {
		at := n.Line - 1
		for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") && n.HeadComment != "" {
			at--
		}
		return at
	}
	start := above(key)
	end := blockEnd(lines, root, slices.Index(root.Content, m)-1)
	if i+2 < len(m.Content) {
		end = above(m.Content[i+2])
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if start >= end {
		return nil, false
	}
	return slices.Clone(lines[start:end]), true
}

// keptLines writes an entry of a mapping as written, comments included.
func keptLines(k, v *yaml.Node, indent string) ([]string, bool) {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{k, v}}
	out, err := encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}})
	if err != nil {
		return nil, false
	}
	var lines []string
	for l := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
		lines = append(lines, indent+l)
	}
	return lines, true
}

// regroupNodes has the groups that drew every node of `proxies` use the set
// they became, in a tree whose aliases are written out.
func (a *adopter) regroupNodes(root *yaml.Node) {
	seq := lookup(root, "proxy-groups")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return
	}
	for _, item := range seq.Content {
		if !slices.Contains(a.regroup, str(valueOf(lookup(item, "name")))) {
			continue
		}
		if i := keyIndex(item, "include-all-proxies"); i >= 0 {
			item.Content = slices.Delete(item.Content, i, i+2)
		}
		use := lookup(item, "use")
		if use == nil || use.Kind != yaml.SequenceNode {
			use = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
			setKey(item, "use", use)
		}
		use.Content = append(use.Content, scalar(a.own))
	}
}
