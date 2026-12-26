package rule

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// trieOf stores names, which may repeat, the way Mihomo does.
func trieOf(names ...string) trie {
	list := make([]string, len(names))
	for i, name := range names {
		list[i] = backwards(name)
	}
	slices.Sort(list)
	list = slices.Compact(list)

	set := func(bits *[]uint64, i int) {
		for i/64 >= len(*bits) {
			*bits = append(*bits, 0)
		}
		(*bits)[i/64] |= 1 << (i % 64)
	}
	var out trie
	// The names below each node of a level, all of which have col bytes in
	// common.
	type span struct{ from, to int }
	level := []span{{0, len(list)}}
	node, bit := 0, 0
	for col := 0; len(level) > 0; col++ {
		var next []span
		for _, below := range level {
			i := below.from
			if i < below.to && len(list[i]) == col {
				set(&out.ends, node)
				i++
			}
			for i < below.to {
				from, label := i, list[i][col]
				for i < below.to && list[i][col] == label {
					i++
				}
				next = append(next, span{from, i})
				out.labels = append(out.labels, label)
				bit++
			}
			set(&out.branches, bit)
			bit++
			node++
		}
		level = next
	}
	return out
}

// Backwards "ab" and "cb" are "ba" and "bc": a root with one edge to b, and
// from there one each to a and c.
func TestTrie(t *testing.T) {
	got := trieOf("cb", "ab", "cb")
	want := trie{ends: []uint64{0b1100}, branches: []uint64{0b1110010}, labels: []byte("bac")}
	if !slices.Equal(got.ends, want.ends) || !slices.Equal(got.branches, want.branches) || !slices.Equal(got.labels, want.labels) {
		t.Errorf("got %b %b %s, want %b %b %s", got.ends, got.branches, got.labels, want.ends, want.branches, want.labels)
	}

	letters := []rune("ab.例\n")
	random := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		var in []string
		for range 1 + random.IntN(200) {
			name := make([]rune, random.IntN(12))
			for i := range name {
				name[i] = letters[random.IntN(len(letters))]
			}
			in = append(in, string(name))
		}
		names, err := trieOf(in...).names()
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(in)
		if got, want := slices.Sorted(names), slices.Compact(in); !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	// Whoever reads can stop.
	names, _ := trieOf("a", "b", "c").names()
	for range names {
		break
	}
}

func TestBrokenTries(t *testing.T) {
	good := trieOf("ab", "cb")
	for what, broken := range map[string]trie{
		"nothing":            {},
		"no ends":            {branches: good.branches, labels: good.labels},
		"no branches":        {ends: good.ends, labels: good.labels},
		"no labels":          {ends: good.ends, branches: good.branches},
		"a label too many":   {ends: good.ends, branches: good.branches, labels: []byte("bacd")},
		"a label missing":    {ends: good.ends, branches: good.branches, labels: []byte("ba")},
		"labels in disorder": {ends: good.ends, branches: good.branches, labels: []byte("bca")},
		"a label twice":      {ends: good.ends, branches: good.branches, labels: []byte("baa")},
		"a path to nowhere":  {ends: []uint64{0b0100}, branches: good.branches, labels: good.labels},
		"ends behind":        {ends: []uint64{0b11100}, branches: good.branches, labels: good.labels},
		"words behind":       {ends: append(slices.Clone(good.ends), 0), branches: good.branches, labels: good.labels},
		"branches behind":    {ends: good.ends, branches: []uint64{0b11110010}, labels: good.labels},
		// The root has no edge, so nothing leads to the other nodes.
		"cut off": {ends: []uint64{0b1111}, branches: []uint64{0b1110001}, labels: good.labels},
	} {
		if names, err := broken.names(); err == nil {
			t.Errorf("%s: read as %q", what, slices.Collect(names))
		}
	}
}
