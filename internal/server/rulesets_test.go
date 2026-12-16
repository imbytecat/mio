package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

type ruleSetJSON struct {
	ID, Name, Kind, Behavior, Note, URL, Text string
	State                                     SourceState
	Resolves                                  bool
	Users                                     []string
}

func TestRuleLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()

	ads := map[string]any{"name": " 广告 ", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt", "text": "a.com"}
	var remote ruleSetJSON
	if code := f.call("POST", "/api/rulesets", ads, &remote); code != 200 || remote.Name != "广告" || remote.Text != "" || len(remote.ID) != 10 {
		t.Fatalf("create remote: %d %+v", code, remote)
	}
	lan := map[string]any{"name": "局域网", "kind": "manual", "behavior": "classical", "note": "本机和内网", "url": "https://x.example",
		"text": "# 内网\r\nIP-CIDR,10.0.0.0/8,no-resolve  \r\nDOMAIN-SUFFIX,lan\r\n\r\n"}
	var manual ruleSetJSON
	if code := f.call("POST", "/api/rulesets", lan, &manual); code != 200 || manual.Text != "# 内网\nIP-CIDR,10.0.0.0/8,no-resolve\nDOMAIN-SUFFIX,lan" ||
		manual.URL != "" || manual.State.Status != "local" || manual.State.Count != 2 || manual.State.Skipped != 0 || manual.Resolves {
		t.Fatalf("create manual: %d %+v", code, manual)
	}
	var cn ruleSetJSON
	f.call("POST", "/api/rulesets", map[string]any{"name": "国内 IP", "kind": "manual", "behavior": "ipcidr", "text": "1.0.1.0/24"}, &cn)
	if !cn.Resolves {
		t.Errorf("an IP set matches on resolved addresses: %+v", cn)
	}

	var failed struct{ Error string }
	for _, c := range []struct {
		spec map[string]any
		code int
		want string
	}{
		{map[string]any{"name": "广告", "kind": "manual", "behavior": "domain", "text": "a.com"}, http.StatusConflict, "规则库里已经有这个名字了"},
		{map[string]any{"name": "a,b", "kind": "manual", "behavior": "domain", "text": "a.com"}, http.StatusBadRequest, "英文逗号"},
		{map[string]any{"name": "x", "kind": "manual", "behavior": "domains", "text": "a.com"}, http.StatusBadRequest, "内容类型"},
		{map[string]any{"name": "x", "kind": "remote", "behavior": "domain", "url": "ftp://x"}, http.StatusBadRequest, "http(s)"},
		{map[string]any{"name": "x", "kind": "manual", "behavior": "domain", "text": "\n# 空\n"}, http.StatusBadRequest, "没有一行能放进「域名」"},
		{map[string]any{"name": "x", "kind": "manual", "behavior": "domain", "text": " "}, http.StatusBadRequest, "至少写一条规则"},
		{map[string]any{"name": "x", "kind": "manual", "behavior": "domain", "text": "IP-CIDR,1.1.1.0/24"}, http.StatusBadRequest, "没有一行能放进「域名」"},
		{map[string]any{"name": "x", "kind": "file", "behavior": "domain"}, http.StatusBadRequest, "下载或手写"},
	} {
		failed.Error = ""
		if code := f.call("POST", "/api/rulesets", c.spec, &failed); code != c.code || !strings.Contains(failed.Error, c.want) {
			t.Errorf("create %v: %d %q", c.spec, code, failed.Error)
		}
	}

	// The library downloads the remote list.
	var list []ruleSetJSON
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		f.call("GET", "/api/rulesets", nil, &list)
		if len(list) == 3 && list[0].State.Status == "ok" || time.Now().After(deadline) {
			break
		}
	}
	if len(list) != 3 || list[0].ID != remote.ID || list[0].State.Count != 2 || list[0].State.Format != "域名列表" || list[1].Note != "本机和内网" {
		t.Fatalf("library: %+v", list)
	}

	// Profiles use sets by address.
	var p struct {
		ID       string
		DraftRev int64
	}
	f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "blank"}, &p)
	text := fmt.Sprintf(`proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  ads: {type: http, url: %s}
  lan: {type: http, url: %s}
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,lan,DIRECT
  - MATCH,Proxy
`, ruleset.Ref(remote.ID), ruleset.Ref(manual.ID))
	var draft struct {
		Rev        int64
		Inspection inspection
	}
	if code := f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": p.DraftRev}, &draft); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if ins := draft.Inspection; len(ins.Diagnostics) != 0 || ins.RuleSets["ads"].Count != 2 || ins.RuleSets["lan"].Status != "local" {
		t.Errorf("inspection: %+v", ins)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var link store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link)

	// Devices get the rules built in, and nothing of where they come from.
	_, body := f.get("/sub/" + link.Token)
	for _, want := range []string{"+.ads.example", "IP-CIDR,10.0.0.0/8,no-resolve", "RULE-SET,lan,DIRECT"} {
		if !strings.Contains(body, want) {
			t.Errorf("compiled config lacks %q:\n%s", want, body)
		}
	}
	for _, leak := range []string{"mio://", f.upstream.URL, "# 内网"} {
		if strings.Contains(body, leak) {
			t.Errorf("compiled config has %q:\n%s", leak, body)
		}
	}

	// Editing a set reaches devices without publishing again; it may
	// change from written to downloaded.
	edited := with(lan, map[string]any{"name": "内网", "text": "DOMAIN-SUFFIX,home.arpa"})
	if code := f.call("PUT", "/api/rulesets/"+manual.ID, edited, &manual); code != 200 || manual.Name != "内网" || manual.Users[0] != "家里" {
		t.Fatalf("update: %d %+v", code, manual)
	}
	if _, body := f.get("/sub/" + link.Token); !strings.Contains(body, "DOMAIN-SUFFIX,home.arpa") || strings.Contains(body, "10.0.0.0/8") {
		t.Errorf("edited set not compiled:\n%s", body)
	}
	var switched ruleSetJSON
	if code := f.call("PUT", "/api/rulesets/"+cn.ID, with(ads, map[string]any{"name": "国内 IP"}), &switched); code != 200 || switched.Kind != "remote" || switched.Text != "" {
		t.Errorf("manual to remote: %d %+v", code, switched)
	}
	if code := f.call("PUT", "/api/rulesets/"+manual.ID, with(edited, map[string]any{"name": "国内 IP"}), &failed); code != http.StatusConflict {
		t.Errorf("renamed onto another set: %d %q", code, failed.Error)
	}

	// A set in use stays.
	if code := f.call("DELETE", "/api/rulesets/"+manual.ID, nil, &failed); code != http.StatusConflict ||
		failed.Error != "「家里」还在用这个规则集合，先从这些配置的规则里去掉它" {
		t.Errorf("delete in use: %d %q", code, failed.Error)
	}

	// A profile using a set the library does not have cannot be published.
	gone := strings.Replace(text, ruleset.Ref(manual.ID), ruleset.Ref("abcdefghij"), 1)
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": gone, "rev": draft.Rev}, &draft)
	if d := draft.Inspection.Diagnostics; len(d) != 1 || d[0].Level != "error" || !strings.Contains(d[0].Message, "lan 用的规则集合不在规则库里") {
		t.Errorf("unknown set: %+v", d)
	}
	if st := draft.Inspection.RuleSets["lan"]; st.Status != "error" {
		t.Errorf("unknown set state: %+v", st)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("published with an unknown set: %d", code)
	}

	// Once no version uses it, it goes.
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": "rules:\n  - MATCH,DIRECT\n", "rev": draft.Rev}, &draft)
	f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil)
	if code := f.call("DELETE", "/api/rulesets/"+manual.ID, nil, nil); code != 200 {
		t.Errorf("delete: %d", code)
	}

	// The library keeps its order; a remote list downloads on request.
	f.call("POST", "/api/rulesets/order", map[string]any{"ids": []string{cn.ID, remote.ID}}, nil)
	if f.call("GET", "/api/rulesets", nil, &list); len(list) != 2 || list[0].ID != cn.ID {
		t.Errorf("order: %+v", list)
	}
	hits := f.hits.Load()
	if code := f.call("POST", "/api/rulesets/"+remote.ID+"/refresh", nil, &remote); code != 200 || remote.State.Status != "ok" || f.hits.Load() != hits+1 {
		t.Errorf("refresh: %d %+v", code, remote.State)
	}
}

