package page

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Changes are made to entries with their aliases and merge keys written out.
// Before a text is written, what still says what an anchor says is pointed at
// it again, so entries go on sharing what they share. The panel does the same,
// see web/src/lib/yaml/anchors.ts, but leaves the names that people gave, also
// when nothing uses them anymore.

// shares are the ways the entries of a text share things, by where these start.
type shares struct {
	aliases, merging map[Place]*yaml.Node
	anchors          map[Place]string
}

func sharesIn(root *yaml.Node) shares {
	s := shares{map[Place]*yaml.Node{}, map[Place]*yaml.Node{}, map[Place]string{}}
	var walk func(n *yaml.Node, key bool)
	walk = func(n *yaml.Node, key bool) {
		at := PlaceOf(n, key)
		if n.Anchor != "" {
			s.anchors[at] = n.Anchor
		}
		if n.Kind == yaml.AliasNode {
			s.aliases[at] = n
		}
		if tree.Merges(n) {
			s.merging[at] = n
		}
		for i, child := range n.Content {
			walk(child, n.Kind == yaml.MappingNode && i%2 == 0)
		}
	}
	walk(root, false)
	return s
}

// Fold is a tree made of the one a text says, with everything shared that can
// be, nil when nothing can. What is merged at the top is not merged again.
func Fold(written, now *yaml.Node) *yaml.Node {
	s := sharesIn(written)
	delete(s.merging, PlaceOf(written, false))
	if len(s.aliases)+len(s.merging) == 0 {
		return nil
	}
	f := folder{s, map[string]*yaml.Node{}, map[Place]bool{}, map[*yaml.Node]*yaml.Node{}}
	out := f.fold(now, false)
	if !f.alike(out, now) {
		return nil
	}
	return f.unnamed(out)
}

// unnamed is a tree without the names that no alias has any use for now.
func (f *folder) unnamed(root *yaml.Node) *yaml.Node {
	left := map[string]bool{}
	for _, alias := range f.aliases {
		left[alias.Value] = true
	}
	var look func(n *yaml.Node)
	look = func(n *yaml.Node) {
		if n.Kind == yaml.AliasNode {
			delete(left, n.Value)
		}
		for _, child := range n.Content {
			look(child)
		}
	}
	look(root)
	// changed has the nodes that are others now, for aliases to stand for these.
	changed := map[*yaml.Node]*yaml.Node{}
	var strip func(n *yaml.Node) *yaml.Node
	strip = func(n *yaml.Node) *yaml.Node {
		if is := changed[n.Alias]; is != nil {
			return pointed(n, is, n)
		}
		content := make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			content[i] = strip(child)
		}
		if !left[n.Anchor] && slices.Equal(content, n.Content) {
			return n
		}
		out := *n
		if out.Content = content; left[n.Anchor] {
			out.Anchor = ""
		}
		changed[n] = &out
		return &out
	}
	return strip(root)
}

type folder struct {
	shares
	// names has the nodes with an anchor in the new tree, as far as that goes.
	names map[string]*yaml.Node
	// named are the places that have their anchor again. What was copied from
	// there comes to the same place.
	named map[Place]bool
	// whole has trees with their aliases and merge keys written out.
	whole map[*yaml.Node]*yaml.Node
}

func (f *folder) plain(n *yaml.Node) *yaml.Node {
	out, ok := f.whole[n]
	if !ok {
		// All there is could be written out before, and what is new shares no
		// more.
		if out, _ = tree.Plain(n); out == nil {
			out = n
		}
		f.whole[n] = out
	}
	return out
}

// alike reports whether two trees come to the same.
func (f *folder) alike(a, b *yaml.Node) bool { return a == b || tree.Alike(f.plain(a), f.plain(b)) }

// fold is a node of the new tree with what is in it shared again.
func (f *folder) fold(n *yaml.Node, key bool) *yaml.Node {
	at := PlaceOf(n, key)
	if alias := f.aliases[at]; alias != nil {
		if is := f.names[alias.Value]; is != nil && f.alike(is, tree.Follow(n)) {
			return pointed(alias, is, n)
		}
	}
	if n.Kind == yaml.AliasNode {
		// Its name is gone, or stands for something else now.
		n = f.plain(n)
	}
	name := n.Anchor
	if name == "" && !f.named[at] {
		name = f.anchors[at]
	}
	if name != "" {
		// It stands for this node from here on, and for nothing else in it.
		f.named[at] = true
		delete(f.names, name)
	}
	out := n
	if n.Kind == yaml.MappingNode {
		out = f.merged(n, f.merging[at])
	}
	content := make([]*yaml.Node, len(out.Content))
	for i, child := range out.Content {
		content[i] = f.fold(child, out.Kind == yaml.MappingNode && i%2 == 0)
	}
	if name != out.Anchor || !slices.Equal(content, out.Content) {
		changed := *out
		changed.Anchor, changed.Content = name, content
		out = &changed
	}
	if name != "" && f.names[name] == nil {
		// Nothing in it has taken the name over.
		f.names[name] = out
	}
	return out
}

