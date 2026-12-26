package page

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The panel goes by the same cases, see web/src/lib/yaml/edits.test.ts.
func TestEdits(t *testing.T) {
	data, err := os.ReadFile("testdata/edits.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range strings.Split(string(data), "\n== ")[1:] {
		name, c, _ := strings.Cut(c, "\n")
		t.Run(name, func(t *testing.T) {
			text, rest, _ := strings.Cut("\n"+c, "\n-- ")
			text = strings.TrimPrefix(text, "\n") + "\n"
			p, root := openPage(t, text)
			now, err := tree.Plain(root)
			if err != nil {
				t.Fatal(err)
			}
			now = tree.Clone(now)
			for more := true; more; {
				edit, after, _ := strings.Cut(rest, "\n")
				change(t, now, edit)
				rest, more = strings.CutPrefix(after, "-- ")
			}
			if again := Fold(root, now); again != nil {
				now = again
			}
			// A blank line parts the cases.
			compare(t, written(t, p, now), strings.TrimSuffix(rest+"\n", "\n\n")+"\n")
		})
	}
}

// change does one of the edits of a case.
func change(t *testing.T, root *yaml.Node, edit string) {
	t.Helper()
	kind, rest, _ := strings.Cut(edit, " ")
	path, rest, _ := strings.Cut(rest, " ")
	word := func() string {
		w, after, _ := strings.Cut(rest, " ")
		rest = after
		return w
	}
	number := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			t.Fatalf("%s: %v", edit, err)
		}
		return n
	}
	// in is what a path leads to, step how many nodes its entries have.
	in := func(path string) (n *yaml.Node, step int) {
		n = root
		for key := range strings.SplitSeq(strings.Trim(path, "."), ".") {
			if n.Kind == yaml.MappingNode && key != "" {
				n = tree.Lookup(n, key)
			} else if key != "" {
				n = n.Content[number(key)]
			}
		}
		if n.Kind == yaml.MappingNode {
			return n, 2
		}
		return n, 1
	}
	// at is the list or mapping an entry is in, and where its nodes are.
	at := func(path string) (n *yaml.Node, i, step int) {
		i = strings.LastIndex(path, ".")
		n, step = in(path[:max(i, 0)])
		if step == 2 {
			return n, tree.Index(n, path[i+1:]), 2
		}
		return n, number(path[i+1:]), 1
	}
	value := func() *yaml.Node {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(rest), &doc); err != nil {
			t.Fatalf("%s: %v", edit, err)
		}
		return fresh(doc.Content[0])
	}
	switch kind {
	case "remove":
		n, i, step := at(path)
		n.Content = slices.Delete(n.Content, i, i+step)
	case "move":
		n, i, step := at(path)
		entry := slices.Clone(n.Content[i : i+step])
		n.Content = slices.Delete(n.Content, i, i+step)
		word()
		to, step := in(word())
		to.Content = slices.Insert(to.Content, number(rest)*step, entry...)
	case "add":
		n, step := in(path)
		i, entry := number(word())*step, value()
		if step == 2 {
			n.Content = slices.Insert(n.Content, i, entry.Content...)
		} else {
			n.Content = slices.Insert(n.Content, i, entry)
		}
	case "set":
		n, i, step := at(path)
		was, now := n.Content[i+step-1], value()
		if step == 1 {
			InPlaceOf(was, now)
		}
		now.LineComment, now.FootComment = was.LineComment, was.FootComment
		if now.FootComment != "" && now.Kind != yaml.ScalarNode {
			now.FootComment, now.Style = comment.Aligned(now.FootComment), 0
		}
		n.Content[i+step-1] = now
	case "group":
		n, i, _ := at(path)
		to := i + number(word())
		group := tree.NewMapping()
		group.Content = []*yaml.Node{tree.Text("name"), tree.Text(rest), tree.Text("rules"), {Kind: yaml.SequenceNode, Tag: "!!seq", Content: slices.Clone(n.Content[i:to])}}
		n.Content = slices.Replace(n.Content, i, to, group)
	default:
		t.Fatalf("no such edit: %s", edit)
	}
}

// fresh is a tree as if it was made up, not read.
func fresh(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		return tree.Text(n.Value)
	}
	n.Line, n.Column = 0, 0
	for i, child := range n.Content {
		n.Content[i] = fresh(child)
	}
	return n
}
