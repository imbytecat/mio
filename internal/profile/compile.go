package profile

import (
	"bytes"
	"errors"
	"fmt"
	"math"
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
// Mio's copies.
//
// Devices read the file, people do not: it is JSON on one line, without a
// comment, which Mihomo reads as the YAML it also is. Every YAML parser
// reads JSON alike, where plain YAML leaves room for doubt, such as
// whether no is a word. Readable lays the same content out as YAML for
// people instead.
//
// It rewrites this Config's node tree, so compile a fresh Parse.
func (c *Config) Compile(src Sources, readable bool) ([]byte, error) {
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
	if !readable {
		return minified(c.root)
	}
	uncomment(c.doc)
	out, err := encode(c.doc)
	if err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	return out, nil
}

// uncomment drops every comment of a tree.
func uncomment(n *yaml.Node) {
	n.HeadComment, n.LineComment, n.FootComment = "", "", ""
	for _, child := range n.Content {
		uncomment(child)
	}
}

// minified writes a tree as JSON on one line.
func minified(n *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	if err := writeJSON(&b, n); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeJSON(b *bytes.Buffer, n *yaml.Node) error {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.MappingNode:
		b.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				b.WriteByte(',')
			}
			k := n.Content[i]
			if k.Kind == yaml.AliasNode && k.Alias != nil {
				k = k.Alias
			}
			if k.Kind != yaml.ScalarNode {
				return fmt.Errorf("第 %d 行：键只能是文本", k.Line)
			}
			writeString(b, k.Value)
			b.WriteByte(':')
			if err := writeJSON(b, n.Content[i+1]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case yaml.SequenceNode:
		b.WriteByte('[')
		for i, item := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, item); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case yaml.ScalarNode:
		return writeScalar(b, n)
	default:
		return fmt.Errorf("第 %d 行无法写出", n.Line)
	}
	return nil
}

// writeScalar writes a value as Mihomo reads it: numbers in decimal, a
// float with a point, everything that is not a number, a bool or null as
// a string.
func writeScalar(b *bytes.Buffer, n *yaml.Node) error {
	tag := n.ShortTag()
	switch tag {
	case "!!null":
		b.WriteString("null")
		return nil
	case "!!bool", "!!int", "!!float":
	default:
		writeString(b, n.Value)
		return nil
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return fmt.Errorf("第 %d 行的「%s」无法读取", n.Line, n.Value)
	}
	switch x := v.(type) {
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case uint64:
		b.WriteString(strconv.FormatUint(x, 10))
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return fmt.Errorf("第 %d 行的「%s」不是有限的数", n.Line, n.Value)
		}
		// Without exponent: YAML 1.1 parsers read 1e+21 as a string.
		f := strconv.FormatFloat(x, 'f', -1, 64)
		if tag == "!!float" && !strings.Contains(f, ".") {
			f += ".0"
		}
		b.WriteString(f)
	default:
		writeString(b, n.Value)
	}
	return nil
}

// writeString writes a JSON string. Beyond what JSON escapes, it escapes
// what YAML does not allow unescaped and what YAML 1.1 parsers take for a
// line break, so every parser reads the same text.
func writeString(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20, r >= 0x7f && r < 0xa0, r == 0x2028, r == 0x2029, r == 0xfeff, r == 0xfffe, r == 0xffff:
			b.WriteString(`\u`)
			b.WriteByte(hex[r>>12&0xf])
			b.WriteByte(hex[r>>8&0xf])
			b.WriteByte(hex[r>>4&0xf])
			b.WriteByte(hex[r&0xf])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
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
		name := m.Content[i].Value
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
		m.Content[i+1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map",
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
