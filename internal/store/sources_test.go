package store

import (
	"errors"
	"slices"
	"testing"
)

func TestSources(t *testing.T) {
	s := open(t)
	a, err := s.CreateSource("机场", `{"kind":"subscription"}`)
	if err != nil || len(a.ID) != 10 || a.Spec != `{"kind":"subscription"}` {
		t.Fatalf("create: %+v %v", a, err)
	}
	b, _ := s.CreateSource("家", `{"kind":"nodes"}`)
	if _, err := s.CreateSource("机场", `{}`); !errors.Is(err, ErrNameTaken) {
		t.Errorf("same name: %v", err)
	}
	if err := s.UpdateSource(b.ID, "机场", `{}`); !errors.Is(err, ErrNameTaken) {
		t.Errorf("renamed onto another: %v", err)
	}
	if err := s.UpdateSource(b.ID, "家里", `{"kind":"nodes","nodes":"x"}`); err != nil {
		t.Errorf("update: %v", err)
	}
	if err := s.UpdateSource("missing", "x", `{}`); !errors.Is(err, ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}
	if got, _ := s.Source(b.ID); got.Name != "家里" || got.Spec != `{"kind":"nodes","nodes":"x"}` {
		t.Errorf("after update: %+v", got)
	}
	s.ReorderSources([]string{b.ID, a.ID, "missing"})
	list, _ := s.Sources()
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

	if err := s.DeleteSource(a.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := s.Source(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted source: %v", err)
	}
	if err := s.DeleteSource(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}
