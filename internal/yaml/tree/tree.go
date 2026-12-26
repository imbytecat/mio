// Package tree reads YAML trees, takes them apart, puts them together and writes
// them. What a tree says is all that counts here; how the text it comes from
// looks is up to package page.
package tree

import (
	"iter"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Pairs are the keys and values of a mapping; anything else has none.
func Pairs(m *yaml.Node) iter.Seq2[*yaml.Node, *yaml.Node] {
	return func(yield func(key, value *yaml.Node) bool) {
		if m == nil || m.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !yield(m.Content[i], m.Content[i+1]) {
				return
			}
		}
	}
}

// Lookup finds the value of a key of a mapping; nil when there is none.
func Lookup(m *yaml.Node, key string) *yaml.Node {
	for k, v := range Pairs(m) {
		if k.Value == key {
			return v
		}
	}
	return nil
}

// Index is where a key of a mapping is among its nodes, -1 without one.
func Index(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// IsNull reports a value that says nothing, or none at all.
func IsNull(n *yaml.Node) bool {
	return n == nil || n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

// Mapping is the node when it is one, and nil otherwise.
func Mapping(n *yaml.Node) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	return n
}

// NewMapping is a mapping without entries, for some on lines of their own.
func NewMapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

// Set gives a key of a mapping a value, at its end when it has none.
func Set(m *yaml.Node, key string, value *yaml.Node) {
	if i := Index(m, key); i >= 0 {
		m.Content[i+1] = value
		return
	}
	m.Content = append(m.Content, Text(key), value)
}

// Without is a mapping less the keys to drop.
func Without(m *yaml.Node, drop func(key string) bool) *yaml.Node {
	out := *m
	out.Content = nil
	for key, value := range Pairs(m) {
		if !drop(key.Value) {
			out.Content = append(out.Content, key, value)
		}
	}
	return &out
}

// Clone copies a tree that has no aliases.
func Clone(n *yaml.Node) *yaml.Node {
	out := *n
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		out.Content[i] = Clone(child)
	}
	return &out
}

// TextStyle is that of values which start below a | or >.
const TextStyle = yaml.LiteralStyle | yaml.FoldedStyle

// Bracketed is a copy of a tree that goes on one line.
func Bracketed(n *yaml.Node) *yaml.Node {
	out := *n
	if out.Style &^= TextStyle; len(n.Content) > 0 {
		out.Style |= yaml.FlowStyle
	}
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		out.Content[i] = Bracketed(child)
	}
	return &out
}

// Items are the entries of a list. A single value stands for a list of one.
func Items(n *yaml.Node) []*yaml.Node {
	if IsNull(n) {
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		return []*yaml.Node{n}
	}
	return n.Content
}

// Heads are the nodes the entries of a list or a mapping have their comments
// on.
func Heads(n *yaml.Node) []*yaml.Node {
	if n.Kind != yaml.MappingNode {
		return n.Content
	}
	out := make([]*yaml.Node, 0, len(n.Content)/2)
	for key := range Pairs(n) {
		out = append(out, key)
	}
	return out
}

// Text is a text as YAML has it, whatever it reads like.
func Text(v string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
	if ambiguous(v) {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

// Texts is a list of texts.
func Texts(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, len(items))}
	for i, item := range items {
		n.Content[i] = Text(item)
	}
	return n
}

// sexagesimal is a number to the base of 60, such as 1:20.
var sexagesimal = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?$`)

// ambiguous reports what YAML 1.1 reads as something else than text, but YAML
// 1.2 and so the encoder do not quote: a node named NO, or 1:20. The apps
// around Mihomo have parsers of both.
func ambiguous(v string) bool {
	switch strings.ToLower(v) {
	case "y", "n", "yes", "no", "on", "off":
		return true
	}
	// Long lists have hardly any colons, and take long to match.
	return strings.Contains(v, ":") && sexagesimal.MatchString(v)
}

// Alike reports whether two trees say the same, in whatever order the keys of
// mappings are.
func Alike(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.ShortTag() != b.ShortTag() || a.Value != b.Value && !IsNull(a) || len(a.Content) != len(b.Content) {
		return false
	}
	if a.Kind != yaml.MappingNode {
		return slices.EqualFunc(a.Content, b.Content, Alike)
	}
	for i := 0; i+1 < len(a.Content); i += 2 {
		at := i
		if b.Content[i].Value != a.Content[i].Value {
			at = Index(b, a.Content[i].Value)
		}
		if at < 0 || !Alike(a.Content[i+1], b.Content[at+1]) {
			return false
		}
	}
	return true
}
