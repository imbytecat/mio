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
		{&v1.SourceSpec{Name: "机场", Kind: nodes, Nodes: direct}, connect.CodeAlreadyExists, "已有同名的来源"},
		{&v1.SourceSpec{Name: "x", Kind: subscription, Url: "ftp://x"}, connect.CodeInvalidArgument, "http:// 或 https://"},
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
	if err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: set.Id, Rev: set.Rev, Spec: filtered}, connect.CodeInvalidArgument); err.Message() != "1 个节点均被筛选条件排除，例如“家宽”" || detail[*v1.InvalidRule](t, err).Key != "filter" {
		t.Errorf("empty filter: %v", err)
	}
	fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Rev: sub.Rev, Spec: home}, connect.CodeInvalidArgument)

	var list []*v1.Source
	deadline := time.Now().Add(time.Minute)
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
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: sub.Id, Spec: edited})
	if len(preview.Nodes) != 2 || preview.Nodes[0].Node.Name != "机场 | HK-1" || preview.Nodes[0].Node.Original != "HK 01" ||
		preview.Nodes[1].Node.Name != "US 01" || preview.Nodes[1].Dropped != v1.DropReason_DROP_REASON_FILTER || preview.State.Count != 1 || preview.State.Total != 2 || preview.Title != "airport" {
		t.Errorf("preview: %v", preview)
	}
	edited = proto.CloneOf(airport)
	edited.Flag = v1.FlagMode_FLAG_MODE_ADD
	flagged := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: sub.Id, Spec: edited})
	if len(flagged.Nodes) != 2 || flagged.Nodes[0].Node.Name != "🇭🇰 机场 | HK-1" || flagged.Nodes[1].Node.Name != "🇺🇸 机场 | US-1" {
		t.Errorf("flags: %v", flagged)
	}
	// Of an expression that cannot be read it learns which one it is.
	edited.ExcludeFilter = "("
	for _, err := range []*connect.Error{
		fail(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: sub.Id, Spec: edited}, connect.CodeInvalidArgument),
		fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Rev: sub.Rev, Spec: edited}, connect.CodeInvalidArgument),
	} {
		if rule := detail[*v1.InvalidRule](t, err); rule.Key != "exclude-filter" || err.Message() != "正则表达式“(”有误：括号未闭合" {
			t.Errorf("%v: %v", rule, err)
		}
	}
	// And of a node, which setting is wrong.
	unfit := proto.CloneOf(home)
	unfit.Nodes = "- {name: 家宽, type: wireguard, server: a.example.com, port: 51820, private-key: abc, public-key: abc, ip: 10.0.0.2}\n"
	err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: set.Id, Rev: set.Rev, Spec: unfit}, connect.CodeInvalidArgument)
	if bad := detail[*v1.InvalidNode](t, err); bad.Name != "家宽" || bad.Key != "private-key" || err.Message() != "节点“家宽”："+bad.Reason {
		t.Errorf("%v: %v", bad, err)
	}
	regions := call(f, f.ListRegions, &v1.ListRegionsRequest{})
	if len(regions.Regions) < 40 || regions.Regions[0].Code != "HK" || regions.Regions[0].Name != "香港" || regions.Regions[0].Flag != "🇭🇰" || regions.Notices == "" || !strings.Contains(regions.Personal, "tailscale") {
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
  - IP-CIDR,10.0.0.0/8,家宽 ⌂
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
	device := f.device(p.Id, "手机")
	// Devices get the nodes as the library processed them, and nothing of
	// where they come from.
	resp, body := f.get(f.path(device))
	for _, want := range []string{"{name: 机场 | HK-1, ", "udp: true}", "{name: 家宽 ⌂, type: socks5, server: 10.0.0.1, port: 1080, dialer-proxy: HK}",
		"{name: HK, type: select, proxies: [机场 | HK-1]}", "{name: 回家, type: select, proxies: [家宽 ⌂, DIRECT]}", "- IP-CIDR,10.0.0.0/8,家宽 ⌂\n"} {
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
	before := sub.Rev
	sub = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Rev: before, Spec: edited}).Source
	if sub.Spec.Prefix != "✈ " || sub.Rev == before {
		t.Fatalf("update: %v", sub)
	}
	// Someone who still has the old one open does not undo that.
	if err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: sub.Id, Rev: before, Spec: airport}, connect.CodeAborted); err.Message() != "内容已在其他位置修改，请刷新后重试" {
		t.Errorf("conflict: %v", err)
	}
	if _, body := f.get(f.path(device)); !strings.Contains(body, "{name: ✈ HK-1, ") {
		t.Errorf("edited source not compiled:\n%s", body)
	}

	// A source in use stays.
	if err := fail(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: set.Id}, connect.CodeFailedPrecondition); !strings.Contains(err.Message(), "“家里”") {
		t.Errorf("delete in use: %v", err)
	}
	if list = call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources; len(list[0].Users) != 1 || list[0].Users[0] != "家里" {
		t.Errorf("users: %+v", list[0].Users)
	}

	// A profile using a source the library does not have cannot be published.
	gone := strings.Replace(text, source.Ref(set.Id), source.Ref("abcdefghij"), 1)
	draft = f.draft(p.Id, draft.Rev, gone)
	// That is what is wrong. Names of its nodes can be right again once there
	// is another source.
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, v1.Severity_SEVERITY_ERROR, "来源“家”不在节点库中") ||
		!hasDiagnostic(d, v1.Severity_SEVERITY_WARNING, "策略“家宽 ⌂”不存在，但来源“家”的节点尚未获取，暂时无法确认") || errorsIn(d) != 1 {
		t.Errorf("unknown source: %+v", d)
	}
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)

	// A shared profile waits for sources of this library, downloading nothing.
	slot := strings.Replace(text, source.Ref(set.Id), source.Slot, 1)
	draft = f.draft(p.Id, draft.Rev, slot)
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, v1.Severity_SEVERITY_ERROR, "“家”未选择来源") || errorsIn(d) != 1 {
		t.Errorf("slot: %+v", d)
	}
	if st := draft.Inspection.Providers["家"]; st.Status != missingState || st.Error != "未选择来源" {
		t.Errorf("slot state: %+v", st)
	}
	if err := fail(f, f.Compile, &v1.CompileRequest{Text: slot}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "“家”未选择来源") {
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
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400, changed = changed - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	// It is downloaded again, and still the same.
	sub = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: sub.Id}).Source
	if sub.State.Status != ready || time.Since(time.Unix(sub.State.Fetched, 0)) > time.Minute || time.Since(time.Unix(sub.State.Changed, 0)) < 6*24*time.Hour {
		t.Errorf("refresh: %v", sub.State)
	}
}

