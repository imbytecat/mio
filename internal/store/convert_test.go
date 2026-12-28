package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// layout is what the tables of a database look like.
func layout(t *testing.T, db *sql.DB) string {
	t.Helper()
	var tables string
	if err := db.QueryRow(`SELECT group_concat(sql, ';' ORDER BY name) FROM sqlite_schema`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(regexp.MustCompile(`--[^\n]*`).ReplaceAllString(tables, "")), " ")
}

// A database keeps the tables it was created with. Whoever changes any adds a
// conversion, so that the databases from before get there too.
func TestFormatCoversTables(t *testing.T) {
	sum := sha256.Sum256([]byte(layout(t, open(t).db)))
	const of, want = 5, "347a6d0a6ea37766"
	if got := hex.EncodeToString(sum[:8]); format != of || got != want {
		t.Errorf("the tables are not those of format %d any more: add a conversion, then expect %q here", of, got)
	}
}

// before is a directory with a database an older Mio left, as testdata has it.
func before(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", name+".sql"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := sql.Open("sqlite", dataSource(filepath.Join(dir, dbFile), nil))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(text)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// What Mio 7.1.1 left is all there after an update.
func TestConvertDatabase(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)

	dir := before(t, "format-4")
	if err := Check(dir); err != nil {
		t.Errorf("check: %v", err)
	}
	if _, err := OpenShared(dir); err == nil {
		t.Error("a command goes on with a database that was not converted")
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := layout(t, s.db), layout(t, open(t).db); got != want {
		t.Errorf("not like a new database:\n got %s\nwant %s", got, want)
	}
	got := take(t, s)
	if len(got.Profiles) != 2 || len(got.Sources) != 2 || len(got.RuleSets) != 1 || len(got.Versions[0]) != 1 || len(got.Devices[0]) != 1 {
		t.Errorf("%+v", got)
	}
	if visits, err := s.Visits(got.Devices[0][0].ID); err != nil || len(visits) != 1 {
		t.Errorf("visits: %v, %v", visits, err)
	}
	rows, err := s.db.Query(`SELECT name || ' ' || access || ' ' || coalesce((SELECT name FROM profiles WHERE id = profile), '*') || ' ' || length(digest) FROM mcp_keys ORDER BY rowid`)
	keys, err := all(rows, err, scanText)
	if want := []string{"Codex inspect 家里 32", "Claude Code read 家里 32", "Cursor edit 家里 32", "全部 publish * 32"}; err != nil || !slices.Equal(keys, want) {
		t.Errorf("keys: %q, %v", keys, err)
	}
	var kept int
	if err := s.db.QueryRow(`SELECT (SELECT generation FROM admin) + (SELECT count(*) FROM sessions) + (SELECT count(*) FROM upstream)`).Scan(&kept); err != nil || kept != 3 {
		t.Errorf("password, session and download: %d, %v", kept, err)
	}
	s.Close()
	if !strings.Contains(log.String(), "已升级数据库") {
		t.Errorf("log: %s", log.String())
	}

	// The copy is what there was, for the Mio from before.
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 2 {
		t.Errorf("files: %v", files)
	}
	copied, err := sql.Open("sqlite", dataSource(filepath.Join(dir, "mio-before-update.sqlite"), nil))
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	var number, all int
	if err := copied.QueryRow(`SELECT user_version, (SELECT count(*) FROM sessions) + (SELECT count(*) FROM upstream) + (SELECT count(*) FROM mcp_keys) FROM pragma_user_version`).
		Scan(&number, &all); err != nil || number != 4 || all != 6 {
		t.Errorf("the copy: format %d, %d rows, %v", number, all, err)
	}
	// It is converted once.
	if s, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if n := strings.Count(log.String(), "已升级数据库"); n != 1 {
		t.Errorf("converted %d times", n)
	}
}

func TestConvertBackup(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(before(t, "format-4-backup"), dbFile))
	if err != nil {
		t.Fatal(err)
	}
	s := open(t)
	counts, err := s.Restore(context.Background(), bytes.NewReader(data))
	if want := (Counts{Profiles: 2, Sources: 2, RuleSets: 1, Devices: 2}); err != nil || counts != want {
		t.Errorf("%+v, %v", counts, err)
	}
	converted, err := Open(before(t, "format-4"))
	if err != nil {
		t.Fatal(err)
	}
	defer converted.Close()
	got, want := take(t, s), take(t, converted)
	if len(got.Profiles) != len(want.Profiles) || got.Drafts[0] != want.Drafts[0] || got.Drafts[1] != want.Drafts[1] {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
