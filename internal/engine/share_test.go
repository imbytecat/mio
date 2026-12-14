package engine

import (
	"bytes"
	"testing"
)

func TestOptionalTailnetIsPerSubscription(t *testing.T) {
	d, err := ReadDocument(Seed)
	if err != nil {
		t.Fatal(err)
	}
	d.Tailnet = "mesh.example"
	d.Sources = []Source{{Name: "mio", Role: "dialer"}}
	sub := Subscription{Policy: "standard", Sources: []string{"mio"}}
	for _, kind := range []string{"tailscale", "ss"} {
		body, err := Compose(d, sub, map[string][]Node{"mio": {{"type": kind, "name": "Fixture"}}}, nil)
		if err != nil || bytes.Contains(body, []byte("ts://Fixture")) != (kind == "tailscale") {
			t.Fatal("MagicDNS must only be present alongside its outbound", err)
		}
	}
}

func TestTemplateRejectsPrivateOrRemoteData(t *testing.T) {
	d, err := ReadDocument(Seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"version: 2\nsources: []", "version: 2\nruleSets: [{name: test, url: https://rules.example, format: domain}]", "version: 1\n", "version: 2\n---\nversion: 2"} {
		if ApplyTemplate(d, []byte(text)) == nil {
			t.Fatal("accepted invalid template")
		}
	}
}
