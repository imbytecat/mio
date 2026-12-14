package service

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

func setup(t *testing.T) *Service {
	t.Helper()
	s, err := Open(t.TempDir(), engine.Seed, &http.Client{Timeout: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRefuseObsoleteStore(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "mio.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const raw = "version: 1\naudit: {}\n"
	if _, err = db.Exec("CREATE TABLE history(id INTEGER PRIMARY KEY, document BLOB); INSERT INTO history VALUES(7,?)", raw); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(dir, engine.Seed, http.DefaultClient, nil); err == nil {
		s.Close()
		t.Fatal("obsolete database accepted")
	}
	var got string
	var count int
	if err := db.QueryRow("SELECT document, (SELECT COUNT(*) FROM sqlite_schema WHERE type='table') FROM history WHERE id=7").Scan(&got, &count); err != nil || got != raw || count != 1 {
		t.Fatal("failed startup rewrote the database", err)
	}
}

func TestSQLiteConnectionSettings(t *testing.T) {
	s := setup(t)
	var mode string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	var timeout int
	if err := s.db.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || timeout != 5000 {
		t.Fatalf("journal_mode=%s busy_timeout=%d", mode, timeout)
	}
}

func TestSnapshotFallback(t *testing.T) {
	var outage atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if outage.Load() {
			http.Error(w, "unavailable", 503)
			return
		}
		w.Write([]byte("- {name: Fixture, type: ss}"))
	}))
	defer server.Close()
	s := setup(t)
	old := s.read()
	d := *old.doc
	d.Sources = []engine.Source{{Name: "demo", Adapter: "clash", Role: "dialer", Params: map[string]any{"url": server.URL}}}
	s.drafts["edit"] = &draft{base: old, doc: &d, snapshots: old.snapshots, expires: time.Now().Add(time.Minute)}
	if _, err := s.commit(t.Context(), "edit"); err != nil {
		t.Fatal(err)
	}
	run := func() snapshot {
		t.Helper()
		v, err := s.refresh(context.Background(), s.read(), []string{"demo"}, true)
		if err != nil {
			t.Fatal(err)
		}
		return v.snapshots["demo"]
	}
	good := run()
	if good.Count != 1 {
		t.Fatal("download failed")
	}
	outage.Store(true)
	stale := run()
	if stale.Failure == "" || stale.Body != good.Body || stale.Saved != good.Saved {
		t.Fatal("lost last good snapshot")
	}
	if s.publish(old, "demo", snapshot{}) != conflict {
		t.Error("stale write")
	}
	outage.Store(false)
	if run().Failure != "" {
		t.Error("failure not cleared")
	}
}

func TestIndexExpiresWithoutAnotherEdit(t *testing.T) {
	d := &engine.Document{Overrides: []engine.Override{{Host: "test.example", Target: "DIRECT", ExpiresAt: 101}}}
	v := &state{doc: d}
	r, err := v.rules(100)
	if err != nil {
		t.Fatal(err)
	}
	same, _ := v.rules(100)
	next, _ := v.rules(101)
	if same != r || next == r || next.Resolve("test.example").Target != "" {
		t.Fatal("cached a timed exception past expiry")
	}
}
