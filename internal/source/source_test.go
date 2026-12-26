package source

import (
	"errors"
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
		{Name: "家里", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Set: map[string]bool{"udp": true}, Flag: node.FlagAdd}},
	}
	for _, s := range ok {
		s.Clean()
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
	sub := ok[0]
	sub.Clean()
	if req, remote := sub.Download(); sub.Proxy != "http://127.0.0.1:7890" || req.Proxy != sub.Proxy || !remote {
		t.Errorf("proxy: %q", sub.Proxy)
	}
	bad := map[string]Spec{
		"请填写名称":               {Kind: Subscription, URL: "https://a.example"},
		"订阅链接":                {Name: "a", Kind: Subscription, URL: "ftp://a.example"},
		"至少添加一个节点":            {Name: "a", Kind: Nodes},
		"节点名称「a」重复":           {Name: "a", Kind: Nodes, Nodes: nodes + nodes},
		"节点「a」：缺少 type":       {Name: "a", Kind: Nodes, Nodes: "- {name: a}\n"},
		"节点「a」：不是节点":          {Name: "a", Kind: Nodes, Nodes: "- a\n"},
		"节点「b」：缺少端口":          {Name: "a", Kind: Nodes, Nodes: nodes + "- {name: b, type: ss, server: 1.1.1.1, cipher: none, password: x}\n"},
		"第 1 行：格式有误":          {Name: "a", Kind: Nodes, Nodes: "- {name: a, name: b, type: ss}\n"},
		"正则":                  {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Filter: "("}},
		"proxy-name":          {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Rename: []node.Rename{{Pattern: "(", Target: ""}}}},
		"不能统一设置":              {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Set: map[string]bool{"name": true}}},
		"节点来源类型仅支持订阅和自建节点":    {Name: "a"},
		"无效的地区标识设置":           {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Flag: "both"}},
		"代理地址":                {Name: "a", Kind: Subscription, URL: "https://a.example", Proxy: "ftp://h:21"},
		"1 个节点都被筛选条件排除，例如「a」": {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Filter: "^b"}},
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
	check := Spec{Kind: Subscription, URL: "https://x.test/sub"}.Check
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

	// For a source, some of them have to be left.
	over := []byte("trojan://x@a.test:443#套餐已到期\ntrojan://x@a.test:443#剩余流量：0 GB\n")
	sub := Spec{Kind: Subscription, URL: "https://x.test/sub", Processing: node.Processing{ExcludeFilter: "套餐|流量"}}
	if req, _ := sub.Download(); req.Check(over) != nil {
		t.Errorf("to look at: %v", req.Check(over))
	}
	if err := sub.Check(over); err == nil || err.Error() != "订阅中只有提示信息，没有节点，例如「套餐已到期」" {
		t.Errorf("for a source: %v", err)
	}
	some := append(over, "trojan://x@a.test:443#HK 01\ntrojan://x@a.test:443#HK 02\ntrojan://x@a.test:443#HK 03\n"...)
	if err := sub.Check(some); err != nil {
		t.Errorf("with nodes: %v", err)
	}
	// The filter that is most to blame is the one to change.
	for _, c := range []struct {
		processing node.Processing
		want       NoneLeft
	}{
		{node.Processing{Filter: "JP", ExcludeFilter: "套餐|流量"}, NoneLeft{"filter", 5, "HK 01"}},
		{node.Processing{Filter: "HK", ExcludeFilter: "HK"}, NoneLeft{"exclude-filter", 5, "HK 01"}},
		{node.Processing{ExcludeType: "trojan"}, NoneLeft{"exclude-type", 5, "套餐已到期"}},
	} {
		sub.Processing = c.processing
		if none, ok := errors.AsType[*NoneLeft](sub.Check(some)); !ok || *none != c.want {
			t.Errorf("%+v: %+v, want %+v", c.processing, none, c.want)
		}
	}
}

func TestProcessing(t *testing.T) {
	s := Spec{Processing: node.Processing{
		Filter: "HK", Rename: []node.Rename{{Pattern: "^HK", Target: "香港"}, {Pattern: ""}},
		Prefix: "A ", Set: map[string]bool{"udp": false}, Flag: node.FlagAdd,
	}}
	s.Clean()
	out, err := node.Process([]node.Node{
		{"name": "HK 01", "type": "ss", "udp": true},
		{"name": "US 01", "type": "ss"},
	}, s.Processing)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].Node["name"] != "🇭🇰 A 香港 01" || out[0].Node["udp"] != false || out[1].Dropped != "filter" {
		t.Errorf("outcomes: %+v", out)
	}
}
