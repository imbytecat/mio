// Package profile reads profiles, explains them (nodes, group members, rule
// matches, problems) and compiles the copy Mihomo devices get.
//
// Profiles are written in Mihomo's config dialect, extended with the
// libraries: proxy-providers whose url is mio://sources/<id> and
// rule-providers whose url is mio://rulesets/<id>. Nodes and rule sets only
// come from the libraries; the nodes of the sources a profile uses can be
// named like any outbound. A profile is stored as the YAML text the user
// edits; parsing keeps the original yaml.Node so comments and key order
// survive editing.
package profile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"go.yaml.in/yaml/v3"
)

// Builtin outbounds that need no definition.
var Builtins = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE"}

type Proxy struct {
	Name string
	Type string
	Spec map[string]any
	Line int
}

// ProxyProvider is a proxy-provider. Profiles only use sources of the node
// library, with local refinements. Others are read to move them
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
	Payload       []map[string]any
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
	Line                int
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
	Line     int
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
	doc            *yaml.Node
	root           *yaml.Node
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
	Code    string `json:"code,omitempty"`
	Level   string `json:"level"` // error | warning
	Path    []any  `json:"path"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	// Fix names what Mio can do about it: FixAdopt.
	Fix string `json:"fix,omitempty"`
}

// FixAdopt marks what moving the config's own nodes and rules into the
// libraries fixes, see Adopt.
const FixAdopt = "adopt"

func (c *Config) problem(level string, line int, msg string, path ...any) {
	c.Problems = append(c.Problems, Diagnostic{Level: level, Path: path, Line: line, Message: msg})
}

var ErrSyntax = errors.New("YAML 语法错误")

// Parse reads a config. Only YAML syntax errors and a non-mapping document
// fail; structural problems are reported in Problems so the panel can still
// show everything else.
func Parse(text []byte) (*Config, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrSyntax, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	c := &Config{doc: &doc}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		// An empty document is an empty config.
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	c.root = doc.Content[0]
	if c.root.Kind != yaml.MappingNode {
		return nil, errors.New("配置顶层必须为键值映射")
	}
	c.readProxies()
	c.readProxyProviders()
	c.readGroups()
	c.readRuleProviders()
	c.readRules()
	return c, nil
}

// lookup returns the value node of key in a mapping node.
func lookup(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func isNull(n *yaml.Node) bool {
	return n == nil || n.Kind == yaml.ScalarNode && n.Tag == "!!null"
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
		c.problem("error", n.Line, fmt.Sprintf("%s 需要是%s", key, want), key)
		return nil
	}
	return n
}

func decodeMap(n *yaml.Node) (map[string]any, bool) {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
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

func (c *Config) readProxies() {
	seq := c.section("proxies", yaml.SequenceNode)
	if seq == nil {
		return
	}
	for i, item := range seq.Content {
		m, ok := decodeMap(item)
		if !ok {
			c.problem("error", item.Line, "每个节点需要是一组键值", "proxies", i)
			continue
		}
		p := Proxy{Name: str(m["name"]), Type: str(m["type"]), Spec: m, Line: item.Line}
		c.Proxies = append(c.Proxies, p)
	}
}

// providerFrom reads a proxy-provider from its mapping.
func providerFrom(name string, spec map[string]any) ProxyProvider {
	p := ProxyProvider{
		Name: name, Type: str(spec["type"]), URL: str(spec["url"]),
		Interval: integer(spec["interval"]), Header: header(spec["header"]),
		Filter: str(spec["filter"]), ExcludeFilter: str(spec["exclude-filter"]), ExcludeType: str(spec["exclude-type"]),
		DialerProxy: str(spec["dialer-proxy"]),
	}
	p.Override, _ = spec["override"].(map[string]any)
	p.Keys = slices.Sorted(maps.Keys(spec))
	if raw, ok := spec["payload"].([]any); ok {
		for _, item := range raw {
			if proxy, ok := item.(map[string]any); ok {
				p.Payload = append(p.Payload, proxy)
			}
		}
	}
	return p
}

func (c *Config) readProxyProviders() {
	m := c.section("proxy-providers", yaml.MappingNode)
	if m == nil {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		name, value := m.Content[i].Value, m.Content[i+1]
		spec, ok := decodeMap(value)
		if !ok {
			c.problem("error", value.Line, "代理集合（proxy-providers）必须为键值映射", "proxy-providers", name)
			continue
		}
		p := providerFrom(name, spec)
		p.Line = m.Content[i].Line
		if _, ok := p.Library(); ok {
			for _, k := range []string{"filter", "exclude-filter", "exclude-type", "dialer-proxy"} {
				if v, has := spec[k]; has {
					if _, valid := v.(string); !valid {
						c.problem("error", p.Line, k+" 需要字符串", "proxy-providers", name)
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
			c.problem("error", item.Line, "每个策略组需要是一组键值", "proxy-groups", i)
			continue
		}
		g := Group{
			Name: str(m["name"]), Type: str(m["type"]), Proxies: strs(m["proxies"]), Use: strs(m["use"]),
			IncludeAll: boolean(m["include-all"]), IncludeAllProxies: boolean(m["include-all-proxies"]),
			IncludeAllProviders: boolean(m["include-all-providers"]),
			Filter:              str(m["filter"]), ExcludeFilter: str(m["exclude-filter"]), ExcludeType: str(m["exclude-type"]),
			EmptyFallback: str(m["empty-fallback"]), Line: item.Line,
		}
		c.Groups = append(c.Groups, g)
	}
}

func (c *Config) readRuleProviders() {
	m := c.section("rule-providers", yaml.MappingNode)
	if m == nil {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		name, value := m.Content[i].Value, m.Content[i+1]
		spec, ok := decodeMap(value)
		if !ok {
			c.problem("error", value.Line, "规则集需要是一组键值", "rule-providers", name)
			continue
		}
		p := ReadRuleProvider(name, spec)
		p.Line = m.Content[i].Line
		c.RuleProviders = append(c.RuleProviders, p)
	}
}

// ReadRuleProvider reads a rule-provider's settings. Mio recognizes the
// format of the content, so format is not read.
func ReadRuleProvider(name string, spec map[string]any) RuleProvider {
	return RuleProvider{
		Name: name, Type: str(spec["type"]), Behavior: str(spec["behavior"]),
		URL: str(spec["url"]), Interval: integer(spec["interval"]), Payload: strs(spec["payload"]),
	}
}

// readRules reads one Rule for every item of `rules`, so their indexes
// match.
func (c *Config) readRules() {
	if n := lookup(c.root, "sub-rules"); !isNull(n) {
		c.problem("error", n.Line, "Mio 不支持子规则（sub-rules），请删除", "sub-rules")
	}
	seq := c.section("rules", yaml.SequenceNode)
	if seq == nil {
		return
	}
	for i, item := range seq.Content {
		if item.Kind != yaml.ScalarNode {
			c.problem("error", item.Line, "每条规则需要是一行文本", "rules", i)
			c.Rules = append(c.Rules, Rule{Raw: "", Line: item.Line, Err: "不是文本"})
			continue
		}
		r := ParseRule(item.Value)
		r.Line = item.Line
		c.Rules = append(c.Rules, r)
	}
}

func (c *Config) RuleProvider(name string) *RuleProvider {
	for i := range c.RuleProviders {
		if c.RuleProviders[i].Name == name {
			return &c.RuleProviders[i]
		}
	}
	return nil
}

func (c *Config) ProxyProvider(name string) *ProxyProvider {
	for i := range c.ProxyProviders {
		if c.ProxyProviders[i].Name == name {
			return &c.ProxyProviders[i]
		}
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

// Loose conversions follow Mihomo, which decodes with weakly typed input.
func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(x)
	}
	return ""
}

func integer(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func boolean(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	case int:
		return x != 0
	}
	return false
}

func strs(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, str(item))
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
		} else if s := str(val); s != "" {
			h[k] = []string{s}
		}
	}
	return h
}
