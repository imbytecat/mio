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
)

type snapshot struct {
	Profiles []ProfileInfo
	Drafts   []string
	Versions [][]VersionInfo
	Devices  [][]Device
	Sources  []*Entry[thing]
	RuleSets []*Entry[thing]
	Geo      map[string]string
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
		devices, _ := s.Devices(p.ID)
		// Visits are not user data: a backup leaves them out.
		for i := range devices {
			devices[i].LastVisit = nil
		}
		out.Devices = append(out.Devices, devices)
	}
	if out.Sources, err = Sources[thing](s).List(); err != nil {
		t.Fatal(err)
	}
	if out.RuleSets, err = RuleSets[thing](s).List(); err != nil {
		t.Fatal(err)
	}
	// So do the entries of the library.
	for _, e := range slices.Concat(out.Sources, out.RuleSets) {
		e.Rev = 0
	}
	if out.Geo, err = s.GeoAddresses(); err != nil {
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
	// What other packages keep in the database is none of the user's data.
	if _, err := s.DB().Exec(`CREATE TABLE sessions(token TEXT PRIMARY KEY); INSERT INTO sessions VALUES('t')`); err != nil {
		t.Fatal(err)
	}
	s.PutSnapshot(&Snapshot{Key: "k", Body: []byte("cache")})

	p, _ := s.CreateProfile("家里", "rules: []\n", "")
	rev, _ := s.SaveDraft(p.ID, "a", 1)
	s.Publish(p.ID, rev, "第一版")
	s.SaveDraft(p.ID, "b", rev)
	s.CreateProfile("公司", "c", "")
	device, _ := s.CreateDevice(p.ID, "手机")
	s.Visit(device.ID, Visit{Kind: VisitConfig})
	for _, name := range []string{"机场", "家", "备用"} {
		Sources[thing](s).Add(thing{Name: name})
	}
	RuleSets[thing](s).Add(thing{Name: "广告"})
	s.SetGeoAddress("geosite", "https://example.com/geosite.dat")
	want := take(t, s)

	data := exported(t, s)
	// Nor are visits and downloads.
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
	if !reflect.DeepEqual(tables, []string{"devices", "geo", "profiles", "rulesets", "sources", "versions"}) {
		t.Fatalf("backup tables: %v", tables)
	}
	db.Close()

	// Change everything, then restore.
	s.DeleteProfile(p.ID)
	s.CreateProfile("别的", "z", "")
	Sources[thing](s).Add(thing{Name: "别的源"})
	s.DB().Exec(`DELETE FROM sources WHERE spec ->> 'name' = '机场'`)
	s.DB().Exec(`DELETE FROM rulesets`)
	s.SetGeoAddress("geosite", "")
	s.SetGeoAddress("geoip", "https://example.com/geoip.dat")
	counts, err := s.Restore(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if counts != (Counts{Profiles: 2, Sources: 3, RuleSets: 1, Devices: 1}) {
		t.Errorf("counts: %+v", counts)
	}
	if got := take(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("restored data differs:\n got %+v\nwant %+v", got, want)
	}
	if _, err := s.DeviceByToken(device.Token); err != nil {
		t.Errorf("device token: %v", err)
	}
	if visits, _ := s.Visits(device.ID); len(visits) != 0 {
		t.Errorf("visits restored: %+v", visits)
	}

	var sessions int
	if s.DB().QueryRow(`SELECT count(*) FROM sessions`).Scan(&sessions); sessions != 1 {
		t.Errorf("%d sessions left", sessions)
	}
	if sn, err := s.Snapshot("k"); err != nil || string(sn.Body) != "cache" {
		t.Errorf("download cache: %v", err)
	}
	// New rows continue after the restored ones.
	if _, err := s.CreateProfile("新", "n", ""); err != nil {
		t.Errorf("create after restore: %v", err)
	}
}

// An editor that had something open before does not save over what was
// restored, whatever revision that had in the backup.
func TestRestoreOutdatesOpenEditors(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("家里", "a", "")
	s.SaveDraft(p.ID, "b", 1)
	entry, _ := Sources[thing](s).Add(thing{Name: "机场"})
	set, _ := RuleSets[thing](s).Add(thing{Name: "广告"})
	backup := exported(t, s)
	open := int64(2)
	for range 3 {
		if _, err := s.Restore(bytes.NewReader(backup)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveDraft(p.ID, "from an old tab", open); !errors.Is(err, ErrConflict) {
			t.Errorf("revision %d: %v", open, err)
		}
		if _, err := Sources[thing](s).Update(entry.ID, entry.Rev, thing{Name: "old"}); !errors.Is(err, ErrConflict) {
			t.Errorf("revision %d of a source: %v", entry.Rev, err)
		}
		if _, err := RuleSets[thing](s).Update(set.ID, set.Rev, thing{Name: "old"}); !errors.Is(err, ErrConflict) {
			t.Errorf("revision %d of a rule set: %v", set.Rev, err)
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
		left := []string{"restore-123.tmp", "backup-123.tmp", "backup-123.tmp-journal"}
		for _, file := range left {
			os.WriteFile(filepath.Join(dir, file), []byte("half of it"), 0o600)
		}
		s, err := Open(dir, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range left {
			if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
				t.Errorf("%s: %s is left from a crash", name, file)
			}
		}
		s.DB().Exec(`CREATE TABLE admin(password_hash TEXT)`)
		s.CreateProfile("家里", "secret", "")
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

// People type names, and have them typed by timers, right where the database is.
func TestExportTo(t *testing.T) {
	s := open(t)
	s.CreateProfile("家里", "secret", "")
	for _, name := range []string{"mio.sqlite", "mio.sqlite-wal", "."} {
		if err := s.ExportTo(filepath.Join(s.dir, name)); err == nil {
			t.Errorf("%s was written to", name)
		}
	}
	if profiles, err := s.Profiles(); err != nil || len(profiles) != 1 {
		t.Fatalf("%v, %v", profiles, err)
	}

	dir := t.TempDir()
	file, link := filepath.Join(dir, "backup.sqlite"), filepath.Join(dir, "latest.sqlite")
	os.WriteFile(file, []byte("an earlier one"), 0o644)
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := s.ExportTo(link); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if counts, err := s.Restore(t.Context(), bytes.NewReader(data)); err != nil || counts.Profiles != 1 {
		t.Errorf("%+v, %v", counts, err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm()&0o077 != 0 {
		t.Errorf("others can read it: %v", info.Mode())
	}
	if files, _ := os.ReadDir(dir); len(files) > 2 {
		t.Errorf("left behind: %v", files)
	}
}

func TestRestoreRejectsOtherFiles(t *testing.T) {
	s := open(t)
	s.CreateProfile("保留", "x", "")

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
		"damaged": {altered(backup, `ALTER TABLE devices DROP COLUMN name`), ErrBackupData},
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
		if _, err := s.CreateProfile(name, "rules: []", ""); err != nil {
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
