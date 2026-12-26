package profile

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoops(t *testing.T) {
	l := links{
		"a": {"b", "c"}, "b": {"c"}, "c": {"d", "b"}, "d": {"e"}, // b and c, which a leads to
		"self": {"x", "self"}, "x": {"y"}, "y": {"z", ""}, "z": {"x"}, "": {"y"},
		"far": {"long", "short"}, "long": {"longer"}, "longer": {"far"}, "short": {"far"},
	}
	names := slices.Sorted(maps.Keys(l))
	var got []string
	for _, way := range l.loops(names) {
		got = append(got, strings.Join(way, " "))
	}
	if want := []string{" y ", "b c b", "far short far", "self self"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := l.loops([]string{"a", "c", "none"}); len(got) != 1 || !slices.Equal(got[0], []string{"c", "b", "c"}) {
		t.Errorf("from c on: %q", got)
	}
	if got := slices.Sorted(maps.Keys(l.reach("d"))); !slices.Equal(got, []string{"d", "e"}) {
		t.Errorf("from d: %q", got)
	}
	if got := slices.Sorted(maps.Keys(l.reach("a"))); !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) {
		t.Errorf("from a: %q", got)
	}

	// Whatever a config can hold takes no time: a long chain, and groups that
	// all offer each other.
	start := time.Now()
	long := links{}
	names = nil
	for i := range 200_000 {
		names = append(names, strconv.Itoa(i))
		long[names[i]] = []string{strconv.Itoa(i + 1)}
	}
	if got := long.loops(names); got != nil {
		t.Errorf("loops in a chain: %d", len(got))
	}
	long["200000"] = []string{"0"}
	if got := long.loops(names); len(got) != 1 || len(got[0]) != 200_002 {
		t.Errorf("a long loop: %d", len(got))
	}
	all := links{}
	for i := range 500 {
		all[names[i]] = names[:500]
	}
	if got := all.loops(names[:500]); len(got) != 1 {
		t.Errorf("one knot: %d", len(got))
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
}
