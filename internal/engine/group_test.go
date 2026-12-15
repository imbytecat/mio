package engine

import (
	"go.yaml.in/yaml/v3"
	"slices"
	"strings"
	"testing"
)

func TestNativeGroupConstraints(t *testing.T) {
	for _, g := range []Group{
		{Type: "relay"},
		{Type: "select", GroupOptions: GroupOptions{Strategy: "round-robin"}},
		{Type: "url-test", GroupOptions: GroupOptions{Tolerance: new(-1)}},
		{Type: "fallback", GroupOptions: GroupOptions{Tolerance: new(40)}},
		{Type: "fallback", GroupOptions: GroupOptions{URL: "not-a-url"}},
		{Type: "fallback", GroupOptions: GroupOptions{ExpectedStatus: "OK"}},
		{Type: "load-balance", GroupOptions: GroupOptions{Strategy: "unsupported"}},
		{Type: "load-balance", GroupOptions: GroupOptions{Strategy: "round-robin", HashKey: "in-user"}},
		{Type: "load-balance", GroupOptions: GroupOptions{HashKey: "device"}},
	} {
		if err := g.validateOptions(); err == nil {
			t.Errorf("accepted invalid group: %+v", g)
		}
	}
}

func TestDialerFollowsSourceNames(t *testing.T) {
	const text = "proxies: [{name: Front,type: http}, {name: Exit,type: socks5,dialer-proxy: Front}]"
	a, b := inlineNodes(text), inlineNodes(text)
	a.Name = "first"
	b.Name = "second"
	d := Document{Sources: []Source{a, b}, Policies: []Policy{{Name: "default"}}}
	sub := Subscription{Policy: "default", Sources: []string{"first", "second"}}
	for _, label := range []string{"", "demo"} {
		batches := map[string][]Node{}
		for _, s := range d.Sources {
			s.Label = label
			batch, _, err := Nodes(s, "")
			if err != nil {
				t.Fatal(err)
			}
			batches[s.Name] = batch
		}
		info, _, err := InspectSubscription(&d, sub, func(s Source) []Node { return batches[s.Name] })
		if err != nil {
			t.Fatal(err)
		}
		if len(info) != 4 || info[3].Via != info[2].Name || info[3].Via == info[0].Name || info[1].Via != info[0].Name {
			t.Fatalf("confused two sources: %+v", info)
		}
		rendered, err := Compose(&d, sub, batches, nil)
		if err != nil {
			t.Fatal(err)
		}
		var config struct{ Proxies []Node }
		if err := yaml.Unmarshal(rendered, &config); err != nil {
			t.Fatal(err)
		}
		if config.Proxies[3]["dialer-proxy"] != info[2].Name || batches[b.Name][1]["dialer-proxy"] != info[0].Name {
			t.Fatal("exported wrong dialer or changed batch")
		}
	}
}

func TestMissingOrCircularDialer(t *testing.T) {
	source := Source{Name: "feed", Role: "exit"}
	d := Document{Sources: []Source{source}, Policies: []Policy{{Name: "default"}}, Groups: []Group{{Name: "Front", Type: "fallback", Sources: []string{"feed"}}}}
	sub := Subscription{Policy: "default", Sources: []string{"feed"}}
	for _, dialer := range []string{"missing", "Front", "Exit"} {
		nodes := []Node{{"name": "Exit", "type": "socks5", "dialer-proxy": dialer}}
		_, err := Compose(&d, sub, map[string][]Node{"feed": nodes}, nil)
		if err == nil || !strings.Contains(err.Error(), "前置代理") {
			t.Errorf("dialer %s: %v", dialer, err)
		}
	}
}

func TestSelectedGroupsFollowNodeDialer(t *testing.T) {
	d := Document{Sources: []Source{{Name: "feed"}}, Policies: []Policy{{Name: "default"}}, Groups: []Group{{Name: "Unused", Type: "select"}, {Name: "Front", Type: "fallback", Prepend: []string{"Backup"}}, {Name: "Backup", Type: "select", Prepend: []string{"DIRECT"}}}}
	s := Subscription{Policy: "default", Sources: []string{"feed"}, Groups: Selection{}}
	batch := []Node{{"name": "Exit", "type": "socks5", "dialer-proxy": "Front"}}
	_, info, err := InspectSubscription(d.ForSubscription(s), s, func(Source) []Node { return batch })
	if err != nil {
		t.Fatal(err)
	}
	if len(info) != 2 || info[0].Name != "Front" || !info[0].Automatic || info[1].Name != "Backup" || info[1].Automatic {
		t.Fatalf("unexpected nested choices %+v", info)
	}
	body, err := Compose(&d, s, map[string][]Node{"feed": batch}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "Unused") || !strings.Contains(string(body), "name: Backup") {
		t.Fatalf("bad group selection %s", body)
	}
}

func TestNativeGroupOptionsAndPreview(t *testing.T) {
	d, err := ReadDocument([]byte(`version: 2
policies: [{name: default}]
refresh: {nodes: 60, rules: 720}
fallback: {china: DIRECT, other: DIRECT}
groups:
  - {name: Backup, type: fallback, lazy: false, prepend: [DIRECT, REJECT], interval: 90, expected-status: '204'}
  - {name: Balance, type: load-balance, prepend: [Backup, DIRECT], strategy: sticky-sessions, hash-key: in-user}
`))
	if err != nil {
		t.Fatal(err)
	}
	groups := groupsFor(d, d.Policies[0], nil)
	if len(groups) != 2 || groups[0].Lazy == nil || *groups[0].Lazy || !slices.Equal(groups[0].Proxies, []string{"DIRECT", "REJECT"}) || groups[1].HashKey != "in-user" {
		t.Fatal(groups)
	}
	_, preview, err := InspectSubscription(d, Subscription{Policy: "default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !preview[0].Automatic || preview[0].Mode != "故障转移" || preview[1].Mode != "负载均衡 · 粘性会话" {
		t.Fatal(preview)
	}
}
