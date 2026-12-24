package source

import (
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/node"
)

func TestRef(t *testing.T) {
	if id, ok := IDOf(Ref("abc123defg")); !ok || id != "abc123defg" {
		t.Errorf("round trip: %q %v", id, ok)
	}
	for _, u := range []string{"https://a.example/sub", "mio://sources/", "mio://sources/a/b", "mio://rules/a"} {
		if _, ok := IDOf(u); ok {
			t.Errorf("%q read as a source", u)
		}
	}
}

const nodes = "- {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: none, password: x}\n"

func TestValidate(t *testing.T) {
	ok := []Spec{
		{Name: "机场", Kind: Subscription, URL: "https://a.example/sub", Proxy: " 127.0.0.1:7890 "},
		{Name: "家里", Kind: Nodes, Nodes: nodes, Set: map[string]bool{"udp": true}, Flag: node.FlagAdd},
	}
	for _, s := range ok {
		s.Clean()
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
	sub := ok[0]
	sub.Clean()
	if sub.Proxy != "http://127.0.0.1:7890" || sub.Request().Proxy != sub.Proxy {
		t.Errorf("proxy: %q", sub.Proxy)
	}
	bad := map[string]Spec{
		"请填写名称":            {Kind: Subscription, URL: "https://a.example"},
		"订阅链接":             {Name: "a", Kind: Subscription, URL: "ftp://a.example"},
		"至少添加一个节点":         {Name: "a", Kind: Nodes},
		"节点名称重复：a":         {Name: "a", Kind: Nodes, Nodes: nodes + nodes},
		"第 1 行「a」：缺少 type": {Name: "a", Kind: Nodes, Nodes: "- {name: a}\n"},
		"第 1 行「a」：不是节点":    {Name: "a", Kind: Nodes, Nodes: "- a\n"},
		"第 2 行「b」：缺少端口":    {Name: "a", Kind: Nodes, Nodes: nodes + "- {name: b, type: ss, server: 1.1.1.1, cipher: none, password: x}\n"},
		"第 1 行：格式有误":       {Name: "a", Kind: Nodes, Nodes: "- {name: a, name: b, type: ss}\n"},
		"正则":               {Name: "a", Kind: Nodes, Nodes: nodes, Filter: "("},
		"proxy-name":       {Name: "a", Kind: Nodes, Nodes: nodes, Rename: []Rename{{Pattern: "(", Target: ""}}},
		"不能统一设置":           {Name: "a", Kind: Nodes, Nodes: nodes, Set: map[string]bool{"name": true}},
		"节点来源类型仅支持订阅和自建节点": {Name: "a"},
		"无效的地区标识设置":        {Name: "a", Kind: Nodes, Nodes: nodes, Flag: "both"},
		"代理地址":             {Name: "a", Kind: Subscription, URL: "https://a.example", Proxy: "ftp://h:21"},
	}
	for want, s := range bad {
		s.Clean()
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", s, err, want)
		}
	}
}

// What comes back in place of a subscription does not replace the nodes from
// before.
func TestDownloadsHaveNodes(t *testing.T) {
	check := Spec{Kind: Subscription, URL: "https://x.test/sub"}.Request().Check
	for _, good := range []string{"proxies:\n" + nodes, "proxies:\n" + nodes + "- {name: b, type: ss}\n", "trojan://x@a.test:443#a\nhttps://t.me/news\n"} {
		if err := check([]byte(good)); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for junk, want := range map[string]string{
		"<!doctype html><title>502</title>": "网页",
		`{"error": "invalid token"}`:        "缺少 proxies",
		"proxies: []":                       "订阅中没有节点",
		"proxies: [{name: a, type: ss}]":    "订阅中没有可用的节点：缺少",
		"proxies:":                          "订阅中没有节点",
		"trojan://a.test:443#a":             "订阅中没有可用的节点：缺少密码",
	} {
		if err := check([]byte(junk)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", junk, err, want)
		}
	}
}

func TestRules(t *testing.T) {
	s := Spec{
		Filter: "HK", Rename: []Rename{{Pattern: "^HK", Target: "香港"}, {Pattern: ""}},
		Prefix: "A ", Set: map[string]bool{"udp": false}, Flag: node.FlagAdd,
	}
	s.Clean()
	out, err := node.Process([]node.Node{
		{"name": "HK 01", "type": "ss", "udp": true},
		{"name": "US 01", "type": "ss"},
	}, s.Rules())
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].Node["name"] != "🇭🇰 A 香港 01" || out[0].Node["udp"] != false || out[1].Dropped != "filter" {
		t.Errorf("outcomes: %+v", out)
	}
}
