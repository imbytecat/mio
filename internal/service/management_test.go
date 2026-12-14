package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
)

func TestTrialBeforeSavingSource(t *testing.T) {
	var requests atomic.Int32
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/ok" {
			http.Error(w, "private fixture upstream", 502)
			return
		}
		fmt.Fprintln(w, "proxies:")
		for i := range 14 {
			fmt.Fprintf(w, "  - {name: Alpha%d, type: trojan, server: n%d.example, port: 443, password: fixture-private}\n", i, i)
		}
	}))
	defer feed.Close()
	s := setup(t)
	p := newTestPanel(t, s)
	src := &engine.Source{Title: "Feed", Adapter: "clash", Role: "dialer", Params: map[string]any{"url": feed.URL + "/bad"}}
	change := Change{Base: 1, Source: src}
	if _, err := s.preview(t.Context(), change); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("bad response admitted", err)
	}
	address := feed.URL + "/ok?token=fixture-secret"
	src.Params["url"] = address
	src.Include = []string{"absent"}
	if _, err := s.preview(t.Context(), change); err == nil {
		t.Fatal("empty filtered source admitted")
	}
	src.Include = nil
	src.Exclude = []string{"Alpha7"}
	var view Preview
	raw := p.admin("POST", "/api/preview", change, 200)
	if json.Unmarshal(raw, &view) != nil || view.Inspection == nil || len(view.Inspection.Nodes) != 13 || view.Inspection.Nodes[12].Name != "Alpha13" || bytes.Contains(raw, []byte("fixture-private")) || bytes.Contains(raw, []byte("fixture-secret")) {
		t.Fatal("incomplete or sensitive trial")
	}
	if len(s.read().doc.Sources) != 0 || len(s.read().snapshots) != 0 {
		t.Fatal("trial already published")
	}
	p.admin("POST", "/api/apply", applyRequest{Key: view.Key}, 200)
	p.request("GET", "/api/source/"+view.SourceID+"/url", "", nil, 401)
	p.request("GET", "/api/nodes/providers/"+view.SourceID, "", nil, 401)
	var url string
	if json.Unmarshal(p.admin("GET", "/api/source/"+view.SourceID+"/url", nil, 200), &url) != nil || url != address {
		t.Fatal("saved address changed")
	}
	if bytes.Contains(p.admin("GET", "/api/state", nil, 200), []byte("fixture-secret")) {
		t.Fatal("state returned upstream credentials")
	}
	var inspection nodeInspection
	if json.Unmarshal(p.admin("GET", "/api/nodes/providers/"+view.SourceID, nil, 200), &inspection) != nil || len(inspection.Nodes) != 13 || requests.Load() != 3 {
		t.Fatal("saved preview did not reuse trial snapshot", requests.Load())
	}
	src.Name = view.SourceID
	src.Params["url"] = feed.URL + "/failed-replacement"
	if _, err := s.preview(t.Context(), Change{Base: 2, Source: src}); err == nil || s.read().snapshots[view.SourceID].Count != 13 || s.read().doc.Sources[0].Params["url"] != address {
		t.Fatal("failed edit changed live source")
	}
}

func TestManageRuleAndReferenceSeparately(t *testing.T) {
	s := ruleSetService(t)
	panel := newTestPanel(t, s)
	unused := panel.save(Change{Base: 1, RuleSet: &RuleSetEdit{Title: "work", Rules: "DOMAIN,office.example"}})
	resolve := func() string {
		rules, err := s.read().rules(1)
		if err != nil {
			t.Fatal(err)
		}
		return rules.Resolve("office.example").Target
	}
	if resolve() != "DIRECT" {
		t.Fatal("unused set applied")
	}
	panel.save(Change{Base: 2, Route: &RouteEdit{Action: "insert", Set: unused.RuleSetID, Section: "normal", Target: "REJECT"}})
	if resolve() != "REJECT" {
		t.Fatal("reference precedence")
	}
	panel.save(Change{Base: 3, RuleSet: &RuleSetEdit{Name: unused.RuleSetID, Title: "edited", Rules: "DOMAIN,other.example"}})
	if resolve() != "DIRECT" || len(s.read().doc.RuleSets) != 3 {
		t.Fatal("editing set failed to update reference")
	}
	panel.save(Change{Base: 4, Route: &RouteEdit{Action: "replace", Section: "normal", Rule: "DOMAIN-SUFFIX,office.example", Target: "REJECT"}})
	if resolve() != "REJECT" {
		t.Fatal("inline condition did not match")
	}
	p, err := s.preview(t.Context(), Change{Base: 5, Route: &RouteEdit{Action: "move", Section: "normal", Position: new(1)}})
	if err != nil || resolve() != "REJECT" {
		t.Fatal("preview leaked", err)
	}
	if _, err = s.commit(t.Context(), p.Key); err != nil || resolve() != "DIRECT" {
		t.Fatal("new priority ignored", err)
	}
	panel.save(Change{Base: 6, Route: &RouteEdit{Action: "move", Section: "normal", Index: 1, Destination: "protected", Position: new(0)}})
	if s.read().doc.Sections[0].Routes[0].Rule != "DOMAIN-SUFFIX,office.example" {
		t.Fatal("move changed condition")
	}
	if resolve() != "REJECT" {
		t.Fatal("cross-section move ignored")
	}
	panel.save(Change{Base: 7, Route: &RouteEdit{Action: "delete", Section: "protected"}})
	if resolve() != "DIRECT" || !exists(s.read().doc, "rules", unused.RuleSetID) {
		t.Fatal("deleting one rule removed a provider")
	}
	for _, bad := range []RouteEdit{{Action: "insert", Section: "normal", Target: "DIRECT", Set: "general", Rule: "DOMAIN,one.example"}, {Action: "replace", Section: "normal", Position: new(55), Set: "general", Target: "DIRECT"}, {Action: "delete", Section: "normal", Index: 55}} {
		if _, err = s.preview(t.Context(), Change{Base: 8, Route: &bad}); err == nil {
			t.Fatal("accepted malformed rule edit")
		}
	}
}

func TestEditSavedRemoteRule(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "+.office.example") }))
	defer server.Close()
	s := ruleSetService(t)
	p := newTestPanel(t, s)
	addr := server.URL + "/?token=fixture-private"
	p.save(Change{Base: 1, RuleSet: &RuleSetEdit{Name: "OldList", Title: "remote", URL: addr, Format: "domain", Fetch: true}})
	if bytes.Contains(p.admin("GET", "/api/state", nil, 200), []byte("fixture-private")) {
		t.Fatal("state leaked URL")
	}
	p.request("GET", "/api/rules/OldList", "", nil, 401)
	if !bytes.Contains(p.admin("GET", "/api/rules/OldList", nil, 200), []byte("DOMAIN-SUFFIX,office.example")) {
		t.Fatal("effective snapshot missing")
	}
	p.save(Change{Base: 2, RuleSet: &RuleSetEdit{Name: "OldList", Title: "local", Rules: "DOMAIN,local.example"}})
	if len(s.read().snapshots) != 0 || len(s.read().doc.Sections[1].Routes) != 3 {
		t.Fatal("remote to local lost references or kept stale data")
	}
}
