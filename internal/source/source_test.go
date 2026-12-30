package source

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/docs"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/script"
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
		{Key: " airport ", Name: "机场", Kind: Subscription, URL: "https://a.example/sub", Proxy: " 127.0.0.1:7890 "},
		{Key: "home", Name: "家里", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Set: map[string]bool{"udp": true}, Flag: node.FlagAdd}},
		{Key: "vpn", Name: "VPN", Kind: Script, Script: "function main() {}", Proxy: "127.0.0.1:7890", Interval: 3600},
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
		"http:// 或 https://":  {Name: "a", Kind: Subscription, URL: "ftp://a.example"},
		"至少添加一个节点":            {Name: "a", Kind: Nodes},
		"节点名称“a”重复":           {Name: "a", Kind: Nodes, Nodes: nodes + nodes},
		"节点“a”：缺少 type":       {Name: "a", Kind: Nodes, Nodes: "- {name: a}\n"},
		"节点“a”：不是节点":          {Name: "a", Kind: Nodes, Nodes: "- a\n"},
		"节点“b”：缺少端口":          {Name: "a", Kind: Nodes, Nodes: nodes + "- {name: b, type: ss, server: 1.1.1.1, cipher: none, password: x}\n"},
		"第 1 行：格式有误":          {Name: "a", Kind: Nodes, Nodes: "- {name: a, name: b, type: ss}\n"},
		"正则":                  {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Filter: "("}},
		"proxy-name":          {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Rename: []node.Rename{{Pattern: "(", Target: ""}}}},
		"不能统一设置":              {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Set: map[string]bool{"name": true}}},
		"来源类型应为订阅、脚本或自建节点":    {Name: "a"},
		"国旗设置无效":              {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Flag: "both"}},
		"代理地址":                {Name: "a", Kind: Subscription, URL: "https://a.example", Proxy: "ftp://h:21"},
		"请填写脚本":               {Name: "a", Kind: Script, Script: " \n"},
		"更新间隔不能是负数":           {Name: "a", Kind: Script, Script: "function main() {}", Interval: -1},
		"1 个节点均被筛选条件排除，例如“a”": {Name: "a", Kind: Nodes, Nodes: nodes, Processing: node.Processing{Filter: "^b"}},
	}
	for want, s := range bad {
		s.Key = "a"
		s.Clean()
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", s, err, want)
		}
	}
	for key, want := range map[string]string{"": "请填写 ID", "机场": "ID 仅支持"} {
		sub.Key = key
		if err := sub.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ID %q: %v, want %q", key, err, want)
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
		if err, ok := errors.AsType[*download.Junk](check([]byte(junk))); !ok || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", junk, err, want)
		}
	}

	// For a source, some of them have to be left.
	over := []byte("trojan://x@a.test:443#套餐已到期\ntrojan://x@a.test:443#剩余流量：0 GB\n")
	sub := Spec{Kind: Subscription, URL: "https://x.test/sub", Processing: node.Processing{ExcludeFilter: "套餐|流量"}}
	if err := sub.Check(over); err == nil || err.Error() != "2 个节点均被筛选条件排除，例如“套餐已到期”" {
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

// What a script gives is read like a subscription, and the script is told when
// there is no node in it.
func TestScripts(t *testing.T) {
	const listed = `[{"name": "HK", "type": "socks5", "server": "hk.example", "port": 1080, "password": " "}, "trojan://x@us.example:443#US"]`
	spec := Spec{Kind: Script, Script: "function main() {}", Variables: map[string]Variable{"username": {Value: "me"}, "password": {" ", true}}}
	r, err := spec.Read([]byte(listed))
	if err != nil || len(r.Nodes) != 2 || node.Str(r.Nodes[1]["name"]) != "US" {
		t.Fatalf("%+v %v", r, err)
	}
	if want := (node.Node{"name": "HK", "type": "socks5", "server": "hk.example", "port": 1080, "password": " "}); !reflect.DeepEqual(r.Nodes[0], want) {
		t.Errorf("%v, want %v", r.Nodes[0], want)
	}
	for body, want := range map[string]string{
		"[]":     "脚本未返回节点",
		"":       "脚本未返回节点",
		"[null]": "脚本返回的内容均不是节点",
		`[{"name": "HK", "type": "socks5", "server": "hk.example"}]`: "脚本返回的节点均无法使用：缺少端口",
		`["hk.example:1080"]`: "脚本返回的内容均不是节点",
		"<html></html>":       "脚本返回的内容无法识别",
	} {
		if err, ok := errors.AsType[*download.ScriptError](spec.Check([]byte(body))); !ok || err.Line != 0 || err.Text != want {
			t.Errorf("%s: %+v, want %s", body, err, want)
		}
	}

	// What is to be done to the nodes comes after the script.
	spec.Processing = node.Processing{Filter: "JP"}
	if err, ok := errors.AsType[*NoneLeft](spec.Check([]byte(listed))); !ok || err.Example != "HK" {
		t.Errorf("%+v", err)
	}
	req, remote := spec.Download()
	if !remote || req.Script != spec.Script || !reflect.DeepEqual(req.Env, map[string]string{"username": "me", "password": " "}) || req.Check([]byte(listed)) != nil || req.Check([]byte("[]")) == nil {
		t.Errorf("%+v %v", req, remote)
	}

	other := spec
	if other.Variables = map[string]Variable{"username": {Value: "you"}, "password": {" ", true}}; spec.Same(other) {
		t.Error("the same for another user")
	}
	if other.Variables = map[string]Variable{"username": {"me", true}, "password": {" ", true}}; !spec.Same(other) {
		t.Error("not the same for a user nobody is told")
	}
	if other = spec; !spec.Same(other) {
		t.Error("not the same as itself")
	}
	if other.Script += "\n"; spec.Same(other) {
		t.Error("the same for another script")
	}

	// Lines count from the first one there is.
	spec.Script, spec.URL, spec.Nodes = "\n\nfunction main() {}\n", "https://a.example", nodes
	spec.Variables["password"] = Variable{"", true}
	if spec.Clean(); spec.Script != "\n\nfunction main() {}\n" || len(spec.Variables) != 1 || spec.URL != "" || spec.Nodes != "" {
		t.Errorf("cleaned: %+v", spec)
	}
	for _, kind := range []Kind{Subscription, Nodes} {
		spec.Kind, spec.Script, spec.Variables = kind, "function main() {}", map[string]Variable{"username": {Value: "me"}}
		if spec.Clean(); spec.Script != "" || spec.Variables != nil {
			t.Errorf("%s: %q %v", kind, spec.Script, spec.Variables)
		}
	}
	for code, want := range map[string]string{
		"async function main() { return fetch('https://www.vpn.example/list') }": "vpn",
		"function main() {}": "script",
	} {
		if _, key := (Spec{Name: "节点", Kind: Script, Script: code}).Keyed(func(string) bool { return false }, ""); key != want {
			t.Errorf("%s has the ID %s, want %s", code, key, want)
		}
	}
}

// always answers with the same page, and notes who asked for what.
type always struct {
	page  string
	asked *http.Request
}

func (a *always) RoundTrip(r *http.Request) (*http.Response, error) {
	a.asked = r
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a.page)), Request: r}, nil
}

