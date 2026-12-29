package profile

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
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
	if len(p.faults) > 0 {
		return "的 " + about(joined(p.faults[0].path...), p.faults[0].text)
	}
	switch p.Type {
	case "http":
		if strings.HasPrefix(p.URL, source.Scheme) {
			return "的地址无效"
		}
		if !validURL(p.URL) {
			return "的地址需要以 http:// 或 https:// 开头"
		}
	case "inline":
		if len(p.Payload) == 0 {
			return "中没有可用的节点"
		}
		if why := unadoptableNodes(p.Payload); why != "" {
			return "中" + why
		}
	case "file":
		return "是设备上的文件，Mio 无法读取"
	case "":
		return "缺少 type（http 或 inline）"
	default:
		return "的 type 只能是 http 或 inline"
	}
	if err := p.Check(); err != nil {
		return "的 " + err.Error()
	}
	// The library takes no source that leaves out all it has.
	nodes := make([]node.Node, len(p.Payload))
	for i, n := range p.Payload {
		nodes[i] = n.Spec
	}
	if _, err := (source.Spec{Kind: source.Nodes, Processing: p.Processing}).Apply(nodes); err != nil {
		return "中 " + err.Error()
	}
	return ""
}

// unadoptableProxies says of each of the nodes of `proxies` why it cannot move
// into the library; "" when it can.
func unadoptableProxies(proxies []Proxy) []string {
	out, named := make([]string, len(proxies)), map[string]int{}
	for _, p := range proxies {
		named[p.Name]++
	}
	for i, p := range proxies {
		switch {
		case p.Err != "":
			out[i] = p.problem()
		case slices.Contains(builtins, p.Name):
			out[i] = "节点不能命名为内置出口“" + p.Name + "”"
		case named[p.Name] > 1:
			// Nobody can tell which of them the config means.
			out[i] = "节点名称“" + p.Name + "”重复"
		}
	}
	return out
}

