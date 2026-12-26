package tree

import (
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
)

// Entries may share what they say through anchors (&a, *a) and merge keys
// (<<). Plain writes all of them out, so that nothing else has to look through
// them.

// room is how many nodes aliases may add to a config, against alias bombs.
// The panel allows as many.
const room = 1 << 18

// Follow is the node an alias stands for, or the node itself.
func Follow(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// IsMerge reports a merge key.
func IsMerge(key *yaml.Node) bool {
	return key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge"
}

// Merges reports whether a mapping merges others into itself.
func Merges(m *yaml.Node) bool {
	for key := range Pairs(m) {
		if IsMerge(key) {
			return true
		}
	}
	return false
}

// Merged are the mappings a merge key names, or whatever is there instead.
func Merged(value *yaml.Node) []*yaml.Node {
	if list := Follow(value); list.Kind == yaml.SequenceNode {
		return list.Content
	}
	return []*yaml.Node{value}
}

// CanMerge reports whether something can be the value of a merge key: a mapping
// or several.
func CanMerge(value *yaml.Node) bool {
	return !slices.ContainsFunc(Merged(value), func(from *yaml.Node) bool { return Mapping(Follow(from)) == nil })
}

// Plain is a tree with its aliases and merge keys written out: the tree
// itself when it has none, a copy otherwise.
func Plain(n *yaml.Node) (*yaml.Node, error) {
	var shares func(n *yaml.Node) bool
	shares = func(n *yaml.Node) bool {
		return n.Kind == yaml.AliasNode || IsMerge(n) || slices.ContainsFunc(n.Content, shares)
	}
	if !shares(n) {
		return n, nil
	}
	w := aliasWriter{left: size(n) + room, inside: map[*yaml.Node]bool{}}
	return w.copy(n)
}

// size counts the nodes of a tree, aliases as one.
func size(n *yaml.Node) int {
	total := 1
	for _, child := range n.Content {
		total += size(child)
	}
	return total
}

type aliasWriter struct {
	// left is how many more nodes the copy may have.
	left int
	// inside holds what the aliases around the current node stand for.
	inside map[*yaml.Node]bool
}

func (w *aliasWriter) copy(n *yaml.Node) (*yaml.Node, error) {
	if w.left--; w.left < 0 {
		return nil, &SyntaxError{0, "锚点（&）展开后超出大小限制"}
	}
	if n.Kind == yaml.AliasNode {
		if w.inside[n.Alias] {
			return nil, &SyntaxError{n.Line, "锚点「" + n.Value + "」引用了自身"}
		}
		w.inside[n.Alias] = true
		defer delete(w.inside, n.Alias)
		out, err := w.copy(n.Alias)
		if err != nil {
			return nil, err
		}
		// Comments explain what is shared where it is written.
		comment.Drop(out)
		out.HeadComment, out.LineComment, out.FootComment = n.HeadComment, n.LineComment, n.FootComment
		out.Line, out.Column = n.Line, n.Column
		return out, nil
	}
	out := *n
	out.Anchor, out.Content = "", nil
	add := func(nodes ...*yaml.Node) error {
		for _, n := range nodes {
			copied, err := w.copy(n)
			if err != nil {
				return err
			}
			out.Content = append(out.Content, copied)
		}
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return &out, add(n.Content...)
	}
	// A mapping's own keys win over merged ones, and earlier merges over
	// later ones.
	taken := map[string]bool{}
	for key := range Pairs(n) {
		taken[key.Value] = true
	}
	// What is said about a merge key stands above what it gives.
	said := ""
	say := func(at int) {
		if at < len(out.Content) {
			out.Content[at].HeadComment = said + out.Content[at].HeadComment
			said = ""
		}
	}
	for key, value := range Pairs(n) {
		at := len(out.Content)
		if !IsMerge(key) {
			if err := add(key, value); err != nil {
				return nil, err
			}
			say(at)
			continue
		}
		said += SaidOf(key, value)
		for _, from := range Merged(value) {
			from, err := w.copy(from)
			if err != nil {
				return nil, err
			}
			for key, value := range Pairs(from) {
				if !taken[key.Value] {
					taken[key.Value] = true
					out.Content = append(out.Content, key, value)
				}
			}
		}
		say(at)
	}
	out.FootComment = said + out.FootComment
	return &out, nil
}

// SaidOf is what is said about a merge key.
func SaidOf(key, value *yaml.Node) string {
	about := *value
	if value.Kind == yaml.MappingNode {
		// What is in it keeps its own.
		about.Content = nil
	}
	_, own := comment.Apart(key.HeadComment)
	return own + comment.Lines(key.LineComment) + comment.Of(&about)
}
