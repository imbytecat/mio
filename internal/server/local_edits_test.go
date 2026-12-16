package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

func TestProfileEditsStayLocalUntilPublish(t *testing.T) {
	f := newFixture(t)
	f.login()
	var src, other sourceJSON
	for i, s := range []*sourceJSON{&src, &other} {
		if code := f.call("POST", "/api/sources", map[string]any{
			"name": fmt.Sprintf("来源%d", i), "kind": "nodes", "prefix": "A-", "set": map[string]bool{"udp": true},
			"nodes": "- {name: HK, type: socks5, server: hk.example.org, port: 8080}\n- {name: JP, type: socks5, server: jp.example.org, port: 8080}\n",
		}, s); code != 200 {
			t.Fatal(code)
		}
	}
	type profileJSON struct {
		ID, Draft string
		DraftRev  int64
	}
	var p, copyOfP, empty profileJSON
	if code := f.call("POST", "/api/profiles", map[string]any{"template": "minimal", "name": "手机", "sources": []string{src.ID}}, &p); code != 200 || !strings.Contains(p.Draft, src.ID) || strings.Contains(p.Draft, other.ID) {
		t.Fatalf("template selection: %d %s", code, p.Draft)
	}
	if code := f.call("POST", "/api/profiles", map[string]any{"template": "minimal", "name": "空", "sources": []string{}}, &empty); code != 200 || strings.Contains(empty.Draft, source.Scheme) {
		t.Fatalf("empty selection: %d %s", code, empty.Draft)
	}
	base := "/api/profiles/" + p.ID
	if code := f.call("POST", base+"/publish", map[string]any{"rev": p.DraftRev}, nil); code != 200 {
		t.Fatal(code)
	}
	var link store.Link
	f.call("POST", base+"/links", map[string]string{"label": "phone"}, &link)
	_, before := f.get("/sub/" + link.Token)
	if !strings.Contains(before, "A-HK") || !strings.Contains(before, "A-JP") {
		t.Fatal(before)
	}
	draft := fmt.Sprintf(`proxy-providers:
  selected:
    type: http
    url: %s
    filter: ^A-HK$
    override:
      proxy-name:
        - {pattern: ^A-, target: ""}
      additional-prefix: Phone-
      udp: false
proxy-groups:
  - {name: Auto, type: select, use: [selected]}
rules:
  - DOMAIN,docs.example.org,DIRECT
  - DOMAIN-SUFFIX,example.net,Auto
  - PROCESS-NAME,app.exe,Auto
  - IP-CIDR,192.0.2.0/24,DIRECT,no-resolve
  - MATCH,Auto
`, source.Ref(src.ID))
	var saved struct {
		Rev        int64
		Inspection Inspection
	}
	if code := f.call("PUT", base+"/draft", map[string]any{"rev": p.DraftRev, "text": draft}, &saved); code != 200 {
		t.Fatal(code)
	}
	ins := saved.Inspection
	if len(ins.Diagnostics) > 0 || len(ins.Nodes) != 1 || ins.Nodes[0].Name != "Phone-HK" || ins.Providers["selected"].Total != 2 || ins.Providers["selected"].Count != 1 || strings.Join(ins.Groups["Auto"].Members, ",") != "Phone-HK" {
		t.Fatalf("inspection: %+v", ins)
	}
	if _, online := f.get("/sub/" + link.Token); online != before {
		t.Fatal("draft changed published subscription")
	}
	if code := f.call("POST", base+"/publish", map[string]any{"rev": saved.Rev}, nil); code != 200 {
		t.Fatal(code)
	}
	_, after := f.get("/sub/" + link.Token)
	for _, part := range []string{"Phone-HK", `"udp":false`, "DOMAIN,docs.example.org,DIRECT", "PROCESS-NAME,app.exe,Auto", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve"} {
		if !strings.Contains(after, part) {
			t.Errorf("missing %q in %s", part, after)
		}
	}
	if strings.Contains(after, "A-JP") {
		t.Fatal("filtered node leaked")
	}
	if code := f.call("POST", "/api/profiles", map[string]any{"from": p.ID, "name": "电脑"}, &copyOfP); code != 200 || copyOfP.Draft != draft {
		t.Fatalf("copy: %d %s", code, copyOfP.Draft)
	}
	if code := f.call("PUT", "/api/profiles/"+copyOfP.ID+"/draft", map[string]any{"rev": copyOfP.DraftRev, "text": strings.ReplaceAll(draft, "Phone-", "Laptop-")}, nil); code != 200 {
		t.Fatal(code)
	}
	if _, online := f.get("/sub/" + link.Token); online != after {
		t.Fatal("editing copy changed original")
	}
	var imported profileJSON
	if code := f.call("POST", "/api/profiles", map[string]any{"name": "导入", "yaml": draft, "localRules": true}, &imported); code != 200 || imported.Draft != draft {
		t.Fatalf("direct conditions were rewritten: %d %s", code, imported.Draft)
	}
	var sets []ruleSetJSON
	f.call("GET", "/api/rulesets", nil, &sets)
	var sources []sourceJSON
	f.call("GET", "/api/sources", nil, &sources)
	if len(sets) != 0 || len(sources) != 2 || sources[0].Prefix != "A-" || sources[0].State.Count != 2 {
		t.Fatalf("library modified: %+v %+v", sets, sources)
	}
	for _, replacement := range []string{"filter: '['", "filter: no-match", "override: {udp: 42}", "override: {dialer-proxy: unknown}", "override: {proxy-name: [{pattern: '(', target: 'x'}]}", "exclude-filter: [x]"} {
		invalid := strings.Replace(draft, "filter: ^A-HK$\n    override:\n      proxy-name:\n        - {pattern: ^A-, target: \"\"}\n      additional-prefix: Phone-\n      udp: false", replacement, 1)
		var report inspection
		if code := f.call("POST", "/api/inspect", map[string]string{"text": invalid}, &report); code != 200 || !hasDiagnostic(report.Diagnostics, "error", "") {
			t.Errorf("missing error for %s, got %+v", replacement, report.Diagnostics)
		}
	}
}

