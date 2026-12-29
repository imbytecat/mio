package server

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

func TestRuleLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	ads := &v1.RuleSetSpec{Name: " 广告 ", Kind: remoteSet, Url: f.upstream.URL + "/ads.txt", Text: "a.com"}
	remote := f.ruleSet(ads)
	if remote.Spec.Name != "广告" || remote.Spec.Text != "" || len(remote.Id) != 10 {
		t.Fatalf("remote: %v", remote)
	}
	lan := &v1.RuleSetSpec{Name: "局域网", Kind: manualSet, Note: "本机和内网", Url: "https://x.example",
		Text: "# 内网\r\nIP-CIDR,10.0.0.0/8,no-resolve  \r\nDOMAIN-SUFFIX,lan\r\n\r\n"}
	manual := f.ruleSet(lan)
	if manual.Spec.Text != "# 内网\nIP-CIDR,10.0.0.0/8,no-resolve\nDOMAIN-SUFFIX,lan" || manual.Spec.Url != "" ||
		manual.State.Status != local || manual.State.Count != 2 || manual.State.Skipped != 0 || manual.Resolves {
		t.Fatalf("manual: %v", manual)
	}
	cn := f.ruleSet(&v1.RuleSetSpec{Name: "国内 IP", Kind: manualSet, Text: "1.0.1.0/24"})
	if !cn.Resolves {
		t.Errorf("an IP set should match on resolved addresses: %v", cn)
	}

	for _, tc := range []struct {
		spec *v1.RuleSetSpec
		code connect.Code
		want string
	}{
		{&v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: "a.com"}, connect.CodeAlreadyExists, "规则库中已有同名的规则集"},
		{&v1.RuleSetSpec{Key: cn.Spec.Key, Name: "x", Kind: manualSet, Text: "a.com"}, connect.CodeAlreadyExists, "规则库中已有相同的 ID"},
		{&v1.RuleSetSpec{Key: "a,b", Name: "x", Kind: manualSet, Text: "a.com"}, connect.CodeInvalidArgument, "ID 只能使用英文字母、数字"},
		{&v1.RuleSetSpec{Name: "x", Kind: remoteSet, Url: "ftp://x"}, connect.CodeInvalidArgument, "http:// 或 https://"},
		{&v1.RuleSetSpec{Name: "x", Kind: manualSet, Text: "\n# 空\n"}, connect.CodeInvalidArgument, "没有可以使用的规则"},
		{&v1.RuleSetSpec{Name: "x", Kind: manualSet, Text: " "}, connect.CodeInvalidArgument, "至少添加一条规则"},
		{&v1.RuleSetSpec{Name: "x", Kind: manualSet, Text: "USER-AGENT,Foo*"}, connect.CodeInvalidArgument, "没有可以使用的规则：不支持按 User-Agent 匹配"},
		{&v1.RuleSetSpec{Name: "x", Kind: 999}, connect.CodeInvalidArgument, "来源类型"},
		{nil, connect.CodeInvalidArgument, "缺少规则集"},
	} {
		err := fail(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: tc.spec}, tc.code)
		if !strings.Contains(err.Message(), tc.want) {
			t.Errorf("create: %v", err)
		}
	}
	var list []*v1.RuleSet
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		list = call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
		if len(list) == 3 && list[0].State.Status == ready || time.Now().After(deadline) {
			break
		}
	}
	if len(list) != 3 || list[0].Id != remote.Id || list[0].State.Count != 2 || list[0].State.Format != "域名列表" || list[1].Spec.Note != "本机和内网" {
		t.Fatalf("library: %+v", list)
	}

	// Profiles use sets by address.
	p := f.template("家里", "blank").Info
	text := fmt.Sprintf(`proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
rule-providers:
  ads: {type: http, url: %s}
  lan: {type: http, url: %s}
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,lan,DIRECT
  - MATCH,Proxy
`, ruleset.Ref(remote.Id), ruleset.Ref(manual.Id))
	draft := f.draft(p.Id, p.DraftRev, text)
	if ins := draft.Inspection; len(ins.Diagnostics) != 0 || ins.RuleSets["ads"].Count != 2 || ins.RuleSets["lan"].Status != local {
		t.Errorf("inspection: %+v", ins)
	}
	f.publish(p.Id, draft.Rev)
	device := f.device(p.Id, "手机")
	// Devices get the rules built in, and nothing of where they come from.
	_, body := f.get(f.path(device))
	for _, want := range []string{"- +.ads.example\n", "- IP-CIDR,10.0.0.0/8,no-resolve\n", "- RULE-SET,lan,DIRECT\n"} {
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
	edited := proto.CloneOf(lan)
	edited.Name, edited.Text = "内网", "DOMAIN-SUFFIX,home.arpa"
	before := manual.Rev
	manual = call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: manual.Id, Rev: before, Spec: edited}).RuleSet
	fail(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: manual.Id, Rev: before, Spec: lan}, connect.CodeAborted)
	if manual.Spec.Name != "内网" || manual.Users[0] != "家里" {
		t.Errorf("update: %v", manual)
	}
	if _, body := f.get(f.path(device)); !strings.Contains(body, "- +.home.arpa\n") || strings.Contains(body, "10.0.0.0/8") {
		t.Errorf("edited set not compiled:\n%s", body)
	}
	ads.Name = "国内 IP"
	switched := call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: cn.Id, Rev: cn.Rev, Spec: ads}).RuleSet
	if switched.Spec.Kind != remoteSet || switched.Spec.Text != "" {
		t.Errorf("manual to remote: %v", switched)
	}
	edited.Name = "国内 IP"
	fail(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: manual.Id, Rev: manual.Rev, Spec: edited}, connect.CodeAlreadyExists)
	err := fail(f, f.DeleteRuleSet, &v1.DeleteRuleSetRequest{Id: manual.Id}, connect.CodeFailedPrecondition)
	if err.Message() != "“家里”正在使用它，请先移除并发布" {
		t.Errorf("delete in use: %v", err)
	}
	// A profile using a set the library does not have cannot be published.
	gone := strings.Replace(text, ruleset.Ref(manual.Id), ruleset.Ref("abcdefghij"), 1)
	draft = f.draft(p.Id, draft.Rev, gone)
	if d := draft.Inspection.Diagnostics; len(d) != 1 || d[0].Level != v1.Severity_SEVERITY_ERROR || !strings.Contains(d[0].Message, "规则集“lan”不在规则库中") {
		t.Errorf("unknown set: %+v", d)
	}
	if st := draft.Inspection.RuleSets["lan"]; st.Status != missingState {
		t.Errorf("unknown set state: %+v", st)
	}
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)
	// Once no version uses it, it goes.
	draft = f.draft(p.Id, draft.Rev, "rules:\n  - MATCH,DIRECT\n")
	f.publish(p.Id, draft.Rev)
	call(f, f.DeleteRuleSet, &v1.DeleteRuleSetRequest{Id: manual.Id})
	list = call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
	if len(list) != 2 || list[0].Id != remote.Id || list[1].Id != cn.Id {
		t.Errorf("order: %v", list)
	}
	hits := f.hits.Load()
	remote = call(f, f.RefreshRuleSet, &v1.RefreshRuleSetRequest{Id: remote.Id}).RuleSet
	if remote.State.Status != ready || f.hits.Load() != hits+1 {
		t.Errorf("refresh: %v", remote.State)
	}
	if gone := f.ruleSet(&v1.RuleSetSpec{Name: "没有", Kind: remoteSet, Url: f.upstream.URL + "/gone"}); !gone.Resolves {
		t.Errorf("there may be addresses in a set nobody has read: %v", gone)
	}
}

