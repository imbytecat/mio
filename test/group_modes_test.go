package test

import (
	"os"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/kernel"
	"go.yaml.in/yaml/v3"
)

func TestMihomoGroupModes(t *testing.T) {
	k, err := kernel.Open(os.Getenv("MIO_TEST_KERNEL"), "../.cache")
	if err != nil {
		t.Fatal(err)
	}
	d := engine.Document{Version: 2, Refresh: engine.Refresh{Nodes: 60, Rules: 60}, Fallback: engine.Fallback{China: "DIRECT", Other: "DIRECT"}, Roles: []engine.Role{{Name: "entry"}, {Name: "exit", Via: "Front"}}, Policies: []engine.Policy{{Name: "default"}}, Sources: []engine.Source{{Name: "first", Role: "entry", Adapter: "nodes", Params: map[string]any{"text": "{name: A, type: socks5, server: a.example, port: 1080}"}}, {Name: "second", Role: "exit", Adapter: "nodes", Params: map[string]any{"text": "{name: B, type: socks5, server: b.example, port: 1081}"}}}}
	sub := engine.Subscription{Name: "fixture", Policy: "default", Sources: []string{"first", "second"}}
	d.Groups = []engine.Group{
		{Name: "Front", Type: "select", Prepend: []string{"Backup", "DIRECT"}},
		{Name: "Speed", Type: "url-test", Sources: []string{"first"}, GroupOptions: engine.GroupOptions{Tolerance: new(75)}},
		{Name: "Backup", Type: "fallback", Prepend: []string{"Speed", "DIRECT"}, GroupOptions: engine.GroupOptions{URL: "https://check.example/204", Interval: 90, Timeout: 1300, MaxFailedTimes: 4, ExpectedStatus: "204/302", Lazy: new(false), DisableUDP: true}},
	}
	for _, strategy := range []string{"round-robin", "consistent-hashing", "sticky-sessions"} {
		opts := engine.GroupOptions{Strategy: strategy}
		if strategy != "round-robin" {
			opts.HashKey = "in-user"
		}
		d.Groups = append(d.Groups, engine.Group{Name: strategy, Type: "load-balance", Sources: sub.Sources, GroupOptions: opts})
	}
	if err := engine.Validate(&d); err != nil {
		t.Fatal(err)
	}
	batches := map[string][]engine.Node{}
	for _, s := range d.Sources {
		nodes, _, err := engine.Nodes(s, "")
		if err != nil {
			t.Fatal(err)
		}
		batches[s.Name] = nodes
	}
	body, err := engine.Compose(&d, sub, batches, []string{"DOMAIN,skip.example,PASS", "DOMAIN-SUFFIX,example,round-robin", "MATCH,Front"})
	if err != nil {
		t.Fatal(err)
	}
	var output struct {
		Groups  []map[string]any `yaml:"proxy-groups"`
		Proxies []engine.Node
	}
	if err := yaml.Unmarshal(body, &output); err != nil {
		t.Fatal(err)
	}
	g := output.Groups
	if len(g) != 6 || g[1]["tolerance"] != 75 || g[2]["lazy"] != false || g[2]["disable-udp"] != true || g[2]["max-failed-times"] != 4 || g[2]["expected-status"] != "204/302" || g[2]["interval"] != 90 || g[2]["timeout"] != 1300 || output.Proxies[1]["dialer-proxy"] != "Front" {
		t.Fatal("group settings or dialer missing from output")
	}
	if g[3]["hash-key"] != nil || g[4]["hash-key"] != "in-user" || g[5]["hash-key"] != "in-user" {
		t.Fatal("invalid hash-key mapping")
	}
	for _, entry := range g[3:] {
		if entry["strategy"] != entry["name"] || entry["type"] != "load-balance" {
			t.Errorf("incorrect strategy: %v", entry)
		}
	}
	if k != nil {
		if err := k.Check(t.Context(), body); err != nil {
			t.Fatal(err)
		}
		t.Logf("Mihomo %s accepted all four modes and three balancing strategies", k.Version())
	}
}