// What is switched off is gone from devices at once, and back as soon as it is
// on again. Whoever goes by it does not have to change anything.
func TestSwitchedOff(t *testing.T) {
	f := newFixture(t)
	f.login()
	airport := f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub2", Set: map[string]bool{"udp": true}})
	home := f.source(&v1.SourceSpec{Name: "家", Kind: nodes, Nodes: "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n- {name: 旧的, type: socks5, server: 10.0.0.2, port: 1080, disabled: true}\n"})
	if home.State.Count != 1 || home.State.Total != 2 {
		t.Errorf("a node that is off: %v", home.State)
	}
	airport = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: airport.Id}).Source
	p := f.template("家里", "blank").Info
	text := fmt.Sprintf(`proxy-providers:
  机场: {type: http, url: "%s"}
  家: {type: http, url: "%s"}
proxy-groups:
  - {name: 全部, type: select, proxies: [旧的, 备选], include-all: true}
  - {name: 备选, type: select, disabled: true, use: [机场]}
rules:
  - DOMAIN,a.com,HK 01
  - DOMAIN,b.com,备选
  - MATCH,全部
`, source.Ref(airport.Id), source.Ref(home.Id))
	draft := f.draft(p.Id, p.DraftRev, text)
	ins := draft.Inspection
	off := func(ins *v1.Inspection) (out []string) {
		for _, o := range ins.Off {
			out = append(out, o.Node.Provider+"/"+o.Node.Name)
		}
		return out
	}
	if d := ins.Diagnostics; len(d) != 1 || !hasDiagnostic(d, v1.Severity_SEVERITY_WARNING, "策略“备选”已停用或被排除，使用此策略的规则暂不生效") {
		t.Errorf("found %v", d)
	}
	if got := off(ins); !slices.Equal(got, []string{"家/旧的"}) || ins.Groups["备选"] != nil {
		t.Errorf("off: %v, %v", got, ins.Groups["备选"])
	}
	f.publish(p.Id, draft.Rev)
	device := f.path(f.device(p.Id, "手机"))
	served := func(group string, rules ...string) *http.Response {
		t.Helper()
		resp, body := f.get(device)
		if !strings.Contains(body, "{name: 全部, type: select, proxies: ["+group+"]}") || strings.Contains(body, "旧的") || strings.Contains(body, "备选") {
			t.Errorf("devices get\n%s", body)
		}
		for _, r := range []string{"DOMAIN,a.com,HK 01", "MATCH,全部"} {
			if strings.Contains(body, r) != slices.Contains(rules, r) {
				t.Errorf("%s:\n%s", r, body)
			}
		}
		return resp
	}
	if resp := served("HK 01, US 01, 家宽", "DOMAIN,a.com,HK 01", "MATCH,全部"); resp.Header.Get("Subscription-Userinfo") == "" {
		t.Error("no usage of the subscription")
	}

	// Devices do without it, and Mio does not ask for it any more.
	spec := proto.CloneOf(airport.Spec)
	spec.Disabled = true
	src := call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: airport.Id, Rev: airport.Rev, Spec: spec}).Source
	if !src.Spec.Disabled || src.State.Status != offState || src.State.Count != 2 || !slices.Equal(src.Users, []string{"家里"}) {
		t.Errorf("switched off: %v", src)
	}
	if resp := served("家宽", "MATCH,全部"); resp.Header.Get("Subscription-Userinfo") != "" {
		t.Errorf("usage of a subscription that is off: %v", resp.Header)
	}
	ins = f.inspect(text)
	if st := ins.Providers["机场"]; st.Status != offState || !slices.Equal(off(ins), []string{"机场/HK 01", "机场/US 01", "家/旧的"}) || errorsIn(ins.Diagnostics) != 0 {
		t.Errorf("in a config: %v, off %v, found %v", st, off(ins), ins.Diagnostics)
	}
	for _, o := range ins.Off {
		if !o.InLibrary {
			t.Errorf("it is not the config that does without %v", o)
		}
	}
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: home.Id, Spec: home.Spec})
	if n := preview.Nodes[1]; n.Dropped != v1.DropReason_DROP_REASON_DISABLED || n.Node.Name != "旧的" {
		t.Errorf("preview: %v", preview)
	}

	// Some of its nodes can stay off in one config alone.
	spec.Disabled = false
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: airport.Id, Rev: src.Rev, Spec: spec}).Source
	if src.State.Status != ready {
		t.Errorf("on again: %v", src.State)
	}
	served("HK 01, US 01, 家宽", "DOMAIN,a.com,HK 01", "MATCH,全部")
	draft = f.draft(p.Id, draft.Rev, strings.Replace(text, `/`+airport.Id+`"`, `/`+airport.Id+`", exclude-filter: ^HK 01$`, 1))
	if got := off(draft.Inspection); !slices.Equal(got, []string{"机场/HK 01", "家/旧的"}) || errorsIn(draft.Inspection.Diagnostics) != 0 {
		t.Errorf("off: %v, found %v", got, draft.Inspection.Diagnostics)
	}
	f.publish(p.Id, draft.Rev)
	served("US 01, 家宽", "MATCH,全部")

	// Without any node, devices keep what they have.
	for _, s := range call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources {
		s.Spec.Disabled = true
		call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: s.Id, Rev: s.Rev, Spec: s.Spec})
	}
	if resp, body := f.get(device); resp.StatusCode == 200 {
		t.Errorf("a file without nodes:\n%s", body)
	}
}