func TestRuleSetPreview(t *testing.T) {
	f := newFixture(t)
	f.login()
	type view struct {
		State struct {
			Status, Format string
			Count, Skipped int
		}
		Fit       string
		Keeps     map[string]int
		Converted int
		Resolves  bool
		Matched   int
		Entries   []struct{ Entry, From string }
		Skipped   []struct {
			Kind, Reason string
			Count        int
			Lines        []string
		}
	}
	manual := map[string]any{"name": "x", "kind": "manual", "behavior": "classical",
		"text": "# 示例\nHOST-SUFFIX, example.com, Proxy\nUSER-AGENT,Foo*\nDOMAIN,a.com\nDOMAIN,a.com\n"}
	var v view
	if code := f.call("POST", "/api/preview/ruleset", map[string]any{"spec": manual}, &v); code != 200 {
		t.Fatalf("preview: %d", code)
	}
	if v.State.Status != "local" || v.State.Format != "Quantumult X 规则" || v.State.Count != 2 || v.State.Skipped != 2 ||
		v.Converted != 1 || v.Matched != 2 || v.Fit != "domain" || v.Keeps["classical"] != 3 || v.Resolves {
		t.Errorf("manual preview: %+v", v)
	}
	if len(v.Entries) != 2 || v.Entries[0].Entry != "DOMAIN-SUFFIX,example.com" || v.Entries[0].From != "HOST-SUFFIX, example.com, Proxy" || v.Entries[1].From != "" {
		t.Errorf("entries: %+v", v.Entries)
	}
	if len(v.Skipped) != 2 || v.Skipped[0].Kind != "unsupported" || v.Skipped[0].Lines[0] != "USER-AGENT,Foo*" || v.Skipped[1].Kind != "ignored" {
		t.Errorf("skipped: %+v", v.Skipped)
	}
	v = view{}
	f.call("POST", "/api/preview/ruleset", map[string]any{"spec": manual, "query": "EXAMPLE"}, &v)
	if v.Matched != 1 || len(v.Entries) != 1 || len(v.Skipped) != 0 || v.State.Count != 2 {
		t.Errorf("search: %+v", v)
	}
	v = view{}
	f.call("POST", "/api/preview/ruleset", map[string]any{"spec": with(manual, map[string]any{"behavior": "ipcidr", "text": "IP-CIDR,1.0.1.0/24"})}, &v)
	if !v.Resolves || v.Fit != "ipcidr" {
		t.Errorf("IP preview: %+v", v)
	}
	v = view{}
	f.call("POST", "/api/preview/ruleset", map[string]any{"spec": with(manual, map[string]any{"behavior": "rules"})}, &v)
	if v.State.Status != "error" {
		t.Errorf("unknown behavior: %+v", v)
	}

	// A list on the network downloads in the background, then reads.
	remote := map[string]any{"name": "x", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt"}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		v = view{}
		f.call("POST", "/api/preview/ruleset", map[string]any{"spec": remote}, &v)
		if v.State.Status != "pending" || time.Now().After(deadline) {
			break
		}
	}
	if v.State.Status != "ok" || v.State.Format != "域名列表" || v.Matched != 2 || v.Entries[0].Entry != "+.ads.example" {
		t.Errorf("remote preview: %+v", v)
	}

	// Devices get the converted list.
	id := f.ruleSet(with(manual, map[string]any{"text": "host-suffix, example.com, proxy"}))
	var compiled struct{ Text, Error string }
	text := "rule-providers:\n  q: {type: http, url: " + ruleset.Ref(id) + "}\nrules:\n  - RULE-SET,q,DIRECT\n"
	f.call("POST", "/api/compile", map[string]string{"text": text}, &compiled)
	if !strings.Contains(compiled.Text, "DOMAIN-SUFFIX,example.com") || strings.Contains(compiled.Text, "host-suffix") {
		t.Errorf("compiled: %+v", compiled)
	}
}

