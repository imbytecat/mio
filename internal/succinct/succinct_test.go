package succinct

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// Backwards "ab" and "cb" are "ba" and "bc": a root with one edge to b, and
// from there one each to a and c.
func TestNew(t *testing.T) {
	got := New([]string{"cb", "ab", "cb"})
	want := Set{Ends: []uint64{0b1100}, Branches: []uint64{0b1110010}, Labels: []byte("bac")}
	if !slices.Equal(got.Ends, want.Ends) || !slices.Equal(got.Branches, want.Branches) || !slices.Equal(got.Labels, want.Labels) {
		t.Errorf("got %b %b %s, want %b %b %s", got.Ends, got.Branches, got.Labels, want.Ends, want.Branches, want.Labels)
	}
}

func names(t *testing.T, s Set) []string {
	t.Helper()
	list, err := s.Names()
	if err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(list)
}

func TestRoundTrip(t *testing.T) {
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
		got := names(t, New(in))
		slices.Sort(in)
		if want := slices.Compact(in); !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	// Whoever reads can stop.
	list, _ := New([]string{"a", "b", "c"}).Names()
	for range list {
		break
	}
}

func TestBrokenSets(t *testing.T) {
	good := New([]string{"ab", "cb"})
	for what, s := range map[string]Set{
		"nothing":            {},
		"no ends":            {Branches: good.Branches, Labels: good.Labels},
		"no branches":        {Ends: good.Ends, Labels: good.Labels},
		"no labels":          {Ends: good.Ends, Branches: good.Branches},
		"a label too many":   {Ends: good.Ends, Branches: good.Branches, Labels: []byte("bacd")},
		"a label missing":    {Ends: good.Ends, Branches: good.Branches, Labels: []byte("ba")},
		"labels in disorder": {Ends: good.Ends, Branches: good.Branches, Labels: []byte("bca")},
		"a label twice":      {Ends: good.Ends, Branches: good.Branches, Labels: []byte("baa")},
		"a path to nowhere":  {Ends: []uint64{0b0100}, Branches: good.Branches, Labels: good.Labels},
		"ends behind":        {Ends: []uint64{0b11100}, Branches: good.Branches, Labels: good.Labels},
		"words behind":       {Ends: append(slices.Clone(good.Ends), 0), Branches: good.Branches, Labels: good.Labels},
		"branches behind":    {Ends: good.Ends, Branches: []uint64{0b11110010}, Labels: good.Labels},
		// The root has no edge, so nothing leads to the other nodes.
		"cut off": {Ends: []uint64{0b1111}, Branches: []uint64{0b1110001}, Labels: good.Labels},
	} {
		if list, err := s.Names(); err == nil {
			t.Errorf("%s: read as %q", what, slices.Collect(list))
		}
	}
}