// The guide shows a script that works, on any page with a table.
func TestGuideScript(t *testing.T) {
	_, rest, _ := strings.Cut(docs.Config, "```js\n")
	code, _, ok := strings.Cut(rest, "```")
	if !ok {
		t.Fatal("no script in the guide")
	}
	from := &always{page: `<table>
<tr><th>Location</th><th>Server</th><th>Port</th></tr>
<tr class="odd">
  <td><img src="hk.png"> Hong Kong</td>
  <td><a href="#">hk.example</a></td>
  <td>1080</td>
</tr>
<tr><td colspan="3">Europe</td></tr>
</table>`}
	out, err := script.Run(t.Context(), code, map[string]string{"username": "me", "password": "x"}, &http.Client{Transport: from})
	if err != nil || from.asked.URL.String() != "https://example.com/servers" || !slices.Equal(out.Variables, []string{"username", "password"}) {
		t.Fatalf("%v, asked for %v, with %v", err, from.asked, out.Variables)
	}
	r, err := Spec{Kind: Script, Script: code}.Read(out.Body)
	if want := []node.Node{{"name": "Hong Kong", "type": "socks5", "server": "hk.example", "port": 1080, "username": "me", "password": "x"}}; err != nil || !reflect.DeepEqual(r.Nodes, want) {
		t.Errorf("%v %v, want %v", r.Nodes, err, want)
	}
}

