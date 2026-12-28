package tree

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// count is how many values a tree has, a key together with what it has.
func count(n *yaml.Node) int {
	total := 1
	for _, c := range n.Content {
		total += count(c)
	}
	if n.Kind == yaml.MappingNode {
		total -= len(n.Content) / 2
	}
	return total
}

func TestValues(t *testing.T) {
	for text, want := range map[string]int{
		"":                     1,
		"a: [1, 2]":            4,
		`{"a": {"b": null}}`:   5,
		"- - a\n-\n-\u2028- b": 6,
		"? a\n?\n":             3,
		"a: 1 # one":           4,
		"a-b":                  1,
	} {
		if got := Values(text); got != want {
			t.Errorf("%q: %d, not %d", text, got, want)
		}
	}
}

// Whatever the parser makes of a text, it has no more values than Values says.
func TestValuesIsABound(t *testing.T) {
	pieces := []string{"-", "- ", "?", "? ", ":", ": ", ",", "[", "]", "{", "}", "a", "b", "0", "\n", "\n  ", "\n    ", " ", "#", " # c",
		"'", `"`, "&a ", "*a", "!t ", "|", ">", "---", "\t", "\r", "\u0085", "\u2028", "\\", "<<"}
	random := rand.New(rand.NewPCG(1, 2))
	read := 0
	for range 50_000 {
		var b strings.Builder
		for range 1 + random.IntN(12) {
			b.WriteString(pieces[random.IntN(len(pieces))])
		}
		var doc yaml.Node
		if yaml.Unmarshal([]byte(b.String()), &doc) != nil || len(doc.Content) == 0 {
			continue
		}
		read++
		if got, limit := count(doc.Content[0]), Values(b.String()); got > limit {
			t.Fatalf("%q has %d values, not at most %d", b.String(), got, limit)
		}
	}
	if read < 5_000 {
		t.Errorf("only %d texts were YAML", read)
	}
}

func TestReadStopsAtTooMuch(t *testing.T) {
	_, err := Read([]byte("a: [" + strings.Repeat("0,", MaxValues) + "]"))
	if syntax, ok := errors.AsType[*SyntaxError](err); !ok || syntax.Error() != "YAML 语法错误：内容过多" {
		t.Error(err)
	}
}
