package service

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

func ruleSetService(t *testing.T) *Service {
	t.Helper()
	const seed = `
version: 2
refresh: {nodes: 60, rules: 60}
policies: [{name: test}]
fallback: {china: DIRECT, other: REJECT}
roles: [{name: node}]
sources:
  - name: feed
    role: node
    adapter: nodes
    params: {text: 'trojan://fixture-password@host.example:443#Fixture'}
ruleSets:
  - {name: OldList, rules: 'DOMAIN,locked.example'}
  - {name: general, rules: 'DOMAIN-SUFFIX,example'}
sections:
  - name: protected
    beforeOverrides: true
    routes: [{set: OldList, target: REJECT}]
  - name: normal
    routes:
      - {set: general, target: DIRECT}
      - {set: OldList, target: DIRECT}
      - {set: OldList, target: REJECT}
  - name: empty
`
	s, err := Open(t.TempDir(), []byte(seed), &http.Client{Timeout: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRuleSetOrderAndDraftIsolation(t *testing.T) {
	s := ruleSetService(t)
	base := s.read()
	add := RuleSetEdit{
		Name: "work", Title: "办公", Section: "normal", Target: "REJECT-DROP",
		Rules: "DOMAIN,work.example\nDOMAIN,locked.example",
	}
	p, err := s.preview(t.Context(), Change{Base: base.id, RuleSet: &add})
	if err != nil {
		t.Fatal(err)
	}
	if base.doc.Sections[1].Routes[0].Set != "general" || len(base.doc.RuleSets) != 2 {
		t.Fatal("preview changed published routes")
	}
	if _, err := s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	rules, err := s.read().rules(1)
	if err != nil {
		t.Fatal(err)
	}
	if rules.Resolve("work.example").Target != add.Target || rules.Resolve("locked.example").Target != "REJECT" {
		t.Fatal("new set must precede existing routes in its section and follow earlier sections")
	}

	before := s.read()
	p, err = s.preview(t.Context(), Change{Base: before.id, RemoveRuleSet: "OldList"})
	if err != nil {
		t.Fatal(err)
	}
	if before.doc.RuleSets[0].Name != "OldList" || before.doc.Sections[0].Routes[0].Set != "OldList" || before.doc.Sections[1].Routes[3].Set != "OldList" {
		t.Fatal("deletion preview mutated the published set or its references")
	}
	if _, err := s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	d := s.read().doc
	want := []engine.Route{{Set: "work", Target: add.Target}, {Set: "general", Target: "DIRECT"}}
	if len(d.Sections[0].Routes) != 0 || !slices.Equal(d.Sections[1].Routes, want) || len(d.RuleSets) != 2 {
		t.Fatalf("unexpected routes after removing a shared set: %+v", d.Sections)
	}
}

func TestRuleSetInsertionPosition(t *testing.T) {
	s := ruleSetService(t)
	c := RuleSetEdit{Section: "normal", Index: 1, Title: "Office", Rules: "DOMAIN,office.example", Target: "REJECT"}
	p, err := s.preview(t.Context(), Change{Base: 1, RuleSet: &c})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	v := s.read()
	routes := v.doc.Sections[1].Routes
	if routes[0].Set != "general" || routes[1].Set != p.RuleSetID || routes[2].Set != "OldList" {
		t.Fatalf("wrong insertion point: %+v", routes)
	}
	rules, err := v.rules(1)
	if err != nil || rules.Resolve("office.example").Target != "DIRECT" {
		t.Fatal("inserting below a matching rule changed precedence", err)
	}
	for _, index := range []int{-1, len(routes) + 1} {
		c.Index = index
		if _, err = s.preview(t.Context(), Change{Base: v.id, RuleSet: &c}); err == nil {
			t.Fatal("accepted invalid insertion position", index)
		}
	}
}

func TestRuleSetRemotePreviewAndRemoval(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte("work.example\n"))
	}))
	defer server.Close()
	s := ruleSetService(t)
	add := RuleSetEdit{Name: "remote", URL: server.URL, Format: "domain", Section: "protected", Target: "REJECT"}
	p, err := s.preview(t.Context(), Change{Base: s.read().id, RuleSet: &add})
	if err != nil || requests.Load() != 0 {
		t.Fatal("preview must work offline", err)
	}
	if _, err := s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	v, err := s.refresh(t.Context(), s.read(), []string{add.Name}, true)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := v.rules(1)
	if err != nil || rules.Resolve("work.example").Target != add.Target {
		t.Fatal("remote set did not take effect after refresh", err)
	}
	p, err = s.preview(t.Context(), Change{Base: v.id, RemoveRuleSet: add.Name})
	if err != nil || v.snapshots[add.Name].Count != 1 || requests.Load() != 1 {
		t.Fatal("removal preview changed or downloaded the active snapshot", err)
	}
	if _, err := s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.read().snapshots[add.Name]; ok {
		t.Fatal("orphaned remote snapshot")
	}
}

func TestRuleSetInvalidChanges(t *testing.T) {
	s := ruleSetService(t)
	base := s.read()
	local := RuleSetEdit{Name: "work", Section: "empty", Target: "DIRECT", Rules: "DOMAIN,work.example"}
	p, err := s.edit(base, Change{RuleSet: &local})
	if err != nil || p.doc.Sections[2].Routes[0].Set != local.Name {
		t.Fatal("cannot add to empty section", err)
	}
	for _, name := range []string{"general", "feed", "../work", "-work", strings.Repeat("a", 41)} {
		bad := local
		bad.Name = name
		if _, err := s.edit(base, Change{RuleSet: &bad}); err == nil {
			t.Errorf("accepted duplicate or unsafe name %q", name)
		}
	}
	for _, bad := range []RuleSetEdit{
		{Name: "work", Section: "absent", Target: "DIRECT", Rules: local.Rules},
		{Name: "work", Section: "normal", Target: "absent", Rules: local.Rules},
		{Name: "work", Section: "normal", Target: "DIRECT", Rules: "# no conditions"},
		{Name: "work", Section: "normal", Target: "DIRECT", URL: "https://rules.example"},
		{Name: "work", Section: "normal", Target: "DIRECT", URL: "file:///list", Format: "domain"},
		{Name: "work", Section: "normal", Target: "DIRECT", URL: "https://rules.example", Format: "domain", Rules: local.Rules},
	} {
		if _, err := s.edit(base, Change{RuleSet: &bad}); err == nil {
			t.Errorf("accepted invalid set %+v", bad)
		}
	}
	if _, err := s.edit(base, Change{RemoveRuleSet: "absent"}); err == nil {
		t.Fatal("removed nonexistent set")
	}
}