func TestRuleSetPreview(t *testing.T) {
	f := newFixture(t)
	f.login()
	manual := &v1.RuleSetSpec{Name: "x", Kind: manualSet,
		Text: "# 示例\nHOST-SUFFIX, example.com, Proxy\nUSER-AGENT,Foo*\nDOMAIN,a.com\nDOMAIN,a.com\n"}
	v := call(f, f.PreviewRuleSet, &v1.PreviewRuleSetRequest{Spec: manual})
	if v.State.Status != local || v.State.Format != "Quantumult X" || v.State.Count != 2 || v.State.Skipped != 2 ||
		v.Matched != 2 {
		t.Errorf("manual preview: %+v", v)
	}
	if len(v.Entries) != 2 || v.Entries[0].Rule != "DOMAIN-SUFFIX,example.com" || v.Entries[0].From != "HOST-SUFFIX, example.com, Proxy" || v.Entries[1].From != "" {
		t.Errorf("entries: %+v", v.Entries)
	}
	if len(v.Skipped) != 2 || v.Skipped[0].Kind != v1.SkipKind_SKIP_KIND_UNSUPPORTED || v.Skipped[0].Lines[0] != "USER-AGENT,Foo*" || v.Skipped[1].Kind != v1.SkipKind_SKIP_KIND_IGNORED {
		t.Errorf("skipped: %+v", v.Skipped)
	}
	v = call(f, f.PreviewRuleSet, &v1.PreviewRuleSetRequest{Spec: manual, Query: "EXAMPLE"})
	if v.Matched != 1 || len(v.Entries) != 1 || len(v.Skipped) != 0 || v.State.Count != 2 {
		t.Errorf("search: %+v", v)
	}
	spec := proto.CloneOf(manual)
	spec.Kind = 999
	fail(f, f.PreviewRuleSet, &v1.PreviewRuleSetRequest{Spec: spec}, connect.CodeInvalidArgument)
	remote := &v1.RuleSetSpec{Name: "x", Kind: remoteSet, Url: f.upstream.URL + "/ads.txt"}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		v = call(f, f.PreviewRuleSet, &v1.PreviewRuleSetRequest{Spec: remote})
		if v.State.Status != v1.SourceStatus_SOURCE_STATUS_PENDING || time.Now().After(deadline) {
			break
		}
	}
	if v.State.Status != ready || v.State.Format != "域名列表" || v.Matched != 2 || v.Entries[0].Rule != "DOMAIN-SUFFIX,ads.example" {
		t.Errorf("remote preview: %+v", v)
	}

	// Devices get the converted list.
	manual.Text = "host-suffix, example.com, proxy"
	id := f.ruleSet(manual).Id
	text := "rule-providers:\n  q: {type: http, url: " + ruleset.Ref(id) + "}\nrules:\n  - RULE-SET,q,DIRECT\n"
	compiled := call(f, f.Compile, &v1.CompileRequest{Text: text})
	if !strings.Contains(compiled.Text, "- +.example.com\n") || strings.Contains(compiled.Text, "host-suffix") {
		t.Errorf("compiled: %+v", compiled)
	}
}

