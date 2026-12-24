package profile

import (
	"bytes"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// pairs are the keys and values of a mapping; anything else has none.
func pairs(m *yaml.Node) iter.Seq2[*yaml.Node, *yaml.Node] {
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

// lookup finds the value of a key of a mapping; nil when there is none.
func lookup(m *yaml.Node, key string) *yaml.Node {
	for k, v := range pairs(m) {
		if k.Value == key {
			return v
		}
	}
	return nil
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func isNull(n *yaml.Node) bool {
	return n == nil || n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// mapping is the node when it is one, and nil otherwise.
func mapping(n *yaml.Node) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	return n
}

func blockMapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"} }

// without is a mapping less the keys to drop.
func without(m *yaml.Node, drop func(key string) bool) *yaml.Node {
	out := *m
	out.Content = nil
	for key, value := range pairs(m) {
		if !drop(key.Value) {
			out.Content = append(out.Content, key, value)
		}
	}
	return &out
}

// clone copies a tree that has no aliases.
func clone(n *yaml.Node) *yaml.Node {
	out := *n
	out.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		out.Content[i] = clone(child)
	}
	return &out
}

// uncomment drops every comment of a tree.
func uncomment(n *yaml.Node) {
	n.HeadComment, n.LineComment, n.FootComment = "", "", ""
	for _, child := range n.Content {
		uncomment(child)
	}
}

// layout is how a config is written, for what Mio writes to look like the
// rest of it.
type layout struct {
	indent int
	// compact lists start at the column of the key above them.
	compact bool
	// padded brackets have spaces inside: { a: 1 } rather than {a: 1}.
	padded bool
}

// encode writes a document as YAML.
func encode(doc *yaml.Node) ([]byte, error) { return layout{indent: 2}.encode(doc) }

func (l layout) encode(doc *yaml.Node) ([]byte, error) {
	defer unfold(doc)()
	if !l.padded {
		return l.write(doc)
	}
	// The encoder has no such option. Whatever is in brackets is written
	// apart, and a word stands in for it.
	word := absent(doc, "MioFlow")
	var swaps []string
	var swap func(n *yaml.Node) *yaml.Node
	swap = func(n *yaml.Node) *yaml.Node {
		out := *n
		if n.Style&yaml.FlowStyle != 0 && len(n.Content) > 0 {
			text := l.inline(n)
			swaps = append(swaps, fmt.Sprintf("%s%06d", word, len(swaps)/2), text)
			out.Kind, out.Tag, out.Style, out.Content, out.Value = yaml.ScalarNode, "!!str", 0, nil, swaps[len(swaps)-2]
			return &out
		}
		out.Content = make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			out.Content[i] = swap(child)
		}
		return &out
	}
	out, err := l.write(swap(doc))
	return []byte(strings.NewReplacer(swaps...).Replace(string(out))), err
}

// inline writes a node on one line, with its brackets padded.
func (l layout) inline(n *yaml.Node) string {
	parts := make([]string, len(n.Content))
	for i, child := range n.Content {
		parts[i] = l.inline(child)
		if child.Anchor != "" && len(child.Content) > 0 {
			parts[i] = "&" + child.Anchor + " " + parts[i]
		}
	}
	switch {
	case len(parts) == 0:
		// As the encoder writes it between brackets.
		out, _ := l.write(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{
			{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Content: []*yaml.Node{n}}}})
		text := strings.TrimSpace(string(out))
		return strings.TrimSuffix(strings.TrimPrefix(text, "["), "]")
	case n.Kind == yaml.SequenceNode:
		return "[ " + strings.Join(parts, ", ") + " ]"
	}
	entries := make([]string, 0, len(parts)/2)
	for i := 0; i+1 < len(parts); i += 2 {
		entries = append(entries, parts[i]+": "+parts[i+1])
	}
	return "{ " + strings.Join(entries, ", ") + " }"
}

// absent is a word that occurs nowhere in a document, word or a longer one.
func absent(doc *yaml.Node, word string) string {
	var has func(n *yaml.Node) bool
	has = func(n *yaml.Node) bool {
		return strings.Contains(n.Value, word) || strings.Contains(n.HeadComment, word) ||
			strings.Contains(n.LineComment, word) || strings.Contains(n.FootComment, word) || slices.ContainsFunc(n.Content, has)
	}
	for has(doc) {
		word += "x"
	}
	return word
}