// A config tells where its nodes are from: their places in the source, and the
// names they have there, if those are others.
func TestNodesInPlace(t *testing.T) {
	f := newFixture(t)
	f.login()
	airport := f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub2", Rename: []*v1.Rename{{Pattern: "US", Target: "美国"}}})
	home := f.source(&v1.SourceSpec{Name: "家", Kind: nodes, Nodes: "- {name: 家宽, type: direct}\n- {name: 旧的, type: direct, disabled: true}\n" +
		"- {name: 落地, type: http, server: a.test, port: 80, dialer-proxy: 旧的}\n"})
	ins := f.inspect(fmt.Sprintf(`proxy-providers:
  机场: {type: http, url: "%[1]s", exclude-filter: ^HK 01$, override: {additional-prefix: "A "}}
  关着: {type: http, url: "%[1]s", filter: HK, disabled: true}
  家: {type: http, url: "%[2]s"}
proxies: [{name: 直连, type: direct, disabled: true}, {name: 本地, type: direct}]
proxy-groups: [{name: 全部, type: select, include-all: true}]
rules: ["MATCH,全部"]
`, source.Ref(airport.Id), source.Ref(home.Id)))
	said := func(n *v1.Node) string {
		return fmt.Sprintf("%s/%d %s < %s < %s", n.Provider, n.Index, n.Name, n.Original, n.Given)
	}
	if got, want := mapSlice(ins.Nodes, said), []string{"/1 本地 <  < ", "机场/1 A 美国 01 <  < 美国 01", "家/0 家宽 <  < "}; !slices.Equal(got, want) {
		t.Errorf("nodes: %q, want %q", got, want)
	}
	why := func(o *v1.OffNode) string {
		return fmt.Sprintf("%s: %s %v", said(o.Node), strings.TrimPrefix(o.Dropped.String(), "DROP_REASON_"), o.InLibrary)
	}
	want := []string{"/0 直连 <  < : DISABLED false", "机场/0 A HK 01 <  < HK 01: DISABLED false", "关着/0 HK 01 <  < : UNSPECIFIED false", "关着/1 美国 01 <  < : FILTER false",
		"家/1 旧的 <  < : DISABLED true", "家/2 落地 <  < : DIALER true"}
	if got := mapSlice(ins.Off, why); !slices.Equal(got, want) {
		t.Errorf("off: %q, want %q", got, want)
	}
}

