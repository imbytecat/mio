package page

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

func openPage(t *testing.T, text string) (*Page, *yaml.Node) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	return Read(text, doc.Content[0]), doc.Content[0]
}

func written(t *testing.T, p *Page, root *yaml.Node) string {
	t.Helper()
	out, err := p.Write(root)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func compare(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// once is true once in n times.
func once(r *rand.Rand, n int) bool { return r.IntN(n) == 0 }

// What a page writes itself has every comment, where it stood as far as that
// is possible.
func TestPageComments(t *testing.T) {
	src := `# 标题

a: # 1
  x: 1   # 2

  # 3
  y: 2
    # 4
b: &b # 5
  - y # 6
  # - z
c: # 7
  [y, z] # 8
d: [ # 9
  1, # 10
  # 11
  2 ] # 12
e: # 13
  text
f: "# no
  # no" # 14
g: |- # 15
  # no

  no
 # 16
h:
- # 17
  k: '# no' # 18
- - 1 # 19
  # 20
  - 2
# - off
#   too
# 21
i: *b # 22

# 23
`
	p, root := openPage(t, src)
	compare(t, written(t, p, root), src)
	compare(t, string(p.anew().text(root)), `# 标题

a: # 1
  x: 1 # 2

  # 3
  y: 2
    # 4
b: &b # 5
  - y # 6
  # - z
c: [y, z] # 7 # 8
d: # 12
  - 1
  - 2
  # 9
  # 10
  # 11
e: text # 13
f: "# no # no" # 14
g: |- # 15
  # no

  no
 # 16
h:
# 17
- k: '# no' # 18
- - 1 # 19
  # 20
  - 2
# - off
#   too
# 21
i: *b # 22

# 23
`)
}

// Marks around a document, and whatever else ends a line for the parser, are
// left alone.
func TestPageEnds(t *testing.T) {
	for _, src := range []string{
		"%YAML 1.1\n# a\n--- # b\n\n# c\na: 1\nb: 2\n\n... # d\n# e\n",
		"--- &x !!map\n# c\na: 1\n",
		"&x:\n  a\n",
		"a: |+\n  x\n\n\n",
		"a: 'x\u2028  y' # b\u2029b: 1\u0085# c\nc: 2\n",
		"# only\n\n# comments\n",
	} {
		doc, err := tree.Read([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		root := doc.Content[0]
		p := Read(src, root)
		if out := written(t, p, root); out != src {
			t.Errorf("written:\n%q\nwant:\n%q", out, src)
		}
		more := *root
		more.Content = append(slices.Clone(more.Content), tree.Text("z"), tree.Text("1"))
		got, err := tree.Read([]byte(written(t, p, &more)))
		if err != nil {
			t.Fatal(err)
		}
		if z := tree.Lookup(got.Content[0], "z"); z == nil || z.Value != "1" || len(got.Content[0].Content) != len(more.Content) {
			t.Errorf("added to %q", src)
		}
	}
}

// Entries move with their lines, at whatever depth.
func TestPageMoves(t *testing.T) {
	p, root := openPage(t, `a:
    text: |2
          deep

        lines
    quoted: "one

  two"   #   behind
    list:
    -   x: 1
        y: [1,2]
# far left
    -   z
b: 1
`)
	a := tree.Lookup(root, "a")
	out := written(t, p, a)
	compare(t, out, `text: |2
      deep

    lines
quoted: "one

two"   #   behind
list:
-   x: 1
    y: [1,2]
# far left
-   z
`)
	deeper := tree.NewMapping()
	deeper.Content = []*yaml.Node{tree.Text("in"), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{a}}}
	compare(t, written(t, p, deeper), `in:
- text: |2
        deep

      lines
  quoted: "one

two"   #   behind
  list:
  -   x: 1
      y: [1,2]
# far left
  -   z
`)
}

// Values are written as they are elsewhere in the text, others so that every
// parser reads them.
func TestPageSpelling(t *testing.T) {
	p, _ := openPage(t, "a: {b: \"x\", c: 'y', d: https://a.test/z#top}\ne: \"🇭🇰 HK\"\nf: a, b\ng: https://a.test/?q=1\nh: 🇭🇰 HK\n")
	quoted := func(v string, style yaml.Style) *yaml.Node {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: style}
	}
	list := tree.Texts([]string{"x", "w", "a, b", "https://a.test/z", "https://a.test/?q=1", "🇭🇰 HK", "no", "1:20", "", "a\nb", "-", "a: b", "?x"})
	list.Content = append(list.Content, quoted("x", yaml.DoubleQuotedStyle), quoted("🇭🇰 HK", yaml.DoubleQuotedStyle), quoted("it's", yaml.SingleQuotedStyle),
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1", Style: yaml.TaggedStyle})
	compare(t, written(t, p, list), `- x
- w
- a, b
- https://a.test/z
- https://a.test/?q=1
- 🇭🇰 HK
- "no"
- "1:20"
- ""
- |-
  a
  b
- '-'
- 'a: b'
- ?x
- "x"
- "🇭🇰 HK"
- 'it''s'
-
- !!int 1
`)
	compare(t, written(t, p, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{tree.Bracketed(list)}}),
		`- [x, w, 'a, b', https://a.test/z, 'https://a.test/?q=1', 🇭🇰 HK, "no", "1:20", "", "a\nb", '-', 'a: b', '?x', "x", "🇭🇰 HK", 'it''s', null, !!int 1]
`)
}

var numbered = regexp.MustCompile(`# c\d+`)

// Wherever comments stand, a page loses none: neither when it writes a tree as
// it was nor when it writes it all itself, and what a changed one keeps keeps
// its own.
func TestPageRandom(t *testing.T) {
	seeds := uint64(2000)
	readable := 0
	for seed := range seeds {
		r := rand.New(rand.NewPCG(seed, 5))
		text := randomYAML(r)
		var doc yaml.Node
		if yaml.Unmarshal([]byte(text), &doc) != nil {
			continue
		}
		readable++
		root := doc.Content[0]
		p := Read(text, root)
		fail := func(what string, got any) {
			t.Helper()
			t.Fatalf("seed %d: %s\n%s\n-----\n%v", seed, what, text, got)
		}
		if same := string(p.text(root)); same != text {
			fail("as it was", same)
		}
		all := numbered.FindAllString(text, -1)
		slices.Sort(all)
		for _, s := range []style{p.style, {step: 2}, {step: 4, mappings: 1, lists: -1}, {step: 2, compact: true, mappings: -1, lists: 1}} {
			out := (&Page{style: s, before: p.before, after: p.after}).text(root)
			if !says(out, root) {
				fail(fmt.Sprintf("anew, %+v", s), string(out))
			}
			if got := numbered.FindAllString(string(out), -1); !slices.Equal(slices.Sorted(slices.Values(got)), all) {
				fail(fmt.Sprintf("anew, %+v: comments %v, want %v", s, got, all), string(out))
			}
			// And it reads its own the same way.
			var again yaml.Node
			if err := yaml.Unmarshal(out, &again); err != nil {
				fail(err.Error(), string(out))
			}
			q := Read(string(out), again.Content[0])
			if twice := (&Page{style: s, before: q.before, after: q.after}).text(again.Content[0]); string(twice) != string(out) {
				fail(fmt.Sprintf("twice, %+v", s), string(out)+"-----\n"+string(twice))
			}
		}
		if strings.Contains(text, "&") {
			continue
		}
		changed := changedAtRandom(r, root)
		out, err := p.Write(changed)
		if err != nil {
			fail(fmt.Sprintf("changed: %v", err), string(out))
		}
		got := numbered.FindAllString(string(out), -1)
		slices.Sort(got)
		want := numbered.FindAllString(p.before+comment.Of(changed)+leftBehind(p, changed)+p.after+values(changed), -1)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			fail(fmt.Sprintf("changed: comments %v, want %v", got, want), string(out))
		}
	}
	if readable < int(seeds)*9/10 {
		t.Errorf("only %d of %d could be read", readable, seeds)
	}
}

// leftBehind are the comments of entries that are gone which stay all the same:
// those on their own, and one that the text starts with.
func leftBehind(p *Page, changed *yaml.Node) string {
	there := map[Place]bool{}
	var note func(n *yaml.Node)
	note = func(n *yaml.Node) {
		for _, head := range tree.Heads(n) {
			there[PlaceOf(head, n.Kind == yaml.MappingNode)] = true
		}
		for _, child := range n.Content {
			note(child)
		}
	}
	note(changed)
	out := ""
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if l := p.lookOf(n); l != nil {
			for i, was := range tree.Heads(l.node) {
				if there[PlaceOf(was, n.Kind == yaml.MappingNode)] {
					continue
				}
				at := strings.LastIndex("\n"+was.HeadComment, "\n\n") + 1
				if out += was.HeadComment[:at]; i == 0 && at == 0 && l.node == p.root {
					out += was.HeadComment
				}
			}
		}
		for _, child := range n.Content {
			walk(child)
		}
	}
	walk(changed)
	return out
}

