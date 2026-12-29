package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// An entry gets what configs call it for an ID, if that can be one, or what is
// made of its name and address. The configs stay as they are.
func TestConvertIDs(t *testing.T) {
	dir := sample(t, 6, "database")
	db, err := sql.Open("sqlite", dataSource(filepath.Join(dir, dbFile), nil))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM profiles; DELETE FROM sources; DELETE FROM rulesets`)
	entries := []struct{ table, id, spec, want string }{
		{"sources", "made", `{"name": "hk", "kind": "nodes", "nodes": "[]"}`, "hk-2"},
		{"sources", "first", `{"name": "香港", "kind": "subscription", "url": "https://a.example/"}`, "hk"},
		// The draft that comes first calls the other one hk.
		{"sources", "second", `{"name": "机场", "kind": "subscription", "url": "https://b.example/"}`, "Paid_1"},
		{"sources", "named", `{"name": "GitHub 加速", "kind": "subscription", "url": "https://c.example/"}`, "github"},
		{"sources", "address", `{"name": "便宜的", "kind": "subscription", "url": "https://sub.cheap.example/link?token=x"}`, "cheap"},
		{"sources", "number", `{"name": "旧的", "kind": "subscription", "url": "https://192.0.2.1/"}`, "sub"},
		{"sources", "own", `{"name": "家里", "kind": "nodes", "nodes": "[]"}`, "nodes"},
		{"sources", "more", `{"name": "家里 2", "kind": "nodes", "nodes": "[]"}`, "nodes-2"},
		{"rulesets", "lan", `{"name": "局域网", "kind": "manual", "text": "DOMAIN,a"}`, "lan"},
		{"rulesets", "file", `{"name": "奈飞", "kind": "remote", "url": "https://lists.example/Netflix.list"}`, "netflix"},
		{"rulesets", "text", `{"name": "公司", "kind": "manual", "text": "DOMAIN,b"}`, "rules"},
	}
	for i, e := range entries {
		exec(`INSERT INTO `+e.table+`(id, position, spec, created, updated) VALUES(?, ?, ?, 1, 1)`, e.id, i, e.spec)
	}
	// What was served before has no say.
	const before = "proxy-providers: {old: {type: http, url: mio://sources/own}}\n"
	configs := []struct{ draft, published string }{
		{"proxy-providers: [", before},
		{"x: &set {type: http}\nproxy-providers:\n  hk: {type: http, url: mio://sources/first}\n  家里: {type: http, url: mio://sources/own}\n" +
			"rule-providers:\n  局域网: {<<: *set, url: mio://rulesets/lan}\n  lan: {<<: *set, url: mio://rulesets/lan}\n", ""},
		{"sources: &all\n  hk: {type: http, url: mio://sources/second}\n  机场: {type: http, url: mio://sources/named}\nproxy-providers: *all\n",
			"proxy-providers:\n  Paid_1: {type: http, url: mio://sources/second}\n  first: {type: http, url: mio://sources/first}\n"},
	}
	for i, c := range configs {
		id := fmt.Sprint("p", i)
		exec(`INSERT INTO profiles(id, name, position, draft, published, created, updated) VALUES(?, ?, ?, ?, 2, 1, 1)`, id, id, i, c.draft)
		exec(`INSERT INTO versions(profile, number, created, hash, body) VALUES(?, 1, 1, '', ?), (?, 2, 1, '', ?)`, id, before, id, c.published)
	}
	exec(`UPDATE profiles SET published = NULL WHERE id = 'p0'`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := map[string]string{}
	for _, e := range must(Sources[source.Spec](s).List()) {
		got[e.ID] = e.Spec.Key
	}
	for _, e := range must(RuleSets[ruleset.Spec](s).List()) {
		got[e.ID] = e.Spec.Key
	}
	for _, e := range entries {
		if got[e.id] != e.want {
			t.Errorf("%s: got %q, want %q", e.id, got[e.id], e.want)
		}
	}
	for i, c := range configs {
		p := must(s.Profile(fmt.Sprint("p", i)))
		versions, err := s.Versions(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if p.Draft != c.draft || p.DraftRev != 1 || len(versions) != 2 {
			t.Errorf("%s: %+v, %d versions", p.ID, p, len(versions))
		}
		if i > 0 && p.PublishedBody != c.published {
			t.Errorf("%s serves\n%s", p.ID, p.PublishedBody)
		}
	}
}
