package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenRequiresExistingDatabase(t *testing.T) {
	if _, err := Open(t.TempDir(), false); err == nil {
		t.Error("opened a missing database without create")
	}
}

func TestRemoveLegacy(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	legacy := []string{"mio.db", "mio.db-wal", "mio.db-shm"}
	for _, name := range legacy {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("v2"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if removed, err := RemoveLegacy(dir); !removed || err != nil {
		t.Fatalf("remove: %v %v", removed, err)
	}
	for _, name := range legacy {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s survived: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, dbFile)); err != nil {
		t.Errorf("the current database was removed: %v", err)
	}
	if _, err := s.CreateProfile("家里", "rules: []\n"); err != nil {
		t.Error(err)
	}
	if removed, err := RemoveLegacy(dir); removed || err != nil {
		t.Errorf("second remove: %v %v", removed, err)
	}
	// A fresh install calls it before the data directory exists.
	if removed, err := RemoveLegacy(filepath.Join(dir, "missing")); removed || err != nil {
		t.Errorf("missing directory: %v %v", removed, err)
	}
}

func TestDraftAndPublish(t *testing.T) {
	s := open(t)
	p, err := s.CreateProfile("家里", "rules: []\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.DraftRev != 1 || !p.Dirty || p.Published != nil {
		t.Fatalf("new profile: %+v", p.ProfileInfo)
	}
	rev, err := s.SaveDraft(p.ID, "rules:\n  - MATCH,DIRECT\n", 1)
	if err != nil || rev != 2 {
		t.Fatalf("save: %d %v", rev, err)
	}
	if _, err := s.SaveDraft(p.ID, "stale", 1); !errors.Is(err, ErrConflict) {
		t.Errorf("stale save: %v", err)
	}
	if _, err := s.SaveDraft("missing", "x", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing profile: %v", err)
	}
	if _, err := s.Publish(p.ID, 1, ""); !errors.Is(err, ErrConflict) {
		t.Errorf("publishing an old revision: %v", err)
	}
	v, err := s.Publish(p.ID, 2, "第一版")
	if err != nil || v.Number != 1 {
		t.Fatalf("publish: %+v %v", v, err)
	}
	p, _ = s.Profile(p.ID)
	if p.Dirty || p.Published.Number != 1 || p.PublishedBody != "rules:\n  - MATCH,DIRECT\n" {
		t.Errorf("after publish: %+v", p)
	}
	s.SaveDraft(p.ID, "rules: []\n", 2)
	p, _ = s.Profile(p.ID)
	if !p.Dirty || p.PublishedBody == p.Draft {
		t.Error("editing after publishing should leave the published copy alone")
	}
	full, err := s.Version(v.ID)
	if err != nil || full.Body != "rules:\n  - MATCH,DIRECT\n" || full.Note != "第一版" {
		t.Errorf("version: %+v %v", full, err)
	}
}

func TestVersionPruning(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("p", "a")
	rev := p.DraftRev
	for i := 0; i < keepVersions+5; i++ {
		var err error
		if rev, err = s.SaveDraft(p.ID, string(rune('a'+i%26))+"x", rev); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Publish(p.ID, rev, ""); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.Versions(p.ID)
	if len(list) != keepVersions || list[0].Number != keepVersions+5 {
		t.Errorf("kept %d versions, newest %d", len(list), list[0].Number)
	}
}

func TestProfilesOrderAndDelete(t *testing.T) {
	s := open(t)
	a, _ := s.CreateProfile("a", "")
	b, _ := s.CreateProfile("b", "")
	if err := s.ReorderProfiles([]string{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Profiles()
	if len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("order: %+v", list)
	}
	l, _ := s.CreateLink(a.ID, "手机")
	if err := s.DeleteProfile(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link(l.ID); !errors.Is(err, ErrNotFound) {
		t.Error("links survive their profile")
	}
	if err := s.DeleteProfile(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestLinks(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("p", "")
	if _, err := s.CreateLink("missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("link for missing profile: %v", err)
	}
	l, err := s.CreateLink(p.ID, "手机")
	if err != nil || len(l.Token) < 20 {
		t.Fatalf("create: %+v %v", l, err)
	}
	s.TouchLink(l.ID, "clash-verge/v2")
	if err := s.UpdateLink(l.ID, "电脑"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.LinkByToken(l.Token)
	if got.Label != "电脑" || got.Uses != 1 || got.LastAgent != "clash-verge/v2" {
		t.Errorf("after update: %+v", got)
	}
	if err := s.RotateLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkByToken(l.Token); !errors.Is(err, ErrNotFound) {
		t.Error("old token still works after rotation")
	}
	if p, _ := s.Profile(p.ID); p.Links != 1 {
		t.Errorf("link count %d", p.Links)
	}
}

func TestSnapshots(t *testing.T) {
	s := open(t)
	if _, err := s.SnapshotInfo("k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing snapshot: %v", err)
	}
	if err := s.FailSnapshot("k", "https://x", 10, "超时"); err != nil {
		t.Fatal(err)
	}
	if sn, _ := s.Snapshot("k"); sn.Fetched != 0 || sn.Error != "超时" || sn.Body != nil {
		t.Errorf("first failure: %+v", sn)
	}
	if err := s.PutSnapshot(&Snapshot{Key: "k", URL: "https://x", Info: "upload=1", Fetched: 20, Attempted: 20, Body: []byte("body")}); err != nil {
		t.Fatal(err)
	}
	s.FailSnapshot("k", "https://x", 30, "HTTP 500")
	sn, _ := s.Snapshot("k")
	if string(sn.Body) != "body" || sn.Fetched != 20 || sn.Attempted != 30 || sn.Error != "HTTP 500" || sn.Info != "upload=1" {
		t.Errorf("failure kept the body? %+v", sn)
	}
	info, _ := s.SnapshotInfo("k")
	if info.Body != nil || info.Size != 4 {
		t.Errorf("info: %+v", info)
	}
	s.PutSnapshot(&Snapshot{Key: "k", URL: "https://x", Fetched: 40, Attempted: 40, Body: []byte("new")})
	if sn, _ := s.SnapshotInfo("k"); sn.Error != "" {
		t.Error("success did not clear the error")
	}
}

func TestMigrateDropsLinkModes(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.CreateProfile("p", "")
	// The links table of Mio 3.0: every link had a mode, with no default.
	for _, q := range []string{
		`DROP TABLE links`,
		`CREATE TABLE links(id TEXT PRIMARY KEY, profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
		  token TEXT UNIQUE NOT NULL, label TEXT NOT NULL, mode TEXT NOT NULL, created INTEGER NOT NULL,
		  last_used INTEGER NOT NULL DEFAULT 0, last_agent TEXT NOT NULL DEFAULT '', uses INTEGER NOT NULL DEFAULT 0)`,
		`INSERT INTO links(id, profile, token, label, mode, created) VALUES('old', '` + p.ID + `', 'tok', '手机', 'inline', 1)`,
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	s, err = Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if l, err := s.LinkByToken("tok"); err != nil || l.Label != "手机" {
		t.Fatalf("old link: %+v %v", l, err)
	}
	if _, err := s.CreateLink(p.ID, "电脑"); err != nil {
		t.Fatalf("new link after migrating: %v", err)
	}
}
