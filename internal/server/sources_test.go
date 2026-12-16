package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

type sourceJSON struct {
	ID, Name, Kind, Prefix string
	State                  SourceState
	Users                  []string
}

func TestSourceLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()

	airport := map[string]any{
		"name": " 机场 ", "kind": "subscription", "url": f.upstream.URL + "/sub",
		"header": map[string][]string{"Authorization": {"Bearer secret"}},
		"rename": []map[string]string{{"pattern": `^(\w+) 0(\d)$`, "target": "$1-$2"}},
		"prefix": "机场 | ", "set": map[string]bool{"udp": true},
	}
	var sub sourceJSON
	if code := f.call("POST", "/api/sources", airport, &sub); code != 200 || sub.Name != "机场" || len(sub.ID) != 10 {
		t.Fatalf("create subscription: %d %+v", code, sub)
	}
	home := map[string]any{"name": "家", "kind": "nodes", "suffix": " ⌂",
		"nodes": "- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n"}
	var set sourceJSON
	if code := f.call("POST", "/api/sources", home, &set); code != 200 || set.State.Status != "local" || set.State.Count != 1 {
		t.Fatalf("create nodes: %d %+v", code, set)
	}

	var failed struct{ Error string }
	for _, c := range []struct {
		spec map[string]any
		code int
		want string
	}{
		{map[string]any{"name": "机场", "kind": "nodes", "nodes": "- {name: a, type: direct}"}, http.StatusConflict, "已存在同名来源"},
		{map[string]any{"name": "x", "kind": "subscription", "url": "ftp://x"}, http.StatusBadRequest, "HTTP 或 HTTPS"},
		{map[string]any{"name": "x", "kind": "nodes", "nodes": "- {name: a, type: direct}", "filter": "("}, http.StatusBadRequest, "正则"},
		{map[string]any{"name": "x", "kind": "nodes", "nodes": "- {name: a, type: direct}", "set": map[string]bool{"password": true}}, http.StatusBadRequest, "password"},
	} {
		if code := f.call("POST", "/api/sources", c.spec, &failed); code != c.code || !strings.Contains(failed.Error, c.want) {
			t.Errorf("create %v: %d %q", c.spec, code, failed.Error)
		}
	}
	// A source that would leave devices without nodes is not saved.
	if code := f.call("PUT", "/api/sources/"+set.ID, with(home, map[string]any{"filter": "nothing"}), &failed); code != http.StatusBadRequest ||
		!strings.Contains(failed.Error, "筛选后无可用节点") {
		t.Errorf("filtered everything out: %d %q", code, failed.Error)
	}
	// A subscription stays one.
	if code := f.call("PUT", "/api/sources/"+sub.ID, home, &failed); code != http.StatusBadRequest {
		t.Errorf("kind changed: %d %q", code, failed.Error)
	}

	// The library downloads the subscription and processes its nodes.
	var list []sourceJSON
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.call("GET", "/api/sources", nil, &list)
		if len(list) == 2 && list[0].State.Status == "ok" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(list) != 2 || list[0].ID != sub.ID || list[0].State.Count != 2 || list[0].State.Usage == nil || list[0].State.Format == "" || list[1].State.Format != "" || list[1].ID != set.ID {
		t.Fatalf("library: %+v", list)
	}

	// The panel previews a source being edited.
	var preview struct {
		State SourceState
		Nodes []struct{ Name, Original, Dropped string }
	}
	edited := with(airport, map[string]any{"filter": "HK"})
	f.call("POST", "/api/preview/source", map[string]any{"spec": edited}, &preview)
	if len(preview.Nodes) != 2 || preview.Nodes[0].Name != "机场 | HK-1" || preview.Nodes[0].Original != "HK 01" ||
		preview.Nodes[1].Name != "US 01" || preview.Nodes[1].Dropped != "filter" || preview.State.Count != 1 || preview.State.Total != 2 {
		t.Errorf("preview: %+v", preview)
	}
	var flagged struct {
		Nodes []struct{ Name, Dropped string }
	}
	f.call("POST", "/api/preview/source", map[string]any{"spec": with(airport, map[string]any{"flag": "add"})}, &flagged)
	if len(flagged.Nodes) != 2 || flagged.Nodes[0].Name != "🇭🇰 机场 | HK-1" || flagged.Nodes[1].Name != "🇺🇸 机场 | US-1" {
		t.Errorf("preview with flags: %+v", flagged)
	}
	// Regions the panel offers for filters.
	var regions struct {
		Regions []struct{ Code, Flag, Name, Pattern string }
		Notices string
	}
	if code := f.call("GET", "/api/regions", nil, &regions); code != 200 || len(regions.Regions) < 40 ||
		regions.Regions[0].Code != "HK" || regions.Regions[0].Flag != "🇭🇰" || regions.Notices == "" {
		t.Errorf("regions: %d %+v", code, regions)
	}

	// Profiles use library sources by address, with a dialer of their own,
	// and name their nodes like any outbound.
	var p struct {
		ID       string
		DraftRev int64
	}
	f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "blank"}, &p)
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
`, source.Ref(sub.ID), source.Ref(set.ID))
	var draft struct {
		Rev        int64
		Inspection inspection
	}
	if code := f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": p.DraftRev}, &draft); code != 200 {
		t.Fatalf("save: %d", code)
	}
	ins := draft.Inspection
	if len(ins.Diagnostics) != 0 || ins.Providers["机场"].Count != 2 || ins.Providers["家"].Status != "local" {
		t.Errorf("inspection: %+v", ins)
	}
	if got := ins.Groups["全部"].Members; !slices.Equal(got, []string{"机场 | HK-1", "机场 | US-1", "家宽 ⌂"}) {
		t.Errorf("members: %v", got)
	}
	if got := ins.Groups["HK"].Members; !slices.Equal(got, []string{"机场 | HK-1"}) {
		t.Errorf("HK members: %v", got)
	}
	var version struct{ Number int }
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, &version); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var link store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link)

	// Devices get the nodes as the library processed them, and nothing of
	// where they come from.
	resp, body := f.get("/sub/" + link.Token)
	for _, want := range []string{`"name":"机场 | HK-1"`, `"udp":true`, `{"name":"家宽 ⌂","type":"socks5","server":"10.0.0.1","port":1080,"dialer-proxy":"HK"}`,
		`{"name":"HK","type":"select","proxies":["机场 | HK-1"]}`, `{"name":"回家","type":"select","proxies":["家宽 ⌂","DIRECT"]}`, `"GEOIP,private,家宽 ⌂"`} {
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
	if code := f.call("PUT", "/api/sources/"+sub.ID, with(airport, map[string]any{"prefix": "✈ "}), &sub); code != 200 || sub.Prefix != "✈ " {
		t.Fatalf("update: %d %+v", code, sub)
	}
	if _, body := f.get("/sub/" + link.Token); !strings.Contains(body, `"name":"✈ HK-1"`) {
		t.Errorf("edited source not compiled:\n%s", body)
	}

	// A source in use stays.
	if code := f.call("DELETE", "/api/sources/"+set.ID, nil, &failed); code != http.StatusConflict || !strings.Contains(failed.Error, "「家里」") {
		t.Errorf("delete in use: %d %q", code, failed.Error)
	}
	if f.call("GET", "/api/sources", nil, &list); len(list[0].Users) != 1 || list[0].Users[0] != "家里" {
		t.Errorf("users: %+v", list[0].Users)
	}

	// A profile using a source the library does not have cannot be published.
	gone := strings.Replace(text, source.Ref(set.ID), source.Ref("abcdefghij"), 1)
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": gone, "rev": draft.Rev}, &draft)
	// Its nodes never come, so names of them are missing for sure.
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, "error", "家 引用的来源不存在") ||
		!hasDiagnostic(d, "error", "出口 家宽 ⌂ 不存在") || hasDiagnostic(d, "warning", "") {
		t.Errorf("unknown source: %+v", d)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("published with an unknown source: %d", code)
	}

	// A shared profile waits for sources of this library, downloading nothing.
	slot := strings.Replace(text, source.Ref(set.ID), source.Slot, 1)
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": slot, "rev": draft.Rev}, &draft)
	if d := draft.Inspection.Diagnostics; !hasDiagnostic(d, "error", "家 尚未关联节点来源") || hasDiagnostic(d, "warning", "") {
		t.Errorf("slot: %+v", d)
	}
	if st := draft.Inspection.Providers["家"]; st.Status != "error" || st.Error != "尚未关联节点来源" {
		t.Errorf("slot state: %+v", st)
	}
	var compiled struct{ Error string }
	if code := f.call("POST", "/api/compile", map[string]string{"text": slot}, &compiled); code != 400 || !strings.Contains(compiled.Error, "「家」尚未关联节点来源") {
		t.Errorf("compiled a slot: %d %q", code, compiled.Error)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("published with a slot: %d", code)
	}

	// Once no version uses it, it goes.
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": "rules:\n  - MATCH,DIRECT\n", "rev": draft.Rev}, &draft)
	f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil)
	if code := f.call("DELETE", "/api/sources/"+set.ID, nil, nil); code != 200 {
		t.Errorf("delete: %d", code)
	}

	// The library keeps its order and its downloads, used or not.
	other := map[string]any{"name": "备用", "kind": "nodes", "nodes": "- {name: b, type: direct}"}
	var spare sourceJSON
	f.call("POST", "/api/sources", other, &spare)
	f.call("POST", "/api/sources/order", map[string]any{"ids": []string{spare.ID, sub.ID}}, nil)
	if f.call("GET", "/api/sources", nil, &list); len(list) != 2 || list[0].ID != spare.ID {
		t.Errorf("order: %+v", list)
	}
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	f.server.prune()
	var n int
	f.store.DB().QueryRow(`SELECT count(*) FROM upstream WHERE url = ?`, f.upstream.URL+"/sub").Scan(&n)
	if n != 1 {
		t.Errorf("the library's download was pruned")
	}
	if code := f.call("POST", "/api/sources/"+sub.ID+"/refresh", nil, &sub); code != 200 || sub.State.Status != "ok" ||
		time.Since(time.Unix(sub.State.Fetched, 0)) > time.Minute {
		t.Errorf("refresh: %d %+v", code, sub.State)
	}
}

type diagnostic struct{ Level, Message string }

// hasDiagnostic reports whether list has a diagnostic of the level whose
// message contains msg.
func hasDiagnostic(list []diagnostic, level, msg string) bool {
	return slices.ContainsFunc(list, func(d diagnostic) bool {
		return d.Level == level && strings.Contains(d.Message, msg)
	})
}

// with returns a copy of base with the changes.
func with(base, changes map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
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

	spec := map[string]any{"name": "机场", "kind": "subscription", "url": f.upstream.URL + "/sub"}
	var src struct {
		ID    string
		Proxy string
		State SourceState
	}
	f.call("POST", "/api/sources", spec, &src)
	wait := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
		}
	}
	wait(func() bool {
		f.call("GET", "/api/sources", nil, &[]any{})
		return f.server.fetcher.State(source.Spec{URL: f.upstream.URL + "/sub"}.Request()) != nil
	})

	// Typed as host:port, the way proxy ports are usually given.
	if code := f.call("PUT", "/api/sources/"+src.ID, with(spec, map[string]any{"proxy": strings.TrimPrefix(proxy.URL, "http://")}), &src); code != 200 || src.Proxy != proxy.URL {
		t.Fatalf("set proxy: %d %+v", code, src)
	}
	wait(func() bool {
		return hits.Load() > 0 && !f.server.fetcher.Running(source.Spec{URL: f.upstream.URL + "/sub"}.Request())
	})
	var preview struct{ Nodes []struct{ Name string } }
	f.call("POST", "/api/preview/source", map[string]any{"spec": with(spec, map[string]any{"proxy": proxy.URL})}, &preview)
	if len(preview.Nodes) != 1 || preview.Nodes[0].Name != "经代理" {
		t.Errorf("nodes after the proxy download: %+v", preview)
	}
	var failed struct{ Error string }
	if code := f.call("PUT", "/api/sources/"+src.ID, with(spec, map[string]any{"proxy": "ftp://x"}), &failed); code != http.StatusBadRequest || !strings.Contains(failed.Error, "代理地址") {
		t.Errorf("bad proxy: %d %q", code, failed.Error)
	}
}