// Addresses may be written without quotes, also in brackets.
var address = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[^\s,\[\]{}#"'\\]*[^\s,\[\]{}#"'\\:]$`)

// write runs the encoder, which is overcautious in two ways. It escapes
// every character beyond the Basic Multilingual Plane, emoji above all, as
// in "\U0001F1ED\U0001F1F0 HK", and it quotes addresses in brackets. Both
// are swapped for words to encode, then swapped back, so they are written
// as they are. And it makes an empty text of a missing value in brackets,
// as in {TLS: }, which is spelled out for it.
func (l layout) write(doc *yaml.Node) ([]byte, error) {
	word := absent(doc, "MioText")
	type original struct {
		n     *yaml.Node
		value string
		style yaml.Style
	}
	var changed []original
	var swaps []string
	standIn := map[string]string{}
	swap := func(text string) string {
		if _, ok := standIn[text]; !ok {
			// Of one length, so none is the start of another.
			standIn[text] = fmt.Sprintf("%s%06d", word, len(standIn))
			swaps = append(swaps, standIn[text], text)
		}
		return standIn[text]
	}
	var walk func(n *yaml.Node, inline bool)
	walk = func(n *yaml.Node, inline bool) {
		if n.Kind == yaml.ScalarNode {
			before := original{n, n.Value, n.Style}
			switch {
			case inline && isNull(n) && n.Value == "":
				n.Value = "null"
			case inline && n.Style == 0 && address.MatchString(n.Value):
				n.Value = swap(n.Value)
			case strings.ContainsFunc(n.Value, astral):
				// Double quotes may be only there to escape them: the
				// encoder decides again, and can no longer take any such
				// scalar for another type.
				if n.Style == yaml.DoubleQuotedStyle {
					n.Style = 0
				}
				var b strings.Builder
				for _, r := range n.Value {
					if astral(r) {
						b.WriteString(swap(string(r)))
					} else {
						b.WriteRune(r)
					}
				}
				n.Value = b.String()
			default:
				return
			}
			changed = append(changed, before)
		}
		for _, child := range n.Content {
			walk(child, inline || n.Style&yaml.FlowStyle != 0)
		}
	}
	walk(doc, false)
	defer func() {
		for _, o := range changed {
			o.n.Value, o.n.Style = o.value, o.style
		}
	}()

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(l.indent)
	if l.compact {
		enc.CompactSeqIndent()
	}
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if len(swaps) == 0 {
		return buf.Bytes(), nil
	}
	return []byte(strings.NewReplacer(swaps...).Replace(buf.String())), nil
}

// unfold has every [] and {} with comments inside written with a line for
// each entry, as the encoder would leave no valid YAML otherwise. It returns
// what puts the tree back.
func unfold(root *yaml.Node) (restore func()) {
	type original struct {
		n    *yaml.Node
		kept yaml.Node
	}
	var changed []original
	change := func(n *yaml.Node) *yaml.Node {
		changed = append(changed, original{n, *n})
		return n
	}
	var walk func(n, key *yaml.Node) (commented bool)
	walk = func(n, key *yaml.Node) bool {
		inside := false
		for i, child := range n.Content {
			var key *yaml.Node
			if n.Kind == yaml.MappingNode && i%2 == 1 {
				key = n.Content[i-1]
			}
			inside = walk(child, key) || inside
		}
		if inside && n.Style&yaml.FlowStyle != 0 {
			change(n).Style &^= yaml.FlowStyle
			// The comment behind it has to go somewhere else.
			if key == nil {
				n.HeadComment = strings.Trim(n.HeadComment+"\n"+n.LineComment, "\n")
			} else if n.LineComment != "" {
				change(key).LineComment = n.LineComment
			}
			n.LineComment = ""
		}
		return inside || n.HeadComment != "" || n.LineComment != "" || n.FootComment != ""
	}
	walk(root, nil)
	return func() {
		for _, o := range slices.Backward(changed) {
			*o.n = o.kept
		}
	}
}

// astral reports a character beyond the Basic Multilingual Plane.
func astral(r rune) bool { return r > 0xFFFF }

// Words and numbers YAML 1.1 reads as something else than text, which YAML
// 1.2 and so the encoder do not quote: a node named NO, or 1:20. Clients
// use parsers of both.
var ambiguous = regexp.MustCompile(`^(?i:y|n|yes|no|on|off)$|^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?$`)

func scalar(v string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
	if ambiguous.MatchString(v) {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

func setKey(m *yaml.Node, key string, value *yaml.Node) {
	if i := keyIndex(m, key); i >= 0 {
		m.Content[i+1] = value
		return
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