// The library is in the order someone puts it in.
func TestLibraryOrder(t *testing.T) {
	f := newFixture(t)
	f.login()
	var sources, sets []string
	for _, name := range []string{"甲", "乙", "丙"} {
		sources = append(sources, f.source(&v1.SourceSpec{Name: name, Kind: nodes, Nodes: "- {name: a, type: direct}\n"}).Id)
		sets = append(sets, f.ruleSet(&v1.RuleSetSpec{Name: name, Kind: manualSet, Text: "a.com"}).Id)
	}
	call(f, f.ReorderSources, &v1.ReorderSourcesRequest{Ids: []string{sources[2], sources[0], sources[1]}})
	call(f, f.ReorderRuleSets, &v1.ReorderRuleSetsRequest{Ids: []string{sets[1], sets[2], sets[0]}})
	var got []string
	for _, s := range call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources {
		got = append(got, s.Spec.Name)
	}
	for _, s := range call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets {
		got = append(got, s.Spec.Name)
	}
	if want := strings.Split("丙甲乙乙丙甲", ""); !slices.Equal(got, want) {
		t.Errorf("order: %v, want %v", got, want)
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
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: src.Id, Spec: src.Spec})
	if len(preview.Nodes) != 1 || len(preview.Skipped) != 2 || preview.Skipped[0].Text != "美国" || preview.Skipped[0].Line != 2 ||
		preview.Skipped[0].Reason != "缺少密码" || preview.Skipped[1].Text != "JP" || strings.Contains(preview.String(), "s3cret") {
		t.Errorf("preview: %v", preview)
	}

	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-providers:\n  机场: {type: http, url: "+source.Ref(src.Id)+
		"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n")
	f.publish(p.Id, draft.Rev)
	device := f.device(p.Id, "手机")
	for junk, want := range map[string]string{
		"<html>502</html>": "网页", "# maintenance": "无法识别", `{"error": "busy"}`: "proxies", "proxies: []": "没有节点", "trojan://a.example:443#a": "缺少密码",
	} {
		body.Store(junk)
		src = call(f, f.RefreshSource, &v1.RefreshSourceRequest{Id: src.Id}).Source
		if src.State.Status != staleState || src.State.Count != 1 || !strings.Contains(src.State.Error, want) {
			t.Errorf("%s: %v", junk, src.State)
		}
		if resp, file := f.get(f.path(device)); resp.StatusCode != 200 || !strings.Contains(file, "{name: 香港, type: trojan") {
			t.Errorf("%s: %d\n%s", junk, resp.StatusCode, file)
		}
	}
}

