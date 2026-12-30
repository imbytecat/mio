package node

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDescribeUDP(t *testing.T) {
	for _, c := range []struct {
		node Node
		want bool
	}{
		{Node{"type": "ss", "udp": true}, true},
		{Node{"type": "ss"}, false},
		{Node{"type": "ss", "smux": map[string]any{"enabled": true}}, true},
		{Node{"type": "hysteria2"}, true},
		{Node{"type": "http"}, false},
		{Node{"type": "naive", "udp": true}, false},
		{Node{"type": "naive", "udp-over-tcp": true}, false},
		{Node{"type": "naive", "udp": true, "udp-over-tcp": true}, true},
		// All there is of a link that cannot be used is its name.
		{Node{"name": "x"}, false},
		{Node{"type": "carrier-pigeon", "udp": true}, false},
	} {
		if got := Describe(c.node).UDP; got != c.want {
			t.Errorf("%v: got %v", c.node, got)
		}
	}
}

func TestProcess(t *testing.T) {
	nodes := []Node{
		{"name": "HK 03", "type": "ss", "disabled": true},
		{"name": "HK 01", "type": "ss"},
		{"name": "HK 02", "type": "vmess"},
		{"name": "US 01", "type": "ss"},
		{"name": "剩余流量：10G", "type": "ss"},
		{"name": "JP 01", "type": "ss"},
		{"name": "JP 02", "type": "ss", "disabled": true},
	}
	outcomes, err := Process(nodes, Processing{
		Filter: "US`HK", ExcludeFilter: "流量", ExcludeType: "VMess", Dialer: "relay",
		Rename: []Rename{{"(\\d+)$", "#$1"}}, Prefix: "[A] ", Set: map[string]bool{"udp": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range outcomes {
		row := o.Name + " → " + o.Node["name"].(string)
		switch {
		case LeftOut(o.Node):
			row += " ✗ " + o.Dropped
		case Off(o.Node):
			row += " – " + o.Dropped
		}
		got = append(got, row)
		if o.Node["dialer-proxy"] != "relay" || o.Node["udp"] != true {
			t.Errorf("%v: not all of it was done", o.Node)
		}
		if Off(o.Node) != (o.Dropped != "") {
			t.Errorf("%v: is off: %v", o.Node, Off(o.Node))
		}
	}
	// Those that are off have the name they would have, and only what filters leave
	// out makes room for the others.
	want := []string{
		"US 01 → [A] US #01", "HK 03 → [A] HK #03 – disabled", "HK 01 → [A] HK #01",
		"HK 02 → [A] HK #02 ✗ exclude-type", "剩余流量：10G → [A] 剩余流量：10G ✗ exclude-filter",
		"JP 01 → [A] JP #01 ✗ filter", "JP 02 → [A] JP #02 ✗ disabled",
	}
	if !slices.Equal(got, want) {
		t.Errorf("outcomes\n%v\nwant\n%v", got, want)
	}
	if kept, given := Kept(outcomes), Given(outcomes); len(kept) != 2 || len(given) != 7 || given[1]["name"] != "[A] HK #03" {
		t.Errorf("kept %v, given %v", kept, given)
	}
	if nodes[1]["name"] != "HK 01" || nodes[2][Disabled] != nil {
		t.Error("input was modified")
	}
	for key, p := range map[string]Processing{"filter": {Filter: "("}, "exclude-filter": {ExcludeFilter: "a`("},
		"override.proxy-name": {Rename: []Rename{{"(", ""}}}} {
		err := p.Check()
		if rule := (*RuleError)(nil); !errors.As(err, &rule) || rule.Key != key || err.Error() != key+" 的正则表达式“(”有误：括号未闭合" {
			t.Errorf("%s: %v", key, err)
		}
	}
	for _, p := range []Processing{{Flag: "wave"}, {Set: map[string]bool{"ip-version": true}}} {
		if p.Check() == nil {
			t.Errorf("%+v passed", p)
		}
	}
	all, _ := Process(nodes, Processing{})
	if len(Kept(all)) != 5 {
		t.Errorf("no filters: %+v", all)
	}
}

// What a profile sets for all nodes goes to those that know it, as others would
// only have a line more.
func TestProcessExtra(t *testing.T) {
	nodes := []Node{{"name": "A", "type": "hysteria2", "up": "10 Mbps"}, {"name": "B", "type": "ss"}}
	p := Processing{Extra: map[string]any{"up": "50 Mbps", "ip-version": "ipv4", "udp-over-tcp": true}}
	out, err := Process(nodes, p)
	if err != nil {
		t.Fatal(err)
	}
	want := []Node{{"name": "A", "type": "hysteria2", "up": "50 Mbps", "ip-version": "ipv4"},
		{"name": "B", "type": "ss", "ip-version": "ipv4", "udp-over-tcp": true}}
	if got := Kept(out); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if p.Same(Processing{}) || !p.Same(p) {
		t.Error("compared without it")
	}
}

// What the servers of REALITY know is a setting inside of others, which nodes
// share with their source.
func TestProcessMLKEM(t *testing.T) {
	reality := func(more Node) Node {
		o := Node{"public-key": realityKey}
		maps.Copy(o, more)
		return o
	}
	nodes := []Node{
		{"name": "A", "type": "vless", "reality-opts": reality(nil), "xhttp-opts": Node{"path": "/", "download-settings": Node{"port": 1, "reality-opts": reality(nil)}}},
		{"name": "B", "type": "vless", "reality-opts": reality(Node{MLKEM: false}), "xhttp-opts": Node{"download-settings": Node{"reality-opts": Node{"public-key": ""}}}},
		{"name": "C", "type": "vless", "xhttp-opts": Node{"path": "/"}},
		{"name": "D", "type": "ss"},
	}
	before := fmt.Sprint(nodes)
	p := Processing{Set: map[string]bool{MLKEM: true}}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	out, _ := Process(nodes, p)
	on := reality(Node{MLKEM: true})
	want := []Node{
		{"name": "A", "type": "vless", "reality-opts": on, "xhttp-opts": Node{"path": "/", "download-settings": Node{"port": 1, "reality-opts": on}}},
		{"name": "B", "type": "vless", "reality-opts": on, "xhttp-opts": Node{"download-settings": Node{"reality-opts": Node{"public-key": ""}}}},
		nodes[2], nodes[3],
	}
	if got := Kept(out); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if after := fmt.Sprint(nodes); after != before {
		t.Errorf("the source is %s now", after)
	}
}

// Renaming leaves no spaces around a name, and never nothing at all.
func TestProcessNames(t *testing.T) {
	for want, p := range map[string]Processing{
		"HK":      {Rename: []Rename{{"01", ""}}},
		"01":      {Rename: []Rename{{"HK", ""}}},
		"HK 01":   {Rename: []Rename{{".*", ""}}},
		"A HK 01": {Prefix: " A ", Suffix: "  "},
	} {
		out, err := Process([]Node{{"name": "HK 01", "type": "ss"}}, p)
		if err != nil || out[0].Node["name"] != want {
			t.Errorf("%+v: %v %v, want %q", p, out, err, want)
		}
	}
}

// A node that connects through another one of its source goes on to do so,
// whatever that one is called now.
func TestProcessChains(t *testing.T) {
	nodes := []Node{
		{"name": "Last", "type": "ss", "dialer-proxy": "Exit"},
		{"name": "Relay", "type": "ss"},
		{"name": "Exit", "type": "ss", "dialer-proxy": "Relay"},
		{"name": "Other", "type": "ss", "dialer-proxy": "Elsewhere"},
	}
	for name, c := range map[string]struct {
		Processing
		want []string
	}{
		"renamed":      {Processing{Prefix: "[A] "}, []string{"[A] Exit", "<nil>", "[A] Relay", "Elsewhere"}},
		"as they were": {Processing{}, []string{"Exit", "<nil>", "Relay", "Elsewhere"}},
		// They cannot do without it.
		"left out":      {Processing{Prefix: "[A] ", ExcludeFilter: "Relay"}, []string{"Elsewhere"}},
		"through a new": {Processing{Prefix: "[A] ", ExcludeFilter: "Exit", Dialer: "Relay"}, []string{"Relay", "Relay", "Relay"}},
	} {
		outcomes, err := Process(nodes, c.Processing)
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
	if nodes[2]["dialer-proxy"] != "Relay" {
		t.Error("input was modified")
	}
	var why []string
	outcomes, _ := Process(nodes, Processing{ExcludeFilter: "Relay"})
	for _, o := range outcomes {
		why = append(why, strings.TrimSpace(o.Name+" "+o.Dropped))
	}
	if want := []string{"Other", "Last dialer-proxy", "Relay exclude-filter", "Exit dialer-proxy"}; !slices.Equal(why, want) {
		t.Errorf("%q, want %q", why, want)
	}
	// What they need may only be off for now, or it is gone.
	nodes[1][Disabled] = true
	for filter, left := range map[string]bool{"": false, "Relay": true} {
		outcomes, _ = Process(nodes, Processing{ExcludeFilter: filter})
		if kept := Kept(outcomes); len(kept) != 1 || kept[0]["name"] != "Other" {
			t.Errorf("without the one they need, %v", kept)
		}
		// Another time over, that is still so.
		outcomes, _ = Process(Given(outcomes), Processing{Prefix: "[B] "})
		for _, n := range Given(outcomes) {
			if name := n["name"]; name != "[B] Other" && (!Off(n) || LeftOut(n) != left) {
				t.Errorf("exclude-filter %q: %s is off: %v, left out: %v", filter, name, Off(n), LeftOut(n))
			}
		}
	}
}

// Whoever writes nodes can switch them off. In a subscription that would say
// nothing about whether someone wants them.
func TestDisabled(t *testing.T) {
	node := func(name, more string) string { return "- {name: " + name + ", type: direct" + more + "}\n" }
	list := node("a", "") + node("b", ", disabled: true") + node("c", ", disabled: false")
	r, err := ParseList(list)
	if err != nil || len(r.Nodes) != 3 || r.Nodes[1][Disabled] != true || r.Nodes[0][Disabled] != nil || r.Nodes[2][Disabled] != nil {
		t.Errorf("by hand: %v %v", r.Nodes, err)
	}
	if r, err := Parse([]byte("proxies:\n" + list)); err != nil || len(r.Nodes) != 3 || r.Nodes[1][Disabled] != nil {
		t.Errorf("in a subscription: %v %v", r.Nodes, err)
	}
	if r, err := ParsePasted("proxies:\n" + list); err != nil || len(r.Nodes) != 3 || r.Nodes[1][Disabled] != true {
		t.Errorf("pasted: %v %v", r.Nodes, err)
	}
	if r, _ := ParseList(node("a", ", disabled: soon")); len(r.Skipped) != 1 || r.Skipped[0].Reason != "disabled 应为 true 或 false" {
		t.Errorf("neither: %+v", r)
	}
}

// The nodes of a subscription are switched off by their names. The panel writes
// the same, see patterns.test.ts.
func TestSingle(t *testing.T) {
	const name = "[HK]+ (01) $5.00 ^ % \\ | ? * `"
	const alone = `^\[HK\]\+ \(01\) \$5\.00 \^ % \\ \| \? \* \x60$`
	for filter, want := range map[string]string{"": alone, "剩余|到期": "剩余|到期`" + alone, "a`" + alone + "`b": "a`" + alone + "`b"} {
		if got := Single(filter, name, true); got != want {
			t.Errorf("%q without the node: %q", filter, got)
		}
	}
	for filter, want := range map[string]string{"": "", alone: "", "a`" + alone + "`b": "a`b", "HK": "HK"} {
		if got := Single(filter, name, false); got != want {
			t.Errorf("%q with the node: %q", filter, got)
		}
	}
	nodes := []Node{{"name": name, "type": "ss"}, {"name": name + " 2", "type": "ss"}}
	if out, err := Process(nodes, Processing{ExcludeFilter: alone}); err != nil || out[0].Name != name+" 2" || out[0].Dropped != "" || out[1].Dropped != Disabled || !LeftOut(out[1].Node) {
		t.Errorf("processed: %+v %v", out, err)
	}
}

// Mihomo refuses the first versions of Snell with UDP, also when a source
// switches it on for all its nodes.
func TestProcessUDPOfSnell(t *testing.T) {
	nodes := []Node{{"name": "a", "type": "snell"}, {"name": "b", "type": "snell", "version": 2},
		{"name": "c", "type": "snell", "version": 3}, {"name": "d", "type": "ss"}}
	outcomes, err := Process(nodes, Processing{Set: map[string]bool{"udp": true}})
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
	if want := []string{"not a link: 不是节点链接", "foo://bar: 不支持 foo:// 链接"}; !slices.Equal(reasons, want) {
		t.Errorf("skipped %v, want %v", reasons, want)
	}
	// Lines for the app, which only say something about the subscription.
	news := "STATUS=剩余流量：100GB,到期：2027-01-01\nREMARKS=Airport\nREMARKS=Airport,Pro\n"
	if r, err := Parse([]byte(news + links)); err != nil || len(r.Skipped) != 5 || len(r.Refused()) != 1 {
		t.Errorf("news: %+v %v", r, err)
	}
	// When none of the nodes can be used, there is a reason to give.
	for _, body := range []string{"foo://bar\n", "foo://bar?a=b#JP: 01\n", base64.StdEncoding.EncodeToString([]byte("foo://bar\n"))} {
		if r, err := Parse([]byte(body)); err != nil || len(r.Refused()) != 1 || r.Refused()[0].Reason != "不支持 foo:// 链接" {
			t.Errorf("%s: %+v %v", body, r, err)
		}
	}
	for body, want := range map[string]string{
		"":                      "内容为空",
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
	// An address of the web is no node lost, but worth a word when there is
	// nothing else.
	r, err = ParsePasted(links + "https://www.example.com\n")
	if err != nil || len(r.Skipped) != 3 || len(r.Refused()) != 1 {
		t.Errorf("with a website: %+v %v", r, err)
	}
	if _, err := ParsePasted("https://www.example.com/sub?token=x"); err == nil || err.Error() != "这是网址，不是节点链接" {
		t.Errorf("a website: %v", err)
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

// A subscription is somebody else's: it must not get into the network of a
// device.
func TestSubscriptionsJoinNoNetwork(t *testing.T) {
	for _, text := range []string{
		`proxies:
  - {name: a, type: direct}
  - {name: ts, type: tailscale, auth-key: k}
  - {name: et, type: EasyTier, network-name: n, peers: ["tcp://a.com:1"], proxy-networks: [192.168.0.0/16], enable-exit-node: true}
  - {name: zt, type: zerotier, network: 8056c2e21c000001}
  - {name: b, type: ss, server: a.com, port: 1, cipher: aes-128-gcm, password: p, dialer-proxy: ts}`,
		`{"outbounds": [{"type": "socks", "tag": "a", "server": "a.com", "server_port": 1}], "endpoints": [{"type": "tailscale", "tag": "ts", "auth_key": "k"}]}`,
	} {
		r, err := Parse([]byte(text))
		if err != nil || len(r.Nodes) != 1 || r.Nodes[0]["name"] != "a" || len(r.Refused()) != len(r.Skipped) ||
			r.Skipped[0].Name != "ts" || r.Skipped[0].Reason != "不允许订阅将设备加入 Tailscale 网络，如有需要请手动添加" {
			t.Errorf("%+v %v", r, err)
		}
		if r, err := ParsePasted(text); err != nil || len(r.Nodes) < 2 {
			t.Errorf("pasted: %+v %v", r, err)
		}
	}
}

// APIs and scripts give nodes as JSON, where a number counts as it is written.
func TestParseJSON(t *testing.T) {
	socks := Node{"name": "HK", "type": "socks5", "server": "hk.example", "port": 1080}
	link := Node{"name": "US", "type": "trojan", "server": "us.example", "port": 443, "password": "x", "udp": true, "client-fingerprint": "chrome"}
	for _, c := range []struct {
		text   string
		format Format
		want   []Node
	}{
		{`[{"name":"HK","type":"socks5","server":"hk.example","port":1080}]`, Clash, []Node{socks}},
		{`[{"name":"HK","type":"SOCKS5","server":"hk.example","port":"1080","disabled":true}]`, Clash, []Node{socks}},
		{`{"name":"HK","type":"socks5","server":"hk.example","port":1080}`, Clash, []Node{socks}},
		{`{"proxies":[{"name":"HK","type":"socks5","server":"hk.example","port":1080}]}`, Clash, []Node{socks}},
		{`["trojan://x@us.example:443#US",null,{"name":"HK","type":"socks5","server":"hk.example","port":1080},"news"]`, Clash, []Node{link, socks}},
		{`["trojan://x@us.example:443#US"]`, Links, []Node{link}},
		{`[{"tag":"HK","type":"socks","server":"hk.example","server_port":1080}]`, SingBox,
			[]Node{{"name": "HK", "type": "socks5", "server": "hk.example", "port": 1080, "udp": true}}},
		// JSON has what YAML does not, and more in its numbers than they say.
		{`[{"name":"\ud83d\ufeff\u0091.","type":"http","server":"a.example","port":1,"username":10000000,"password":1.50,"more":10000000}]`, Clash,
			[]Node{{"name": "\ufffd\ufeff\u0091.", "type": "http", "server": "a.example", "port": 1, "username": "10000000", "password": "1.50", "more": 10000000}}},
		{`[]`, Clash, nil},
		// Some service may have a list of anything else.
		{`[{"name":"HK","host":"hk.example"}]`, "", nil},
		{`["hk.example","us.example"]`, "", nil},
	} {
		r, err := Parse([]byte(c.text))
		if err != nil || r.Format != c.format || !slices.EqualFunc(r.Nodes, c.want, func(a, b Node) bool { return reflect.DeepEqual(a, b) }) {
			t.Errorf("%s\n%s %v %v\nwant %v", c.text, r.Format, r.Nodes, err, c.want)
		}
	}
	for _, text := range []string{`{"error": "none"}`, `{"type": "error"}`, "[", "5", "true"} {
		if r, err := Parse([]byte(text)); err == nil {
			t.Errorf("%q: %+v", text, r)
		}
	}
	r, err := Parse([]byte(`[{"name":"HK","type":"socks5"},{"type":"http","server":"a.example"},{"name":"home","type":"tailscale"},"ss://x"]`))
	if err != nil || len(r.Nodes) != 0 || len(r.Refused()) != 4 || r.Skipped[0].Name != "HK" || r.Skipped[0].Reason != "缺少服务器地址" || r.Skipped[1].Name != "a.example" {
		t.Errorf("%+v %v", r, err)
	}
}
