package store

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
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

// shape is what a type looks like as JSON.
func shape(of reflect.Type) string {
	switch of.Kind() {
	case reflect.Slice, reflect.Map:
		return of.Kind().String() + " of " + shape(of.Elem())
	case reflect.Struct:
		var fields []string
		for _, field := range reflect.VisibleFields(of) {
			if name := field.Tag.Get("json"); name != "" && name != "-" {
				fields = append(fields, name+" "+shape(field.Type))
			}
		}
		return "{" + strings.Join(fields, "; ") + "}"
	}
	return of.Kind().String()
}

// A database keeps the tables and the specs it was created with. Whoever
// changes any adds a conversion, so that those from before get there too.
func TestFormatCoversData(t *testing.T) {
	kept := layout(t, open(t).db) + shape(reflect.TypeFor[source.Spec]()) + shape(reflect.TypeFor[ruleset.Spec]()) + shape(reflect.TypeFor[SharedSource]())
	sum := sha256.Sum256([]byte(kept))
	const of, want = 11, "669f5cd617aac998"
	if got := hex.EncodeToString(sum[:8]); format != of || got != want {
		t.Errorf("the tables and specs are not those of format %d any more: add a conversion, then expect %q here", of, got)
	}
}

// sample puts a database of a format into a directory, or a backup of it, see
// TestFormats of internal/server.
func sample(t *testing.T, number int, name string) (dir string) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", fmt.Sprintf("format-%d", number), name+".sql"))
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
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

