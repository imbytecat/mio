package server

import (
	"fmt"
	"strings"
	"testing"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
)

func TestProfileEditsStayLocalUntilPublish(t *testing.T) {
	f := newFixture(t)
	f.login()
	add := func(i int) *v1.Source {
		return f.source(&v1.SourceSpec{
			Name: fmt.Sprintf("来源%d", i), Kind: nodes, Prefix: "A-", Set: map[string]bool{"udp": true},
			Nodes: "- {name: HK, type: socks5, server: hk.example.org, port: 8080}\n- {name: JP, type: socks5, server: jp.example.org, port: 8080}\n",
		})
	}
	src, other := add(0), add(1)
	p := f.template("手机", "minimal", src.Id)
	if !strings.Contains(p.Draft, src.Id) || strings.Contains(p.Draft, other.Id) {
		t.Fatalf("template selection: %s", p.Draft)
	}
	empty := f.template("空", "minimal")
	if strings.Contains(empty.Draft, source.Scheme) {
		t.Fatalf("empty selection: %s", empty.Draft)
	}
	f.publish(p.Info.Id, p.Info.DraftRev)
	device := f.device(p.Info.Id, "phone")
	_, before := f.get(f.path(device))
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
`, source.Ref(src.Id))
	saved := f.draft(p.Info.Id, p.Info.DraftRev, draft)
	ins := saved.Inspection
	if !hasDiagnostic(ins.Diagnostics, v1.Severity_SEVERITY_WARNING, "“Phone-HK”没有开启 UDP") || len(ins.Diagnostics) > 1 || ins.Diagnostics[0].Fix != profile.FixUDP || len(ins.Nodes) != 1 || ins.Nodes[0].Name != "Phone-HK" || ins.Providers["selected"].Total != 2 || ins.Providers["selected"].Count != 1 || strings.Join(ins.Groups["Auto"].Members, ",") != "Phone-HK" {
		t.Fatalf("inspection: %+v", ins)
	}
	if _, online := f.get(f.path(device)); online != before {
		t.Fatal("the draft changed what devices get")
	}
	f.publish(p.Info.Id, saved.Rev)
	_, after := f.get(f.path(device))
	for _, part := range []string{"Phone-HK", "udp: false", "DOMAIN,docs.example.org,DIRECT", "PROCESS-NAME,app.exe,Auto", "IP-CIDR,192.0.2.0/24,DIRECT,no-resolve"} {
		if !strings.Contains(after, part) {
			t.Errorf("missing %q in %s", part, after)
		}
	}
	if strings.Contains(after, "A-JP") {
		t.Fatal("filtered node leaked")
	}
	copyOfP := call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "电脑", Input: &v1.CreateProfileRequest_CopyFrom{CopyFrom: p.Info.Id}}).Profile
	if copyOfP.Draft != draft {
		t.Fatalf("copy: %s", copyOfP.Draft)
	}
	f.draft(copyOfP.Info.Id, copyOfP.Info.DraftRev, strings.ReplaceAll(draft, "Phone-", "Laptop-"))
	if _, online := f.get(f.path(device)); online != after {
		t.Fatal("editing copy changed original")
	}
	imported := f.importProfile("导入", draft)
	if imported.Draft != draft {
		t.Fatalf("direct conditions rewritten: %s", imported.Draft)
	}
	sets := call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
	sources := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources
	if len(sets) != 0 || len(sources) != 2 || sources[0].Spec.Prefix != "A-" || sources[0].State.Count != 2 {
		t.Fatalf("library modified: %+v %+v", sets, sources)
	}
	for _, replacement := range []string{"filter: '['", "filter: no-match", "override: {udp: maybe}", "override: {dialer-proxy: unknown}", "override: {proxy-name: [{pattern: '(', target: 'x'}]}", "exclude-filter: [x]"} {
		invalid := strings.Replace(draft, "filter: ^A-HK$\n    override:\n      proxy-name:\n        - {pattern: ^A-, target: \"\"}\n      additional-prefix: Phone-\n      udp: false", replacement, 1)
		report := f.inspect(invalid)
		if !hasDiagnostic(report.Diagnostics, v1.Severity_SEVERITY_ERROR, "") {
			t.Errorf("missing error for %s, got %v", replacement, report.Diagnostics)
		}
	}
}

func TestNodeComparison(t *testing.T) {
	f := newFixture(t)
	f.login()
	src := f.source(&v1.SourceSpec{Name: "Example", Kind: nodes, Prefix: "Library-", ExcludeFilter: "skip",
		Nodes: "- {name: skip, type: http, server: a.example.org, port: 80}\n- {name: A, type: http, server: a.example.org, port: 80}\n- {name: B, type: socks5, server: b.example.org, port: 1080}\n- {name: C, type: http, server: c.example.org, port: 80}\n- {name: D, type: http, server: d.example.org, port: 80}\n- {name: E, type: http, server: e.example.org, port: 80}\n",
	})
	text := fmt.Sprintf("proxy-providers:\n  original: {type: http, url: %s}\n  local:\n    type: http\n    url: %s\n    filter: 'D`A'\n    exclude-filter: 'C'\n    exclude-type: socks5\n    override: {proxy-name: [{pattern: '.*[AD]$', target: 'One'}]}\nproxy-groups:\n  - {name: One, type: select, include-all: true}\nrules:\n  - MATCH,One\n", source.Ref(src.Id), source.Ref(src.Id))
	inspect := func(name string) *v1.Inspection {
		ins := call(f, f.Inspect, &v1.InspectRequest{Text: text, PreviewProvider: name}).Inspection
		if ins.Error != nil {
			t.Fatalf("inspect: %v", ins)
		}
		return ins
	}
	normal := inspect("")
	if normal.Preview != nil || len(normal.Nodes) != 7 {
		t.Fatalf("ordinary inspection: %+v", normal)
	}
	original := inspect("original")
	if len(original.Preview) != 5 || original.Preview[0].Node.Name != "Library-A" || original.Preview[0].Node.Original != "" {
		t.Fatalf("inherited: %+v", original.Preview)
	}
	local := inspect("local")
	if len(local.Preview) != 5 || local.Providers["local"].Count != 2 || local.Providers["local"].Total != 5 {
		t.Fatalf("summary: %+v", local)
	}
	for i, want := range []struct {
		index          int32
		name, original string
		dropped        v1.DropReason
	}{
		{3, "One (2)", "Library-D", 0}, {0, "One (3)", "Library-A", 0},
		{1, "Library-B", "", v1.DropReason_DROP_REASON_TYPE}, {2, "Library-C", "", v1.DropReason_DROP_REASON_EXCLUDE}, {4, "Library-E", "", v1.DropReason_DROP_REASON_FILTER},
	} {
		row := local.Preview[i]
		n := row.Node
		if row.Index != want.index || n.Name != want.name || n.Original != want.original || row.Dropped != want.dropped {
			t.Errorf("row %d: %v, want %+v", i, row, want)
		}
		if row.Dropped == 0 && n.Name != normal.Nodes[5+i].Name {
			t.Errorf("preview differs from actual node: %v", n)
		}
	}
}