// What is said of a node by its name goes on to be about it once it has another
// one.
func TestRenames(t *testing.T) {
	line := func(name, server string) string {
		return fmt.Sprintf("- {name: %s, type: ss, server: %s, port: 1, cipher: none, password: x}\n", name, server)
	}
	a, b, c := line("a", "1.1.1.1"), line("b", "2.2.2.2"), line("c", "3.3.3.3")
	for _, test := range []struct {
		what, before, now string
		want              map[string]string
	}{
		{"nothing", a + b, a + b, nil},
		{"one more", a, a + b, map[string]string{}},
		{"one less", a + b, b, map[string]string{}},
		{"another order", a + b, b + a, map[string]string{}},
		{"two names, in another order", a + b + c, c + line("y", "2.2.2.2") + line("x", "1.1.1.1"), map[string]string{"a": "x", "b": "y"}},
		{"another name and server at once", a + b, line("x", "4.4.4.4") + b, map[string]string{"a": "x"}},
		{"everything", a + b, line("x", "4.4.4.4") + line("y", "5.5.5.5"), map[string]string{}},
		{"names that change places", a + b, line("b", "1.1.1.1") + line("a", "2.2.2.2"), map[string]string{"a": "b", "b": "a"}},
		{"another server", a + b, line("a", "4.4.4.4") + b, map[string]string{}},
		{"another server, and another name elsewhere", a + b, line("a", "4.4.4.4") + line("y", "2.2.2.2"), map[string]string{"b": "y"}},
		{"another name and server beside another server", a + b, line("x", "4.4.4.4") + line("b", "5.5.5.5"), map[string]string{"a": "x"}},
	} {
		was, now := Spec{Kind: Nodes, Nodes: test.before}, Spec{Kind: Nodes, Nodes: test.now}
		if got := now.Renames(was); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %v, want %v", test.what, got, test.want)
		}
	}
	if got := (Spec{Kind: Subscription, URL: "https://a.example"}).Renames(Spec{Kind: Subscription, URL: "https://b.example"}); got != nil {
		t.Errorf("of a subscription: %v", got)
	}
}

// Someone who switches off every node knows that there is none, but filters that
// leave none are a mistake.
func TestDisabled(t *testing.T) {
	list := "- {name: HK, type: direct, disabled: true}\n- {name: US, type: direct%s}\n"
	spec := func(more string, p node.Processing) Spec {
		return Spec{Key: "nodes", Name: "自建", Kind: Nodes, Nodes: fmt.Sprintf(list, more), Processing: p}
	}
	for _, c := range []struct {
		Spec
		want string
	}{
		{spec("", node.Processing{}), ""},
		{spec(", disabled: true", node.Processing{}), ""},
		{spec(", disabled: true", node.Processing{Filter: "JP"}), ""},
		{spec("", node.Processing{Filter: "HK"}), "1 个节点均被筛选条件排除，例如“US”"},
	} {
		if err := c.Validate(); (err == nil) != (c.want == "") || err != nil && err.Error() != c.want {
			t.Errorf("%s with %q: %v, want %q", c.Nodes, c.Filter, err, c.want)
		}
	}
	on, off := spec("", node.Processing{}), spec("", node.Processing{})
	if off.Disabled = true; on.Same(off) || !off.Same(off) || on.Same(spec(", disabled: true", node.Processing{})) {
		t.Error("what is switched off gives other nodes")
	}
	if req, _ := (Spec{Kind: Subscription, Disabled: true}).Download(); !req.Off {
		t.Error("nobody needs the download")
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
