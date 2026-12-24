package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/source"
)

func TestSourceLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	airport := &v1.SourceSpec{Name: " 机场 ", Kind: subscription, Url: f.upstream.URL + "/sub",
		Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"Bearer secret"}}, "X-Test": {Values: []string{"a", "b"}}},
		Rename: []*v1.Rename{{Pattern: `^(\w+) 0(\d)$`, Target: "$1-$2"}},
		Prefix: "机场 | ", Set: map[string]bool{"udp": true, "tfo": false}}
	sub := f.source(airport)
	if sub.Spec.Name != "机场" || len(sub.Id) != 10 || !slices.Equal(sub.Spec.Header["X-Test"].Values, []string{"a", "b"}) {
		t.Fatalf("subscription: %v", sub)
	}
	if value, ok := sub.Spec.Set["tfo"]; !ok || value {
		t.Fatal("explicit false was lost")
	}
	if _, ok := sub.Spec.Set["mptcp"]; ok {
		t.Fatal("unset option was forced")
	}
	home := &v1.SourceSpec{Name: "家", Kind: nodes, Suffix: " ⌂", Nodes: "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n"}
	set := f.source(home)
	if set.State.Status != local || set.State.Count != 1 {
		t.Fatalf("nodes: %v", set)
	}
	const direct = "- {name: a, type: direct}"
	for _, c := range []struct {
		spec *v1.SourceSpec
		code connect.Code
		want string
	}{
		{&v1.SourceSpec{Name: "机场", Kind: nodes, Nodes: direct}, connect.CodeAlreadyExists, "已存在同名来源"},
		{&v1.SourceSpec{Name: "x", Kind: subscription, Url: "ftp://x"}, connect.CodeInvalidArgument, "HTTP 或 HTTPS"},
		{&v1.SourceSpec{Name: "x", Kind: nodes, Nodes: direct, Filter: "("}, connect.CodeInvalidArgument, "正则"},
		{&v1.SourceSpec{Name: "x", Kind: nodes, Nodes: direct, Set: map[string]bool{"password": true}}, connect.CodeInvalidArgument, "password"},
		{nil, connect.CodeInvalidArgument, "节点来源"},
	} {
		err := fail(f, f.CreateSource, &v1.CreateSourceRequest{Spec: c.spec}, c.code)
		if !strings.Contains(err.Message(), c.want) {
			t.Errorf("create: %v", err)
		}
	}
	filtered := proto.CloneOf(home)
	filtered.Filter = "nothing"
	if err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: set.Id, Spec: filtered}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "筛选后无可用节点") {
		t.Errorf("empty filter: %v", err)
	}
	fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Spec: home}, connect.CodeInvalidArgument)

	var list []*v1.Source
	deadline := time.Now().Add(5 * time.Second)
	for {
		list = call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources
		if len(list) == 2 && list[0].State.Status == ready || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(list) != 2 || list[0].Id != sub.Id || list[0].State.Count != 2 || list[0].State.Usage == nil || list[0].State.Format == "" || list[1].State.Format != "" || list[1].Id != set.Id {
		t.Fatalf("library: %+v", list)
	}

	// The panel previews a source being edited.
	edited := proto.CloneOf(airport)
	edited.Filter = "HK"
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: edited})
	if len(preview.Nodes) != 2 || preview.Nodes[0].Node.Name != "机场 | HK-1" || preview.Nodes[0].Node.Original != "HK 01" ||
		preview.Nodes[1].Node.Name != "US 01" || preview.Nodes[1].Dropped != v1.DropReason_DROP_REASON_FILTER || preview.State.Count != 1 || preview.State.Total != 2 {
		t.Errorf("preview: %v", preview)
	}
	edited = proto.CloneOf(airport)
	edited.Flag = v1.FlagMode_FLAG_MODE_ADD
	flagged := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: edited})
	if len(flagged.Nodes) != 2 || flagged.Nodes[0].Node.Name != "🇭🇰 机场 | HK-1" || flagged.Nodes[1].Node.Name != "🇺🇸 机场 | US-1" {
		t.Errorf("flags: %v", flagged)
	}
	regions := call(f, f.ListRegions, &v1.ListRegionsRequest{})
	if len(regions.Regions) < 40 || regions.Regions[0].Code != "HK" || regions.Regions[0].Name != "香港" || regions.Regions[0].Flag != "🇭🇰" || regions.Notices == "" {
		t.Errorf("regions: %v", regions)
	}
	p := f.template("家里", "blank").Info
	text := fmt.Sprintf(`proxy-providers:
  机场: {type: http, url: "%s"}
  家: {type: http, url: "%s", dialer-proxy: HK}
proxy-groups:
  - {name: HK, type: select, use: [机场], filter: HK}
  - {name: 全部, type: select, use: [机场, 家]}
  - {name: 回家, type: select, proxies: [家宽 ⌂, DIRECT]}
rules:
  - GEOIP,private,家宽 ⌂
  - MATCH,全部
`, source.Ref(sub.Id), source.Ref(set.Id))
	draft := f.draft(p.Id, p.DraftRev, text)
	ins := draft.Inspection
	if len(ins.Diagnostics) != 0 || ins.Providers["机场"].Count != 2 || ins.Providers["家"].Status != local {
		t.Errorf("inspection: %+v", ins)
	}
	if got := ins.Groups["全部"].Members; !slices.Equal(got, []string{"机场 | HK-1", "机场 | US-1", "家宽 ⌂"}) {
		t.Errorf("members: %v", got)
	}
	if got := ins.Groups["HK"].Members; !slices.Equal(got, []string{"机场 | HK-1"}) {
		t.Errorf("HK members: %v", got)
	}
	f.publish(p.Id, draft.Rev)
	link := f.link(p.Id, "手机")
	// Devices get the nodes as the library processed them, and nothing of
	// where they come from.
	resp, body := f.get("/sub/" + link.Token)
	for _, want := range []string{"{name: 机场 | HK-1, ", "udp: true}", "{name: 家宽 ⌂, type: socks5, server: 10.0.0.1, port: 1080, dialer-proxy: HK}",
		"{name: HK, type: select, proxies: [机场 | HK-1]}", "{name: 回家, type: select, proxies: [家宽 ⌂, DIRECT]}", "- GEOIP,private,家宽 ⌂\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("compiled config lacks %q:\n%s", want, body)
		}
	}
	for _, leak := range []string{"mio://", "secret", f.upstream.URL, "HK 01", "proxy-providers", "use:", "filter"} {
		if strings.Contains(body, leak) {
			t.Errorf("compiled config has %q:\n%s", leak, body)
		}
	}
	if !strings.Contains(resp.Header.Get("Subscription-Userinfo"), "total=1073741824") {
		t.Errorf("usage header: %q", resp.Header.Get("Subscription-Userinfo"))
	}

	// Editing a source reaches devices without publishing again.
	edited = proto.CloneOf(airport)
	edited.Prefix = "✈ "
	sub = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Spec: edited}).Source
	if sub.Spec.Prefix != "✈ " {
		t.Fatalf("update: %v", sub)
	}
	if _, body := f.get("/sub/" + link.Token); !strings.Contains(body, "{name: ✈ HK-1, ") {
		t.Errorf("edited source not compiled:\n%s", body)
	}

	// A source in use stays.
	if err := fail(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: set.Id}, connect.CodeFailedPrecondition); !strings.Contains(err.Message(), "「家里」") {
		t.Errorf("delete in use: %v", err)
	}
	if list = call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources; len(list[0].Users) != 1 || list[0].Users[0] != "家里" {
		t.Errorf("users: %+v", list[0].Users)
	}

	// A profile using a source the library does not have cannot be published.
	gone := strings.Replace(text, source.Ref(set.Id), source.Ref("abcdefghij"), 1)
	draft = f.draft(p.Id, draft.Rev, gone)
	// Its nodes never come, so names of them are missing for sure.
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, v1.Severity_SEVERITY_ERROR, "家 引用的来源不存在") ||
		!hasDiagnostic(d, v1.Severity_SEVERITY_ERROR, "出口 家宽 ⌂ 不存在") || hasDiagnostic(d, v1.Severity_SEVERITY_WARNING, "") {
		t.Errorf("unknown source: %+v", d)
	}
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)

	// A shared profile waits for sources of this library, downloading nothing.
	slot := strings.Replace(text, source.Ref(set.Id), source.Slot, 1)
	draft = f.draft(p.Id, draft.Rev, slot)
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, v1.Severity_SEVERITY_ERROR, "家 尚未关联节点来源") || hasDiagnostic(d, v1.Severity_SEVERITY_WARNING, "") {
		t.Errorf("slot: %+v", d)
	}
	if st := draft.Inspection.Providers["家"]; st.Status != failedState || st.Error != "尚未关联节点来源" {
		t.Errorf("slot state: %+v", st)
	}
	if err := fail(f, f.Compile, &v1.CompileRequest{Text: slot}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "「家」尚未关联节点来源") {
		t.Errorf("compiled a slot: %v", err)
	}
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)

	// Once no version uses it, it goes.
	draft = f.draft(p.Id, draft.Rev, "rules:\n  - MATCH,DIRECT\n")
	f.publish(p.Id, draft.Rev)
	call(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: set.Id})
	spare := f.source(&v1.SourceSpec{Name: "备用", Kind: nodes, Nodes: "- {name: b, type: direct}"})
	if list = call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources; len(list) != 2 || list[0].Id != sub.Id || list[1].Id != spare.Id {
		t.Errorf("order: %+v", list)
	}
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	f.server.prune()
	if entry, err := f.server.sources.Get(sub.Id); err != nil || f.server.fetcher.State(entry.Spec.Request()) == nil {
		t.Errorf("the library's download was pruned: %v", err)
	}
	sub = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: sub.Id}).Source
	if sub.State.Status != ready || time.Since(time.Unix(sub.State.Fetched, 0)) > time.Minute {
		t.Errorf("refresh: %v", sub.State)
	}
}