// unadoptableNodes says why nodes cannot be a source of the library.
func unadoptableNodes(nodes []Proxy) string {
	seen := map[string]bool{}
	for _, n := range nodes {
		switch {
		case n.Err != "":
			return n.problem()
		case seen[n.Name]:
			return "节点名称“" + n.Name + "”重复"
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
	return "节点“" + p.Name + "”：" + p.Err
}

// sourceSpec is what the library keeps of a proxy-provider written into a
// config: a subscription for one that downloads, the nodes for an inline
// one, with what the provider does to its nodes.
func (d *draft) sourceSpec(p ProxyProvider, value *yaml.Node) (source.Spec, error) {
	spec := source.Spec{Processing: p.Processing}
	// What depends on where the nodes are used stays with the config.
	spec.Dialer, spec.Extra = "", nil
	if p.Type == "http" {
		spec.Kind, spec.URL, spec.Header, spec.Interval = source.Subscription, p.URL, p.Header, max(p.Interval, 0)
	} else {
		value, err := tree.Plain(value)
		if err != nil {
			return spec, err
		}
		spec.Kind = source.Nodes
		if spec.Nodes, err = d.nodesText(tree.Lookup(value, "payload")); err != nil {
			return spec, err
		}
	}
	spec.Clean()
	return spec, nil
}

// nodesText writes a list of nodes as a source of the library keeps it: one
// node a line, comments included, aliases and links written out.
func (d *draft) nodesText(seq *yaml.Node) (string, error) {
	list, err := tree.Plain(seq)
	if err != nil {
		return "", err
	}
	out := *list
	out.Content = slices.Clone(list.Content)
	for i, item := range out.Content {
		switch n, err := node.FromYAML(item); {
		case item.Kind == yaml.ScalarNode && err == nil:
			spec := node.ToYAML(n)
			spec.HeadComment, spec.LineComment, spec.FootComment = item.HeadComment, item.LineComment, item.FootComment
			out.Content[i] = spec
		case item.Kind == yaml.MappingNode && comment.In(item) == "":
			out.Content[i] = tree.Bracketed(item)
		}
	}
	text, err := d.page.WritePart(&out)
	return strings.Trim(string(text), "\n"), err
}

// moveNodes moves the proxy-providers a config writes itself and the nodes
// of `proxies` into the library, the latter as a source of that name. Nodes
// that cannot move stay where they are.
func (d *draft) moveNodes(sources *Shelf[source.Spec], name string) error {
	list, checks, err := d.moveProviders(sources)
	if err != nil {
		return err
	}
	had := slices.Clone(list.Content)
	own, earlier, err := d.moveProxies(sources, name, list)
	if err != nil {
		return err
	}
	if err := d.regroup(own, earlier, checks); err != nil {
		return err
	}
	if len(checks) > 0 || !slices.Equal(list.Content, had) {
		d.set("proxy-providers", list, "proxy-groups", "rule-providers", "rules")
	}
	return nil
}

// moveProviders moves the proxy-providers. It gives all there are then, and
// the health checks of those that moved by their names.
func (d *draft) moveProviders(sources *Shelf[source.Spec]) (*yaml.Node, map[string]*yaml.Node, error) {
	was, checks := d.at("proxy-providers"), map[string]*yaml.Node{}
	list := emptied(was)
	for key, value := range tree.Pairs(was) {
		p := d.ProxyProvider(key.Value)
		moves := p != nil && !p.Slot() && unadoptableProvider(*p) == ""
		if moves {
			_, there := p.Library()
			moves = !there
		}
		if moves {
			written, err := tree.Plain(value)
			if err != nil {
				return nil, nil, err
			}
			checks[p.Name] = tree.Mapping(tree.Lookup(written, "health-check"))
			ref, nodes, err := d.moveProvider(sources, *p, value)
			if err != nil {
				return nil, nil, err
			}
			key, value = commented(key, value, nodes), ref
		}
		list.Content = append(list.Content, key, value)
	}
	return list, checks, nil
}

// moveProvider moves one of them, and gives what stands in its place, and what
// the library has for nodes it lists.
func (d *draft) moveProvider(sources *Shelf[source.Spec], p ProxyProvider, value *yaml.Node) (ref *yaml.Node, nodes string, err error) {
	spec, err := d.sourceSpec(p, value)
	if err != nil {
		return nil, "", err
	}
	own := spec
	if spec.Kind == source.Subscription && spec.ExcludeFilter == "" {
		// News from the service are no nodes.
		own.ExcludeFilter = node.Notices
	}
	src, err := sources.take(p.Name, own, spec)
	if err != nil {
		return nil, "", err
	}
	var dialer []string
	if p.Dialer != "" {
		dialer = []string{"dialer-proxy", p.Dialer}
	}
	ref = reference(value, source.Ref(src.ID), dialer...)
	if p.Disabled {
		tree.Set(ref, disabled, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
	}
	if p.Extra != nil {
		written, err := tree.Plain(tree.Lookup(value, "override"))
		if err != nil {
			return nil, "", err
		}
		override := tree.NewMapping()
		for key, value := range tree.Pairs(written) {
			if p.Extra[key.Value] != nil {
				override.Content = append(override.Content, tree.Clone(key), tree.Clone(value))
			}
		}
		comment.Drop(override)
		tree.Set(ref, "override", tree.Bracketed(override))
	}
	return ref, src.Spec.Nodes, nil
}

// moveProxies moves the nodes of `proxies`, as far as they can, to a source
// that list gets a provider for. It gives the name of that provider, "" when
// nothing moved, and those of earlier times.
func (d *draft) moveProxies(sources *Shelf[source.Spec], name string, list *yaml.Node) (own string, earlier []string, err error) {
	stuck := unadoptableProxies(d.Proxies)
	if !slices.Contains(stuck, "") {
		return "", nil, nil
	}
	at := tree.Index(d.now, "proxies")
	was, value := d.now.Content[at], d.now.Content[at+1]
	// The first providers have their section where these nodes had theirs.
	first := tree.Index(d.now, "proxy-providers") < 0
	all, err := tree.Plain(value)
	if err != nil {
		return "", nil, err
	}
	// Both are lists of their own.
	fit, rest := *all, *all
	fit.Line, fit.Content, rest.Line, rest.Content = 0, nil, 0, nil
	for i, item := range all.Content {
		if stuck[i] == "" {
			fit.Content = append(fit.Content, item)
			continue
		}
		left := *item
		if fit.FootComment = ""; len(rest.Content) == 0 {
			left.HeadComment = comment.WithoutGap(left.HeadComment)
		}
		rest.Content = append(rest.Content, &left)
	}
	text, err := d.nodesText(&fit)
	if err != nil {
		return "", nil, err
	}
	name = cmp.Or(strings.TrimSpace(name), defaultNodes)
	src, err := sources.take(name, source.Spec{Kind: source.Nodes, Nodes: text})
	if err != nil {
		return "", nil, err
	}
	// What is behind the name of the section goes with the last of its nodes.
	behind := ""
	if len(rest.Content) == 0 {
		behind = comment.Lines(was.LineComment, value.LineComment)
	}
	if own = d.whole(src.ID); own == "" {
		own, earlier = d.sourceKey(list, src.Name), d.earlier(sources.Items, fitting(name, longestName))
		key := tree.Text(own)
		switch {
		case len(rest.Content) > 0:
		case first:
			d.now.Content[at] = page.InPlaceOf(was, tree.Text("proxy-providers"))
		default:
			page.InPlaceOf(was, key)
		}
		key.HeadComment += behind + unsaid(comment.In(&fit), src.Spec.Nodes)
		// Ahead of the others, as groups had these nodes before.
		list.Content = slices.Insert(list.Content, 0, key, reference(nil, source.Ref(src.ID)))
	} else if i := tree.Index(list, own); i >= 0 {
		key := *list.Content[i]
		if len(rest.Content) == 0 {
			_, title := comment.Apart(was.HeadComment)
			behind = comment.Only(title) + behind
		}
		if left := unsaid(behind+comment.In(&fit), src.Spec.Nodes+"\n"+key.HeadComment); left != "" {
			key.HeadComment += left
			list.Content[i] = &key
		}
	}
	if len(rest.Content) == 0 {
		d.remove("proxies")
	} else {
		d.set("proxies", &rest)
	}
	return own, earlier, nil
}

// whole is the provider that has all the nodes of a source of the library, as
// they are; "" when there is none.
func (d *draft) whole(id string) string {
	for _, p := range d.ProxyProviders {
		if of, _ := p.Library(); of == id && !p.Disabled && p.Processing.Same(node.Processing{}) {
			return p.Name
		}
	}
	return ""
}

// earlier are the providers with nodes the config wrote itself before: the
// first time to the last they went to sources called name, name 2 and so on.
func (d *draft) earlier(sources []Item[source.Spec], name string) []string {
	var out []string
	for _, p := range d.ProxyProviders {
		id, _ := p.Library()
		if slices.ContainsFunc(sources, func(src Item[source.Spec]) bool {
			more, ok := strings.CutPrefix(src.Name, name)
			_, err := strconv.Atoi(strings.TrimPrefix(more, " "))
			return src.ID == id && src.Spec.Kind == source.Nodes && ok && (more == "" || err == nil)
		}) {
			out = append(out, p.Name)
		}
	}
	return out
}

// regroup has groups say themselves what Mihomo has other ways for. own is
// the provider the nodes of `proxies` became, "" when none did, earlier are
// those with the ones before them, and checks the health checks of the
// providers that moved.
func (d *draft) regroup(own string, earlier []string, checks map[string]*yaml.Node) error {
	var providers []string
	for _, p := range d.ProxyProviders {
		if p.Name != own {
			providers = append(providers, p.Name)
		}
	}
	return d.changeGroups(func(g, written *yaml.Node) *yaml.Node {
		return widened(d.redrawn(tested(d.trimmed(g), providers, checks), written, own, providers), earlier, own)
	})
}

// widened is a group that draws from another provider when it draws from all
// of those that belong with it.
func widened(g *yaml.Node, with []string, own string) *yaml.Node {
	use := tree.Lookup(g, "use")
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	if use != nil && use.Kind == yaml.SequenceNode {
		*list = *use
	}
	list.Content = slices.Clone(tree.Items(use))
	at := func(name string) int {
		return slices.IndexFunc(list.Content, func(item *yaml.Node) bool { return item.Value == name })
	}
	last := -1
	for _, name := range with {
		i := at(name)
		if i < 0 {
			return g
		}
		last = max(last, i)
	}
	if last < 0 || at(own) >= 0 {
		return g
	}
	list.Content = slices.Insert(list.Content, last+1, tree.Text(own))
	out := *g
	out.Content = slices.Clone(g.Content)
	tree.Set(&out, "use", list)
	return &out
}

// trimmed is a group that names nodes the way the library does, without
// spaces around them.
func (d *draft) trimmed(g *yaml.Node) *yaml.Node {
	list := tree.Lookup(g, "proxies")
	spaced := func(item *yaml.Node) bool {
		name := strings.TrimSpace(item.Value)
		return name != item.Value && slices.ContainsFunc(d.Proxies, func(p Proxy) bool { return p.Name == name })
	}
	if !slices.ContainsFunc(tree.Items(list), spaced) {
		return g
	}
	out := tree.Clone(g)
	for _, item := range tree.Items(tree.Lookup(out, "proxies")) {
		if spaced(item) {
			item.Value = strings.TrimSpace(item.Value)
		}
	}
	return out
}

// tested is a group with the way to test its nodes that it had from its
// providers: the first that says something counts.
func tested(g *yaml.Node, providers []string, checks map[string]*yaml.Node) *yaml.Node {
	if kind := valueOf(tree.Lookup(g, "type")); kind == "select" || kind == nil {
		return g
	}
	if !isOn(tree.Lookup(g, "include-all")) && !isOn(tree.Lookup(g, allProviders)) {
		providers = nil
		for _, item := range tree.Items(tree.Lookup(g, "use")) {
			providers = append(providers, item.Value)
		}
	}
	i := slices.IndexFunc(providers, func(name string) bool { return checks[name] != nil })
	if i < 0 {
		return g
	}
	out := *g
	out.Content = slices.Clone(g.Content)
	check := tree.Clone(checks[providers[i]])
	comment.Drop(check)
	for _, s := range []struct{ key, usual string }{{"url", ""}, {"interval", "300"}, {"lazy", "true"}, {"timeout", ""}, {"expected-status", "*"}} {
		value := tree.Lookup(check, s.key)
		if tree.Lookup(g, s.key) == nil && !tree.IsNull(value) && value.Value != s.usual && (s.key == "url" || isOn(tree.Lookup(check, "enable"))) {
			tree.Set(&out, s.key, value)
		}
	}
	if len(out.Content) == len(g.Content) {
		return g
	}
	return &out
}

// redrawn is a group that says what it draws from the one way profiles do:
// the halves of include-all that Mihomo has become the whole, or a list where
// that would draw more. So does what groups share.
func (d *draft) redrawn(g, written *yaml.Node, own string, others []string) *yaml.Node {
	flow := func(names ...string) *yaml.Node { return tree.Bracketed(tree.Texts(names)) }
	if tree.Lookup(g, allProxies) == nil && tree.Lookup(g, allProviders) == nil {
		return g
	}
	on := func(key string) bool { return isOn(tree.Lookup(g, key)) }
	// None of the nodes in `proxies` could move, so there is no name yet for
	// what a group draws from there.
	stuck := own == "" && len(d.Proxies) > 0
	if stuck && on(allProxies) && !on(allProviders) && !on("include-all") {
		return g
	}
	listed := func(key string) bool { return len(tree.Items(tree.Lookup(g, key))) > 0 }
	all := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
	// The one key, and what it says.
	var one string
	var says *yaml.Node
	switch {
	case on("include-all"), on(allProviders) && (on(allProxies) || own == "" && !stuck || len(others) == 0):
		one, says = "include-all", all
	case on(allProviders):
		one, says = "use", flow(others...)
	case on(allProxies) && own != "":
		one, says = "use", flow(own)
		if was := tree.Lookup(g, "use"); was != nil && was.Kind == yaml.SequenceNode {
			says.Style, says.Content, says.FootComment = was.Style, append(says.Content, was.Content...), was.FootComment
		}
	case !on(allProxies) || listed("proxies") || listed("use") || len(others) > 0 && tree.Lookup(g, "name") == nil:
		// They add nothing to what the others say, or what a group says that
		// shares them.
		return less(g, written, "include-all", allProxies, allProviders)
	case len(others) == 0:
		one, says = "include-all", all
	default:
		// There are no nodes for it to draw, which Mihomo makes up for.
		one, says = "proxies", flow("DIRECT")
	}
	return inOneKey(g, one, says, "include-all", allProxies, allProviders)
}

// less is a mapping without some keys. What is written about a merge key stays
// above the rest of what that gives.
func less(m, written *yaml.Node, keys ...string) *yaml.Node {
	out := *m
	out.Content = nil
	said := ""
	for key, value := range tree.Pairs(m) {
		merged := tree.Index(written, key.Value) < 0
		if !merged {
			said = ""
		}
		switch {
		case !slices.Contains(keys, key.Value):
			if said != "" {
				head := *key
				head.HeadComment = said + key.HeadComment
				key, said = &head, ""
			}
			out.Content = append(out.Content, key, value)
		case merged:
			said += key.HeadComment
		}
	}
	return &out
}

// inOneKey is a mapping with one key in the place of several. It gets the
// comments of all.
func inOneKey(m *yaml.Node, one string, says *yaml.Node, others ...string) *yaml.Node {
	out := *m
	out.Content = nil
	var at *yaml.Node
	left := func(value *yaml.Node) {
		if len(value.Content) == 0 || !slices.Contains(says.Content, value.Content[0]) {
			at.HeadComment += comment.In(value)
		}
	}
	for key, value := range tree.Pairs(m) {
		switch {
		case key.Value != one && !slices.Contains(others, key.Value):
			out.Content = append(out.Content, key, value)
		case at == nil:
			at = page.InPlaceOf(key, tree.Text(one))
			at.LineComment, says.LineComment = key.LineComment, value.LineComment
			out.Content = append(out.Content, at, says)
			left(value)
		default:
			_, own := comment.Apart(key.HeadComment)
			at.HeadComment += comment.Only(own) + comment.Lines(key.LineComment, value.LineComment)
			left(value)
		}
	}
	return &out
}

// changeGroups replaces the groups change gives another node for. It gets
// them with their aliases written out, beside the way they are written, and
// what they alone share as well, for them to go on sharing it.
func (d *draft) changeGroups(change func(g, written *yaml.Node) *yaml.Node) error {
	was := d.at("proxy-groups")
	if was == nil || was.Kind != yaml.SequenceNode {
		return nil
	}
	whole := func(n *yaml.Node) (*yaml.Node, error) {
		g, err := tree.Plain(n)
		if err != nil || tree.Mapping(g) == nil {
			return n, err
		}
		if out := change(g, n); out != g {
			return out, nil
		}
		return n, nil
	}
	list := *was
	list.Anchor, list.Content = "", slices.Clone(was.Content)
	for i, item := range was.Content {
		var err error
		if list.Content[i], err = whole(item); err != nil {
			return err
		}
	}
	if slices.Equal(list.Content, was.Content) {
		return nil
	}
	d.set("proxy-groups", &list)
	common := defaults(d.written)
	for i := 1; i < len(d.now.Content); i += 2 {
		if d.now.Content[i-1].Value == "proxy-groups" {
			continue
		}
		var err error
		if d.now.Content[i], err = changed(d.now.Content[i], common, whole); err != nil {
			return err
		}
	}
	return nil
}

// sourceKey is a key for a new proxy-provider in list: name, unless a
// provider or a group has it.
func (d *draft) sourceKey(list *yaml.Node, name string) string {
	return freeName(name, func(s string) bool {
		return tree.Index(list, s) >= 0 || slices.ContainsFunc(d.Groups, func(g Group) bool { return g.Name == s })
	})
}

// UseSources has a config use sources of the node library it does not use
// yet, each under a key of its own, after the ones it uses.
func UseSources(text []byte, sources []Item[source.Spec]) ([]byte, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, err
	}
	was, added := d.at("proxy-providers"), false
	list := emptied(was)
	if tree.Mapping(was) != nil {
		list.Content = slices.Clone(was.Content)
	} else if !tree.IsNull(was) {
		return nil, errors.New("proxy-providers 应为键值映射，请先修正")
	}
	for _, src := range sources {
		if slices.ContainsFunc(d.ProxyProviders, func(p ProxyProvider) bool { id, _ := p.Library(); return id == src.ID }) {
			continue
		}
		list.Content = append(list.Content, tree.Text(d.sourceKey(list, src.Name)), reference(nil, source.Ref(src.ID)))
		added = true
	}
	if added {
		d.set("proxy-providers", list, "proxy-groups", "rule-providers", "rules")
	}
	return d.write()
}
