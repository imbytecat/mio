package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
	"go.yaml.in/yaml/v3"
)

func TestIndependentConfigComposition(t *testing.T) {
	dir := t.TempDir()
	const doc = `version: 2
refresh: {nodes: 60, rules: 60, localRulesOnly: true}
policies: [{name: main}]
fallback: {china: DIRECT, other: REJECT}
roles: [{name: main}]
sources:
 - name: fixture-feed
   adapter: nodes
   role: main
   params: {text: 'trojan://fixture-secret@node.example:443#Test'}
groups:
 - {name: Office, type: select, prepend: [Auto]}
 - {name: Auto, type: url-test, sources: [fixture-feed]}
 - {name: Games, type: select, prepend: [DIRECT]}
sections:
 - name: first
   routes: [{rule: 'DOMAIN,work.example',target: Office}]
 - name: second
   routes: [{rule: 'DOMAIN,play.example',target: Games}]
`
	s, err := Open(dir, []byte(doc), http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := newTestPanel(t, s)
	sub := engine.Subscription{Title: "Office", Policy: "main", Sources: []string{"fixture-feed"}, Groups: engine.Selection{}, Sections: engine.Selection{"first"}}
	preview := p.admin("POST", "/api/preview", Change{Base: 1, Subscription: &sub}, 200)
	var trial Preview
	if json.Unmarshal(preview, &trial) != nil || trial.Inspection == nil || bytes.Contains(preview, []byte("fixture-secret")) {
		t.Fatal("sensitive or invalid preview")
	}
	req := draftConfigRequest{Key: trial.Key, Name: trial.SubscriptionID}
	p.request("POST", "/api/preview/config", "", req, 401)
	var pending string
	if json.Unmarshal(p.admin("POST", "/api/preview/config", req, 200), &pending) != nil || !strings.Contains(pending, "fixture-secret") {
		t.Fatal("explicit draft YAML missing")
	}
	if len(trial.Inspection.Groups) != 2 || trial.Inspection.Groups[1].Name != "Auto" || !slices.Equal(trial.Inspection.Groups[1].Proxies, []string{"Test"}) {
		t.Fatal("missing group dependency")
	}
	p.admin("POST", "/api/apply", applyRequest{Key: trial.Key}, 200)
	p.admin("POST", "/api/preview/config", req, 409)
	sub.Sections = engine.Selection{}
	second := p.save(Change{Base: 2, Subscription: &sub})
	firstYAML := p.admin("GET", "/subscriptions/"+trial.SubscriptionID, nil, 200)
	if string(firstYAML) != pending || strings.Contains(pending, "Games") || !strings.Contains(pending, "DOMAIN,work.example,Office") {
		t.Fatal("download differed from selected draft")
	}
	if tpl := p.admin("GET", "/templates/routing", nil, 200); bytes.Contains(tpl, []byte("fixture-feed")) || bytes.Contains(tpl, []byte("fixture-secret")) {
		t.Fatal("template leaked local binding")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, engine.Seed, http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	secondSub := s.read().doc.Subscriptions[1]
	if secondSub.Sections == nil || secondSub.Groups == nil {
		t.Fatal("lost explicit empty selection after restart")
	}
	body, err := s.read().render(secondSub)
	var config struct {
		Rules  []string
		Groups []engine.Group `yaml:"proxy-groups"`
	}
	if err != nil || yaml.Unmarshal(body, &config) != nil || len(config.Groups) != 0 || !slices.Equal(config.Rules, []string{"GEOIP,CN,DIRECT", "MATCH,REJECT"}) {
		t.Fatal("second subscription inherited excluded rules or groups", err)
	}
	for id, want := range map[string]string{trial.SubscriptionID: "Office", second.SubscriptionID: ""} {
		got, err := s.resolve(t.Context(), resolveRequest{Host: "work.example", Subscription: id})
		if err != nil || got.Target != want {
			t.Fatal("replay differs from download", err)
		}
	}
}