// Nodes nobody could use are left out and said to be, and what comes back in
// place of a subscription does not cost devices the nodes from before.
func TestSubscriptionProblems(t *testing.T) {
	f := newFixture(t)
	f.login()
	var body atomic.Value
	body.Store("trojan://s3cret@a.example:443#%E9%A6%99%E6%B8%AF\ntrojan://a.example:443#%E7%BE%8E%E5%9B%BD\nSTATUS=剩余 3 天\nss://bm90LWEtY2lwaGVyOnMzY3JldA@a.example:443#JP\n")
	airport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body.Load().(string)) }))
	defer airport.Close()
	src := f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: airport.URL})
	src = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: src.Id}).Source
	if src.State.Status != ready || src.State.Count != 1 || src.State.Total != 1 || src.State.Skipped != 2 {
		t.Errorf("state: %v", src.State)
	}
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: src.Spec})
	if len(preview.Nodes) != 1 || len(preview.Skipped) != 2 || preview.Skipped[0].Text != "美国" || preview.Skipped[0].Line != 2 ||
		preview.Skipped[0].Reason != "缺少密码" || preview.Skipped[1].Text != "JP" || strings.Contains(preview.String(), "s3cret") {
		t.Errorf("preview: %v", preview)
	}

	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-providers:\n  机场: {type: http, url: "+source.Ref(src.Id)+
		"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n")
	f.publish(p.Id, draft.Rev)
	link := f.link(p.Id, "手机")
	for junk, want := range map[string]string{
		"<html>502</html>": "网页", "# maintenance": "无法识别", `{"error": "busy"}`: "proxies", "proxies: []": "没有节点", "trojan://a.example:443#a": "缺少密码",
	} {
		body.Store(junk)
		src = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: src.Id}).Source
		if src.State.Status != staleState || src.State.Count != 1 || !strings.Contains(src.State.Error, want) {
			t.Errorf("%s: %v", junk, src.State)
		}
		if resp, file := f.get("/sub/" + link.Token); resp.StatusCode != 200 || !strings.Contains(file, "{name: 香港, type: trojan") {
			t.Errorf("%s: %d\n%s", junk, resp.StatusCode, file)
		}
	}
}

