//go:build release

package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/service"
	"github.com/imbytecat/mio/test/fixtures"
	"github.com/imbytecat/mio/web"
)

func TestEmbeddedRelease(t *testing.T) {
	doc, network, err := fixtures.Load()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, err := service.Open(dir, doc, &http.Client{Transport: network}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Restart with the empty factory seed and no working upstreams.
	s, err = service.Open(dir, engine.Seed, &http.Client{Transport: fixtures.Network{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	handler := s.Handler("fixture-admin", web.FS())
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer fixture-admin")
		handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("GET %s returned %d", path, w.Code)
		}
		return w
	}
	if !strings.Contains(get("/").Body.String(), "/assets/") {
		t.Fatal("missing embedded web app")
	}
	var view service.View
	if err := json.Unmarshal(get("/api/state").Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Subscriptions) != 3 || len(view.Rules) == 0 {
		t.Fatal("lost configuration after restart")
	}
	for _, src := range append(view.Sources, view.Rules...) {
		if src.Failure != "" || src.Count == 0 {
			t.Errorf("missing fixture for %s", src.Name)
		}
	}
	for _, sub := range view.Subscriptions {
		w := get("/subscriptions/" + sub.Name)
		if w.Header().Get("Subscription-Userinfo") == "" {
			t.Errorf("missing usage for %s", sub.Name)
		}
		checkSubscription(t, sub.Name, w.Body.Bytes())
	}
}
