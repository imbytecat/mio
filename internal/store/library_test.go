package store

import (
	"errors"
	"slices"
	"testing"
)

func TestLibrary(t *testing.T) {
	s := open(t)
	a, err := s.CreateEntry(Sources, "机场", `{"kind":"subscription"}`)
	if err != nil || len(a.ID) != 10 || a.Spec != `{"kind":"subscription"}` {
		t.Fatalf("create: %+v %v", a, err)
	}
	b, _ := s.CreateEntry(Sources, "家", `{"kind":"nodes"}`)
	if _, err := s.CreateEntry(Sources, "机场", `{}`); !errors.Is(err, ErrNameTaken) || err.Error() != "节点库里已经有这个名字了" {
		t.Errorf("same name: %v", err)
	}
	// Each library has names of its own.
	r, err := s.CreateEntry(RuleSets, "机场", `{"kind":"manual"}`)
	if err != nil {
		t.Fatalf("rule set: %v", err)
	}
	if _, err := s.CreateEntry(RuleSets, "机场", `{}`); err == nil || err.Error() != "规则库里已经有这个名字了" {
		t.Errorf("same rule set name: %v", err)
	}
	if list, _ := s.Entries(RuleSets); len(list) != 1 || list[0].ID != r.ID {
		t.Errorf("rule sets: %+v", list)
	}
	if err := s.UpdateEntry(Sources, b.ID, "机场", `{}`); !errors.Is(err, ErrNameTaken) {
		t.Errorf("renamed onto another: %v", err)
	}
	if err := s.UpdateEntry(Sources, b.ID, "家里", `{"kind":"nodes","nodes":"x"}`); err != nil {
		t.Errorf("update: %v", err)
	}
	if err := s.UpdateEntry(Sources, "missing", "x", `{}`); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}
	if got, _ := s.Entry(Sources, b.ID); got.Name != "家里" || got.Spec != `{"kind":"nodes","nodes":"x"}` {
		t.Errorf("after update: %+v", got)
	}
	s.ReorderEntries(Sources, []string{b.ID, a.ID, "missing"})
	list, _ := s.Entries(Sources)
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Errorf("order: %+v", list)
	}

	// Drafts and published versions both count as using a source.
	p, _ := s.CreateProfile("手机", "proxy-providers:\n  a: {type: http, url: mio://sources/"+a.ID+"}\n")
	q, _ := s.CreateProfile("电脑", "rules: []\n")
	s.Publish(q.ID, 1, "")
	s.SaveDraft(q.ID, "rules: []\n# mio://sources/"+a.ID+"\n", 1)
	s.Publish(q.ID, 2, "")
	s.SaveDraft(q.ID, "rules: []\n", 2)
	if users, err := s.ProfilesMentioning("mio://sources/" + a.ID); err != nil || !slices.Equal(users, []string{"手机", "电脑"}) {
		t.Errorf("users: %v %v", users, err)
	}
	if users, _ := s.ProfilesMentioning("mio://sources/" + b.ID); len(users) != 0 {
		t.Errorf("unused source: %v", users)
	}
	s.DeleteProfile(p.ID)

	if err := s.DeleteEntry(Sources, a.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := s.Entry(Sources, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted source: %v", err)
	}
	if err := s.DeleteEntry(Sources, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}