func hasDiagnostic(list []*v1.Diagnostic, level v1.Severity, msg string) bool {
	return slices.ContainsFunc(list, func(d *v1.Diagnostic) bool { return d.Level == level && strings.Contains(d.Message, msg) })
}

// A subscription can be downloaded through a proxy; changing it downloads
// again right away.
func TestSourceDownloadProxy(t *testing.T) {
	f := newFixture(t)
	f.login()
	var hits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("proxies:\n  - {name: 经代理, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}\n"))
	}))
	defer proxy.Close()

	spec := &v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub"}
	src := f.source(spec)
	wait := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
		}
	}
	wait(func() bool {
		call(f, f.ListSources, &v1.ListSourcesRequest{})
		return f.server.fetcher.State(source.Spec{URL: f.upstream.URL + "/sub"}.Request()) != nil
	})

	// Typed as host:port, the way proxy ports are usually given.
	spec.Proxy = strings.TrimPrefix(proxy.URL, "http://")
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Spec: spec}).Source
	if src.Spec.Proxy != proxy.URL {
		t.Fatalf("set proxy: %v", src)
	}
	wait(func() bool {
		return hits.Load() > 0 && !f.server.fetcher.Running(source.Spec{URL: f.upstream.URL + "/sub"}.Request())
	})
	spec.Proxy = proxy.URL
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: spec})
	if len(preview.Nodes) != 1 || preview.Nodes[0].Node.Name != "经代理" {
		t.Errorf("nodes after the proxy download: %v", preview)
	}
	spec.Proxy = "ftp://x"
	if err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Spec: spec}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "代理地址") {
		t.Errorf("bad proxy: %v", err)
	}
}
