package profile

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Sources hands out Mio's copies of what a config depends on besides nodes.
type Sources struct {
	// RuleSet returns the rules Mio has for a rule-provider, or why there
	// are none.
	RuleSet func(RuleProvider) (*ruleset.Set, error)
	// GeoSite and GeoIP load the Geo databases, to look into them.
	GeoSite func() (*geo.Site, error)
	GeoIP   func() (*geo.IP, error)
	// OtherCountries says that devices may know other countries than GeoIP
	// has, see geo.SameCountries.
	OtherCountries bool
	// GeoBase is where devices download Geo databases, followed by "/" and
	// the name.
	GeoBase string
}

// Write writes the file of a device: a plain config of Mihomo, with nothing
// left to work out. Mio does what Mihomo would do with providers and the
// filters of groups, and writes down the result. Every node of the sources the
// config uses is in `proxies`, as the node library processed it, and every
// group lists its members by name. Rule sets are written out as well, so that
// devices download nothing from the upstreams of a profile. Only the Geo
// databases are far too large for that: they stay files, which the device
// downloads from Mio.
//
// Sources change after a profile is published, and what it names may have left
// its source. Devices get the rest then rather than nothing: groups go without
// the node, and names are resolved and connections made by the other rules.
// Write only fails where nothing would be better.
func (p *Placed) Write(src Sources) ([]byte, error) {
	d, err := p.device(src)
	if err != nil {
		return nil, err
	}
	d.findNodes()
	sets := newSetWriter(d)
	rules := sets.lines(d.rules)
	lists := tree.NewMapping()
	for _, l := range p.SubRules {
		tree.Set(lists, l.Name, sets.lines(d.lists[l.Name]))
	}
	root := made(settings, d.root, sets.refer)
	if sets.err != nil {
		return nil, sets.err
	}
	files := tree.NewMapping()
	for _, name := range geo.Names {
		tree.Set(files, name, tree.Text(src.GeoBase+"/"+url.PathEscape(name)))
	}
	tree.Set(root, geoSetting, files)
	nodes := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, n := range d.specs {
		nodes.Content = append(nodes.Content, node.ToYAML(n))
	}
	for _, part := range []struct {
		key  string
		says *yaml.Node
	}{{"proxies", nodes}, {"proxy-groups", d.groups()}, {"rule-providers", sets.providers}, {"rules", rules}, {"sub-rules", lists}} {
		if len(part.says.Content) > 0 {
			tree.Set(root, part.key, part.says)
		}
	}
	// Comments are the user's notes, not the device's business, and nothing
	// names an anchor any more.
	comment.Drop(root)
	unnamed(root)
	out, err := tree.InPieces(root, 1000)
	if err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	return out, nil
}

// unnamed takes the anchors from a tree.
func unnamed(n *yaml.Node) {
	n.Anchor = ""
	for _, child := range n.Content {
		unnamed(child)
	}
}

// device is the config of a device while it is being made: what holds of the
// profile with the nodes there are.
type device struct {
	*Placed
	src Sources
	// root has the settings, written the one way Mio does.
	root *yaml.Node
	// rules are those of `rules`, and lists those of `sub-rules`.
	rules []Rule
	lists map[string][]Rule
	ways  ways
	hosts hosts
	// specs are the nodes, also by their names.
	specs []node.Node
	named map[string]node.Node
	// reached has the DNS servers that can be asked without a node, and those
	// that cannot, as far as somebody wanted to know.
	reached map[dnsServer]bool
}

