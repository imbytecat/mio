package store

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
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

// Mio keeps no migrations: a database of an earlier schema is refused.
func TestOpenRefusesOldSchema(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`ALTER TABLE upstream DROP COLUMN hash`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(dir, false); !errors.Is(err, ErrOldSchema) {
		t.Errorf("opened an old database: %v", err)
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
	s.Visit(l.ID, Visit{IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitConfig, Name: "mihomo", Version: 3})
	s.Visit(l.ID, Visit{IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitGeo, Name: "geosite"})
	s.Visit(l.ID, Visit{IP: "10.0.0.3", Agent: "FlClash", Kind: VisitConfig, Name: "mihomo", Error: "配置尚未发布"})
	if err := s.UpdateLink(l.ID, "电脑"); err != nil {
		t.Fatal(err)
	}
	// Only a config the device got is a use.
	got, _ := s.LinkByToken(l.Token)
	if got.Label != "电脑" || got.Uses != 1 || got.LastUsed == 0 {
		t.Errorf("after update: %+v", got)
	}
	// The panel sees the latest visit, failed or not.
	if got, _ := s.Link(l.ID); got.LastVisit == nil || got.LastVisit.Agent != "FlClash" || got.LastVisit.Error == "" {
		t.Errorf("last visit: %+v", got.LastVisit)
	}
	if list, _ := s.Links(p.ID); len(list) != 1 || list[0].LastVisit == nil || list[0].LastVisit.IP != "10.0.0.3" {
		t.Errorf("links: %+v", list)
	}
	visits, err := s.Visits(l.ID)
	if err != nil || len(visits) != 3 || visits[0].Error == "" || visits[1].Name != "geosite" ||
		visits[2] != (Visit{At: visits[2].At, IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitConfig, Name: "mihomo", Version: 3}) {
		t.Errorf("visits, newest first: %+v %v", visits, err)
	}
	if _, err := s.Visits("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("visits of a missing link: %v", err)
	}
	// A link keeps its latest visits.
	for i := range keepVisits + 5 {
		s.Visit(l.ID, Visit{Kind: VisitGeo, Name: strconv.Itoa(i)})
	}
	if visits, _ := s.Visits(l.ID); len(visits) != keepVisits || visits[0].Name != strconv.Itoa(keepVisits+4) {
		t.Errorf("kept %d visits, newest %+v", len(visits), visits[0])
	}
	if err := s.RotateLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkByToken(l.Token); !errors.Is(err, ErrNotFound) {
		t.Error("old token still works after rotation")
	}
	if got, _ := s.Link(l.ID); got.Uses != 0 || got.LastUsed != 0 {
		t.Errorf("rotated link kept its uses: %+v", got)
	}
	if visits, _ := s.Visits(l.ID); len(visits) != 0 {
		t.Errorf("rotated link kept %d visits", len(visits))
	}
	if got, _ := s.Link(l.ID); got.LastVisit != nil {
		t.Errorf("rotated link kept its last visit: %+v", got.LastVisit)
	}
	if err := s.RotateLink("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rotate a missing link: %v", err)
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
	if info.Body != nil || info.Size != 4 || info.Hash != sn.Hash || len(info.Hash) != 64 {
		t.Errorf("info: %+v", info)
	}
	s.PutSnapshot(&Snapshot{Key: "k", URL: "https://x", Fetched: 40, Attempted: 40, Body: []byte("new")})
	if again, _ := s.SnapshotInfo("k"); again.Error != "" || again.Hash == info.Hash {
		t.Errorf("success did not clear the error or change the hash: %+v", again)
	}
}

func TestPruneSnapshots(t *testing.T) {
	s := open(t)
	s.PutSnapshot(&Snapshot{Key: "used", URL: "https://x/a", Fetched: 10, Attempted: 10, Body: []byte("a")})
	s.PutSnapshot(&Snapshot{Key: "old", URL: "https://x/b", Fetched: 10, Attempted: 10, Body: []byte("b")})
	s.FailSnapshot("failed", "https://x/c", 10, "超时")
	s.FailSnapshot("recent", "https://x/d", 100, "超时")

	if n, err := s.PruneSnapshots([]string{"used"}, 50); n != 2 || err != nil {
		t.Errorf("pruned %d: %v", n, err)
	}
	for key, want := range map[string]bool{"used": true, "old": false, "failed": false, "recent": true} {
		if _, err := s.SnapshotInfo(key); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", key, err == nil, want)
		}
	}
	// Nothing to keep is not the same as keeping everything.
	if n, err := s.PruneSnapshots(nil, 200); n != 2 || err != nil {
		t.Errorf("pruned %d with nothing to keep: %v", n, err)
	}
}

func TestVisitAgentStorageAndPresentation(t *testing.T) {
	s := open(t)
	p, err := s.CreateProfile("demo", "rules: []")
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.CreateLink(p.ID, "phone")
	if err != nil {
		t.Fatal(err)
	}
	raw := "Mihomo/1.19.35 (internal-marker) " + strings.Repeat("测", 100)
	s.Visit(l.ID, Visit{Agent: raw, Kind: VisitConfig, Name: "mihomo"})
	history, err := s.Visits(l.ID)
	if err != nil || len(history) != 1 {
		t.Fatal("missing visit")
	}
	saved := history[0].Agent
	if len(saved) > 200 || !strings.Contains(saved, "internal-marker") || !utf8.ValidString(saved) {
		t.Error("unexpected stored agent")
	}
	link, err := s.Link(l.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{link, history} {
		result, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := string(result)
		if strings.Contains(text, "internal-marker") || !strings.Contains(text, `"client":`) || !strings.Contains(text, `"version":"1.19.35"`) || !strings.Contains(text, `"agent":"Mihomo"`) {
			t.Error("expected only client metadata in link and visit responses")
		}
	}
}
