package page

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Texts whose entries share a lot come back as they were when nothing changes.
// After any change they say what the tree says, still sharing what they can.
func TestFoldRandom(t *testing.T) {
	folded := 0
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 9))
		// What is merged into the config itself stays written out.
		s, sections := &sharer{r, map[string]*yaml.Node{}}, tree.NewMapping()
		for i := range 4 {
			sections.Content = append(sections.Content, tree.Text(fmt.Sprintf("s%d", i)), s.node(3))
		}
		raw, err := tree.Encode(sections)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		p, root := openPage(t, text)
		now, err := tree.Plain(root)
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, text)
		}
		if now == root {
			continue
		}
		fold := func(now *yaml.Node) string {
			t.Helper()
			again := Fold(root, now)
			if again == nil {
				t.Fatalf("seed %d: nothing is shared\n%s", seed, text)
			}
			out, err := p.Write(again)
			if err != nil {
				t.Fatalf("seed %d: %v\n%s", seed, err, text)
			}
			return string(out)
		}
		if same := fold(now); same != text {
			t.Fatalf("seed %d: without a change\n%s\n-----\n%s", seed, text, same)
		}
		changed := changedAtRandom(r, now)
		out := fold(changed)
		_, back := openPage(t, out)
		if says, err := tree.Plain(back); err != nil || !tree.Alike(says, changed) {
			t.Fatalf("seed %d: says something else, %v\n%s\n-----\n%s", seed, err, text, out)
		}
		folded++
	}
	if folded < 2000 {
		t.Errorf("only %d of the texts share anything", folded)
	}
}

// sharer makes up trees whose entries share a lot. Names is what has each name
// so far.
type sharer struct {
	*rand.Rand
	names map[string]*yaml.Node
}

// alias stands for something that has a name, or is nil when nothing fits.
func (s *sharer) alias(fits func(name string, n *yaml.Node) bool) *yaml.Node {
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(s.names)), func(name string) bool { return !fits(name, s.names[name]) })
	if len(names) == 0 {
		return nil
	}
	name := names[s.IntN(len(names))]
	return &yaml.Node{Kind: yaml.AliasNode, Value: name, Alias: s.names[name]}
}

// named is something made up, with a name every other time. Names are given
// again and again, inside of what has them too.
func (s *sharer) named(made func() *yaml.Node) *yaml.Node {
	if once(s.Rand, 2) {
		return made()
	}
	name := string("abcd"[s.IntN(4)])
	delete(s.names, name)
	n := made()
	if n.Anchor = name; s.names[name] == nil {
		s.names[name] = n
	}
	return n
}

func (s *sharer) node(depth int) *yaml.Node {
	if once(s.Rand, 3) {
		if alias := s.alias(func(string, *yaml.Node) bool { return true }); alias != nil {
			return alias
		}
	}
	return s.named(func() *yaml.Node {
		switch {
		case depth <= 0 || once(s.Rand, 3):
			return tree.Text(fmt.Sprintf("v%d", s.IntN(20)))
		case once(s.Rand, 2):
			return s.mapping(depth)
		}
		list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for range 1 + s.IntN(3) {
			list.Content = append(list.Content, s.node(depth-1))
		}
		return s.styled(list)
	})
}

func (s *sharer) mapping(depth int) *yaml.Node {
	out := tree.NewMapping()
	before := maps.Clone(s.names)
	keys := s.Perm(5)[:1+s.IntN(4)]
	merge := s.IntN(2 * len(keys))
	for i, key := range keys {
		if i == merge {
			out.Content = append(out.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<"}, s.merged(depth, before))
		}
		out.Content = append(out.Content, tree.Text(fmt.Sprintf("k%d", key)), s.node(depth-1))
	}
	return s.styled(out)
}

// merged is the value of a merge key: something that had its name before the
// mapping started, mappings of its own, or both.
func (s *sharer) merged(depth int, before map[string]*yaml.Node) *yaml.Node {
	alias := s.alias(func(name string, n *yaml.Node) bool { return before[name] == n && tree.CanMerge(n) })
	own := func() *yaml.Node {
		return s.named(func() *yaml.Node { return s.mapping(max(depth-1, 0)) })
	}
	switch {
	case alias == nil:
		return own()
	case once(s.Rand, 3) && alias.Alias.Kind == yaml.MappingNode:
		return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Content: []*yaml.Node{alias, own()}}
	}
	return alias
}

// styled is a list or mapping in brackets now and then.
func (s *sharer) styled(n *yaml.Node) *yaml.Node {
	if once(s.Rand, 4) {
		n.Style = yaml.FlowStyle
	}
	return n
}
