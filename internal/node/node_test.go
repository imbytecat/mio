package node

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestProcess(t *testing.T) {
	nodes := []Node{
		{"name": "HK 01", "type": "ss"},
		{"name": "HK 02", "type": "vmess"},
		{"name": "US 01", "type": "ss"},
		{"name": "剩余流量：10G", "type": "ss"},
		{"name": "HK 01", "type": "ss"},
		{"name": "JP 01", "type": "ss"},
	}
	r := Rules{
		Filter: "US`HK", ExcludeFilter: "流量", ExcludeType: "VMess", DialerProxy: "relay",
		Override: map[string]any{
			"udp":               true,
			"additional-prefix": "[A] ",
			"proxy-name":        []any{map[string]any{"pattern": "(\\d+)$", "target": "#$1"}},
		},
	}
	outcomes, err := Process(nodes, r)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range outcomes {
		if o.Node == nil {
			got = append(got, o.Name+" ✗ "+o.Dropped)
			continue
		}
		got = append(got, o.Name+" → "+o.Node["name"].(string))
		if o.Node["dialer-proxy"] != "relay" || o.Node["udp"] != true {
			t.Errorf("%v: override not applied", o.Node)
		}
	}
	want := []string{
		"US 01 → [A] US #01", "HK 01 → [A] HK #01",
		"HK 02 ✗ type", "剩余流量：10G ✗ exclude", "HK 01 ✗ duplicate", "JP 01 ✗ filter",
	}
	if !slices.Equal(got, want) {
		t.Errorf("outcomes\n%v\nwant\n%v", got, want)
	}
	if nodes[0]["name"] != "HK 01" {
		t.Error("input was modified")
	}
	if _, err := Process(nodes, Rules{Filter: "("}); err == nil {
		t.Error("bad filter accepted")
	}
	if err := CheckOverride(map[string]any{"proxy-name": []any{map[string]any{"pattern": "("}}}); err == nil {
		t.Error("bad rename accepted")
	}
	all, _ := Process(nodes, Rules{})
	if len(all) != 6 || all[4].Node == nil || all[5].Dropped != "duplicate" {
		t.Errorf("no filters: %+v", all)
	}
}

// A node that connects through another one of its source goes on to do so,
// whatever that one is called now.
func TestProcessChains(t *testing.T) {
	nodes := []Node{
		{"name": "Relay", "type": "ss"},
		{"name": "Exit", "type": "ss", "dialer-proxy": "Relay"},
		{"name": "Other", "type": "ss", "dialer-proxy": "Elsewhere"},
	}
	rename := map[string]any{"additional-prefix": "[A] "}
	for name, c := range map[string]struct {
		rules Rules
		want  []string
	}{
		"renamed":       {Rules{Override: rename}, []string{"<nil>", "[A] Relay", "Elsewhere"}},
		"as they were":  {Rules{}, []string{"<nil>", "Relay", "Elsewhere"}},
		"left out":      {Rules{Override: rename, ExcludeFilter: "Relay"}, []string{"Relay", "Elsewhere"}},
		"through a new": {Rules{Override: rename, DialerProxy: "Relay"}, []string{"Relay", "Relay", "Relay"}},
		"overridden":    {Rules{Override: map[string]any{"dialer-proxy": "Exit"}}, []string{"Exit", "Exit", "Exit"}},
	} {
		outcomes, err := Process(nodes, c.rules)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range Kept(outcomes) {
			got = append(got, fmt.Sprint(n["dialer-proxy"]))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: through %v, want %v", name, got, c.want)
		}
	}
	if nodes[1]["dialer-proxy"] != "Relay" {
		t.Error("input was modified")
	}
}

// Mihomo refuses the first versions of Snell with UDP, also when a source
// switches it on for all its nodes.
func TestProcessUDPOfSnell(t *testing.T) {
	nodes := []Node{{"name": "a", "type": "snell"}, {"name": "b", "type": "snell", "version": 2},
		{"name": "c", "type": "snell", "version": 3}, {"name": "d", "type": "ss"}}
	outcomes, err := Process(nodes, Rules{Override: map[string]any{"udp": true}})
	if err != nil {
		t.Fatal(err)
	}
	var got []any
	for _, n := range Kept(outcomes) {
		got = append(got, n["udp"])
	}
	if want := []any{nil, nil, true, true}; !slices.Equal(got, want) {
		t.Errorf("udp %v, want %v", got, want)
	}
}

