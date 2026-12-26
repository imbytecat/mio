package profile

import (
	"cmp"
	"errors"
	"fmt"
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
	// GeoSite and GeoIP load the Geo databases Mio has to look into itself.
	GeoSite func() (*geo.Site, error)
	GeoIP   func() (*geo.IP, error)
	// OtherCountries says that devices may know other countries than GeoIP
	// has, see geo.Addresses.
	OtherCountries bool
	// GeoBase is where devices download Geo databases, followed by "/" and
	// the name.
	GeoBase string
}

// Plan is a profile with everything worked out: the nodes of its sources
// under the names devices see, the members of its groups, the content of
// its rule sets, and its settings. It is what every output format is
// rendered from, so none of them has to know how a profile is written.
//
// Devices download nothing from the upstreams of a profile. They get what
// Mio has, and nothing is left for them to work out. Formats only read a
// plan, so one serves any number of them.
type Plan struct {
	Settings Settings
	Nodes    []node.Node
	Groups   []PlannedGroup
	Rules    []PlannedRule
	Sets     []PlannedSet

	src    Sources
	config *Config
	// uses tells which groups something other than a group needs.
	uses func(group string) bool
	ways ways
}

// PlannedGroup is a group with its members by name: nodes, other groups and
// builtin outbounds.
type PlannedGroup struct {
	Name    string
	Type    string // select, url-test, fallback or load-balance
	Members []string
	// Fallback stands in when none of the members can be used.
	Fallback string
	GroupOptions
	// Index is the group's place in proxy-groups.
	Index int

	spec *yaml.Node
}

// testInterval is Mihomo's, in seconds, for groups that do not say how often
// to test their members.
const testInterval = 300

// ByChoice lists the members in the order a group comes to them by itself:
// first the one a select group uses until another one is chosen.
func (g PlannedGroup) ByChoice() []string {
	i := slices.Index(g.Members, g.Selected)
	if g.Type != "select" || i <= 0 {
		return g.Members
	}
	return slices.Concat(g.Members[i:i+1], g.Members[:i], g.Members[i+1:])
}

// PlannedRule sends the connections that match a condition to an outbound.
type PlannedRule struct {
	rule.Rule
	Outbound string
	// Path is the rule's place in the profile.
	Path []any
}

// PlannedSet is a rule set and its rules, under the name rules use.
type PlannedSet struct {
	Name string
	*ruleset.Set
}

// Plan works a config out. Sources change after it is published, and what it
// names may have left its source: devices get the rest rather than nothing.
// Groups go without the node, and names are resolved and connections made by
// the other rules. Plan only fails where nothing would be better.
func (placed *Placed) Plan(src Sources) (*Plan, error) {
	for _, provider := range placed.ProxyProviders {
		if _, known := placed.Nodes[provider.Name]; !known {
			return nil, fmt.Errorf("「%s」的节点尚未就绪", provider.Name)
		}
	}
	nodes := placed.nodes()
	if len(nodes) == 0 && len(placed.ProxyProviders) > 0 {
		return nil, errors.New("所有节点来源都没有可用节点")
	}
	if loops := placed.loops(true); len(loops) > 0 {
		return nil, errors.New(loops[0].Message)
	}
	c := placed.device()
	listNodes(c.root, nodes)
	c.eachServer(func(_ []any, n *yaml.Node, srv DNSServer) {
		switch {
		case srv.OfNode() && !(placed.exists(srv.Host) && placed.answers(srv)):
			*n = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
		case srv.Outbound != "" && srv.Outbound != ByRules && !placed.exists(srv.Outbound):
			n.Value = byRules(n.Value)
		}
	})
	tidy(c.root, configSettings)
	p := &Plan{Settings: readSettings(c.root), Nodes: nodes, src: src, config: c, uses: placed.uses(), ways: placed.ways()}
	groups := tree.Lookup(c.root, "proxy-groups")
	for _, g := range c.Groups {
		list := placed.Members[g.Name].Members
		if len(list) == 0 {
			if !p.uses(g.Name) {
				continue
			}
			list = []string{"DIRECT"}
		}
		fallback := placed.fallback(g)
		if group, ok := placed.Members[fallback]; ok && len(group.Members) == 0 {
			fallback = "" // What is sent there goes out without a proxy.
		}
		planned := PlannedGroup{Name: g.Name, Type: g.Type, Members: list, Fallback: fallback, Index: g.Index,
			spec: explicit(groups.Content[g.Index], g.Name, list)}
		tidy(planned.spec, groupSettings)
		readInto(planned.spec, &planned.GroupOptions)
		if g.Type != "select" {
			planned.Interval = cmp.Or(planned.Interval, testInterval)
		}
		p.Groups = append(p.Groups, planned)
	}
	for _, r := range c.Rules {
		if r.Err != "" || r.Disabled {
			continue
		}
		if !placed.exists(r.Outbound) {
			if r.Type == rule.Match {
				// All that is left would go out without a proxy.
				return nil, fmt.Errorf("规则「%s」的出口「%s」不存在", r.Raw, r.Outbound)
			}
			continue
		}
		planned := PlannedRule{Rule: r.Condition, Outbound: r.Outbound, Path: r.Path}
		planned.Line = r.Raw
		p.Rules = append(p.Rules, planned)
	}
	for _, rp := range c.RuleProviders {
		set, err := src.RuleSet(rp)
		if err != nil {
			return nil, fmt.Errorf("规则集「%s」%v", rp.Name, err)
		}
		p.Sets = append(p.Sets, PlannedSet{rp.Name, set})
	}
	return p, nil
}

