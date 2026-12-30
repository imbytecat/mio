package store

import (
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
)

// thing is what these tests keep in the library.
type thing struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func unused([]byte) []string { return nil }

func TestLibrary(t *testing.T) {
	s := open(t)
	sources, sets := Sources[thing](s), RuleSets[thing](s)
	a, err := sources.Add(thing{Name: "机场", Note: "x"})
	if err != nil || len(a.ID) != 10 || a.Rev != 1 || a.Spec != (thing{Name: "机场", Note: "x"}) || a.Created == 0 || a.Updated != a.Created {
		t.Fatalf("add: %+v %v", a, err)
	}
	b, _ := sources.Add(thing{Name: "家"})
	taken := func(err error, want NameTaken) {
		t.Helper()
		if got, ok := errors.AsType[NameTaken](err); !ok || got != want {
			t.Errorf("same name: %v, want %s", err, want)
		}
	}
	_, err = sources.Add(thing{Name: "机场"})
	taken(err, "节点库中已有同名的来源")
	_, err = sources.Update(b.ID, b.Rev, thing{Name: "机场"}, Follow{})
	taken(err, "节点库中已有同名的来源")
	// Each shelf has names of its own.
	r, err := sets.Add(thing{Name: "机场"})
	if err != nil {
		t.Fatalf("rule set: %v", err)
	}
	_, err = sets.Add(thing{Name: "机场"})
	taken(err, "规则库中已有同名的规则集")
	if list, err := sets.List(); err != nil || len(list) != 1 || list[0].ID != r.ID {
		t.Errorf("rule sets: %+v %v", list, err)
	}

	if got, err := sources.Update(b.ID, b.Rev, thing{Name: "家里", Note: "y"}, Follow{}); err != nil || got.Rev != b.Rev+1 || got.Spec != (thing{Name: "家里", Note: "y"}) {
		t.Errorf("update: %+v %v", got, err)
	}
	// Whoever had it open meanwhile does not undo that.
	if _, err := sources.Update(b.ID, b.Rev, thing{Name: "家"}, Follow{}); !errors.Is(err, ErrConflict) {
		t.Errorf("update of an old revision: %v", err)
	}
	if _, err := sources.Update("missing", 1, thing{Name: "x"}, Follow{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}
	if list, err := sources.List(); err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].Spec.Name != "家里" {
		t.Errorf("in the order they were added: %+v %v", list, err)
	}

	// They stay where someone puts them, and new ones come last.
	c, _ := sources.Add(thing{Name: "办公室"})
	if err := sources.Reorder([]string{c.ID, "missing", b.ID, a.ID}); err != nil {
		t.Errorf("reorder: %v", err)
	}
	d, _ := sources.Add(thing{Name: "手机"})
	var order []string
	for _, e := range must(sources.List()) {
		order = append(order, e.Spec.Name)
	}
	if got := strings.Join(order, " "); got != "办公室 家里 机场 手机" {
		t.Errorf("order: %s", got)
	}
	// It is no change of any of them.
	if got, err := sources.Get(c.ID); err != nil || got.Rev != c.Rev || got.Updated != c.Updated {
		t.Errorf("moved: %+v %v, was %+v", got, err, c)
	}
	for _, id := range []string{c.ID, d.ID} {
		if err := sources.Delete(id, unused); err != nil {
			t.Errorf("delete: %v", err)
		}
	}

	if err := sources.Delete(a.ID, unused); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := sources.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted source: %v", err)
	}
	if err := sources.Delete(a.ID, unused); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

func TestGeoAddresses(t *testing.T) {
	s := open(t)
	expect := func(want map[string]GeoAddress) {
		t.Helper()
		if got, err := s.GeoAddresses(); err != nil || !maps.Equal(got, want) {
			t.Errorf("addresses: %v %v, want %v", got, err, want)
		}
	}
	expect(nil)
	for _, to := range []GeoAddress{{"https://a.example/geoip.dat", true}, {"https://b.example/geoip.dat", false}} {
		if err := s.SetGeoAddress("geoip", to); err != nil {
			t.Fatal(err)
		}
		expect(map[string]GeoAddress{"geoip": to})
	}
	for range 2 {
		if err := s.SetGeoAddress("geoip", GeoAddress{}); err != nil {
			t.Fatal(err)
		}
		expect(nil)
	}
}

// A version devices get has all it uses: that is neither deleted, nor gone when
// the version is published.
func TestEntriesInUse(t *testing.T) {
	s := open(t)
	sources := Sources[thing](s)
	one, other := must(sources.Add(thing{Name: "机场"})), must(sources.Add(thing{Name: "家"}))
	uses := func(config []byte) []string {
		list, _ := strings.CutPrefix(string(config), "uses ")
		return strings.Fields(list)
	}
	refused := func(id string, want ...string) {
		t.Helper()
		if err := sources.Delete(id, uses); !reflect.DeepEqual(err, InUse{Profiles: want}) {
			t.Errorf("deleted: %v, want it used by %v", err, want)
		}
	}
	a, b := must(s.CreateProfile("手机", "uses "+one.ID, "")), must(s.CreateProfile("电脑", "uses "+one.ID+" "+other.ID, ""))
	refused(one.ID, "手机", "电脑")
	// Devices still get it.
	must(s.Publish(a.ID, 1, "", one.ID))
	must(s.SaveDraft(a.ID, "uses ", 1))
	refused(one.ID, "手机", "电脑")
	must(s.Publish(a.ID, 2, ""))
	refused(one.ID, "电脑")

	// Someone deletes it in between.
	if _, err := s.DB().Exec(`DELETE FROM sources WHERE id = ?`, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(b.ID, 1, "", one.ID, other.ID); !errors.Is(err, ErrGone) {
		t.Errorf("published: %v", err)
	}
	if p := must(s.Profile(b.ID)); p.Published != nil {
		t.Errorf("published in spite of that: %+v", p.Published)
	}
	set := must(RuleSets[thing](s).Add(thing{Name: "广告"}))
	must(s.Publish(b.ID, 1, "", one.ID, set.ID))

	// Mentioning it is not using it.
	must(s.SaveDraft(b.ID, "# "+one.ID, 1))
	must(s.Publish(b.ID, 2, ""))
	if err := sources.Delete(one.ID, unused); err != nil {
		t.Errorf("not deleted: %v", err)
	}
}
