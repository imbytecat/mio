// Package profile reads profiles, explains them (nodes, group members, rule
// matches, problems) and writes the files devices get.
//
// A profile is a config of Mihomo with a little more to it. Rules can be put
// into groups, have notes and be switched off, and what others keep up is in
// the libraries of Mio: proxy-providers whose url is mio://sources/<id> and
// rule-providers whose url is mio://rulesets/<id>. Nodes and rule sets only
// come from there, and the nodes of the sources a profile uses can be named
// like any outbound. A profile is stored as the YAML text the user edits;
// parsing keeps the original yaml.Node so comments and key order survive
// editing.
package profile

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// builtins are the outbounds that are there before anything is defined.
var builtins = []string{"DIRECT", "REJECT", "REJECT-DROP", Pass, passRule, "COMPATIBLE"}

const (
	// Pass is the outbound of rules that do not decide: connections they match
	// go on to the rules after them, those of `rules` that is, also from
	// sub-rules. passRule has them go on to the next one of the sub-rules.
	Pass     = "PASS"
	passRule = "PASS-RULE"
	// global is a group Mihomo makes when the others are there, unless one of
	// them has the name. So these cannot have it as a member.
	global = "GLOBAL"
)

type Proxy struct {
	Name string
	Type string
	Spec node.Node
	Line int
	// Err says why the node cannot be used; "" when it can be.
	Err string
}

// off reports whether the node is switched off.
func (p Proxy) off() bool { return node.Bool(p.Spec[disabled]) }

type Group struct {
	Name string
	Type string
	// Disabled is for one that devices are not to have for now.
	Disabled bool
	Drawing
	// Selected is the member a select group uses until someone chooses.
	Selected string
	// DisableUDP has rules pass over the group for UDP.
	DisableUDP bool
	Line       int
	// Index is its place in proxy-groups.
	Index int

	// node is what is written there.
	node *yaml.Node
}

// Drawing is where a group gets its members from.
type Drawing struct {
	// Proxies are the members listed by name, Use the providers the group
	// draws nodes from, and All tells that it draws whatever there is.
	Proxies, Use []string
	All          bool
	// AllProxies and AllProviders are the halves of All: the nodes of
	// `proxies` and those of the providers. Profiles have the whole only,
	// which Adopt writes in their place.
	AllProxies, AllProviders bool

	// Which of the nodes it draws it keeps, see node.NewFilter.
	Filter, ExcludeFilter, ExcludeType string
	// EmptyFallback stands in when there are no members.
	EmptyFallback string
}

// RuleProvider is a rule-provider. Profiles only use sets of the rule
// library; others are read to move them there.
type RuleProvider struct {
	// Key is what the config calls it, and Name what people do, see Named.
	Key      string
	Name     string
	Note     string
	Type     string
	URL      string
	Interval int
	Payload  []string
	Line     int

	// node is what is written under its name.
	node *yaml.Node
}

// Library is the ID of the set of the rule library the provider uses;
// false for a provider written into the config.
func (p RuleProvider) Library() (string, bool) {
	if p.Type != "http" {
		return "", false
	}
	return ruleset.IDOf(p.URL)
}

type Config struct {
	doc *yaml.Node
	// written is the top-level mapping as the text has it, and root what it
	// says: the same with its aliases and merge keys written out.
	written, root *yaml.Node

	Proxies        []Proxy
	ProxyProviders []ProxyProvider
	Groups         []Group
	RuleProviders  []RuleProvider
	Rules          []Rule
	SubRules       []RuleList
	// Problems found while reading the structure. Check adds semantic ones.
	Problems []Diagnostic
	// Sum tells the text apart from others.
	Sum string
}

// Codes tell apart diagnostics that someone treats in a way of its own.
const (
	// MissingSource is a provider without an entry in the library.
	MissingSource = "missing-source"
	// UnusedSource is a provider no group has nodes of.
	UnusedSource = "unused-source"
	// SwitchedOff is a provider without nodes, as the library has it or all of
	// its nodes switched off. That is no fault of the config.
	SwitchedOff = "switched-off"
	// Unavailable is an entry of the library that Mio has nothing of so far.
	// That is no fault of the config.
	Unavailable = "unavailable"
	// GoesDirect is a group without members, or a config without nodes: what
	// was to be proxied goes out as if there was no proxy.
	GoesDirect = "goes-direct"
)