// A script gets nodes from a page. The panel tells whoever writes it what comes of
// it, or else what is wrong and where.
func TestScripts(t *testing.T) {
	f := newFixture(t)
	f.login()
	spec := &v1.SourceSpec{Name: "VPN", Kind: scripted, Script: findServers}
	id := ""
	look := func(run bool) *v1.PreviewSourceResponse {
		t.Helper()
		v := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: id, Spec: spec, Run: run})
		for deadline := time.Now().Add(time.Minute); (v.State.Status == v1.SourceStatus_SOURCE_STATUS_PENDING || v.State.Refreshing) && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			v = call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: id, Spec: spec})
		}
		return v
	}
	content := func(request int32) *v1.GetSourceContentResponse {
		return call(f, f.GetSourceContent, &v1.GetSourceContentRequest{Id: id, Spec: spec, Request: request})
	}
	if v := look(false); v.State.Status != untriedState || v.State.Error != "" || v.Script != nil || content(0).Text != "" || f.hits.Load() > 0 {
		t.Errorf("nobody ran it: %v", v)
	}
	page := &v1.ScriptRequest{Method: "GET", Url: publicName + "/servers", Status: 200}
	broken := strings.Replace(findServers, "return nodes", "return nodes.sorted()", 1)
	for code, want := range map[string]*v1.ScriptRun{
		"function main() {\n  return [\n}": {Error: "脚本第 3 行：SyntaxError: ", Line: 3},
		"const main = 1":                   {Error: "脚本缺少 main 函数"},
		broken:                             {Error: "脚本第 9 行：TypeError: ", Line: 9, Console: "2 undefined\n", Variables: []string{"username", "password"}, Requests: []*v1.ScriptRequest{page}},
		"function main() { return [] }":    {Error: "脚本未返回节点"},
	} {
		spec.Script = code
		v := look(true)
		said := v.Script
		if said == nil || v.State.Status != failedState || v.State.Error != said.Error || !strings.HasPrefix(said.Error, want.Error) {
			t.Fatalf("%s\ngot %v, want %v", code, v, want)
		}
		if err := fail(f, f.CreateSource, &v1.CreateSourceRequest{Spec: spec}, connect.CodeInvalidArgument); err.Message() != said.Error || detail[*v1.InvalidScript](t, err).Line != want.Line {
			t.Errorf("saved %s\n%v", code, err)
		}
		if said.Error = want.Error; !proto.Equal(said, want) {
			t.Errorf("%s\ngot %v, want %v", code, said, want)
		}
	}
	spec.Script = ""
	fail(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: spec, Run: true}, connect.CodeInvalidArgument)
	// What does not come now may do so some other time.
	spec.Script = "async function main() {\n  await fetch('" + publicName + "/nothing')\n  return []\n}"
	if v := look(true); v.State.Status != failedState || !v.Script.Temporary || !strings.Contains(v.Script.Error, "HTTP 404") {
		t.Errorf("a page that is gone: %v", v)
	}
	call(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: f.source(spec).Id})

	// More than one answer, of which there can be more than anyone looks at.
	spec.Script = "async function main() {\n  await fetch('" + publicName + "/long')\n  await fetch('" + publicName + "/nothing')\n  return ['trojan://x@a.example:443#a']\n}"
	if v := look(true); v.State.Count != 1 || v.State.Format != "节点链接" || len(v.Script.Requests) != 2 || v.Script.Requests[1].Status != 404 || v.Script.Requests[1].Error != "" {
		t.Errorf("two requests: %v", v)
	}
	if got := content(0); !got.Cut || !strings.HasPrefix(longPage, strings.TrimSuffix(got.Text, "\ufffd")) || len(got.Text) < 1_000_000 {
		t.Errorf("%d bytes of a long page", len(got.Text))
	}
	if got := content(1); got.Cut || got.Text != "404 page not found\n" || content(2).Text != "" || content(-1).Text != "" {
		t.Errorf("the other answers: %q", got.Text)
	}

	spec.Script = findServers
	spec.Variables = map[string]*v1.Variable{"username": {Value: "me"}, "password": {Value: "secret", Secret: true}, "unused": {Secret: true}}
	did := &v1.ScriptRun{Console: "2 me\n", Variables: []string{"username", "password"}, Requests: []*v1.ScriptRequest{page}}
	if v := look(true); v.State.Status != ready || v.State.Count != 2 || !proto.Equal(v.Script, did) || content(0).Text != serversPage {
		t.Errorf("a script: %v", v)
	}
	hits := f.hits.Load()
	src := f.source(spec)
	delete(spec.Variables, "unused")
	if src.State.Status != ready || src.State.Count != 2 || src.Spec.Script != findServers || f.hits.Load() != hits ||
		!proto.Equal(&v1.SourceSpec{Variables: src.Spec.Variables}, &v1.SourceSpec{Variables: spec.Variables}) {
		t.Errorf("saved: %v", src)
	}

	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-providers:\n  vpn: {type: http, url: "+source.Ref(src.Id)+
		"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n")
	f.publish(p.Id, draft.Rev)
	device := f.path(f.device(p.Id, "手机"))
	served := func(password string) {
		t.Helper()
		want := "{name: United States, type: socks5, server: us.vpn.example, port: 1081, password: " + password + ", username: me}"
		if resp, file := f.get(device); resp.StatusCode != http.StatusOK || !strings.Contains(file, want) {
			t.Errorf("%d, no %s\n%s", resp.StatusCode, want, file)
		}
	}
	served("secret")
	update := func() (*v1.UpdateSourceResponse, error) {
		return f.UpdateSource(t.Context(), &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec})
	}
	save := func() {
		t.Helper()
		saved, err := update()
		if err != nil {
			t.Fatal(err)
		}
		src = saved.Source
	}
	id, spec.Variables["password"].Value = src.Id, "other"
	save()
	served("other")
	spec.Script = broken
	if _, err := update(); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a script that fails was saved: %v", err)
	}
	served("other")
	// A name is changed without running the script.
	hits, spec.Script, spec.Name = f.hits.Load(), findServers, "另一个"
	save()
	if now := f.hits.Load(); now != hits {
		t.Errorf("%d more downloads", now-hits)
	}

	// What was a subscription can turn out to need a script, but nodes written by
	// hand are none.
	other := f.source(&v1.SourceSpec{Name: "网页", Kind: subscription, Url: publicName + "/servers"})
	turned := proto.CloneOf(spec)
	turned.Name, turned.Key = "网页", ""
	if got := call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: other.Id, Rev: other.Rev, Spec: turned}).Source; got.State.Count != 2 || got.Spec.Url != "" || got.Spec.Key != other.Spec.Key {
		t.Errorf("a subscription that is a script now: %v", got)
	}
	own := f.source(&v1.SourceSpec{Name: "自建", Kind: nodes, Nodes: "- {name: 回家, type: socks5, server: home.example.net, port: 1080}"})
	fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: own.Id, Rev: own.Rev, Spec: turned}, connect.CodeInvalidArgument)
}

