package service

import (
	"reflect"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
)

func TestProxyGroupRenamePreservesReferencesAndPublishedDocument(t *testing.T) {
	document := func(name string) engine.Document {
		return engine.Document{
			Groups: []engine.Group{
				{Name: name, Type: "url-test", Sources: []string{"hop"}, GroupOptions: engine.GroupOptions{Tolerance: new(40)}, Note: "hop"},
				{Name: "front", Type: "select", Pool: "hop", Prepend: []string{"DIRECT", name}},
				{Name: "back", Type: "select", Append: []string{name, "REJECT"}},
			},
			Policies: []engine.Policy{
				{Name: "default"},
				{Name: "custom", Groups: map[string]engine.Options{
					name:    {Append: []string{}},
					"front": {Prepend: []string{}, Append: []string{name}},
					"back":  {Prepend: []string{name}, Append: []string{}},
				}},
			},
			Roles: []engine.Role{{Name: "entry"}, {Name: "exit", Via: name}},
			Sections: []engine.Section{{Name: "hop", BeforeOverrides: true, Routes: []engine.Route{
				{Rule: "DOMAIN,hop.example", Target: name},
				{Set: "hop", Target: "DIRECT"},
				{Set: "other", Target: name},
			}}},
			Fallback:     engine.Fallback{China: name, Other: name},
			Overrides:    []engine.Override{{Host: "hop.example", Target: name, IncludeSubdomains: true}},
			Expectations: []engine.Expectation{{Host: "hop.example", Target: new(name)}, {Host: "other.example", Upstream: true}},
			Subscriptions: []engine.Subscription{
				{Name: "all", Sources: []string{"hop"}},
				{Name: "custom", Sources: []string{"hop"}, Groups: []string{"front", name, "back"}, Sections: []string{"hop"}},
			},
		}
	}
	base := document("hop")
	draft := base
	group := base.Groups[0]
	group.Name = "relay"
	group.Note = "updated"
	if _, err := editProxyGroup(&draft, ProxyGroupEdit{Action: "update", Name: "hop", Group: &group}); err != nil {
		t.Fatal(err)
	}
	want := document("relay")
	want.Groups[0].Note = group.Note
	if !reflect.DeepEqual(draft, want) {
		t.Fatalf("rename changed unrelated settings or lost a reference: %+v", draft)
	}
	if !reflect.DeepEqual(base, document("hop")) {
		t.Fatal("rename preview changed the published configuration")
	}
}

func TestProxyGroupDeletePreservesExplicitSelections(t *testing.T) {
	document := func() engine.Document {
		return engine.Document{
			Groups: []engine.Group{{Name: "spare"}, {Name: "main"}},
			Policies: []engine.Policy{{Name: "custom", Groups: map[string]engine.Options{
				"spare": {Prepend: []string{"main"}}, "main": {Append: []string{}},
			}}},
			Subscriptions: []engine.Subscription{
				{Name: "all"},
				{Name: "one", Groups: []string{"spare"}},
				{Name: "both", Groups: []string{"spare", "main"}, Sections: []string{"spare"}},
			},
		}
	}
	base := document()
	draft := base
	if _, err := editProxyGroup(&draft, ProxyGroupEdit{Action: "delete", Name: "spare"}); err != nil {
		t.Fatal(err)
	}
	want := document()
	want.Groups = want.Groups[1:]
	delete(want.Policies[0].Groups, "spare")
	want.Subscriptions[1].Groups = []string{}
	want.Subscriptions[2].Groups = []string{"main"}
	if !reflect.DeepEqual(draft, want) || !reflect.DeepEqual(base, document()) {
		t.Fatalf("deletion changed inherited selections, other settings or the published version: %+v", draft)
	}
}

func TestProxyGroupDeletionNamesDependency(t *testing.T) {
	for _, tc := range []struct {
		dependency string
		doc        engine.Document
	}{
		{"front", engine.Document{Groups: []engine.Group{{Name: "front", Prepend: []string{"hop"}}}}},
		{"custom", engine.Document{Policies: []engine.Policy{{Name: "custom", Groups: map[string]engine.Options{"front": {Append: []string{"hop"}}}}}}},
		{"exit", engine.Document{Roles: []engine.Role{{Name: "exit", Via: "hop"}}}},
		{"office", engine.Document{Sections: []engine.Section{{Name: "office", Routes: []engine.Route{{Target: "hop"}}}}}},
		{"兜底", engine.Document{Fallback: engine.Fallback{Other: "hop"}}},
		{"rule.example", engine.Document{Overrides: []engine.Override{{Host: "rule.example", Target: "hop"}}}},
		{"check.example", engine.Document{Expectations: []engine.Expectation{{Host: "check.example", Target: new("hop")}}}},
	} {
		d := tc.doc
		d.Groups = append(d.Groups, engine.Group{Name: "hop"})
		d.Subscriptions = []engine.Subscription{{Groups: []string{"hop"}}}
		_, err := editProxyGroup(&d, ProxyGroupEdit{Action: "delete", Name: "hop"})
		if err == nil || !strings.Contains(err.Error(), tc.dependency) || d.Groups[len(d.Groups)-1].Name != "hop" || d.Subscriptions[0].Groups[0] != "hop" {
			t.Errorf("deletion should identify %s and leave the document intact: %v", tc.dependency, err)
		}
	}
}

func TestProxyGroupCreateOwnsSettings(t *testing.T) {
	var d engine.Document
	group := engine.Group{Name: "fast", Type: "url-test", Sources: []string{"local"}, GroupOptions: engine.GroupOptions{Tolerance: new(15), Lazy: new(false)}}
	if _, err := editProxyGroup(&d, ProxyGroupEdit{Action: "create", Group: &group}); err != nil {
		t.Fatal(err)
	}
	group.Sources[0] = "remote"
	*group.Tolerance = 30
	*group.Lazy = true
	if got := d.Groups[0]; got.Sources[0] != "local" || *got.Tolerance != 15 || *got.Lazy {
		t.Fatal("changes to the submitted group leaked into the draft")
	}
}

func TestProxyGroupNameConflictsCannotOverwritePolicy(t *testing.T) {
	d := engine.Document{
		Groups: []engine.Group{{Name: "first"}, {Name: "second"}},
		Policies: []engine.Policy{{Name: "custom", Groups: map[string]engine.Options{
			"first": {Prepend: []string{"DIRECT"}}, "second": {Append: []string{}},
		}}},
	}
	for _, change := range []ProxyGroupEdit{
		{Action: "create", Group: &engine.Group{Name: "second"}},
		{Action: "update", Name: "first", Group: &engine.Group{Name: "second"}},
		{Action: "update", Name: "first", Group: &engine.Group{Name: "DIRECT"}},
	} {
		if _, err := editProxyGroup(&d, change); err == nil {
			t.Errorf("allowed conflicting name %q", change.Group.Name)
		}
	}
	if opts, ok := d.Policies[0].Groups["second"]; !ok || opts.Append == nil || opts.Prepend != nil {
		t.Fatal("conflicting edit overwrote the second group's policy")
	}
}
