package service

import (
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

func TestPreviewUndo(t *testing.T) {
	s := setup(t)
	start := s.read()
	c := Change{Base: start.id, Source: &engine.Source{Title: "demo", Role: "dialer", Adapter: "nodes", Params: map[string]any{"text": "trojan://fixture-password@host.example:443#Fixture\nunknown://skip.example"}}, Subscription: &engine.Subscription{Title: "phone", Policy: "standard"}, Device: "Test"}
	preview, err := s.preview(t.Context(), c)
	if err != nil || preview.Skipped != 1 || preview.Nodes != 1 {
		t.Fatal(preview, err)
	}
	if len(s.read().doc.Sources) != 0 {
		t.Fatal("preview changed source")
	}
	second, err := s.preview(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.commit(t.Context(), preview.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.commit(t.Context(), second.Key); err != conflict {
		t.Fatal("stale commit accepted")
	}
	view, err := s.view(true)
	if err != nil || len(view.Links) != 1 {
		t.Fatal("device not created", err)
	}
	apply := func(change Change) {
		t.Helper()
		p, err := s.preview(t.Context(), change)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.commit(t.Context(), p.Key); err != nil {
			t.Fatal(err)
		}
	}
	apply(Change{Base: id, Override: &OverrideEdit{Override: engine.Override{Host: "demo.example", Target: "DIRECT"}}})
	rules, _ := s.read().rules(time.Now().Unix())
	if rules.Resolve("demo.example").Target != "DIRECT" {
		t.Fatal("override not effective")
	}
	apply(Change{Base: s.read().id, Restore: start.id})
	apply(Change{Base: s.read().id, Restore: id})
	view, err = s.view(true)
	if err != nil || len(view.Links) != 0 || len(view.Sources) != 1 || len(view.Overrides) != 0 {
		t.Fatal("restore resurrected a link or override", err)
	}
}

func TestRouteDraftIsolation(t *testing.T) {
	s := setup(t)
	v := s.read()
	sec := v.doc.Sections[0]
	text := "DOMAIN,fixture.example"
	p, err := s.preview(t.Context(), Change{Base: v.id, Route: &RouteEdit{Action: "replace", Section: sec.Name, Index: 0, Target: "REJECT", Rule: text}})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := v.rules(1)
	if before.Resolve("fixture.example").Target == "REJECT" {
		t.Fatal("draft leaked into published rules")
	}
	if _, err := s.commit(t.Context(), p.Key); err != nil {
		t.Fatal(err)
	}
	after, _ := s.read().rules(1)
	if after.Resolve("fixture.example").Target != "REJECT" {
		t.Fatal("route was not changed")
	}
}

func TestTrackedHostAfterRemoval(t *testing.T) {
	s := setup(t)
	for _, o := range []OverrideEdit{
		{Override: engine.Override{Host: "tracked.example", Target: "DIRECT"}, Track: true},
		{Override: engine.Override{Host: "tracked.example"}},
	} {
		p, err := s.preview(t.Context(), Change{Base: s.read().id, Override: &o})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.commit(t.Context(), p.Key); err != nil {
			t.Fatal(err)
		}
	}
	view, err := s.view(true)
	if err != nil || len(view.Drift) != 1 || view.Drift[0].Host != "tracked.example" {
		t.Fatal("long-term expectation lost", err)
	}
}
