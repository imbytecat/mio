package profile

import (
	"cmp"
	"errors"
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
// nodes inline, and the nodes of `proxies`, which become a source of their
// own.
// The config keeps naming those nodes as before: the nodes of the sources a
// profile uses are outbounds of the profile.

// defaultNodes names the source the nodes of a config become when nothing
// else does.
const defaultNodes = "自建节点"

// unadoptableProvider says why a proxy-provider written into the config
// cannot move into the library; "" when it can.
func unadoptableProvider(p ProxyProvider) string {
	switch p.Type {
	case "http":
		if strings.HasPrefix(p.URL, source.Scheme) {
			return "的节点来源地址无效"
		}
		if !validURL(p.URL) {
			return "需要完整的 HTTP 或 HTTPS 订阅地址"
		}
	case "inline":
		if len(p.Payload) == 0 {
			return "中无可用节点"
		}
		if why := unadoptableNodes(p.Payload); why != "" {
			return "中" + why
		}
	case "file":
		return "为设备本地文件，Mio 无法读取"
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
	// What sourceSpec and dialing take over.
	known := append(slices.Clone(source.Settable), "proxy-name", "additional-prefix", "additional-suffix", "dialer-proxy")
	if unknown := beyond(slices.Sorted(maps.Keys(p.Override)), known...); len(unknown) > 0 {
		return "的 override 包含不支持的字段：" + strings.Join(unknown, "、")
	}
	return ""
}

// unadoptableProxies says why the nodes of `proxies` cannot move into the
// library; "" when they can.
func unadoptableProxies(proxies []Proxy) string {
	for _, p := range proxies {
		if slices.Contains(Builtins, p.Name) {
			return "节点不能命名为内置出口 " + p.Name
		}
	}
	return unadoptableNodes(proxies)
}

// unadoptableNodes says why nodes cannot be a source of the library.
func unadoptableNodes(nodes []Proxy) string {
	seen := map[string]bool{}
	for _, n := range nodes {
		switch {
		case n.Err != "":
			return n.problem()
		case seen[n.Name]:
			return "节点名称重复：" + n.Name
		}
		seen[n.Name] = true
	}
	return ""
}

// problem says which node cannot be used, and why.
func (p Proxy) problem() string {
	if p.Name == "" {
		return "有一项：" + p.Err
	}
	return "节点「" + p.Name + "」：" + p.Err
}

// sourceSpec is what the library keeps of a proxy-provider written into a
// config: a subscription for one that downloads, the nodes for an inline
// one, with what the provider does to its nodes.
func sourceSpec(p ProxyProvider, value *yaml.Node) (source.Spec, error) {
	spec := source.Spec{Filter: p.Filter, ExcludeFilter: p.ExcludeFilter, ExcludeType: p.ExcludeType,
		Prefix: node.Str(p.Override["additional-prefix"]), Suffix: node.Str(p.Override["additional-suffix"])}
	for _, k := range source.Settable {
		if v, ok := p.Override[k]; ok {
			if spec.Set == nil {
				spec.Set = map[string]bool{}
			}
			spec.Set[k] = node.Bool(v)
		}
	}
	list, _ := p.Override["proxy-name"].([]any)
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			spec.Rename = append(spec.Rename, source.Rename{Pattern: node.Str(m["pattern"]), Target: node.Str(m["target"])})
		}
	}
	if p.Type == "http" {
		spec.Kind, spec.URL, spec.Header, spec.Interval = source.Subscription, p.URL, p.Header, max(p.Interval, 0)
	} else {
		value, err := plain(value)
		if err != nil {
			return spec, err
		}
		spec.Kind = source.Nodes
		if spec.Nodes, err = listText(lookup(value, "payload")); err != nil {
			return spec, err
		}
	}
	spec.Clean()
	return spec, nil
}