const links = "ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#HK%2001\ntrojan://secret@example.com:443?sni=example.com#US\nnot a link\nfoo://bar\n"

func TestParse(t *testing.T) {
	r, err := Parse([]byte("proxies:\n  - {name: a, type: direct}\n  - just text\n  - {name: b, type: direct}\n"))
	if err != nil || r.Format != Clash || len(r.Nodes) != 2 || len(r.Skipped) != 1 || r.Skipped[0].Line != 3 {
		t.Errorf("clash: %+v %v", r, err)
	}
	if r, err := Parse([]byte("proxies: []\n")); err != nil || len(r.Nodes) != 0 {
		t.Errorf("empty: %+v %v", r, err)
	}
	r, err = Parse([]byte(base64.StdEncoding.EncodeToString([]byte(links))))
	if err != nil || r.Format != Links || len(r.Nodes) != 2 {
		t.Fatalf("links: %+v %v", r, err)
	}
	if r.Nodes[0]["port"] != 8388 || r.Nodes[1]["port"] != 443 {
		t.Errorf("ports should be numbers: %#v %#v", r.Nodes[0]["port"], r.Nodes[1]["port"])
	}
	var reasons []string
	for _, s := range r.Skipped {
		reasons = append(reasons, s.Text+": "+s.Reason)
	}
	if want := []string{"not a link: 不是分享链接", "foo://bar: 不支持 foo:// 链接"}; !slices.Equal(reasons, want) {
		t.Errorf("skipped %v, want %v", reasons, want)
	}
	for body, want := range map[string]string{
		"":                      "空的",
		"<!doctype html><html>": "网页",
		"mixed-port: 7890\n":    "缺少 proxies",
		"hello world":           "无法识别",
		"proxies: {name: a}\n":  "节点列表",
	} {
		if _, err := Parse([]byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

func TestParsePasted(t *testing.T) {
	r, err := ParsePasted(links)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Nodes) != 2 || len(r.Skipped) != 2 || r.Nodes[0]["name"] != "HK 01" || r.Nodes[1]["type"] != "trojan" {
		t.Errorf("links: %+v", r)
	}
	if r, err := ParsePasted(base64.StdEncoding.EncodeToString([]byte(links))); err != nil || len(r.Nodes) != 2 {
		t.Errorf("base64: %+v %v", r, err)
	}
	if r, err := ParsePasted("proxies:\n  - {name: a, type: direct}\n  - {name: b, type: direct}\n"); err != nil || len(r.Nodes) != 2 {
		t.Errorf("config: %+v %v", r, err)
	}
	if r, err := ParsePasted("- {name: a, type: direct}\n"); err != nil || len(r.Nodes) != 1 {
		t.Errorf("list: %+v %v", r, err)
	}
	if r, err := ParsePasted("name: a\ntype: socks5\nserver: 1.1.1.1\nport: 1080\n"); err != nil || len(r.Nodes) != 1 {
		t.Errorf("single: %+v %v", r, err)
	}
	for _, text := range []string{"hello world", "mixed-port: 7890", "- a\n- b\n", "proxies: []"} {
		if _, err := ParsePasted(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
	// This is a node that lacks something, and nothing else than a node.
	for _, text := range []string{"- {name: a}", "proxies: [{name: a}]", "{name: a, server: a.example.com}",
		`{"outbounds": [{"tag": "a", "server": "a.example.com"}]}`} {
		r, err := ParsePasted(text)
		if err == nil || err.Error() != "没有可用的节点：缺少 type" || len(r.Skipped) != 1 || r.Skipped[0].Text != "a" {
			t.Errorf("%s: %+v %v", text, r, err)
		}
	}
}

func TestParseList(t *testing.T) {
	r, err := ParseList("# 家里\n- name: a\n  type: direct\n- {name: b, type: dns}\n- oops\n")
	if err != nil || len(r.Nodes) != 2 || len(r.Skipped) != 1 || r.Skipped[0].Line != 5 {
		t.Errorf("list: %+v %v", r, err)
	}
	if r, err := ParseList("  \n"); err != nil || len(r.Nodes) != 0 {
		t.Errorf("empty: %+v %v", r, err)
	}
	for _, text := range []string{"name: a", "- [", "proxies: []"} {
		if _, err := ParseList(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}