type Diagnostic struct {
	Code    string
	Level   string // error | warning
	Path    []any
	Line    int
	Message string
	// Fix names what can be done about it: FixAdopt or FixUDP.
	Fix string
}

const (
	// FixAdopt marks what moving the config's own nodes and rules into the
	// libraries fixes, see Adopt.
	FixAdopt = "adopt"
	// FixUDP marks what turning UDP on for the nodes of proxy-providers fixes.
	FixUDP = "udp"
)

func (c *Config) problem(line int, msg string, path ...any) {
	c.Problems = append(c.Problems, Diagnostic{Level: "error", Path: path, Line: line, Message: msg})
}

// Parse reads a config. It fails with a SyntaxError only; structural
// problems are reported in Problems so the panel can still show everything
// else.
func Parse(text []byte) (*Config, error) {
	doc, err := tree.Read(text)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(text)
	c := &Config{doc: doc, written: doc.Content[0], Sum: hex.EncodeToString(sum[:])}
	if c.written.Kind != yaml.MappingNode {
		return nil, &tree.SyntaxError{Line: c.written.Line, Message: "配置顶层应为键值映射"}
	}
	c.wellFormed(c.written, nil)
	if c.root, err = tree.Plain(c.written); err != nil {
		return nil, err
	}
	c.Proxies = nodesIn(c.section("proxies", yaml.SequenceNode))
	c.readProxyProviders()
	c.readGroups()
	c.readRuleProviders()
	c.readRules()
	return c, nil
}

// wellFormed reports what Mihomo refuses a file for, wherever in it that is:
// keys a mapping has twice, and merge keys for something they cannot merge.
func (c *Config) wellFormed(n *yaml.Node, path []any) {
	if n.Kind == yaml.SequenceNode {
		for i, item := range n.Content {
			c.wellFormed(item, append(slices.Clone(path), i))
		}
	}
	first := map[string]int{}
	for key, value := range tree.Pairs(n) {
		at := append(slices.Clone(path), key.Value)
		if line, ok := first[key.Value]; ok && key.Kind == yaml.ScalarNode {
			c.problem(key.Line, fmt.Sprintf("%s 重复，已在第 %d 行定义", key.Value, line), at...)
			continue
		}
		first[key.Value] = key.Line
		if tree.IsMerge(key) && !tree.CanMerge(value) {
			c.problem(key.Line, "合并（<<）只能用于键值映射", path...)
		}
		c.wellFormed(value, at)
	}
}

func (c *Config) section(key string, kind yaml.Kind) *yaml.Node {
	n := tree.Lookup(c.root, key)
	if tree.IsNull(n) {
		return nil
	}
	if n.Kind != kind {
		want := "列表"
		if kind == yaml.MappingNode {
			want = "键值映射"
		}
		c.problem(n.Line, fmt.Sprintf("%s 应为%s", key, want), key)
		return nil
	}
	return n
}

// nodesIn reads the nodes a config writes itself, as the node library does.
func nodesIn(list *yaml.Node) []Proxy {
	if list == nil || list.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]Proxy, len(list.Content))
	for i, item := range list.Content {
		p := Proxy{Line: item.Line}
		var err error
		if p.Spec, err = node.FromYAML(item); err != nil {
			p.Err = err.Error()
			// What it says still tells which one it is.
			if said, ok := decodeMap(item); ok {
				p.Spec = said
			}
		}
		p.Name, p.Type = node.Str(p.Spec["name"]), node.Str(p.Spec["type"])
		out[i] = p
	}
	return out
}