// listText writes a list of nodes as a source of the library keeps it: one
// node a line, comments included and aliases written out.
func listText(seq *yaml.Node) (string, error) {
	list, err := plain(seq)
	if err != nil {
		return "", err
	}
	list = clone(list)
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

// moveNodes moves the proxy-providers a config writes itself and the nodes
// of `proxies` into the library, the latter as a source called own.
func (d *draft) moveNodes(sources *Shelf[source.Spec], own string) error {
	list, moved := blockMapping(), false
	for key, value := range pairs(d.at("proxy-providers")) {
		if p := d.ProxyProvider(key.Value); p != nil && !p.Slot() {
			if _, ok := p.Library(); !ok && unadoptableProvider(*p) == "" {
				spec, err := sourceSpec(*p, value)
				if err != nil {
					return err
				}
				src, err := sources.take(p.Name, spec)
				if err != nil {
					return err
				}
				value, moved = reference(value, source.Ref(src.ID), dialing(*p)...), true
			}
		}
		list.Content = append(list.Content, key, value)
	}
	if len(d.Proxies) > 0 && unadoptableProxies(d.Proxies) == "" {
		at := keyIndex(d.now, "proxies")
		text, err := listText(d.now.Content[at+1])
		if err != nil {
			return err
		}
		src, err := sources.take(cmp.Or(strings.TrimSpace(own), defaultNodes), source.Spec{Kind: source.Nodes, Nodes: text})
		if err != nil {
			return err
		}
		key := scalar(d.sourceKey(list, src.Name))
		key.HeadComment = d.now.Content[at].HeadComment
		list.Content, moved = append(list.Content, key, reference(nil, source.Ref(src.ID))), true
		if err := d.regroup(key.Value); err != nil {
			return err
		}
		d.remove("proxies")
	}
	if moved {
		d.set("proxy-providers", list, "proxy-groups", "rule-providers", "rules")
	}
	return nil
}

// dialing is what a provider says about the dialer of its nodes. Overrides
// come last on Mihomo.
func dialing(p ProxyProvider) []string {
	name := cmp.Or(node.Str(p.Override["dialer-proxy"]), p.DialerProxy)
	if name == "" {
		return nil
	}
	return []string{"dialer-proxy", name}
}

// regroup keeps the members of groups as the nodes of `proxies` become a
// source: groups that drew all of these use it, and groups that drew the
// nodes of every provider go on without it.
func (d *draft) regroup(own string) error {
	var others []string
	for _, p := range d.ProxyProviders {
		others = append(others, p.Name)
	}
	// Mihomo takes them in this order.
	slices.Sort(others)
	return d.changeGroups(func(g *yaml.Node) *yaml.Node {
		on := func(key string) bool { return isOn(lookup(g, key)) }
		proxies, providers := on("include-all-proxies"), on("include-all-providers")
		if on("include-all") || proxies == providers || providers && len(others) == 0 {
			return g
		}
		use := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
		if was := lookup(g, "use"); was != nil && was.Kind == yaml.SequenceNode {
			use.Style, use.Content = was.Style, slices.Clone(was.Content)
		}
		if providers {
			use.Content = stringList(others).Content
		} else {
			use.Content = append(use.Content, scalar(own))
		}
		out := without(g, func(key string) bool { return key == "include-all-proxies" || key == "include-all-providers" })
		setKey(out, "use", use)
		return out
	})
}

// changeGroups replaces the groups change gives another node for. It gets
// them with their aliases written out.
func (d *draft) changeGroups(change func(g *yaml.Node) *yaml.Node) error {
	was := d.at("proxy-groups")
	if was == nil || was.Kind != yaml.SequenceNode {
		return nil
	}
	list := *was
	list.Anchor, list.Content = "", slices.Clone(was.Content)
	for i, item := range was.Content {
		g, err := plain(item)
		if err != nil {
			return err
		}
		if mapping(g) == nil {
			continue
		}
		if out := change(g); out != g {
			list.Content[i] = out
		}
	}
	if !slices.Equal(list.Content, was.Content) {
		d.set("proxy-groups", &list)
	}
	return nil
}

// sourceKey is a key for a new proxy-provider in list: name, unless a
// provider or a group has it.
func (d *draft) sourceKey(list *yaml.Node, name string) string {
	return UniqueName(setName(name), func(s string) bool {
		return keyIndex(list, s) >= 0 || slices.ContainsFunc(d.Groups, func(g Group) bool { return g.Name == s })
	})
}

// UseSources has a config use sources of the node library it does not use
// yet, each under a key of its own, after the ones it uses.
func UseSources(text []byte, sources []Item[source.Spec]) ([]byte, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, err
	}
	list, added := blockMapping(), false
	if was := d.at("proxy-providers"); mapping(was) != nil {
		list.Content = slices.Clone(was.Content)
	} else if !isNull(was) {
		return nil, errors.New("proxy-providers 需要是键值映射，请先修正")
	}
	for _, src := range sources {
		if slices.ContainsFunc(d.ProxyProviders, func(p ProxyProvider) bool { id, _ := p.Library(); return id == src.ID }) {
			continue
		}
		list.Content = append(list.Content, scalar(d.sourceKey(list, src.Name)), reference(nil, source.Ref(src.ID)))
		added = true
	}
	if added {
		d.set("proxy-providers", list, "proxy-groups", "rule-providers", "rules")
	}
	return d.write()
}
