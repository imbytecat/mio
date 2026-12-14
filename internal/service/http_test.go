package service

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

func TestDeviceAndAdmin(t *testing.T) {
	s := setup(t)
	panel := newTestPanel(t, s)
	h := panel.h
	call := func(method, path, body string, login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if login {
			r.AddCookie(panel.cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if call("GET", "/api/state?token=fixture-only", "", false).Code != 401 {
		t.Fatal("URL authentication")
	}
	if call("GET", "/unknown", "", false).Code != 404 {
		t.Error("unknown path")
	}
	panel.request("GET", "/api/state", fixturePassword, nil, 401)
	d := *s.read().doc
	d.RuleSets = nil
	d.Sections = nil
	d.Expectations = nil
	d.Sources = []engine.Source{{Name: "test", Adapter: "nodes", Role: "dialer", Params: map[string]any{"text": "trojan://fixture-password@demo.example:443#Example"}}}
	d.Subscriptions = []engine.Subscription{{Name: "test", Policy: "standard", Sources: []string{"test"}}}
	data, err := yaml.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	change, _ := json.Marshal(Change{Base: 1, Document: string(data)})
	w := call("POST", "/api/preview", string(change), true)
	var p Preview
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatal(w.Body.String())
	}
	if call("POST", "/api/apply", `{"key":"`+p.Key+`"}`, true).Code != 200 {
		t.Fatal("apply")
	}
	w = call("POST", "/api/links", `{"kind":"subscriptions","name":"test","label":"phone","base":2}`, true)
	var l Link
	if json.Unmarshal(w.Body.Bytes(), &l) != nil || l.ID == "" {
		t.Fatal("create link")
	}
	path := "/subscriptions/test?token=" + l.Token
	if call("GET", "/subscriptions/test?token=invalid", "", true).Code != 401 {
		t.Fatal("panel cookie bypassed an invalid share token")
	}
	if call("GET", "/providers/test?token="+l.Token, "", false).Code != 401 {
		t.Fatal("cross-target access")
	}
	w = call("GET", path, "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "fixture-password") {
		t.Fatal("invalid device config")
	}
	w = call("GET", "/api/state", "", true)
	var v View
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Links[0].Version != 2 || strings.Contains(w.Body.String(), "fixture-password") {
		t.Fatal("invalid dashboard")
	}
	call("DELETE", "/api/links/"+l.ID, "", true)
	if call("GET", path, "", false).Code != 401 {
		t.Fatal("revocation")
	}
}
