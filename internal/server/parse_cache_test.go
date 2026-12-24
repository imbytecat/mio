package server

import (
	"errors"
	"slices"
	"testing"
)

func TestParseCache(t *testing.T) {
	const size = 100 + itemSize
	pc := newParseCache(3 * size)
	var loaded []string
	get := func(key, version string) {
		t.Helper()
		v, err := pc.get(key, version, func() (any, int, error) {
			loaded = append(loaded, key+version)
			return key + version, 100, nil
		})
		if v != key+version || err != nil {
			t.Errorf("%s%s: %v %v", key, version, v, err)
		}
	}
	want := func(step string, items int, loads ...string) {
		t.Helper()
		if !slices.Equal(loaded, loads) || len(pc.items) != items || pc.order.Len() != items || pc.size != items*size {
			t.Errorf("%s: loaded %v, want %v; %d items, %d in order, %d bytes", step, loaded, loads, len(pc.items), pc.order.Len(), pc.size)
		}
		loaded = nil
	}
	get("a", "1")
	get("a", "1")
	want("repeated", 1, "a1")
	// Only the newest version of a download is of use.
	for _, v := range []string{"2", "3", "4", "5"} {
		get("a", v)
	}
	want("refreshed", 1, "a2", "a3", "a4", "a5")
	get("b", "1")
	get("c", "1")
	get("a", "5")
	get("d", "1")
	want("full", 3, "b1", "c1", "d1")
	get("a", "5")
	get("c", "1")
	get("b", "1")
	want("least recently used dropped", 3, "b1")

	// One that is larger than everything allowed is still kept, alone.
	for range 2 {
		if v, err := pc.get("big", "1", func() (any, int, error) { loaded = append(loaded, "big"); return 1, 4 * size, nil }); v != 1 || err != nil {
			t.Error(v, err)
		}
	}
	if len(loaded) != 1 || len(pc.items) != 1 || pc.size != 4*size+itemSize {
		t.Errorf("big: loaded %v, %d items, %d bytes", loaded, len(pc.items), pc.size)
	}
	get("a", "5")
	want("after big", 1, "big", "a5")

	// Content that cannot be parsed is not read again; content that is gone
	// may come back.
	for _, c := range []struct {
		err   error
		loads int
	}{{errors.New("broken"), 1}, {errNoBody, 2}} {
		loads := 0
		for range 2 {
			if _, err := pc.get("bad", c.err.Error(), func() (any, int, error) { loads++; return nil, 0, c.err }); !errors.Is(err, c.err) {
				t.Errorf("%v: %v", c.err, err)
			}
		}
		if loads != c.loads {
			t.Errorf("%v: loaded %d times, want %d", c.err, loads, c.loads)
		}
	}
}
