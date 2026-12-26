package tree

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestEncodeAstral(t *testing.T) {
	var doc yaml.Node
	src := "# 🌐\na: 🇭🇰 HK\nb: MioRune01F1ED\nc: \"🇭🇰: x\"\nd: [🇭🇰, 🇯🇵 JP]\n🔑: |\n  🇭🇰\n  line\n"
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	out, err := Encode(&doc)
	if err != nil {
		t.Fatal(err)
	}
	want := "# 🌐\na: 🇭🇰 HK\nb: MioRune01F1ED\nc: '🇭🇰: x'\nd: [🇭🇰, 🇯🇵 JP]\n🔑: |\n  🇭🇰\n  line\n"
	if string(out) != want {
		t.Errorf("encoded:\n%s\nwant:\n%s", out, want)
	}
	if doc.Content[0].Content[1].Value != "🇭🇰 HK" {
		t.Errorf("document changed: %q", doc.Content[0].Content[1].Value)
	}
}

// A file is the same in how many pieces it is ever written.
func TestInPieces(t *testing.T) {
	texts := []string{
		"a", "1", "", "~", "null", "true", "no", "1:20", "0x1F", "2024-01-01", "x: y", "# no", "- a", "?", "? a", "[a", "it's", `"q"`, "\\",
		" lead", "trail ", "\tb", "a\tb", "🇭🇰 HK", "https://a.test/x?y=1", "::1", "a\u2028b", "a\u2029\nb", "a\u0085b", "\ufeffx", "a\r\nb",
		"one\ntwo", "one\n\n  two\n", "one\n\n\n", "\none", "  one\ntwo", "\n", "# one\n#two", strings.Repeat("long ", 40), strings.Repeat("k", 130),
	}
	styles := []yaml.Style{0, 0, 0, yaml.DoubleQuotedStyle, yaml.SingleQuotedStyle, yaml.LiteralStyle, yaml.FoldedStyle}
	pieces := 0
	for seed := range uint64(4000) {
		r := rand.New(rand.NewPCG(seed, 8))
		scalar := func() *yaml.Node {
			n := Text(texts[r.IntN(len(texts))])
			if n.Style == 0 {
				n.Style = styles[r.IntN(len(styles))]
			}
			return n
		}
		var tree func(depth int) *yaml.Node
		tree = func(depth int) *yaml.Node {
			if depth == 0 || chance(r, 3) {
				if chance(r, 8) {
					return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
				}
				return scalar()
			}
			n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for range r.IntN(6) {
				n.Content = append(n.Content, tree(depth-1))
			}
			if chance(r, 2) {
				n = NewMapping()
				for i := range r.IntN(6) {
					key := scalar()
					key.Value = fmt.Sprintf("%s%d", key.Value, i)
					n.Content = append(n.Content, key, tree(depth-1))
				}
			}
			switch {
			case chance(r, 10):
				n = Bracketed(n)
			case chance(r, 20):
				n.Tag = "!own"
			case chance(r, 20):
				n.Anchor = "a"
			}
			return n
		}
		root := tree(4)
		for root.Kind == yaml.ScalarNode {
			root = tree(4)
		}
		want, err := Encode(root)
		if err != nil {
			t.Fatal(err)
		}
		var read yaml.Node
		if err := yaml.Unmarshal(want, &read); err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, want)
		}
		if at := differing(typed(read.Content[0]), typed(root)); at != "" {
			t.Fatalf("seed %d is read as something else, %s", seed, at)
		}
		for _, limit := range []int{1, 3, 10, 1000} {
			got, err := InPieces(root, limit)
			if err != nil {
				t.Fatal(err)
			}
			if at := differing(string(got), string(want)); at != "" {
				t.Fatalf("seed %d in pieces of %d, %s", seed, limit, at)
			}
			if limit < sizeOf(root, 1000) {
				pieces++
			}
		}
	}
	if pieces < 4000 {
		t.Errorf("only %d were cut", pieces)
	}
}

// differing is where a text is not the one wanted, if it is not.
func differing(got, want string) string {
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(a), len(b)) {
		if i >= len(a) || i >= len(b) || a[i] != b[i] {
			from := max(0, i-3)
			return fmt.Sprintf("line %d:\n%q\nwant:\n%q", i+1, a[min(from, len(a)):min(i+1, len(a))], b[min(from, len(b)):min(i+1, len(b))])
		}
	}
	return ""
}

// typed are the values in a tree with their types.
func typed(n *yaml.Node) string {
	out := n.ShortTag()
	if out != "!!null" {
		out += fmt.Sprintf(" %q", n.Value)
	}
	for _, child := range n.Content {
		out += "\n" + strings.ReplaceAll(typed(child), "\n", "\n ")
	}
	return out
}

// Characters that only some parsers take for the end of a line are escaped.
func TestEncodeLineBreaks(t *testing.T) {
	doc := NewMapping()
	Set(doc, "a", Text("x\u2028y"))
	Set(doc, "b", Texts([]string{"🇭🇰\u2029\nHK"}))
	out, err := Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	if want := "a: \"x\\Ly\"\nb:\n  - \"🇭🇰\\P\\nHK\"\n"; string(out) != want {
		t.Errorf("encoded:\n%s\nwant:\n%s", out, want)
	}
}

// chance is true once in n times.
func chance(r *rand.Rand, n int) bool { return r.IntN(n) == 0 }
