// Package profile reads profiles, explains them (nodes, group members, rule
// matches, problems) and works them out into the Plan every output format is
// rendered from.
//
// Profiles are written in Clash's config dialect. A profile has a common
// part, which says what the user wants whatever client reads it, and a
// section for what belongs to one client only, see Settings and Sections.
// Mio's own are the libraries: proxy-providers whose url is
// mio://sources/<id> and rule-providers whose url is mio://rulesets/<id>.
// Nodes and rule sets only come from there, and the nodes of the sources a
// profile uses can be named like any outbound. A profile is stored as the
// YAML text the user edits; parsing keeps the original yaml.Node so comments
// and key order survive editing.
package profile

import (
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// Builtin outbounds that need no definition.
var Builtins = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE"}

type Proxy struct {
	Name string
	Type string
	Spec node.Node
	Line int
	// Err says why the node cannot be used; "" when it can be.
	Err string
}

// ProxyProvider is a proxy-provider. Profiles only use sources of the node
// library, with refinements of their own. Others are read to move them
// there.
type ProxyProvider struct {
	Name          string
	Type          string
	URL           string
	Interval      int
	Header        map[string][]string
	Filter        string
	ExcludeFilter string
	ExcludeType   string
	DialerProxy   string
	Override      map[string]any
	Payload       []Proxy
	// Keys are the keys the entry is written with, sorted.
	Keys []string
	Line int
}

// Library is the ID of the source of the node library the provider uses;
// false for a provider written into the config and for one waiting for a
// source, see source.Slot.
func (p ProxyProvider) Library() (string, bool) {
	if p.Type != "http" {
		return "", false
	}
	return source.IDOf(p.URL)
}

// Slot reports whether the provider waits for a source of the library.
func (p ProxyProvider) Slot() bool { return p.Type == "http" && source.IsSlot(p.URL) }

type Group struct {
	Name                string
	Type                string
	Proxies             []string
	Use                 []string
	IncludeAll          bool
	IncludeAllProxies   bool
	IncludeAllProviders bool
	Filter              string
	ExcludeFilter       string
	ExcludeType         string
	EmptyFallback       string
	DefaultSelected     string
	Line                int

	// index is its place in proxy-groups, node what is written there.
	index int
	node  *yaml.Node
}

// RuleProvider is a rule-provider. Profiles only use sets of the rule
// library; others are read to move them there.
type RuleProvider struct {
	Name     string
	Type     string
	Behavior string
	URL      string
	Interval int
	Payload  []string
	// Title and Note are what the library calls the set, in a profile
	// shared by another Mio.
	Title string
	Note  string
	// Keys are the keys the entry is written with, sorted.
	Keys []string
	Line int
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
	// Problems found while reading the structure. Check adds semantic ones.
	Problems []Diagnostic
}

// Codes let the UI suppress a duplicate diagnostic when the source row
// already describes it, independently of the displayed language.
const (
	MissingSource = "missing-source"
	UnusedSource  = "unused-source"
)

type Diagnostic struct {
	Code    string
	Level   string // error | warning
	Path    []any
	Line    int
	Message string
	// Fix names what Mio can do about it: FixAdopt.
	Fix string
}

// FixAdopt marks what moving the config's own nodes and rules into the
// libraries fixes, see Adopt.
const FixAdopt = "adopt"

func (c *Config) problem(line int, msg string, path ...any) {
	c.Problems = append(c.Problems, Diagnostic{Level: "error", Path: path, Line: line, Message: msg})
}

// Parse reads a config. It fails with a SyntaxError only; structural
// problems are reported in Problems so the panel can still show everything
// else.
func Parse(text []byte) (*Config, error) {
	doc, err := readYAML(text)
	if err != nil {
		return nil, err
	}
	c := &Config{doc: doc, written: doc.Content[0]}
	if c.written.Kind != yaml.MappingNode {
		return nil, &SyntaxError{c.written.Line, "配置顶层必须为键值映射"}
	}
	c.wellFormed(c.written, nil)
	if c.root, err = plain(c.written); err != nil {
		return nil, err
	}
	c.Proxies = nodesIn(c.section("proxies", yaml.SequenceNode))
	c.readProxyProviders()
	c.readGroups()
	c.readRuleProviders()
	c.readRules()
	return c, nil
}

// wellFormed reports what clients refuse a file for, wherever in it that is:
// keys a mapping has twice, and merge keys for something they cannot merge.
func (c *Config) wellFormed(n *yaml.Node, path []any) {
	if n.Kind == yaml.SequenceNode {
		for i, item := range n.Content {
			c.wellFormed(item, append(slices.Clone(path), i))
		}
	}
	first := map[string]int{}
	for key, value := range pairs(n) {
		at := append(slices.Clone(path), key.Value)
		if line, ok := first[key.Value]; ok && key.Kind == yaml.ScalarNode {
			c.problem(key.Line, fmt.Sprintf("%s 重复，第 %d 行已经写过", key.Value, line), at...)
			continue
		}
		first[key.Value] = key.Line
		if isMerge(key) && slices.ContainsFunc(merged(value), func(from *yaml.Node) bool { return mapping(follow(from)) == nil }) {
			c.problem(key.Line, "合并（<<）只能用于一组键值", path...)
		}
		c.wellFormed(value, at)
	}
}

func (c *Config) section(key string, kind yaml.Kind) *yaml.Node {
	n := lookup(c.root, key)
	if isNull(n) {
		return nil
	}
	if n.Kind != kind {
		want := "列表"
		if kind == yaml.MappingNode {
			want = "键值映射"
		}
		c.problem(n.Line, fmt.Sprintf("%s 需要是%s", key, want), key)
		return nil
	}
	return n
}

func decodeMap(n *yaml.Node) (map[string]any, bool) {
	if n.Kind != yaml.MappingNode {
		return nil, false
	}
	var m map[string]any
	if n.Decode(&m) != nil {
		return nil, false
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, true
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
			p.Spec, _ = decodeMap(item)
		}
		p.Name, p.Type = node.Str(p.Spec["name"]), node.Str(p.Spec["type"])
		out[i] = p
	}
	return out
}

