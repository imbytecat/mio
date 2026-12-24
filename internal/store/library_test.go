package store

import (
	"errors"
	"slices"
	"testing"
)

// thing is what these tests keep in the libraries.
type thing struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

func TestLibrary(t *testing.T) {
	s := open(t)
	sources, sets := Sources[thing](s), RuleSets[thing](s)
	a, err := sources.Add(thing{Name: "机场", Note: "x"})
	if err != nil || len(a.ID) != 10 || a.Spec != (thing{Name: "机场", Note: "x"}) || a.Created == 0 || a.Updated != a.Created {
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
	taken(err, "节点库中已存在同名来源")
	_, err = sources.Update(b.ID, thing{Name: "机场"})
	taken(err, "节点库中已存在同名来源")
	// Each library has names of its own.
	r, err := sets.Add(thing{Name: "机场"})
	if err != nil {
		t.Fatalf("rule set: %v", err)
	}
	_, err = sets.Add(thing{Name: "机场"})
	taken(err, "规则库中已存在同名规则集")
	if list, err := sets.List(); err != nil || len(list) != 1 || list[0].ID != r.ID {
		t.Errorf("rule sets: %+v %v", list, err)
	}

	if got, err := sources.Update(b.ID, thing{Name: "家里", Note: "y"}); err != nil || got.Spec != (thing{Name: "家里", Note: "y"}) {
		t.Errorf("update: %+v %v", got, err)
	}
	if _, err := sources.Update("missing", thing{Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}
	if list, err := sources.List(); err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].Spec.Name != "家里" {
		t.Errorf("in the order they were added: %+v %v", list, err)
	}

	if err := sources.Delete(a.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := sources.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted source: %v", err)
	}
	if err := sources.Delete(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

// Drafts and published versions both count as using a source.
func TestProfilesMentioning(t *testing.T) {
	s := open(t)
	s.CreateProfile("手机", "proxy-providers:\n  a: {type: http, url: mio://sources/a}\n")
	q, _ := s.CreateProfile("电脑", "rules: []\n")
	s.Publish(q.ID, 1, "")
	s.SaveDraft(q.ID, "rules: []\n# mio://sources/a\n", 1)
	s.Publish(q.ID, 2, "")
	s.SaveDraft(q.ID, "rules: []\n", 2)
	if users, err := s.ProfilesMentioning("mio://sources/a"); err != nil || !slices.Equal(users, []string{"手机", "电脑"}) {
		t.Errorf("users: %v %v", users, err)
	}
	if users, err := s.ProfilesMentioning("mio://sources/b"); err != nil || len(users) != 0 {
		t.Errorf("unused source: %v %v", users, err)
	}
}