// What a config writes itself moves into the library: when a profile is
// created, and when the panel asks.
func TestAdoptRules(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	text := fmt.Sprintf(`proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  # 广告
  ads:
    type: http
    behavior: domain
    url: "%s/ads.txt"
rules:
  - RULE-SET,ads,REJECT
  # 公司
  - DOMAIN-SUFFIX,corp.example,DIRECT
  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve
  - MATCH,Proxy
`, f.upstream.URL)
	var p struct {
		ID, Draft string
		DraftRev  int64
	}
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "导入", "yaml": text}, &p); code != 200 {
		t.Fatalf("create: %d", code)
	}
	var list []ruleSetJSON
	f.call("GET", "/api/rulesets", nil, &list)
	names := []string{}
	for _, set := range list {
		names = append(names, set.Name+" "+set.Kind+" "+set.Behavior)
	}
	if want := []string{"广告 remote domain", "公司（域名） manual domain", "公司（IP 段） manual ipcidr"}; !slices.Equal(names, want) {
		t.Fatalf("library: %v", names)
	}
	for _, want := range []string{
		// Written as the config writes its own.
		"  ads: {type: http, url: " + ruleset.Ref(list[0].ID) + "}",
		"  - RULE-SET,公司（域名）,DIRECT\n  - RULE-SET,公司（IP 段）,DIRECT,no-resolve\n",
	} {
		if !strings.Contains(p.Draft, want) {
			t.Errorf("draft lacks %q:\n%s", want, p.Draft)
		}
	}
	if got := logged(t, "已把配置里的规则移入规则库"); got["created"] != "3" || got["reused"] != "0" {
		t.Errorf("logged: %v", got)
	}

	// The panel's fix for a config written by hand takes the sets the
	// library has.
	var adopted adoptionJSON
	if code := f.call("POST", "/api/adopt", map[string]string{"text": text, "name": "导入"}, &adopted); code != 200 ||
		adopted.Text != p.Draft || len(adopted.RuleSets.Created) != 0 || !slices.Equal(adopted.RuleSets.Reused, []string{"广告", "公司（域名）", "公司（IP 段）"}) {
		t.Errorf("adopt: %d %+v", code, adopted)
	}
	if code := f.call("POST", "/api/adopt", map[string]string{"text": "rules: [\n"}, &adopted); code != http.StatusBadRequest {
		t.Errorf("adopt unreadable: %d", code)
	}

	// A template's sets are the ones of the same name, edited since or not.
	var first, second struct{ Draft string }
	f.call("POST", "/api/profiles", map[string]string{"name": "推荐", "template": "recommended"}, &first)
	f.call("GET", "/api/rulesets", nil, &list)
	n := len(list)
	i := slices.IndexFunc(list, func(s ruleSetJSON) bool { return s.Kind == "manual" && strings.HasPrefix(s.Name, "IP 检测") })
	if i < 0 {
		t.Fatalf("library: %+v", list)
	}
	f.call("PUT", "/api/rulesets/"+list[i].ID, map[string]any{"name": list[i].Name, "kind": "manual", "behavior": list[i].Behavior, "text": "DOMAIN-SUFFIX,ip.example"}, nil)
	f.call("POST", "/api/profiles", map[string]string{"name": "推荐 2", "template": "recommended"}, &second)
	if f.call("GET", "/api/rulesets", nil, &list); len(list) != n || first.Draft != second.Draft {
		t.Errorf("template sets added again: %d sets, was %d", len(list), n)
	}
	var ins inspection
	f.call("POST", "/api/inspect", map[string]string{"text": second.Draft}, &ins)
	for _, d := range ins.Diagnostics {
		if d.Level == "error" {
			t.Errorf("recommended: %s", d.Message)
		}
	}
}

