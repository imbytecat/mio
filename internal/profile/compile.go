package profile

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/node"
	"go.yaml.in/yaml/v3"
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
	if u := str(valueOf(lookup(lookup(c.root, "geox-url"), name))); u != "" {
		return u
	}
	return defaultGeoURL[name]
}

// Sources hands the compiler Mio's copies of what a config depends on.
type Sources struct {
	// ProxyNodes returns the nodes Mio has for an http provider, from the
	// source library or a download, or why there are none.
	ProxyNodes func(ProxyProvider) ([]node.Node, error)
	// RuleSet returns the rules a set of the rule library gives devices,
	// or why there are none.
	RuleSet func(id string) (*RuleSet, error)
	// GeoBase is where devices download Geo databases instead, followed by
	// "/" and the name.
	GeoBase string
}

// Compile produces the file devices get. Subscriptions and rule lists are
// built in, so a device downloads nothing from their upstreams and gets
// them as fresh as Mio has them, and nodes and group members are written
// out, so it has nothing to work out either. Geo databases are far too
// large for that and stay binary files, which the device downloads from
// Mio's copies. It rewrites this Config's node tree, so compile a fresh
// Parse.
func (c *Config) Compile(src Sources, header string) ([]byte, error) {
	if err := c.flatten(src); err != nil {
		return nil, err
	}
	if err := c.inlineRules(src); err != nil {
		return nil, err
	}
	geo := lookup(c.root, "geox-url")
	if geo == nil || geo.Kind != yaml.MappingNode {
		geo = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setKey(c.root, "geox-url", geo)
	}
	for _, name := range GeoNames {
		setKey(geo, name, scalar(src.GeoBase+"/"+name))
	}
	if header != "" {
		c.doc.HeadComment = joinComments(header, c.doc.HeadComment)
	}
	out, err := encode(c.doc)
	if err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	return out, nil
}

// encode writes a document as YAML. The encoder escapes every character
// beyond the Basic Multilingual Plane, emoji above all, as in
// "\U0001F1ED\U0001F1F0 HK": valid, but unreadable. Such characters are
// swapped for ASCII markers to encode, then swapped back, so they are
// written as they are.
func encode(doc *yaml.Node) ([]byte, error) {
	var nodes, swapped []*yaml.Node
	var originals []string
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		nodes = append(nodes, n)
		if n.Kind == yaml.ScalarNode && strings.ContainsFunc(n.Value, astral) {
			swapped = append(swapped, n)
			originals = append(originals, n.Value)
		}
		for _, child := range n.Content {
			walk(child)
		}
	}
	walk(doc)
	// The marker must not occur in the document already. It overlaps
	// itself nowhere, so it cannot be found across text and a marker.
	marker := "MioRune"
	for slices.ContainsFunc(nodes, func(n *yaml.Node) bool {
		return strings.Contains(n.Value, marker) || strings.Contains(n.HeadComment, marker) ||
			strings.Contains(n.LineComment, marker) || strings.Contains(n.FootComment, marker)
	}) {
		marker += "x"
	}
	styles := make([]yaml.Style, len(swapped))
	for i, n := range swapped {
		// Double quotes may be only there to escape them: the encoder
		// decides again, and can no longer take any such scalar for
		// another type.
		styles[i] = n.Style
		if n.Style == yaml.DoubleQuotedStyle {
			n.Style = 0
		}
		var b strings.Builder
		for _, r := range n.Value {
			if astral(r) {
				fmt.Fprintf(&b, "%s%06X", marker, r)
			} else {
				b.WriteRune(r)
			}
		}
		n.Value = b.String()
	}
	defer func() {
		for i, n := range swapped {
			n.Value, n.Style = originals[i], styles[i]
		}
	}()

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(swapped) == 0 {
		return out, nil
	}
	text := string(out)
	var b strings.Builder
	for {
		i := strings.Index(text, marker)
		if i < 0 || i+len(marker)+6 > len(text) {
			break
		}
		r, err := strconv.ParseUint(text[i+len(marker):i+len(marker)+6], 16, 32)
		if err != nil {
			return nil, err
		}
		b.WriteString(text[:i])
		b.WriteRune(rune(r))
		text = text[i+len(marker)+6:]
	}
	b.WriteString(text)
	return []byte(b.String()), nil
}

// astral reports a character beyond the Basic Multilingual Plane.
func astral(r rune) bool { return r > 0xFFFF }

func joinComments(a, b string) string {
	if b == "" {
		return a
	}
	return a + "\n\n" + b
}

// inlineRules builds the rules of every set of the rule library in,
// written for Mihomo whatever the list was written in. Rule sets stay rule
// sets: Mihomo matches a large one in one lookup, the same rules written
// out one by one in as many.
func (c *Config) inlineRules(src Sources) error {
	m := lookup(c.root, "rule-providers")
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		name, value := m.Content[i].Value, m.Content[i+1]
		p := c.RuleProvider(name)
		if p == nil {
			continue
		}
		id, ok := p.Library()
		if !ok {
			return fmt.Errorf("规则集合「%s」写在配置里，需要先移入规则库", name)
		}
		set, err := src.RuleSet(id)
		if err != nil {
			return fmt.Errorf("规则集合「%s」%v", name, err)
		}
		m.Content[i+1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", LineComment: value.LineComment,
			Content: []*yaml.Node{scalar("type"), scalar("inline"), scalar("behavior"), scalar(set.Behavior),
				scalar("payload"), stringList(set.Entries)}}
	}
	return nil
}

func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func setKey(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			value.LineComment = m.Content[i+1].LineComment
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, scalar(key), value)
}

func stringList(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, len(items))}
	for i, item := range items {
		n.Content[i] = scalar(item)
	}
	return n
}

// Proxies read best as one flow mapping per line, name and type first.
var leadingKeys = []string{"name", "type", "server", "port"}

func proxyNode(p map[string]any) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle}
	keys := make([]string, 0, len(p))
	for k := range p {
		if !slices.Contains(leadingKeys, k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range append(slices.Clone(leadingKeys), keys...) {
		v, ok := p[k]
		if !ok {
			continue
		}
		var value yaml.Node
		if value.Encode(v) != nil {
			continue
		}
		m.Content = append(m.Content, scalar(k), &value)
	}
	return m
}

// ProxyYAML renders proxies for the panel to insert into `proxies`.
func ProxyYAML(proxies []map[string]any) []*yaml.Node {
	out := make([]*yaml.Node, len(proxies))
	for i, p := range proxies {
		out[i] = proxyNode(p)
	}
	return out
}