func (c *Config) readProxyProviders() {
	for key, value := range pairs(c.section("proxy-providers", yaml.MappingNode)) {
		spec, ok := decodeMap(value)
		if !ok {
			c.problem(value.Line, "代理集合（proxy-providers）必须为键值映射", "proxy-providers", key.Value)
			continue
		}
		p := ProxyProvider{
			Name: key.Value, Type: node.Str(spec["type"]), URL: node.Str(spec["url"]),
			Interval: node.Int(spec["interval"]), Header: header(spec["header"]),
			Filter: node.Str(spec["filter"]), ExcludeFilter: node.Str(spec["exclude-filter"]), ExcludeType: node.Str(spec["exclude-type"]),
			DialerProxy: node.Str(spec["dialer-proxy"]), Payload: nodesIn(lookup(value, "payload")),
			Keys: slices.Sorted(maps.Keys(spec)), Line: key.Line,
		}
		p.Override, _ = spec["override"].(map[string]any)
		if _, ok := p.Library(); ok {
			for _, k := range []string{"filter", "exclude-filter", "exclude-type", "dialer-proxy"} {
				if v, has := spec[k]; has {
					if _, valid := v.(string); !valid {
						c.problem(p.Line, k+" 需要字符串", "proxy-providers", p.Name)
					}
				}
			}
		}
		c.ProxyProviders = append(c.ProxyProviders, p)
	}
}

func (c *Config) readGroups() {
	seq := c.section("proxy-groups", yaml.SequenceNode)
	if seq == nil {
		return
	}
	for i, item := range seq.Content {
		m, ok := decodeMap(item)
		if !ok {
			c.problem(item.Line, "每个策略组需要是一组键值", "proxy-groups", i)
			continue
		}
		c.Groups = append(c.Groups, Group{
			Name: node.Str(m["name"]), Type: node.Str(m["type"]), Proxies: strs(m["proxies"]), Use: strs(m["use"]),
			IncludeAll: node.Bool(m["include-all"]), IncludeAllProxies: node.Bool(m["include-all-proxies"]),
			IncludeAllProviders: node.Bool(m["include-all-providers"]),
			Filter:              node.Str(m["filter"]), ExcludeFilter: node.Str(m["exclude-filter"]), ExcludeType: node.Str(m["exclude-type"]),
			EmptyFallback: node.Str(m["empty-fallback"]), DefaultSelected: node.Str(m["default-selected"]),
			Line: item.Line, index: i, node: item,
		})
	}
}

// readRuleProviders does not read the format of a set: Mio recognizes that
// of the content.
func (c *Config) readRuleProviders() {
	for key, value := range pairs(c.section("rule-providers", yaml.MappingNode)) {
		spec, ok := decodeMap(value)
		if !ok {
			c.problem(value.Line, "规则集需要是一组键值", "rule-providers", key.Value)
			continue
		}
		c.RuleProviders = append(c.RuleProviders, RuleProvider{
			Name: key.Value, Type: node.Str(spec["type"]), Behavior: node.Str(spec["behavior"]),
			URL: node.Str(spec["url"]), Interval: node.Int(spec["interval"]), Payload: strs(spec["payload"]),
			Title: node.Str(spec["name"]), Note: node.Str(spec["note"]),
			Keys: slices.Sorted(maps.Keys(spec)), Line: key.Line,
		})
	}
}

func (c *Config) RuleProvider(name string) *RuleProvider {
	return find(c.RuleProviders, func(p RuleProvider) bool { return p.Name == name })
}

func (c *Config) ProxyProvider(name string) *ProxyProvider {
	return find(c.ProxyProviders, func(p ProxyProvider) bool { return p.Name == name })
}

// find is the first of a list that fits; nil when none does.
func find[T any](list []T, fits func(T) bool) *T {
	if i := slices.IndexFunc(list, fits); i >= 0 {
		return &list[i]
	}
	return nil
}

func valueOf(n *yaml.Node) any {
	if n == nil || n.Kind != yaml.ScalarNode {
		return nil
	}
	var v any
	n.Decode(&v)
	return v
}

// textOf is the text of a scalar as written, whatever it reads like, such as
// a number or a date; "" for anything else.
func textOf(n *yaml.Node) string {
	if isNull(n) || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

func numberOf(n *yaml.Node) int { return node.Int(valueOf(n)) }

func isOn(n *yaml.Node) bool { return node.Bool(valueOf(n)) }

func strs(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, node.Str(item))
	}
	return out
}

func header(v any) map[string][]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	h := map[string][]string{}
	for k, val := range m {
		if list := strs(val); list != nil {
			h[k] = list
		} else if s := node.Str(val); s != "" {
			h[k] = []string{s}
		}
	}
	return h
}