func (c *Config) readGroups() {
	seq := c.section("proxy-groups", yaml.SequenceNode)
	if seq == nil {
		return
	}
	for i, item := range seq.Content {
		if tree.Mapping(item) == nil {
			c.problem(item.Line, "每个策略组应为键值映射", "proxy-groups", i)
			continue
		}
		of := func(key string) *yaml.Node { return tree.Lookup(item, key) }
		g := Group{
			Name: textOf(of("name")), Type: textOf(of("type")), Disabled: isOn(of(disabled)),
			Selected: textOf(of("default-selected")), DisableUDP: isOn(of("disable-udp")),
			Drawing: Drawing{
				Proxies: textsOf(of("proxies")), Use: textsOf(of("use")),
				All: isOn(of("include-all")), AllProxies: isOn(of(allProxies)), AllProviders: isOn(of(allProviders)),
				Filter: textOf(of("filter")), ExcludeFilter: textOf(of("exclude-filter")), ExcludeType: textOf(of("exclude-type")),
				EmptyFallback: textOf(of("empty-fallback")),
			},
			Line: item.Line, Index: i, node: item,
		}
		c.Groups = append(c.Groups, g)
	}
}

// readRuleProviders reads neither the format nor the behavior of a set: the
// content shows both.
func (c *Config) readRuleProviders() {
	for key, value := range tree.Pairs(c.section("rule-providers", yaml.MappingNode)) {
		if tree.Mapping(value) == nil {
			c.problem(value.Line, "规则集应为键值映射", "rule-providers", key.Value)
			continue
		}
		c.RuleProviders = append(c.RuleProviders, RuleProvider{
			Key: key.Value, Name: cmp.Or(textOf(tree.Lookup(value, "name")), key.Value), Note: textOf(tree.Lookup(value, "note")),
			Type: textOf(tree.Lookup(value, "type")), URL: textOf(tree.Lookup(value, "url")),
			Interval: numberOf(tree.Lookup(value, "interval")), Payload: textsOf(tree.Lookup(value, "payload")), Line: key.Line, node: value,
		})
	}
}

// refPattern finds the addresses of library entries.
var refPattern = regexp.MustCompile(`mio://(?:sources|rulesets)/([0-9A-Za-z_-]+)`)

// Uses are the IDs of the library entries a config uses. One that cannot be
// read may use any it mentions.
func Uses(text []byte) []string {
	c, err := Parse(text)
	if err == nil {
		return c.Uses()
	}
	var out []string
	for _, found := range refPattern.FindAllSubmatch(text, -1) {
		if id := string(found[1]); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// Uses are the IDs of the library entries it uses.
func (c *Config) Uses() []string {
	var out []string
	add := func(id string, ok bool) {
		if ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, p := range c.ProxyProviders {
		add(p.Library())
	}
	for _, p := range c.RuleProviders {
		add(p.Library())
	}
	return out
}

func (c *Config) RuleProvider(key string) *RuleProvider {
	return find(c.RuleProviders, func(p RuleProvider) bool { return p.Key == key })
}

func (c *Config) ProxyProvider(key string) *ProxyProvider {
	return find(c.ProxyProviders, func(p ProxyProvider) bool { return p.Key == key })
}

// Named is the config with the names the library has for the sources and rule
// sets it uses, which are given by the addresses of these. Others go by what the
// config says. Where several have the same name, the key tells them apart.
func (c *Config) Named(sources, sets map[string]string) *Config {
	out := *c
	out.ProxyProviders, out.RuleProviders = slices.Clone(c.ProxyProviders), slices.Clone(c.RuleProviders)
	times := map[string]int{}
	for i := range out.ProxyProviders {
		p := &out.ProxyProviders[i]
		p.Name = cmp.Or(sources[p.URL], p.Name)
		times[p.Name]++
	}
	for i := range out.ProxyProviders {
		p := &out.ProxyProviders[i]
		p.Name = apart(p.Name, p.Key, times)
	}
	clear(times)
	for i := range out.RuleProviders {
		p := &out.RuleProviders[i]
		p.Name = cmp.Or(sets[p.URL], p.Name)
		times[p.Name]++
	}
	for i := range out.RuleProviders {
		p := &out.RuleProviders[i]
		p.Name = apart(p.Name, p.Key, times)
	}
	return &out
}

// apart is a name with the key behind it if there are several of that name.
func apart(name, key string, times map[string]int) string {
	if times[name] < 2 || name == key {
		return name
	}
	return name + "（" + key + "）"
}

// find is the first of a list that fits; nil when none does.
func find[T any](list []T, fits func(T) bool) *T {
	if i := slices.IndexFunc(list, fits); i >= 0 {
		return &list[i]
	}
	return nil
}
