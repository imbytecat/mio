package profile

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
)

// GeoNames are the Geo databases a device may download: the keys of geox-url.
var GeoNames = []string{"geoip", "geosite", "mmdb", "asn"}

// The databases Mihomo downloads when geox-url does not say, through the
// jsDelivr CDN, which is easier to reach than GitHub releases.
var defaultGeoURL = map[string]string{
	"geoip":   "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat",
	"geosite": "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat",
	"mmdb":    "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.metadb",
	"asn":     "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/GeoLite2-ASN.mmdb",
}

// DefaultGeoURL is where a Geo database comes from when geox-url does not say.
func DefaultGeoURL(name string) string { return defaultGeoURL[name] }

// GeoURL is where the config gets a Geo database ("geoip", "geosite", "mmdb"
// or "asn").
func (c *Config) GeoURL(name string) string {
	return cmp.Or(textOf(c.setting("geox-url", name)), DefaultGeoURL(name))
}

// Sources hands out Mio's copies of what a config depends on.
type Sources struct {
	// ProxyNodes returns the nodes Mio has for a proxy-provider, or why
	// there are none.
	ProxyNodes func(ProxyProvider) ([]node.Node, error)
	// RuleSet returns the rules Mio has for a rule-provider, or why there
	// are none.
	RuleSet func(RuleProvider) (*RuleSet, error)
	// GeoSite and GeoIP load the databases the config points at, where Mio
	// has to look into them itself.
	GeoSite func() (*GeoSite, error)
	GeoIP   func() (*GeoIP, error)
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
}

// PlannedGroup is a group with its members by name: nodes, other groups and
// builtin outbounds.
type PlannedGroup struct {
	Name    string
	Type    string // select, url-test, fallback or load-balance
	Members []string
	GroupOptions
	// Index is the group's place in proxy-groups.
	Index int

	spec *yaml.Node
}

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
	*RuleSet
}

// Plan works a config out.
func (c *Config) Plan(src Sources) (*Plan, error) {
	c = c.device()
	nodes, members, err := c.flatten(src)
	if err != nil {
		return nil, err
	}
	tidy(c.root, configSettings)
	p := &Plan{Settings: readSettings(c.root), src: src, config: c}
	for _, own := range c.Proxies {
		if own.Err == "" {
			p.Nodes = append(p.Nodes, own.Spec)
		}
	}
	p.Nodes = append(p.Nodes, nodes...)
	groups := lookup(c.root, "proxy-groups")
	for _, g := range c.Groups {
		planned := PlannedGroup{Name: g.Name, Type: g.Type, Members: members[g.Name].Members, Index: g.index, spec: groups.Content[g.index]}
		tidy(planned.spec, groupSettings)
		readInto(planned.spec, &planned.GroupOptions)
		p.Groups = append(p.Groups, planned)
	}
	for _, r := range c.Rules {
		if r.Err == "" && !r.Disabled {
			planned := PlannedRule{Rule: r.Condition, Outbound: r.Target, Path: r.Path}
			planned.Line = r.Raw
			p.Rules = append(p.Rules, planned)
		}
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
	out.root = clone(without(c.root, func(key string) bool { _, ok := held[key]; return ok }))
	return &out
}

// Section is what the config says in the section of one target; nil when it
// has none.
func (c *Config) Section(id string) *yaml.Node { return mapping(lookup(c.root, id)) }

// Mentions reports whether the config or one of its groups has a section
// for a target.
func (c *Config) Mentions(id string) bool {
	return lookup(c.root, id) != nil || slices.ContainsFunc(c.Groups, func(g Group) bool { return lookup(g.node, id) != nil })
}

// Section is what the profile says in the section of one target.
func (p *Plan) Section(id string) *yaml.Node { return p.config.Section(id) }

// Section is what the group says in the section of one target.
func (g PlannedGroup) Section(id string) *yaml.Node { return mapping(lookup(g.spec, id)) }

// Set finds a rule set by name.
func (p *Plan) Set(name string) *PlannedSet {
	return find(p.Sets, func(s PlannedSet) bool { return s.Name == name })
}

// Document is the profile in the dialect it is written in, everything
// worked out: Clash's, which Mihomo reads. Rule sets stay rule sets: Mihomo
// matches a large one in one lookup, the same rules written out one by one
// in as many. Geo databases are far too large to be written out and stay
// files, which the device downloads from Mio's copies.
//
// The sections of the targets are left out. The tree is the caller's.
func (p *Plan) Document() *yaml.Node {
	section := func(key string) bool { return slices.Contains(Sections, key) }
	root := without(clone(p.config.root), section)
	groups := lookup(root, "proxy-groups")
	for _, g := range p.Groups {
		groups.Content[g.Index] = without(groups.Content[g.Index], section)
	}
	for key, value := range pairs(lookup(root, "rule-providers")) {
		if set := p.Set(key.Value); set != nil {
			*value = *blockMapping()
			value.Content = []*yaml.Node{scalar("type"), scalar("inline"), scalar("behavior"), scalar(set.Behavior),
				scalar("payload"), stringList(set.Entries)}
		}
	}
	if lookup(root, "rules") != nil {
		lines := make([]string, len(p.Rules))
		for i, r := range p.Rules {
			lines[i] = rule.InASCII(r.Line, true)
		}
		setKey(root, "rules", stringList(lines))
	}
	geo := mapping(lookup(root, "geox-url"))
	if geo == nil {
		geo = blockMapping()
		setKey(root, "geox-url", geo)
	}
	for _, name := range GeoNames {
		setKey(geo, name, scalar(p.src.GeoBase+"/"+name))
	}
	return root
}

// EncodeYAML writes a tree as a YAML file, without comments: they are the
// user's notes, not the device's business.
func EncodeYAML(root *yaml.Node) ([]byte, error) {
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	uncomment(doc)
	out, err := encode(doc)
	if err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	return out, nil
}

// GeoRules are the rules of a category of the Geo databases, kind being
// GEOSITE or GEOIP. There are none in a category the databases lack.
func (src Sources) GeoRules(kind, code string) ([]rule.Rule, error) {
	if kind == "GEOIP" {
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
