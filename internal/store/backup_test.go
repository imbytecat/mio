package store

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/auth"
)

type snapshot struct {
	Profiles []ProfileInfo
	Drafts   []string
	Versions [][]VersionInfo
	Links    [][]Link
	Sources  []Entry
	RuleSets []Entry
}

func take(t *testing.T, s *Store) snapshot {
	t.Helper()
	var out snapshot
	var err error
	if out.Profiles, err = s.Profiles(); err != nil {
		t.Fatal(err)
	}
	for _, p := range out.Profiles {
		full, _ := s.Profile(p.ID)
		out.Drafts = append(out.Drafts, full.Draft+"|"+full.PublishedBody)
		v, _ := s.Versions(p.ID)
		out.Versions = append(out.Versions, v)
		l, _ := s.Links(p.ID)
		// Visits are not user data: a backup leaves them out.
		for i := range l {
			l[i].LastVisit = nil
		}
		out.Links = append(out.Links, l)
	}
	if out.Sources, err = s.Entries(Sources); err != nil {
		t.Fatal(err)
	}
	if out.RuleSets, err = s.Entries(RuleSets); err != nil {
		t.Fatal(err)
	}
	return out
}

func exported(t *testing.T, s *Store) []byte {
	t.Helper()
	path, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBackupRoundTrip(t *testing.T) {
	s := open(t)
	a, err := auth.New(s.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	s.DB().Exec(`UPDATE admin SET password_hash = 'hash' WHERE id = 1`)
	s.DB().Exec(`INSERT INTO sessions(token, data, expiry) VALUES('t', x'00', 1e12)`)
	s.PutSnapshot(&Snapshot{Key: "k", URL: "http://x", Body: []byte("cache")})

	p, _ := s.CreateProfile("家里", "rules: []\n")
	rev, _ := s.SaveDraft(p.ID, "a", 1)
	s.Publish(p.ID, rev, "第一版")
	s.SaveDraft(p.ID, "b", rev)
	s.CreateProfile("公司", "c")
	link, _ := s.CreateLink(p.ID, "手机")
	s.Visit(link.ID, Visit{Kind: VisitConfig, Name: "mihomo"})
	s.CreateEntry(Sources, "机场", `{"kind":"subscription"}`)
	s.CreateEntry(RuleSets, "广告", `{"kind":"manual"}`)
	want := take(t, s)

	data := exported(t, s)
	// Not user data: the password, sessions and downloads.
	copyPath := filepath.Join(t.TempDir(), "copy.sqlite")
	os.WriteFile(copyPath, data, 0o600)
	db, err := sql.Open("sqlite", copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables []string
	rows, _ := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	if !reflect.DeepEqual(tables, []string{"links", "profiles", "rulesets", "sources", "versions"}) {
		t.Fatalf("backup tables: %v", tables)
	}
	db.Close()

	// Change everything, then restore.
	s.DeleteProfile(p.ID)
	s.CreateProfile("别的", "z")
	s.CreateEntry(Sources, "别的源", `{}`)
	s.DB().Exec(`DELETE FROM sources WHERE name = '机场'`)
	s.DB().Exec(`DELETE FROM rulesets`)
	counts, err := s.Restore(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if counts != (Counts{Profiles: 2, Sources: 1, RuleSets: 1, Links: 1}) {
		t.Errorf("counts: %+v", counts)
	}
	if got := take(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("restored data differs:\n got %+v\nwant %+v", got, want)
	}
	if _, err := s.LinkByToken(link.Token); err != nil {
		t.Errorf("link token: %v", err)
	}
	if visits, _ := s.Visits(link.ID); len(visits) != 0 {
		t.Errorf("visits restored: %+v", visits)
	}

	var hash string
	s.DB().QueryRow(`SELECT password_hash FROM admin`).Scan(&hash)
	var sessions int
	s.DB().QueryRow(`SELECT count(*) FROM sessions`).Scan(&sessions)
	if hash != "hash" || sessions != 1 {
		t.Errorf("auth changed: %q %d", hash, sessions)
	}
	if sn, err := s.Snapshot("k"); err != nil || string(sn.Body) != "cache" {
		t.Errorf("download cache: %v", err)
	}
	// New rows continue after the restored ones.
	if _, err := s.CreateProfile("新", "n"); err != nil {
		t.Errorf("create after restore: %v", err)
	}
}

func TestRestoreRejectsOtherFiles(t *testing.T) {
	s := open(t)
	s.CreateProfile("保留", "x")

	other := filepath.Join(t.TempDir(), "other.sqlite")
	db, _ := sql.Open("sqlite", other)
	db.Exec(`CREATE TABLE profiles(id TEXT PRIMARY KEY, name TEXT)`)
	db.Close()
	sqliteData, _ := os.ReadFile(other)

	for name, data := range map[string][]byte{
		"text":    []byte(strings.Repeat("hello", 100)),
		"empty":   nil,
		"missing": sqliteData,
	} {
		if _, err := s.Restore(bytes.NewReader(data)); !errors.Is(err, ErrBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := s.Profiles(); len(list) != 1 {
		t.Errorf("a rejected restore changed the data: %d profiles", len(list))
	}
	if left, _ := filepath.Glob(filepath.Join(s.dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestBackupBeforeUpdate(t *testing.T) {
	s := open(t)
	for _, name := range []string{"first", "second"} {
		if _, err := s.CreateProfile(name, "rules: []"); err != nil {
			t.Fatal(err)
		}
		if err := s.BackupBeforeUpdate(); err != nil {
			t.Fatal(err)
		}
	}
	want := take(t, s)
	f, err := os.Open(filepath.Join(s.dir, "mio-before-update.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	restored := open(t)
	if _, err := restored.Restore(f); err != nil {
		t.Fatal(err)
	}
	if got := take(t, restored); !reflect.DeepEqual(got, want) {
		t.Errorf("restored backup: got %+v, want %+v", got, want)
	}
}