func TestNodeComparison(t *testing.T) {
	f := newFixture(t)
	f.login()
	var src sourceJSON
	if code := f.call("POST", "/api/sources", map[string]any{
		"name": "Example", "kind": "nodes", "prefix": "Library-", "excludeFilter": "skip",
		"nodes": "- {name: skip, type: http, server: a.example.org, port: 80}\n- {name: A, type: http, server: a.example.org, port: 80}\n- {name: B, type: socks5, server: b.example.org, port: 1080}\n- {name: C, type: http, server: c.example.org, port: 80}\n- {name: D, type: http, server: d.example.org, port: 80}\n- {name: E, type: http, server: e.example.org, port: 80}\n",
	}, &src); code != 200 {
		t.Fatal(code)
	}
	text := fmt.Sprintf("proxy-providers:\n  original: {type: http, url: %s}\n  local:\n    type: http\n    url: %s\n    filter: 'D`A'\n    exclude-filter: 'C'\n    exclude-type: socks5\n    override: {proxy-name: [{pattern: '.*[AD]$', target: 'One'}]}\nproxy-groups:\n  - {name: One, type: select, include-all: true}\nrules:\n  - MATCH,One\n", source.Ref(src.ID), source.Ref(src.ID))
	inspect := func(name string) Inspection {
		var ins Inspection
		if code := f.call("POST", "/api/inspect", map[string]string{"text": text, "previewProvider": name}, &ins); code != 200 || ins.Error != "" {
			t.Fatalf("inspect: %d %+v", code, ins)
		}
		return ins
	}
	normal := inspect("")
	if normal.Preview != nil || len(normal.Nodes) != 7 {
		t.Fatalf("ordinary inspection: %+v", normal)
	}
	original := inspect("original")
	if len(original.Preview) != 5 || original.Preview[0].Name != "Library-A" || original.Preview[0].Original != "" {
		t.Fatalf("inherited: %+v", original.Preview)
	}
	local := inspect("local")
	if len(local.Preview) != 5 || local.Providers["local"].Count != 2 || local.Providers["local"].Total != 5 {
		t.Fatalf("summary: %+v", local)
	}
	for i, want := range []struct {
		index                   int
		name, original, dropped string
	}{
		{3, "One (2)", "Library-D", ""}, {0, "One (3)", "Library-A", ""},
		{1, "Library-B", "", "type"}, {2, "Library-C", "", "exclude"}, {4, "Library-E", "", "filter"},
	} {
		n := local.Preview[i]
		if n.Index != want.index || n.Name != want.name || n.Original != want.original || n.Dropped != want.dropped {
			t.Errorf("row %d: %+v, want %+v", i, n, want)
		}
		if n.Dropped == "" && n.Name != normal.Nodes[5+i].Name {
			t.Errorf("preview differs from actual node: %+v", n)
		}
	}
}