func (p *Placed) device(src Sources) (*device, error) {
	for _, provider := range p.ProxyProviders {
		if _, known := p.Nodes[provider.Key]; !known {
			return nil, fmt.Errorf("“%s”的节点尚未就绪", provider.Name)
		}
	}
	d := &device{Placed: p, src: src, lists: map[string][]Rule{}, ways: p.ways(), specs: p.ForDevices(), named: map[string]node.Node{}, reached: map[dnsServer]bool{}}
	for _, n := range d.specs {
		d.named[node.Str(n["name"])] = n
	}
	// Someone who switches off all sources wants none.
	if len(d.specs) == 0 && len(p.ProxyProviders) > 0 {
		return nil, errors.New("没有可用的节点")
	}
	if loops := p.loops(true); len(loops) > 0 {
		return nil, errors.New(loops[0].Message)
	}
	// Keys that only hold what aliases name have done their part, and the Geo
	// databases come from Mio.
	held := holders(p.written)
	d.root = made(settings, tree.Without(tree.Clone(p.root), func(key string) bool {
		_, holds := held[key]
		return holds || key == geoSetting || slices.Contains(entryKeys, key)
	}), d.holds)
	d.hosts = hostsOf(tree.Lookup(d.root, "hosts"))
	for _, r := range p.Rules {
		// All that is left would go out without a proxy.
		if r.Type == rule.Match && !r.Disabled && r.Err == "" && !p.exists(r.Outbound) {
			return nil, fmt.Errorf("规则“%s”的策略“%s”%s", r.Raw, r.Outbound, p.lacks(r.Outbound))
		}
	}
	d.rules = d.usable(p.Rules)
	for _, l := range p.SubRules {
		d.lists[l.Name] = d.usable(l.Rules)
	}
	return d, nil
}

// usable are the rules that say something on a device.
func (d *device) usable(rules []Rule) []Rule {
	return slices.DeleteFunc(slices.Clone(rules), func(r Rule) bool {
		if r.List != "" {
			return r.Disabled || r.Err != "" || d.subRule(r.List) == nil
		}
		return r.Disabled || r.Err != "" || !d.exists(r.Outbound)
	})
}

// holds is what is left of a text in the settings without outbounds that are
// gone.
func (d *device) holds(is *syntax, text string) []string {
	text = tidied(is, text)
	if is.outbound == nil {
		return []string{text}
	}
	to := is.outbound(text)
	if srv, _ := parseDNSServer(text); to == "" || d.exists(to) && !(is == serverText && srv.ofNode() && !d.answers(srv)) {
		return []string{text}
	}
	return is.without(text)
}

// ForDevices are the nodes devices get, under the names they know them by.
func (p *Placed) ForDevices() []node.Node {
	var out []node.Node
	for _, own := range p.Proxies {
		// Something else can have the name of one that nobody can use.
		if own.Err == "" && !own.off() && p.exists(own.Name) {
			out = append(out, own.Spec)
		}
	}
	for _, provider := range p.ProxyProviders {
		for _, n := range p.Nodes[provider.Key] {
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

// groups writes the groups of the config with their members. One without any
// is only there when something needs it.
func (d *device) groups() *yaml.Node {
	out, uses := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}, d.uses()
	for _, g := range d.Groups {
		members := d.Members[g.Name].Members
		if len(members) == 0 {
			if !uses(g.Name) {
				continue
			}
			members = []string{"DIRECT"}
		}
		out.Content = append(out.Content, made(groupSettings, explicit(tree.Clone(g.node), g.Name, members), d.holds))
	}
	return out
}

// explicit is a group that lists its members, in place of what drew them.
func explicit(m *yaml.Node, name string, members []string) *yaml.Node {
	list := tree.Texts(members)
	// A list written one name per line stays so.
	if was := tree.Lookup(m, "proxies"); was == nil || was.Kind != yaml.SequenceNode || was.Style&yaml.FlowStyle != 0 {
		list.Style = yaml.FlowStyle
	}
	out := *m
	out.Content = nil
	for key, value := range tree.Pairs(m) {
		if _, draws := drawing[key.Value]; draws {
			tree.Set(&out, "proxies", list)
		} else if key.Value == disabled {
			continue // It is not, or it would not be here.
		} else if key.Value == "name" {
			// Merge keys can leave it anywhere; it reads best first.
			out.Content = slices.Insert(out.Content, 0, key, tree.Text(name))
		} else {
			out.Content = append(out.Content, key, value)
		}
	}
	tree.Set(&out, "proxies", list)
	return &out
}
