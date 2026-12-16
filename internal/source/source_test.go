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

func TestValidate(t *testing.T) {
	nodes := "- {name: a, type: ss, server: 1.1.1.1, port: 1, cipher: none, password: x}\n"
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
		"请填写名称":      {Kind: Subscription, URL: "https://a.example"},
		"订阅链接":       {Name: "a", Kind: Subscription, URL: "ftp://a.example"},
		"至少添加一个节点":   {Name: "a", Kind: Nodes},
		"节点名称重复：a":   {Name: "a", Kind: Nodes, Nodes: nodes + nodes},
		"缺少 type":    {Name: "a", Kind: Nodes, Nodes: "- {name: a}\n"},
		"第 1 行不是节点":  {Name: "a", Kind: Nodes, Nodes: "- a\n"},
		"正则":         {Name: "a", Kind: Nodes, Nodes: nodes, Filter: "("},
		"proxy-name": {Name: "a", Kind: Nodes, Nodes: nodes, Rename: []Rename{{Pattern: "(", Target: ""}}},
		"不能统一设置":     {Name: "a", Kind: Nodes, Nodes: nodes, Set: map[string]bool{"name": true}},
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