// contents counts the rows of each table of a database file, and has the format
// under "".
func contents(t *testing.T, path string) map[string]int {
	t.Helper()
	db, err := sql.Open("sqlite", dataSource(path, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table'`)
	tables, err := all(rows, err, scanText)
	if err != nil {
		t.Fatal(err)
	}
	var number int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&number); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{"": number}
	for _, table := range tables {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

func eachFormat(t *testing.T, test func(t *testing.T, number int)) {
	for number := oldest; number <= format; number++ {
		t.Run(fmt.Sprintf("format-%d", number), func(t *testing.T) { test(t, number) })
	}
}

// What any Mio left is all there after an update.
func TestConvertDatabase(t *testing.T) {
	eachFormat(t, func(t *testing.T, number int) {
		var log bytes.Buffer
		was := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
		defer slog.SetDefault(was)

		dir := sample(t, number, "database")
		path, copied := filepath.Join(dir, dbFile), filepath.Join(dir, "mio-before-update.sqlite")
		had := contents(t, path)
		if err := Check(dir); err != nil {
			t.Errorf("check: %v", err)
		}
		if shared, err := OpenShared(dir); err == nil {
			shared.Close()
			if number < format {
				t.Error("a command goes on with a database that was not converted")
			}
		}
		if got := contents(t, path); !maps.Equal(got, had) {
			t.Errorf("a check changes the database: %v, there was %v", got, had)
		}
		// It is converted once.
		for range 2 {
			s, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := layout(t, s.db), layout(t, open(t).db); got != want {
				t.Errorf("not like a new database:\n got %s\nwant %s", got, want)
			}
			s.Close()
		}
		want := maps.Clone(had)
		want[""] = format
		if got := contents(t, path); !maps.Equal(got, want) {
			t.Errorf("there is %v, want %v", got, want)
		}
		if n := strings.Count(log.String(), "已升级数据库"); n != min(format-number, 1) {
			t.Errorf("converted %d times: %s", n, log.String())
		}
		if number == format {
			return
		}
		// The copy is what there was, for the Mio from before.
		if got := contents(t, copied); !maps.Equal(got, had) {
			t.Errorf("the copy has %v, there was %v", got, had)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "*")); len(files) != 2 {
			t.Errorf("files: %v", files)
		}
	})
}

// Before the library had an order of its own, the oldest entry came first.
func TestConvertOrder(t *testing.T) {
	for number := oldest; number < 6; number++ {
		dir := sample(t, number, "database")
		db, err := sql.Open("sqlite", dataSource(filepath.Join(dir, dbFile), nil))
		if err != nil {
			t.Fatal(err)
		}
		// All of a sample are made within a second or two.
		if _, err := db.Exec(`UPDATE sources SET created = created - rowid / 2; UPDATE rulesets SET created = created - rowid / 2`); err != nil {
			t.Fatal(err)
		}
		had := map[string][]string{}
		for _, table := range []string{"sources", "rulesets"} {
			rows, err := db.Query(`SELECT id FROM ` + table + ` ORDER BY created, rowid`)
			if had[table], err = all(rows, err, scanText); err != nil || len(had[table]) < 3 {
				t.Fatal(had[table], err)
			}
		}
		db.Close()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		sources, sets := Sources[source.Spec](s), RuleSets[ruleset.Spec](s)
		had["sources"] = append(had["sources"], must(sources.Add(source.Spec{Name: "新的"})).ID)
		had["rulesets"] = append(had["rulesets"], must(sets.Add(ruleset.Spec{Name: "新的"})).ID)
		var got = map[string][]string{}
		for _, e := range must(sources.List()) {
			got["sources"] = append(got["sources"], e.ID)
		}
		for _, e := range must(sets.List()) {
			got["rulesets"] = append(got["rulesets"], e.ID)
		}
		if !reflect.DeepEqual(got, had) {
			t.Errorf("format %d: got %v, want %v", number, got, had)
		}
	}
}

// Before a text for a script was secret or not, agents got to see none, and the
// address of a script was none of it. An update does not change that.
func TestConvertVariables(t *testing.T) {
	s, err := Open(sample(t, 8, "database"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := map[string]source.Spec{}
	for _, e := range must(Sources[source.Spec](s).List()) {
		got[e.Spec.Name] = e.Spec
	}
	want := map[string]source.Variable{"username": {Value: "me", Secret: true}, "password": {Value: "p@ss 词", Secret: true}}
	vpn := got["VPN"]
	address := vpn.Variables["url"]
	delete(vpn.Variables, "url")
	if vpn.Kind != source.Script || !maps.Equal(vpn.Variables, want) || !strings.Contains(vpn.Script, "async function main(env) {") || vpn.URL != "" || vpn.Interval != 86400 {
		t.Errorf("got %+v, want %v", vpn, want)
	}
	if !address.Secret || !strings.HasPrefix(address.Value, "http") {
		t.Errorf("its address: %+v", address)
	}
	if airport := got["机场"]; airport.Variables != nil || airport.Header == nil {
		t.Errorf("got %+v", airport)
	}
}

func TestConvertBackup(t *testing.T) {
	eachFormat(t, func(t *testing.T, number int) {
		s := open(t)
		data, err := os.ReadFile(filepath.Join(sample(t, number, "backup"), dbFile))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Restore(t.Context(), bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		converted, err := Open(sample(t, number, "database"))
		if err != nil {
			t.Fatal(err)
		}
		defer converted.Close()
		if got, want := take(t, s), take(t, converted); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v\nwant %+v", got, want)
		}
	})
}

// A conversion can replace a table others refer to, but not leave anything
// behind that belongs to nothing.
func TestConversionsKeepWhatRefers(t *testing.T) {
	was := conversions
	defer func() { conversions = was }()
	last := len(conversions) - 1
	// also has the last step do more.
	also := func(text string) {
		conversions[last] = func(tx *sql.Tx) error {
			if err := was[last](tx); err != nil {
				return err
			}
			return statements(text)(tx)
		}
	}
	backup, err := os.ReadFile(filepath.Join(sample(t, format-1, "backup"), dbFile))
	if err != nil {
		t.Fatal(err)
	}
	var made string
	if err := open(t).db.QueryRow(`SELECT sql FROM sqlite_schema WHERE name = 'profiles'`).Scan(&made); err != nil {
		t.Fatal(err)
	}

	also(strings.Replace(made, "profiles", "fresh", 1) + `;
INSERT INTO fresh SELECT * FROM profiles;
DROP TABLE profiles;
ALTER TABLE fresh RENAME TO profiles;`)
	dir := sample(t, format-1, "database")
	had := contents(t, filepath.Join(dir, dbFile))
	if err := Check(dir); err != nil {
		t.Errorf("check: %v", err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.ReplaceAll(layout(t, s.db), `"`, ""), layout(t, open(t).db); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if n, err := s.Restore(t.Context(), bytes.NewReader(backup)); err != nil || n.Devices+n.Shares != had["devices"] {
		t.Errorf("restored %+v of %v, %v", n, had, err)
	}
	s.Close()
	had[""] = format
	// Backups leave out visits, and with other profiles their keys go.
	delete(had, "visits")
	got := contents(t, filepath.Join(dir, dbFile))
	delete(got, "visits")
	if !maps.Equal(got, had) {
		t.Errorf("there is %v, want %v", got, had)
	}

	also(`DELETE FROM profiles`)
	dir = sample(t, format-1, "database")
	had = contents(t, filepath.Join(dir, dbFile))
	_, opened := Open(dir)
	_, restored := open(t).Restore(t.Context(), bytes.NewReader(backup))
	for what, err := range map[string]error{"check": Check(dir), "open": opened, "restore": restored} {
		if err == nil {
			t.Errorf("%s: loses all profiles", what)
		}
	}
	if got := contents(t, filepath.Join(dir, dbFile)); !maps.Equal(got, had) {
		t.Errorf("there is %v after it was refused, there was %v", got, had)
	}
}
