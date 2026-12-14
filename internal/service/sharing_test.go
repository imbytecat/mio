package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/test/fixtures"
)

const fixturePassword = "fixture-admin-password"

type testPanel struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func newTestPanel(t *testing.T, s *Service) testPanel {
	t.Helper()
	p := testPanel{t: t, h: s.Handler(fstest.MapFS{})}
	code, err := s.SetupCode()
	if err != nil || code == "" {
		t.Fatal("no initial setup code", err)
	}
	w := p.send("POST", "/api/setup", "", nil, map[string]string{"code": code, "password": fixturePassword}, 200)
	p.cookie = w.Result().Cookies()[0]
	return p
}

func (p testPanel) admin(method, path string, input any, status int) []byte {
	p.t.Helper()
	return p.send(method, path, "", p.cookie, input, status).Body.Bytes()
}

func (p testPanel) request(method, path, key string, input any, status int) []byte {
	p.t.Helper()
	return p.send(method, path, key, nil, input, status).Body.Bytes()
}

func (p testPanel) send(method, path, key string, cookie *http.Cookie, input any, status int) *httptest.ResponseRecorder {
	p.t.Helper()
	var body bytes.Buffer
	if input != nil {
		if err := json.NewEncoder(&body).Encode(input); err != nil {
			p.t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, &body)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	if w.Code != status {
		p.t.Fatalf("%s %s: got HTTP %d, want %d", method, r.URL.Path, w.Code, status)
	}
	return w
}

func (p testPanel) save(c Change) Preview {
	p.t.Helper()
	var result Preview
	body := p.admin("POST", "/api/preview", c, 200)
	if err := json.Unmarshal(body, &result); err != nil {
		p.t.Fatal(err)
	}
	p.admin("POST", "/api/apply", map[string]string{"key": result.Key}, 200)
	return result
}

func TestIndependentSharing(t *testing.T) {
	_, network, err := fixtures.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, err := Open(dir, engine.Seed, &http.Client{Transport: network}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	panel := newTestPanel(t, s)
	// Identical subscription, aliases and display names are intentional.
	feed := engine.Source{Title: "JMS", Role: "dialer", Adapter: "clash", Params: map[string]any{"url": "https://jmssub.net/members/getsub.php?service=1001&id=00000000-0000-4000-8000-000000000001&format=clash&exclude=6", "preset": "justmysocks"}}
	first := panel.save(Change{Base: 1, Source: &feed, Subscription: &engine.Subscription{Title: "重复", Policy: "standard"}})
	second := panel.save(Change{Base: 2, Source: &feed, Subscription: &engine.Subscription{Title: "重复", Policy: "standard", Sources: []string{first.SourceID}}})
	if first.SourceID == second.SourceID || first.SubscriptionID == second.SubscriptionID {
		t.Fatal("two independent purchases replaced each other")
	}
	third := panel.save(Change{Base: 3, RuleSet: &RuleSetEdit{Title: "JMS", Section: "Local", Rules: "DOMAIN,work.example", Target: "DIRECT"}})
	if third.RuleSetID == "" {
		t.Fatal("cannot reference added rule set")
	}
	var combined struct{ Proxies []engine.Node }
	get := func(path string) []byte { return panel.request("GET", path, "", nil, 200) }
	links := map[string]string{}
	for _, item := range []struct{ kind, name string }{
		{"subscriptions", second.SubscriptionID}, {"providers", first.SourceID}, {"providers", second.SourceID}, {"rules", third.RuleSetID}, {"templates", "routing"},
	} {
		resource := "/" + item.kind + "/" + item.name
		issue := func() Link {
			t.Helper()
			var l Link
			if err := json.Unmarshal(panel.admin("POST", "/api/links", linkRequest{Base: 4, Kind: item.kind, Name: item.name, Label: "同名设备"}, 200), &l); err != nil {
				t.Fatal(err)
			}
			return l
		}
		a, b := issue(), issue()
		if a.ID == b.ID || a.Token == b.Token || a.Token == "" || a.Token == a.ID {
			t.Fatal("non-independent link")
		}
		for _, path := range []string{"/api/state", "/api/links"} {
			data := panel.admin("GET", path, nil, 200)
			if bytes.Contains(data, []byte(a.Token)) || bytes.Contains(data, []byte("fixture-password")) {
				t.Fatal("token or nodes in list")
			}
		}
		if !bytes.Contains(panel.admin("GET", "/api/links/"+a.ID, nil, 200), []byte(a.Token)) {
			t.Fatal("explicit copy failed")
		}
		get(resource + "?token=" + a.Token)
		panel.admin("DELETE", "/api/links/"+a.ID, nil, 200)
		panel.request("GET", resource+"?token="+a.Token, "", nil, 401)
		panel.request("GET", resource+"?token="+b.ID, "", nil, 401)
		links[item.name] = resource + "?token=" + b.Token
		get(links[item.name])
	}
	if err := yaml.Unmarshal(get(links[second.SubscriptionID]), &combined); err != nil {
		t.Fatal(err)
	}
	if len(combined.Proxies) != 10 || combined.Proxies[0]["name"] == combined.Proxies[5]["name"] {
		t.Fatal("both batches and distinct names must survive composition")
	}
	if !strings.Contains(combined.Proxies[5]["name"].(string), second.SourceID) {
		t.Fatal("renamed node lost its source identity")
	}
	feed.Name = second.SourceID
	feed.Label = "changed"
	panel.save(Change{Base: 4, Source: &feed})
	if bytes.Contains(get(links[first.SourceID]), []byte("@changed")) || !bytes.Contains(get(links[second.SourceID]), []byte("@changed")) {
		t.Fatal("editing the second feed changed a different share")
	}
	var rules struct{ Payload []string }
	if err := yaml.Unmarshal(get(links[third.RuleSetID]), &rules); err != nil || !slices.Equal(rules.Payload, []string{"DOMAIN,work.example"}) {
		t.Fatal("rule provider must contain just match conditions", err)
	}
	template := get(links["routing"])
	for _, private := range []string{"fixture-password", "subscriptionId", first.SourceID, "proxies:", "subscriptions:", "https://raw.githubusercontent.com", "overrides:"} {
		if bytes.Contains(template, []byte(private)) {
			t.Errorf("template includes private field %s", private)
		}
	}
	panel.save(Change{Base: 5, Template: string(template)})
	if len(s.read().doc.Sources) != 2 || len(s.read().doc.Subscriptions) != 2 {
		t.Fatal("template replaced recipient sources")
	}
	panel.save(Change{Base: 6, RemoveRuleSet: third.RuleSetID})
	panel.request("GET", links[third.RuleSetID], "", nil, 401)
	panel.save(Change{Base: 7, Restore: 6})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, engine.Seed, &http.Client{Transport: fixtures.Network{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	panel.h = s.Handler(fstest.MapFS{})
	panel.admin("GET", "/api/state", nil, 200)
	panel.request("GET", links[third.RuleSetID], "", nil, 401)
	get(links[second.SubscriptionID])
	get(links[first.SourceID])
	get(links[second.SourceID])
}

func TestLocalOnlyNeverFetchesRules(t *testing.T) {
	s := setup(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("DOMAIN,remote.example")) }))
	defer server.Close()
	p := newTestPanel(t, s)
	d := *s.read().doc
	d.Sections = []engine.Section{{Name: "remote", Routes: []engine.Route{{Set: "fixture", Target: "REJECT"}}}}
	d.RuleSets = []engine.RuleSet{{Name: "fixture", URL: server.URL, Format: "surge"}}
	raw, err := yaml.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	p.save(Change{Base: 1, Document: string(raw)})
	if err := s.RefreshAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(s.read().snapshots) != 0 {
		t.Fatal("local mode fetched a rule list")
	}
	p.save(Change{Base: 2, Refresh: &engine.Refresh{Nodes: 60, Rules: 60}})
	if len(s.read().snapshots) != 0 {
		t.Fatal("preview or apply fetched rules")
	}
	if err := s.RefreshAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	template := p.admin("GET", "/templates/routing", nil, 200)
	if bytes.Contains(template, []byte(server.URL)) || !bytes.Contains(template, []byte("DOMAIN,remote.example")) {
		t.Fatal("template should materialize upstream rules without their addresses")
	}
	p.save(Change{Base: 3, Refresh: &engine.Refresh{Nodes: 60, Rules: 60, LocalRulesOnly: true}})
	v := s.read()
	r, err := v.rules(0)
	if err != nil || len(v.snapshots) != 0 || r.Resolve("remote.example").Target != "" || len(r.Resolve("remote.example").Missing) > 0 {
		t.Fatal("disabled remote rules still active", err)
	}
}