// A subscription that moves to another address keeps its nodes until there are
// some from there.
func TestMovedSubscription(t *testing.T) {
	f := newFixture(t)
	f.login()
	spec := &v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub2"}
	src := f.source(spec)
	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.Id)+
		"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n")
	f.publish(p.Id, draft.Rev)
	device := f.path(f.device(p.Id, "手机"))
	served := func(want string) {
		t.Helper()
		if resp, body := f.get(device); resp.StatusCode != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%d, no %s\n%s", resp.StatusCode, want, body)
		}
	}
	served("server: 1.1.1.1")
	state := func(done func(st *v1.SourceState) bool) *v1.SourceState {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
			if st := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources[0].State; done(st) || time.Now().After(deadline) {
				return st
			}
		}
	}
	spec.Url = f.upstream.URL + "/moved"
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec}).Source
	if st := state(func(st *v1.SourceState) bool { return st.Error != "" && !st.Refreshing }); st.Status != staleState || st.Count != 2 || !strings.Contains(st.Error, "404") {
		t.Errorf("nothing there: %v", st)
	}
	served("server: 1.1.1.1")

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, strings.ReplaceAll(upstreamProxies, "1.1.1.1", "3.3.3.3"))
	}))
	defer other.Close()
	spec.Url = other.URL
	call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec})
	if st := state(func(st *v1.SourceState) bool { return st.Status == ready && !st.Refreshing }); st.Error != "" || st.Count != 2 {
		t.Errorf("moved: %v", st)
	}
	served("server: 3.3.3.3")
}

func errorsIn(list []*v1.Diagnostic) int {
	return len(slices.DeleteFunc(slices.Clone(list), func(d *v1.Diagnostic) bool { return d.Level != v1.Severity_SEVERITY_ERROR }))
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
	wait := func(ok func(st *v1.SourceState) bool) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !ok(call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources[0].State); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
		}
	}
	// It needs a header, which this one lacks.
	wait(func(st *v1.SourceState) bool { return st.Status == failedState })

	// Typed as host:port, the way proxy ports are usually given.
	spec.Proxy = strings.TrimPrefix(proxy.URL, "http://")
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec}).Source
	if src.Spec.Proxy != proxy.URL {
		t.Fatalf("set proxy: %v", src)
	}
	wait(func(st *v1.SourceState) bool { return hits.Load() == 1 && st.Status == ready })
	spec.Proxy = proxy.URL
	preview := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: src.Id, Spec: spec})
	if len(preview.Nodes) != 1 || preview.Nodes[0].Node.Name != "经代理" {
		t.Errorf("nodes after the proxy download: %v", preview)
	}
	spec.Proxy = "ftp://x"
	if err := fail(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "代理地址") {
		t.Errorf("bad proxy: %v", err)
	}
}