// pointed is an alias of a node, in the place of another.
func pointed(alias, is, was *yaml.Node) *yaml.Node {
	out := *alias
	out.Alias, out.HeadComment, out.LineComment, out.FootComment = is, was.HeadComment, was.LineComment, was.FootComment
	return &out
}

// merged is a mapping with the merge keys it had in the text, less what these
// give. It is written out when what they name is gone or no mapping, or gives
// what it does not have anymore.
func (f *folder) merged(n, text *yaml.Node) *yaml.Node {
	if text == nil {
		return n
	}
	n = f.plain(n)
	out := *n
	out.Content = slices.Clone(n.Content)
	for key, value := range tree.Pairs(text) {
		if tree.IsMerge(key) {
			unsaid(&out, tree.SaidOf(key, value))
		}
	}
	given := map[string]bool{}
	for was, key := range text.Content {
		if was%2 != 0 || !tree.IsMerge(key) {
			continue
		}
		again := f.pointers(text.Content[was+1])
		if again == nil || !tree.CanMerge(again) {
			return n
		}
		// It goes where the first entry is that it gives, and stays ahead of
		// those that were behind it.
		at := len(out.Content)
		for i := was + 2; i < len(text.Content); i += 2 {
			if i := tree.Index(&out, text.Content[i].Value); i >= 0 {
				at = min(at, i)
			}
		}
		// Mappings that come first win.
		for _, m := range tree.Merged(again) {
			for name, value := range tree.Pairs(f.plain(tree.Follow(m))) {
				if given[name.Value] {
					continue
				}
				given[name.Value] = true
				i := tree.Index(&out, name.Value)
				if i < 0 {
					return n
				}
				if tree.Index(text, name.Value) >= 0 {
					continue
				}
				at = min(at, i)
				// One with something of its own to say stays.
				if now := out.Content[i+1]; comment.Of(out.Content[i])+comment.Of(now) == "" && f.alike(value, now) {
					out.Content = slices.Delete(out.Content, i, i+2)
				}
			}
		}
		out.Content = slices.Insert(out.Content, at, key, again)
	}
	return &out
}

// pointers is the value of a merge key with aliases of what there is now, nil
// when one of them is gone, or none has anything left to give.
func (f *folder) pointers(value *yaml.Node) *yaml.Node {
	switch value.Kind {
	case yaml.AliasNode:
		is := f.names[value.Value]
		if is == nil || f.emptied(value) {
			return nil
		}
		return pointed(value, is, value)
	case yaml.SequenceNode:
		out := *value
		out.Content = slices.DeleteFunc(slices.Clone(value.Content), f.emptied)
		if len(out.Content) == 0 && len(value.Content) > 0 {
			return nil
		}
		for i, item := range out.Content {
			if out.Content[i] = f.pointers(item); out.Content[i] == nil {
				return nil
			}
		}
		return &out
	}
	return value
}

// emptied reports an alias of something that had entries, and has none left.
func (f *folder) emptied(alias *yaml.Node) bool {
	is := f.names[alias.Value]
	return alias.Kind == yaml.AliasNode && is != nil && len(is.Content) == 0 && len(alias.Alias.Content) > 0
}

// unsaid takes the comment about a merge key back from the entry that got it
// when the key was written out.
func unsaid(n *yaml.Node, said string) bool {
	if said == "" {
		return false
	}
	for _, comment := range []*string{&n.HeadComment, &n.FootComment} {
		if before, after, ok := strings.Cut(*comment, said); ok {
			*comment = before + after
			return true
		}
	}
	for i, child := range n.Content {
		if tree.IsMerge(child) || i > 0 && tree.IsMerge(n.Content[i-1]) {
			continue
		}
		copied := *child
		copied.Content = slices.Clone(child.Content)
		if unsaid(&copied, said) {
			n.Content[i] = &copied
			return true
		}
	}
	return false
}