type adoptionJSON struct {
	Text              string
	RuleSets, Sources struct{ Created, Reused []string }
}

// Nodes a config writes itself move into the node library alike, and a
// profile made from a template uses every source of it.
func TestAdoptNodes(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	text := fmt.Sprintf(`proxies:
  - {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}
proxy-providers:
  # 机场
  airport:
    type: http
    url: "%s/sub"
    header: {Authorization: [Bearer secret]}
    override: {additional-prefix: "✈ "}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
  - {name: 回家, type: select, proxies: [家宽]}
rules:
  - GEOIP,private,家宽
  - MATCH,Proxy
`, f.upstream.URL)
	var p struct{ ID, Draft string }
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "导入", "yaml": text}, &p); code != 200 {
		t.Fatalf("create: %d", code)
	}
	var list []sourceJSON
	f.call("GET", "/api/sources", nil, &list)
	if len(list) != 2 || list[0].Name != "机场" || list[0].Kind != "subscription" || list[0].Prefix != "✈ " ||
		list[1].Name != "导入" || list[1].Kind != "nodes" || !slices.Equal(list[1].Users, []string{"导入"}) {
		t.Fatalf("library: %+v", list)
	}
	for _, want := range []string{"  airport: {type: http, url: " + source.Ref(list[0].ID) + "}\n", "  导入: {type: http, url: " + source.Ref(list[1].ID) + "}\n"} {
		if !strings.Contains(p.Draft, want) || strings.Contains(p.Draft, "proxies:\n") {
			t.Errorf("draft lacks %q:\n%s", want, p.Draft)
		}
	}
	if got := logged(t, "已把配置里的节点移入节点库"); got["created"] != "2" || got["reused"] != "0" {
		t.Errorf("logged: %v", got)
	}
	var ins inspection
	f.call("POST", "/api/inspect", map[string]string{"text": p.Draft}, &ins)
	if len(ins.Diagnostics) != 0 || !slices.Equal(ins.Groups["回家"].Members, []string{"家宽"}) {
		t.Errorf("inspection: %+v", ins)
	}

	// The same nodes again are the sources the library has.
	var adopted adoptionJSON
	if code := f.call("POST", "/api/adopt", map[string]string{"text": text, "name": "导入"}, &adopted); code != 200 ||
		adopted.Text != p.Draft || len(adopted.Sources.Created) != 0 || !slices.Equal(adopted.Sources.Reused, []string{"机场", "导入"}) {
		t.Errorf("adopt: %d %+v", code, adopted)
	}

	// A template uses every source of the library.
	var tpl struct{ Draft string }
	f.call("POST", "/api/profiles", map[string]string{"name": "推荐", "template": "recommended"}, &tpl)
	for _, want := range []string{"  机场: { type: http, url: " + source.Ref(list[0].ID) + " }\n", "  导入: { type: http, url: " + source.Ref(list[1].ID) + " }\n"} {
		if !strings.Contains(tpl.Draft, want) {
			t.Errorf("template lacks %q:\n%s", want, tpl.Draft)
		}
	}
}
