package profile

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A config is read with its aliases and merge keys written out, as the panel
// does, so nothing else has to look through them. Only an edit of the text
// works on what is written, to leave alone what it does not change.

// spare starts the names of top-level keys that will never be settings, so
// that no later version of Mihomo gives them a meaning.
const spare = "x-"

// holders are the top-level keys that are no settings and only hold what
// aliases elsewhere name:
//
//	x-defaults: &auto {type: url-test, interval: 300}
//
// They are named with spare, or anything else as long as there are anchors in
// them. The value tells whether any alias names something in them.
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
	var settings, unknown []string
	for key, value := range tree.Pairs(root) {
		walk(key.Value, value)
		if tree.IsMerge(key) || known(key.Value) {
			settings = append(settings, key.Value)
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
	from(settings, true)
	// A key with anchors no alias names is one the config needs no more, and
	// so are those only such keys name. One with aliases of its own only
	// holds nothing for others.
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
	for _, key := range unknown {
		if _, done := out[key]; !done && strings.HasPrefix(key, spare) {
			out[key] = false
		}
	}
	return out
}

// unshared is a config with its aliases and merge keys written out, less the
// keys that were only there for those. One that no alias names stays, to be
// of use another time.
func unshared(root *yaml.Node) (*yaml.Node, error) {
	held, idle := holders(root), map[string]*yaml.Node{}
	rest := *root
	rest.Content = slices.Clone(root.Content)
	for i := 0; i < len(rest.Content); {
		key, value := rest.Content[i], rest.Content[i+1]
		used, holder := held[key.Value]
		if !holder {
			i += 2
			continue
		}
		alone, err := tree.Plain(value)
		if err != nil {
			return nil, err
		}
		if used || alone != value && value.Anchor == "" {
			// Nothing in it has a name any more.
			rest.Content = slices.Delete(rest.Content, i, i+2)
			continue
		}
		alone.Anchor = value.Anchor
		idle[key.Value], rest.Content[i+1] = alone, tree.NewMapping()
		i += 2
	}
	written, err := tree.Plain(&rest)
	if err != nil {
		return nil, err
	}
	out := *written
	out.Content = slices.Clone(written.Content)
	for i := 0; i+1 < len(out.Content); i += 2 {
		if value := idle[out.Content[i].Value]; value != nil {
			out.Content[i+1] = value
		}
	}
	return &out, nil
}

// defaults are the mappings that only groups merge, and those that only such
// mappings merge, by where they start.
func defaults(root *yaml.Node) map[page.Place]bool {
	groups := map[*yaml.Node]bool{}
	for _, g := range tree.Items(tree.Follow(tree.Lookup(root, "proxy-groups"))) {
		groups[g] = true
	}
	// by has who merges a mapping, nil for anyone who does something else.
	by := map[*yaml.Node][]*yaml.Node{}
	var walk func(n, merging *yaml.Node)
	walk = func(n, merging *yaml.Node) {
		if n.Kind == yaml.AliasNode {
			by[n.Alias] = append(by[n.Alias], merging)
		}
		for i, child := range n.Content {
			switch {
			case n.Kind == yaml.MappingNode && i%2 == 1 && tree.IsMerge(n.Content[i-1]):
				walk(child, n)
			case n.Kind == yaml.SequenceNode && merging != nil:
				walk(child, merging)
			default:
				walk(child, nil)
			}
		}
	}
	walk(root, nil)
	for found := true; found; {
		found = false
		for n, users := range by {
			if n.Kind != yaml.MappingNode || slices.ContainsFunc(users, func(u *yaml.Node) bool { return !groups[u] && by[u] == nil }) {
				delete(by, n)
				found = true
			}
		}
	}
	out := map[page.Place]bool{}
	for n := range by {
		out[page.PlaceOf(n, false)] = true
	}
	return out
}

// changed is a tree with the mappings at some places changed. They keep their
// names.
func changed(n *yaml.Node, at map[page.Place]bool, change func(*yaml.Node) (*yaml.Node, error)) (*yaml.Node, error) {
	if n.Kind == yaml.MappingNode && at[page.PlaceOf(n, false)] {
		out, err := change(n)
		if err != nil || out == n {
			return n, err
		}
		named := *out
		named.Anchor = n.Anchor
		return &named, nil
	}
	content := make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		var err error
		if content[i], err = changed(child, at, change); err != nil {
			return nil, err
		}
	}
	if slices.Equal(content, n.Content) {
		return n, nil
	}
	out := *n
	out.Content = content
	return &out, nil
}