// A config that is refused leaves nothing in the library, however much of it
// had moved there.
func TestRefusedAdoption(t *testing.T) {
	f := newFixture(t)
	f.login()
	// Someone looks at what the subscription has first.
	sub := &v1.SourceSpec{Name: "x", Kind: subscription, Url: f.upstream.URL + "/quiet"}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		v := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Spec: sub})
		if v.State.Status != v1.SourceStatus_SOURCE_STATUS_PENDING || time.Now().After(deadline) {
			break
		}
	}
	text := "proxy-providers:\n  机场: {type: http, url: '" + f.upstream.URL + "/sub2'}\n  月球: {type: http, url: '" + sub.Url + "', filter: 月球}\nrules:\n  - MATCH,DIRECT\n"
	err := fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "A", Input: &v1.CreateProfileRequest_Yaml{Yaml: text}}, connect.CodeInvalidArgument)
	if !strings.HasPrefix(err.Message(), "来源“月球”：") {
		t.Errorf("refused for %q", err.Message())
	}
	if left := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources; len(left) != 0 {
		t.Errorf("it left %v", left)
	}
}

// What a config writes itself moves into the library: when a profile is
// created, and when the panel asks.
func TestAdoptRules(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	text := fmt.Sprintf(`unified-delay: true
proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT]}
geox-url: {mmdb: "https://geo.example/country.mmdb"}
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
	p := f.importProfile("导入", text)
	list := call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
	if len(list) != 1 || list[0].Spec.Name != "ads" || list[0].Spec.Kind != remoteSet || list[0].Spec.Url != f.upstream.URL+"/ads.txt" {
		t.Fatalf("library: %v", list)
	}
	// Conditions stay in the draft, in the groups its comments make.
	for _, want := range []string{
		"  # 广告\n  ads: {type: http, url: " + ruleset.Ref(list[0].Id) + "}\n",
		"  - name: 公司\n    rules:\n      - DOMAIN-SUFFIX,corp.example,DIRECT\n      - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve\n  - MATCH,Proxy\n",
	} {
		if !strings.Contains(p.Draft, want) {
			t.Errorf("draft lacks %q:\n%s", want, p.Draft)
		}
	}
	if got := logged(t, "已将配置中的规则移到规则库"); got["created"] != "1" || got["reused"] != "0" {
		t.Errorf("logged: %v", got)
	}
	// In a draft, comments are only comments.
	adopted := call(f, f.Adopt, &v1.AdoptRequest{Text: text, Name: "导入"})
	if !strings.Contains(adopted.Text, "  # 公司\n  - DOMAIN-SUFFIX,corp.example,DIRECT\n") || len(adopted.RuleSets.Created) != 0 ||
		!slices.Equal(namesOf(adopted.RuleSets.Reused), []string{"ads"}) || !slices.Equal(adopted.Removed, []string{"geox-url"}) {
		t.Errorf("adopt: %v", adopted)
	}
	if again := call(f, f.Adopt, &v1.AdoptRequest{Text: adopted.Text, Name: "导入"}); again.Text != adopted.Text ||
		len(again.RuleSets.Reused) != 0 || len(again.Removed) != 0 {
		t.Errorf("adopt again: %v", again)
	}
	fail(f, f.Adopt, &v1.AdoptRequest{Text: "rules: [\n"}, connect.CodeInvalidArgument)
	first := f.template("推荐", "recommended")
	list = call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
	n := len(list)
	i := slices.IndexFunc(list, func(s *v1.RuleSet) bool { return s.Spec.Kind == manualSet && s.Spec.Name == "IP 检测" })
	if i < 0 {
		t.Fatalf("no set of the template among %d", n)
	}
	list[i].Spec.Text = "DOMAIN-SUFFIX,ip.example"
	call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: list[i].Id, Rev: list[i].Rev, Spec: list[i].Spec})
	second := f.template("推荐 2", "recommended")
	if list = call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets; len(list) != n || first.Draft != second.Draft {
		t.Errorf("template sets added again: %d sets, was %d", len(list), n)
	}
	ins := f.inspect(second.Draft)
	for _, d := range ins.Diagnostics {
		// The tests cannot download what it names.
		if d.Level == v1.Severity_SEVERITY_ERROR && d.Code != profile.Unavailable {
			t.Errorf("recommended: %s", d.Message)
		}
	}
}

// Configs that come at the same time share the entries they have in common.
func TestAdoptAtOnce(t *testing.T) {
	f := newFixture(t)
	f.login()
	text := fmt.Sprintf(`proxies:
  - {name: A, type: ss, server: a.example.com, port: 443, cipher: aes-128-gcm, password: x}
proxy-providers:
  one: {type: http, url: "%[1]s/quiet"}
rule-providers:
  ads: {type: http, behavior: domain, format: text, url: "%[1]s/ads.txt"}
proxy-groups:
  - {name: Proxy, type: select, use: [one], proxies: [A]}
rules:
  - RULE-SET,ads,REJECT
  - MATCH,Proxy
`, f.upstream.URL)
	var wg sync.WaitGroup
	texts := make([]string, 6)
	for i := range texts {
		wg.Go(func() {
			res, err := f.Adopt(t.Context(), &v1.AdoptRequest{Text: text, Name: "家"})
			if err != nil {
				t.Error(err)
				return
			}
			texts[i] = res.Text
		})
	}
	wg.Wait()
	if different := slices.Compact(slices.Clone(texts)); len(different) != 1 || different[0] == "" {
		t.Errorf("not the same draft each time: %q", texts)
	}
	if sources, sets := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources, call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets; len(sources) != 2 || len(sets) != 1 {
		t.Errorf("library: %d sources, %d sets", len(sources), len(sets))
	}
}

func TestAdoptNodes(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	text := fmt.Sprintf(`proxies:
  - {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080, udp: true}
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
  - IP-CIDR,10.0.0.0/8,家宽
  - MATCH,Proxy
`, f.upstream.URL)
	p := f.importProfile("导入", text)
	list := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources
	if len(list) != 2 || list[0].Spec.Name != "airport" || list[0].Spec.Kind != subscription || list[0].Spec.Prefix != "✈ " ||
		list[1].Spec.Name != "导入" || list[1].Spec.Kind != nodes || !slices.Equal(list[1].Users, []string{"导入"}) {
		t.Fatalf("library: %v", list)
	}
	for _, want := range []string{"  airport: {type: http, url: " + source.Ref(list[0].Id) + "}\n", "  nodes: {type: http, url: " + source.Ref(list[1].Id) + "}\n"} {
		if !strings.Contains(p.Draft, want) || strings.Contains(p.Draft, "proxies:\n") {
			t.Errorf("draft lacks %q:\n%s", want, p.Draft)
		}
	}
	if got := logged(t, "已将配置中的节点移到节点库"); got["created"] != "2" || got["reused"] != "0" {
		t.Errorf("logged: %v", got)
	}
	ins := f.inspect(p.Draft)
	if len(ins.Diagnostics) != 0 || !slices.Equal(ins.Groups["回家"].Members, []string{"家宽"}) {
		t.Errorf("inspection: %+v", ins)
	}

	// The same nodes again are the sources the library has.
	adopted := call(f, f.Adopt, &v1.AdoptRequest{Text: text, Name: "导入"})
	if adopted.Text != p.Draft || len(adopted.Sources.Created) != 0 || !slices.Equal(namesOf(adopted.Sources.Reused), []string{"airport", "导入"}) {
		t.Errorf("adopt: %v", adopted)
	}
	tpl := f.template("推荐", "recommended", list[0].Id, list[1].Id)
	for _, want := range []string{"  airport: { type: http, url: " + source.Ref(list[0].Id) + " }\n", "  nodes: { type: http, url: " + source.Ref(list[1].Id) + " }\n"} {
		if !strings.Contains(tpl.Draft, want) {
			t.Errorf("template lacks %q:\n%s", want, tpl.Draft)
		}
	}
}

func namesOf(list []*v1.Moved_Entry) []string { return mapSlice(list, (*v1.Moved_Entry).GetName) }
