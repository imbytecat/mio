package cache

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/imbytecat/mio/internal/logs"
)

// at is a version that stays.
func at(version string) func() string { return func() string { return version } }

func TestCache(t *testing.T) {
	const size = 100 + 2 + overhead // with a key and a version of one letter
	c := New(3 * size)
	var loaded []string
	get := func(key, version string) {
		t.Helper()
		v, err := Get(c, key, at(version), func() (string, int, error) {
			loaded = append(loaded, key+version)
			return key + version, 100, nil
		})
		if v != key+version || err != nil {
			t.Errorf("%s%s: %v %v", key, version, v, err)
		}
	}
	want := func(step string, items int, loads ...string) {
		t.Helper()
		if !slices.Equal(loaded, loads) || len(c.items) != items || c.order.Len() != items || c.size != items*size {
			t.Errorf("%s: loaded %v, want %v; %d items, %d in order, %d bytes", step, loaded, loads, len(c.items), c.order.Len(), c.size)
		}
		loaded = nil
	}
	get("a", "1")
	get("a", "1")
	want("repeated", 1, "a1")
	// Only the newest version of a thing is of use.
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
	want("the least recently used dropped", 3, "b1")

	// One that is larger than everything allowed is still kept, alone.
	loads := 0
	for range 2 {
		if v, err := Get(c, "x", at("1"), func() (int, int, error) { loads++; return 1, 4 * size, nil }); v != 1 || err != nil {
			t.Error(v, err)
		}
	}
	if loads != 1 || len(c.items) != 1 || c.size < 4*size {
		t.Errorf("large: loaded %d times, %d items, %d bytes", loads, len(c.items), c.size)
	}
	get("a", "5")
	want("after the large one", 1, "a5")

	// The names of things count too.
	Get(c, strings.Repeat("k", 4*size), Fixed, func() (int, int, error) { return 1, 0, nil })
	if len(c.items) != 1 || c.size < 4*size {
		t.Errorf("long key: %d items, %d bytes", len(c.items), c.size)
	}
}

func TestFailuresAreNotKept(t *testing.T) {
	c, broken := New(1<<20), errors.New("broken")
	for range 2 {
		if v, err := Get(c, "a", Fixed, func() (*int, int, error) { return nil, 0, broken }); v != nil || !errors.Is(err, broken) {
			t.Errorf("failed: %v %v", v, err)
		}
	}
	if v, err := Get(c, "a", Fixed, func() (*int, int, error) { panic("broken") }); v != nil || !errors.Is(err, logs.ErrCrash) {
		t.Errorf("crashed: %v %v", v, err)
	}
	if v, err := Get(c, "a", Fixed, func() (*int, int, error) { return new(7), 0, nil }); err != nil || *v != 7 {
		t.Errorf("after failures: %v %v", v, err)
	}
}

// What is made while its version changes may be of either. It is not kept for
// the one before, which can come back.
func TestVersionChangesMeanwhile(t *testing.T) {
	c, now := New(1<<20), "old"
	version := func() string { return now }
	if v, _ := Get(c, "a", version, func() (string, int, error) { now = "new"; return now, 0, nil }); v != "new" {
		t.Errorf("meanwhile: %q", v)
	}
	for _, version := range []string{"old", "new"} {
		if v, _ := Get(c, "a", at(version), func() (string, int, error) { return version, 0, nil }); v != version {
			t.Errorf("%s: %q", version, v)
		}
	}
}

func TestOneLoadForAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New(1 << 20)
		loads := 0
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				Get(c, "a", Fixed, func() (int, int, error) { time.Sleep(time.Second); loads++; return 1, 0, nil })
			})
		}
		wg.Wait()
		if loads != 1 {
			t.Errorf("loaded %d times", loads)
		}
	})
}