// device is the config with a tree of its own, less the keys that only hold
// what aliases name.
func (c *Config) device() *Config {
	out, held := *c, holders(c.written)
	out.root = tree.Clone(tree.Without(c.root, func(key string) bool { _, ok := held[key]; return ok }))
	return &out
}

// Section is what the config says in the section of one target; nil when it
// has none.
func (c *Config) Section(id string) *yaml.Node { return tree.Mapping(tree.Lookup(c.root, id)) }

// Mentions reports whether the config or one of its groups has a section
// for a target.
func (c *Config) Mentions(id string) bool {
	return tree.Lookup(c.root, id) != nil || slices.ContainsFunc(c.Groups, func(g Group) bool { return tree.Lookup(g.node, id) != nil })
}

// Section is what the group says in the section of one target.
func (g Group) Section(id string) *yaml.Node { return tree.Mapping(tree.Lookup(g.node, id)) }

// Section is what the profile says in the section of one target.
func (p *Plan) Section(id string) *yaml.Node { return p.config.Section(id) }

// HasGroup reports whether a name is that of a group of the config, which may
// have no members and stay out of the plan.
func (p *Plan) HasGroup(name string) bool {
	return slices.ContainsFunc(p.config.Groups, func(g Group) bool { return g.Name == name })
}

// Section is what the group says in the section of one target.
func (g PlannedGroup) Section(id string) *yaml.Node { return tree.Mapping(tree.Lookup(g.spec, id)) }

// Narrow is what is left of the groups on a device that cannot use some of
// the nodes and builtin outbounds in them, which can tells by the group. A
// group that is left without members is in no other, and is only there at all
// when something else needs it.
func (p *Plan) Narrow(can func(g PlannedGroup, member string) bool) []PlannedGroup {
	groups := map[string]PlannedGroup{}
	for _, g := range p.Groups {
		groups[g.Name] = g
	}
	left := func(g PlannedGroup, names ...string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
			_, group := groups[name]
			return !group && !can(g, name)
		})
	}
	lists := map[string]GroupMembers{}
	for _, g := range p.Groups {
		lists[g.Name] = GroupMembers{Members: left(g, g.Members...)}
	}
	settle(lists, func(group string) string {
		if g := groups[group]; g.Fallback != "" && len(left(g, g.Fallback)) > 0 {
			return g.Fallback
		}
		return ""
	})
	var out []PlannedGroup
	for _, g := range p.Groups {
		if g.Members = lists[g.Name].Members; len(g.Members) > 0 || p.uses(g.Name) {
			out = append(out, g)
		}
	}
	return out
}

// Set finds a rule set by name.
func (p *Plan) Set(name string) *PlannedSet {
	return find(p.Sets, func(s PlannedSet) bool { return s.Name == name })
}

// Document is the profile in the dialect it is written in, everything
// worked out: Clash's, which Mihomo reads. Two parts are left to the target.
// What rule sets become depends on the kinds of sets a client has, so there
// are none, only the rules that name them. And Geo databases are far too
// large to be written out: they stay files, which the device downloads from
// Mio's copies.
//
// The sections of the targets are left out. The tree is the caller's.
func (p *Plan) Document() *yaml.Node {
	section := func(key string) bool { return slices.Contains(Sections, key) }
	root := tree.Without(tree.Clone(p.config.root), func(key string) bool { return section(key) || key == "rule-providers" })
	if groups := tree.Lookup(root, "proxy-groups"); groups != nil {
		groups.Content = nil
		for _, g := range p.Groups {
			groups.Content = append(groups.Content, tree.Without(tree.Clone(g.spec), section))
		}
	}
	if tree.Lookup(root, "rules") != nil {
		lines := make([]string, len(p.Rules))
		for i, r := range p.Rules {
			lines[i] = rule.InASCII(r.Line, true)
		}
		tree.Set(root, "rules", tree.Texts(lines))
	}
	files := tree.NewMapping()
	for _, name := range geo.Names {
		tree.Set(files, name, tree.Text(p.GeoFile(name)))
	}
	tree.Set(root, geoSetting, files)
	return root
}

// EncodeYAML writes a tree as a YAML file, without comments: they are the
// user's notes, not the device's business.
func EncodeYAML(root *yaml.Node) ([]byte, error) {
	comment.Drop(root)
	out, err := tree.InPieces(root, 1000)
	if err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	return out, nil
}

// GeoRules are the rules of a category of the Geo databases, kind being
// GEOSITE or GEOIP. There are none in a category the databases lack.
func (src Sources) GeoRules(kind, code string) ([]rule.Rule, error) {
	if kind == "GEOIP" {
		if ranges := geo.Local(code); ranges != nil {
			rules := make([]rule.Rule, len(ranges))
			for i, p := range ranges {
				rules[i] = rule.Rule{Type: rule.IPCIDR, Value: p.String()}
			}
			return rules, nil
		}
		db, err := src.GeoIP()
		if err != nil {
			return nil, err
		}
		rules, _ := db.Rules(code)
		return rules, nil
	}
	db, err := src.GeoSite()
	if err != nil {
		return nil, err
	}
	rules, _ := db.Rules(code)
	return rules, nil
}

// GeoRules are the rules of a category, see Sources.
func (p *Plan) GeoRules(kind, code string) ([]rule.Rule, error) { return p.src.GeoRules(kind, code) }

// GeoFile is where devices download a file made from the Geo databases.
func (p *Plan) GeoFile(name string) string { return p.src.GeoBase + "/" + url.PathEscape(name) }