// values are the values in a tree, some of which look like comments.
func values(n *yaml.Node) string {
	out := n.Value + "\n"
	for _, child := range n.Content {
		out += values(child)
	}
	return out
}

// changedAtRandom is a tree with some entries gone, replaced, moved or added.
func changedAtRandom(r *rand.Rand, n *yaml.Node) *yaml.Node {
	if len(n.Content) == 0 || once(r, 3) {
		return n
	}
	out := *n
	out.Content = nil
	for i, child := range n.Content {
		if n.Kind != yaml.MappingNode && once(r, 5) {
			continue
		}
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			out.Content = append(out.Content, child)
			continue
		}
		out.Content = append(out.Content, changedAtRandom(r, child))
	}
	if n.Kind == yaml.MappingNode {
		if len(out.Content) > 2 && once(r, 2) {
			i := 2 * r.IntN(len(out.Content)/2)
			inner := tree.NewMapping()
			inner.Content = slices.Clone(out.Content[i : i+2])
			if out.Content = slices.Delete(out.Content, i, i+2); once(r, 2) {
				out.Content = slices.Insert(out.Content, 2*r.IntN(len(out.Content)/2+1), tree.Text("new"), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{tree.Text("a"), inner}})
			}
		}
	}
	return &out
}

// randomYAML is a config of any shape, with comments at any place.
func randomYAML(r *rand.Rand) string {
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	chance := func(n int) bool { return once(r, n) }
	var b strings.Builder
	comments := 0
	comment := func(before string, n int) string {
		if !chance(n) {
			return ""
		}
		comments++
		return fmt.Sprintf("%s# c%d", before, comments)
	}
	anchors := 0
	anchor := func() string {
		if !chance(12) {
			return ""
		}
		anchors++
		return fmt.Sprintf("&a%d ", anchors) + pick("", "", "!!str ")
	}
	scalar := func() string {
		if anchors > 0 && chance(6) {
			return fmt.Sprintf("*a%d", 1+r.IntN(anchors))
		}
		return pick("a", "1", "''", "null", "~", "true", "https://a.test/x", "'x: y'", `"q"`, "", "🇭🇰 HK", "no", "!!str 1", `"# \" no"`, "'it''s # no'", "a#b", "a, b")
	}
	line := func(text string) { b.WriteString(strings.TrimRight(text, " ") + "\n") }
	var brackets func(depth int) string
	brackets = func(depth int) string {
		if depth == 0 || chance(2) {
			return cmp.Or(strings.ReplaceAll(scalar(), "a, b", "a"), "x")
		}
		open, shut, mapping := "[", "]", chance(2)
		if mapping {
			open, shut = "{", "}"
		}
		var parts []string
		for i := range r.IntN(4) {
			part := brackets(depth - 1)
			if mapping {
				part = fmt.Sprintf("k%d: %s", i, part)
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 || !chance(4) {
			return open + strings.Join(parts, ", ") + shut
		}
		// Over several lines, which may have comments.
		out := open + comment(pick(" ", ""), 6) + "\n"
		for _, part := range parts {
			if above := comment("          ", 3); above != "" {
				out += above + "\n"
			}
			out += "          " + part + "," + comment(pick(" ", ""), 4) + "\n"
		}
		return out + "          " + shut
	}
	// A value of several lines, in an entry at an indent.
	text := func(indent string) string {
		switch r.IntN(4) {
		case 0:
			return `"one` + "\n" + pick("", indent+"  ") + "# two\n\n   three\""
		case 1:
			return "one\n" + indent + "  two\n\n" + indent + "    three"
		}
		out := pick("|", ">", "|-", "|+", ">2") + comment(" ", 5) + "\n"
		return out + indent + "  # one\n" + pick("", "\n") + indent + "   two" + pick("", "\n", "\n\n")
	}
	var block func(indent string, depth int, first string)
	block = func(indent string, depth int, first string) {
		mapping := chance(2)
		for i := range 1 + r.IntN(3) {
			lead := indent
			if i == 0 && first != "" {
				lead = first
			} else {
				if chance(8) {
					line(pick("", "  "))
				}
				if above := comment(pick(indent, indent, indent+"  ", ""), 6); above != "" {
					line(above)
				}
			}
			key := lead + "- "
			if mapping {
				key = fmt.Sprintf("%s%s: ", lead, pick(fmt.Sprintf("k%d", i), fmt.Sprintf("'k%d'", i)))
			}
			bare := strings.TrimRight(key, " ")
			switch {
			case depth > 0 && chance(6) && !mapping:
				block(indent+"  ", depth-1, key)
			case depth > 0 && chance(2):
				line(bare + strings.TrimSuffix(" "+strings.TrimSuffix(strings.TrimSpace(anchor()), "!!str"), " ") + comment(" ", 4))
				block(indent+pick("  ", "  ", "   "), depth-1, "")
			case chance(3):
				line(key + anchor() + brackets(2) + comment(" ", 4))
			case chance(6):
				line(key + text(indent))
			case mapping && chance(6):
				line(bare + comment(" ", 4))
				line(indent + "  " + brackets(2) + comment(" ", 4))
			case mapping && depth > 0 && chance(4):
				line(bare + comment(" ", 4))
				for range 1 + r.IntN(2) {
					line(indent + "- " + scalar() + comment(" ", 4))
				}
				if chance(3) {
					comments++
					line(fmt.Sprintf("%s# - c%d\n%s#   # c%d", indent, comments, indent, comments))
				}
			default:
				line(strings.TrimRight(key+scalar(), " ") + comment(" ", 4))
			}
		}
		if below := comment(pick(indent, indent+"  ", ""), 8); below != "" {
			line(below)
		}
	}
	if chance(12) {
		line(comment("", 2))
		line("---" + comment(" ", 3))
	}
	block("", 3, "")
	return b.String()
}
