package profile

import (
	"slices"

	"go.yaml.in/yaml/v3"
)

// Entries may share what they say through anchors (&a, *a) and merge keys
// (<<). A config is read with all of them written out, as the panel does, so
// nothing else has to look through them. Only an edit of the text works on
// what is written, to leave alone what it does not change.

// room is how many nodes aliases may add to a config, against alias bombs.
// The panel allows as many.
const room = 1 << 18

// follow is the node an alias stands for, or the node itself.
func follow(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

func isMerge(key *yaml.Node) bool {
	return key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge"
}

// merges reports whether a mapping merges others into itself.
func merges(m *yaml.Node) bool {
	for key := range pairs(m) {
		if isMerge(key) {
			return true
		}
	}
	return false
}

// merged are the mappings a merge key names, or whatever is there instead.
func merged(value *yaml.Node) []*yaml.Node {
	if list := follow(value); list.Kind == yaml.SequenceNode {
		return list.Content
	}
	return []*yaml.Node{value}
}

// plain is a tree with its aliases and merge keys written out: the tree
// itself when it has none, a copy otherwise.
func plain(n *yaml.Node) (*yaml.Node, error) {
	var shares func(n *yaml.Node) bool
	shares = func(n *yaml.Node) bool {
		return n.Kind == yaml.AliasNode || isMerge(n) || slices.ContainsFunc(n.Content, shares)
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
		uncomment(out)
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
	for key := range pairs(n) {
		taken[key.Value] = true
	}
	for key, value := range pairs(n) {
		if !isMerge(key) {
			if err := add(key, value); err != nil {
				return nil, err
			}
			continue
		}
		for _, from := range merged(value) {
			from, err := w.copy(from)
			if err != nil {
				return nil, err
			}
			for key, value := range pairs(from) {
				if !taken[key.Value] {
					taken[key.Value] = true
					out.Content = append(out.Content, key, value)
				}
			}
		}
	}
	return &out, nil
}

// holders are the top-level keys that are no settings and only hold what
// aliases elsewhere name:
//
//	defaults: &auto {type: url-test, interval: 300}
//
// The value tells whether any alias names something in them.
func holders(root *yaml.Node) map[string]bool {
	home := map[*yaml.Node]string{}
	names := map[string][]*yaml.Node{}
	var walk func(key string, n *yaml.Node)
	walk = func(key string, n *yaml.Node) {
		if n.Anchor != "" {
			home[n] = key
		}
		if n.Kind == yaml.AliasNode {
			names[key] = append(names[key], n.Alias)
		}
		for _, child := range n.Content {
			walk(key, child)
		}
	}
	var known, unknown []string
	for key, value := range pairs(root) {
		walk(key.Value, value)
		if isMerge(key) || configSettings.at(key.Value) != nil {
			known = append(known, key.Value)
		} else {
			unknown = append(unknown, key.Value)
		}
	}
	out := map[string]bool{}
	from := func(queue []string, used bool) {
		for ; len(queue) > 0; queue = queue[1:] {
			for _, n := range names[queue[0]] {
				key, ok := home[n]
				if _, done := out[key]; ok && !done && slices.Contains(unknown, key) {
					out[key] = used
					queue = append(queue, key)
				}
			}
		}
	}
	from(known, true)
	// A key with anchors no alias names is one the config needs no more, and
	// so are those only such keys name. One with aliases of its own only is
	// a setting.
	named := map[string]bool{}
	for _, list := range names {
		for _, n := range list {
			named[home[n]] = true
		}
	}
	var idle []string
	for _, key := range home {
		if slices.Contains(unknown, key) && !named[key] && !slices.Contains(idle, key) {
			idle = append(idle, key)
			out[key] = false
		}
	}
	from(idle, false)
	return out
}
