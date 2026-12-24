package store

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/auth"
)

type snapshot struct {
	Profiles []ProfileInfo
	Drafts   []string
	Versions [][]VersionInfo
	Links    [][]Link
	Sources  []*Entry[thing]
	RuleSets []*Entry[thing]
}

func take(t *testing.T, s *Store) snapshot {
	t.Helper()
	var out snapshot
	var err error
	if out.Profiles, err = s.Profiles(); err != nil {
		t.Fatal(err)
	}
	for i, p := range out.Profiles {
		// Restored drafts get revisions of their own.
		out.Profiles[i].DraftRev = 0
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
	if out.Sources, err = Sources[thing](s).List(); err != nil {
		t.Fatal(err)
	}
	if out.RuleSets, err = RuleSets[thing](s).List(); err != nil {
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
	s.PutSnapshot(&Snapshot{Key: "k", Body: []byte("cache")})

	p, _ := s.CreateProfile("家里", "rules: []\n")
	rev, _ := s.SaveDraft(p.ID, "a", 1)
	s.Publish(p.ID, rev, "第一版")
	s.SaveDraft(p.ID, "b", rev)
	s.CreateProfile("公司", "c")
	link, _ := s.CreateLink(p.ID, "手机")
	s.Visit(link.ID, Visit{Kind: VisitConfig, Name: "mihomo"})
	for _, name := range []string{"机场", "家", "备用"} {
		Sources[thing](s).Add(thing{Name: name})
	}
	RuleSets[thing](s).Add(thing{Name: "广告"})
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
	Sources[thing](s).Add(thing{Name: "别的源"})
	s.DB().Exec(`DELETE FROM sources WHERE spec ->> 'name' = '机场'`)
	s.DB().Exec(`DELETE FROM rulesets`)
	counts, err := s.Restore(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if counts != (Counts{Profiles: 2, Sources: 3, RuleSets: 1, Links: 1}) {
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

// An editor that had the draft open before does not save over the restored
// one, whatever revision it had in the backup.
func TestRestoreOutdatesOpenEditors(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("家里", "a")
	s.SaveDraft(p.ID, "b", 1)
	backup := exported(t, s)
	open := int64(2)
	for range 3 {
		if _, err := s.Restore(bytes.NewReader(backup)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveDraft(p.ID, "from an old tab", open); !errors.Is(err, ErrConflict) {
			t.Errorf("revision %d: %v", open, err)
		}
		restored, _ := s.Profile(p.ID)
		if restored.Draft != "b" || restored.DraftRev <= open {
			t.Errorf("draft %q at %d", restored.Draft, restored.DraftRev)
		}
		var err error
		if open, err = s.SaveDraft(p.ID, "c", restored.DraftRev); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Backups hold nothing but user data, and nobody else can read the database,
// whatever the directory is called and whoever can look into it.
func TestDataDirectories(t *testing.T) {
	for _, name := range []string{"mio?mode=ro", "mio#1", "mio 100%25", "数据"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		left := filepath.Join(dir, "restore-123.tmp")
		os.WriteFile(left, []byte("half of an upload"), 0o600)
		s, err := Open(dir, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(left); err == nil {
			t.Errorf("%s: an upload is left from a crash", name)
		}
		s.DB().Exec(`CREATE TABLE admin(password_hash TEXT)`)
		s.CreateProfile("家里", "secret")
		files, _ := os.ReadDir(dir)
		if len(files) != 3 {
			t.Errorf("%s: %v", name, files)
		}
		for _, f := range files {
			if info, _ := f.Info(); info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s is %v", name, f.Name(), info.Mode())
			}
		}
		path, err := s.Export()
		if err != nil {
			t.Fatal(err)
		}
		db, _ := sql.Open("sqlite", dataSource(path, nil))
		rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite%' ORDER BY name`)
		tables, err := all(rows, err, scanText)
		if err != nil || !slices.Equal(tables, slices.Sorted(slices.Values(backupTables))) {
			t.Errorf("%s: %v in a backup, %v", name, tables, err)
		}
		db.Close()
		data, _ := os.ReadFile(path)
		if counts, err := s.Restore(bytes.NewReader(data)); err != nil || counts.Profiles != 1 {
			t.Errorf("%s: %+v %v", name, counts, err)
		}
		s.Close()
	}
}

func TestRestoreRejectsOtherFiles(t *testing.T) {
	s := open(t)
	s.CreateProfile("保留", "x")

	altered := func(data []byte, statements string) []byte {
		path := filepath.Join(t.TempDir(), "altered.sqlite")
		os.WriteFile(path, data, 0o600)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(statements); err != nil {
			t.Fatal(err)
		}
		db.Close()
		data, _ = os.ReadFile(path)
		return data
	}
	backup := exported(t, s)

	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"text":  {[]byte(strings.Repeat("hello", 100)), ErrBackup},
		"empty": {nil, ErrBackup},
		"cut":   {backup[:5000], ErrBackup},
		// Databases of other programs, whatever they number them.
		"other": {altered(nil, fmt.Sprintf(`CREATE TABLE notes(id TEXT); PRAGMA user_version = %d`, format)), ErrBackup},
		// Of other versions of Mio.
		"older":   {altered(backup, `PRAGMA user_version = 0`), ErrBackupFormat},
		"newer":   {altered(backup, `PRAGMA user_version = 1000`), ErrBackupFormat},
		"damaged": {altered(backup, `ALTER TABLE links DROP COLUMN label`), ErrBackupData},
	} {
		if _, err := s.Restore(bytes.NewReader(tc.data)); !errors.Is(err, tc.want) {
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
	files, _ := filepath.Glob(filepath.Join(s.dir, "*before-update*"))
	if len(files) != 1 {
		t.Fatalf("backups: %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	restored := open(t)
	if _, err := restored.Restore(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if got, want := take(t, restored), take(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("restored backup: got %+v, want %+v", got, want)
	}
}
