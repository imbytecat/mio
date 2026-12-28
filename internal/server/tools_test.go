package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

type mcpBearer string

func (b mcpBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(req)
}

const (
	inspecting = v1.McpAccess_MCP_ACCESS_INSPECT
	reading    = v1.McpAccess_MCP_ACCESS_READ
	drafting   = v1.McpAccess_MCP_ACCESS_EDIT
	releasing  = v1.McpAccess_MCP_ACCESS_PUBLISH
)

func (f *fixture) issueKey(access v1.McpAccess, profile string) *v1.IssuedMcpKey {
	f.t.Helper()
	req := &v1.CreateMcpKeyRequest{Name: "Local agent", Access: access, LifetimeDays: new(int32(90))}
	if profile != "" {
		req.Scope = &v1.CreateMcpKeyRequest_ProfileId{ProfileId: profile}
	} else {
		req.Scope = &v1.CreateMcpKeyRequest_AllProfiles{AllProfiles: true}
	}
	return call(f, f.CreateMcpKey, req).Issued
}

// session is an agent with a key.
type session struct {
	t *testing.T
	*mcp.ClientSession
}

func (f *fixture) agent(secret string) session {
	f.t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	s, err := c.Connect(f.t.Context(), &mcp.StreamableClientTransport{
		Endpoint: f.srv.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true,
		HTTPClient: &http.Client{Transport: mcpBearer(secret), Timeout: 8 * time.Second},
	}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { s.Close() })
	return session{f.t, s}
}

// agentFor is one with a new key, for all profiles or a single one.
func (f *fixture) agentFor(access v1.McpAccess, profile string) session {
	f.t.Helper()
	return f.agent(f.issueKey(access, profile).Secret)
}

type args = map[string]any

func (s session) call(name string, in args) *mcp.CallToolResult {
	s.t.Helper()
	reply, err := s.CallTool(s.t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		s.t.Fatalf("%s: %v", name, err)
	}
	return reply
}

func textOf(c mcp.Content) string { return c.(*mcp.TextContent).Text }

// refused is why a tool did not do something.
func (s session) refused(name string, in args) string {
	s.t.Helper()
	reply, err := s.CallTool(s.t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		return err.Error()
	}
	if !reply.IsError {
		s.t.Errorf("%s unexpectedly succeeded", name)
		return ""
	}
	return textOf(reply.Content[0])
}

// answer is what a tool gives.
func answer[T any](s session, name string, in args) (out T) {
	s.t.Helper()
	reply := s.call(name, in)
	if reply.IsError {
		s.t.Fatalf("%s failed: %s", name, textOf(reply.Content[0]))
	}
	body, _ := json.Marshal(reply.StructuredContent)
	if err := json.Unmarshal(body, &out); err != nil {
		s.t.Fatal(err)
	}
	return out
}

// What the tools give, as far as a test looks at it.
type (
	saidReport struct {
		Profile                                string
		Revision                               int64
		Version                                int32
		Nodes, Groups, Rules, Errors, Warnings int
		RuleSets                               int `json:"rule_sets"`
		Issues                                 []struct {
			Level, Place, Message, Fix string
			Line                       int
		}
		Members []struct {
			Name, Type     string
			Count          int
			First, Pending []string
		} `json:"group_members"`
		Saved  bool
		Tidied *struct {
			Sources  []saidMove
			RuleSets []saidMove `json:"rule_sets"`
			Removed  []string
		}
	}
	saidMove struct {
		Name, Ref string
		New       bool
	}
	saidDecision struct {
		Matched                    bool
		Outbound, Rule, Mode, Host string
		Path, Addresses            []string
		Line, Undecided            int
		RuleGroup                  string                          `json:"rule_group"`
		SubRules                   string                          `json:"sub_rules"`
		Entry                      string                          `json:"matched_entry"`
		UndecidedRules             []struct{ Rule, Reason string } `json:"undecided_rules"`
		SkippedRules               []struct{ Rule, Reason string } `json:"skipped_rules"`
	}
	saidNodes struct {
		Total int
		Nodes []struct {
			Name, Type, Source string
			UDP                bool
		}
		Others  []string `json:"other_members"`
		Missing []string
	}
	saidEntry struct {
		Ref, Name, Kind, Note, Status, Error string
		Count, Skipped, Matches              int
		Used                                 int64    `json:"used_bytes"`
		Total                                int64    `json:"total_bytes"`
		Expires                              string   `json:"expires_at"`
		Updated                              string   `json:"updated_at"`
		Users                                []string `json:"used_by"`
		Nodes                                []struct {
			Name, Type, Server string
			Port               int
			UDP                bool
			Original           string `json:"original_name"`
			Excluded           string `json:"excluded_by"`
		}
		Rules   []string
		Reasons []struct {
			Reason   string
			Count    int
			Examples []string
		} `json:"skip_reasons"`
	}
	saidLibrary struct {
		Sources  []saidEntry
		RuleSets []saidEntry `json:"rule_sets"`
	}
	saidProfiles struct {
		Profiles []struct {
			ID, Name  string
			Revision  int64
			Pending   bool `json:"unpublished_changes"`
			Published int  `json:"published_version"`
			Errors    int  `json:"published_errors"`
			Warnings  int  `json:"published_warnings"`
			Devices   int
			Updated   string `json:"updated_at"`
		}
	}
	saidVersion struct {
		Profile   string
		Version   int
		Note      string
		Published string `json:"published_at"`
		Devices   int
	}
	saidDevice struct{ ID, Name, Profile, URL, Client, Error string }
)

// config reads a config, and what comes with it.
func (s session) config(in args) (head struct {
	Profile                                  string
	Revision                                 int64
	Version, Lines, From, To, Matches, Shown int
	Sections                                 map[string]int
}, text string) {
	s.t.Helper()
	reply := s.call("mio_get_config", in)
	if reply.IsError || len(reply.Content) != 2 {
		s.t.Fatalf("mio_get_config: %d parts, %s", len(reply.Content), textOf(reply.Content[0]))
	}
	if err := json.Unmarshal([]byte(textOf(reply.Content[0])), &head); err != nil {
		s.t.Fatal(err)
	}
	return head, textOf(reply.Content[1])
}

func (f *fixture) profile(id string) *v1.Profile {
	f.t.Helper()
	return call(f, f.GetProfile, &v1.GetProfileRequest{Id: id}).Profile
}

// held is how much there is in the library.
func (f *fixture) held() (sources, sets int) {
	f.t.Helper()
	return len(call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources), len(call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets)
}

func TestAgentAccess(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("Work", "mixed-port: 7890\nrules:\n  - DOMAIN-SUFFIX,example.org,REJECT\n  - MATCH,DIRECT\n")
	other := f.template("Private", "blank")
	for _, access := range []v1.McpAccess{inspecting, reading, drafting, releasing} {
		c := f.agentFor(access, p.Info.Id)
		list := answer[saidProfiles](c, "mio_list_profiles", nil).Profiles
		if len(list) != 1 || list[0].ID != p.Info.Id || !list[0].Pending {
			t.Fatalf("profiles: %+v", list)
		}
		// With a single profile, there is no need to name it.
		for _, in := range []args{{}, {"profile": p.Info.Id}, {"profile": "Work"}} {
			in["destination"] = "www.example.org"
			if d := answer[saidDecision](c, "mio_resolve", in); !d.Matched || d.Outbound != "REJECT" || d.Line != 3 {
				t.Errorf("decision: %+v", d)
			}
		}
		for _, name := range []string{other.Info.Id, "Private"} {
			got := c.refused("mio_resolve", args{"profile": name, "destination": "www.example.org"})
			if want := "没有配置“" + name + "”，或者这个密钥不能访问它。可以访问的配置有：“Work”"; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
			c.refused("mio_get_config", args{"profile": name})
			c.refused("mio_save_draft", args{"profile": name, "yaml": "rules: ['MATCH,DIRECT']", "revision": 1})
			c.refused("mio_create_device", args{"profile": name, "name": "手机"})
		}
		if access == inspecting {
			c.refused("mio_get_config", nil)
		} else if head, text := c.config(nil); text != p.Draft || head.Revision != p.Info.DraftRev || head.Profile != "Work" {
			t.Errorf("draft: %+v\n%s", head, text)
		}
		if access < releasing {
			c.refused("mio_publish", args{"revision": 1})
			c.refused("mio_list_devices", nil)
		}
		for _, name := range []string{"mio_install_update", "mio_create_key", "mio_change_password"} {
			c.refused(name, nil)
		}
	}
	all := f.agentFor(inspecting, "")
	if got, want := all.refused("mio_inspect", nil), "有多份配置，请用 profile 指定一份：“Work”、“Private”"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if list := answer[saidProfiles](all, "mio_list_profiles", nil).Profiles; len(list) != 2 {
		t.Errorf("profiles: %+v", list)
	}
}

// An agent gets one answer, so it waits for what Mio has never downloaded, and
// learns of what does not come.
func TestAgentWaitsForDownloads(t *testing.T) {
	f := newFixture(t)
	f.login()
	airport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		io.WriteString(w, upstreamProxies)
	}))
	defer airport.Close()
	text := "proxy-providers:\n  机场: {type: http, url: " + source.Ref(f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: airport.URL}).Id) +
		"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n"
	p := f.template("Work", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, text)
	if st := draft.Inspection.Providers["机场"].Status; st != v1.SourceStatus_SOURCE_STATUS_PENDING {
		t.Errorf("the panel waited: %v", st)
	}
	c := f.agentFor(releasing, p.Id)
	r := answer[saidReport](c, "mio_inspect", nil)
	if r.Nodes != 2 || r.Rules != 1 || r.Errors != 0 || len(r.Members) != 1 {
		t.Fatalf("inspection: %+v", r)
	}
	if g := r.Members[0]; g.Name != "P" || g.Type != "select" || g.Count != 2 || !slices.Equal(g.First, []string{"HK 01", "US 01"}) || g.Pending != nil {
		t.Errorf("group: %+v", g)
	}

	// The upstream of another source is down, which is no fault of the text.
	gone := f.source(&v1.SourceSpec{Name: "失效", Kind: subscription, Url: f.upstream.URL + "/gone"}).Id
	text = strings.Replace(text, "proxy-groups:", "  失效: {type: http, url: "+source.Ref(gone)+"}\nproxy-groups:", 1)
	const why = "来源“失效”下载失败：服务器返回 HTTP 404"
	saved := answer[saidReport](c, "mio_save_draft", args{"yaml": text, "revision": draft.Rev})
	if !saved.Saved || saved.Revision != draft.Rev+1 || saved.Errors != 1 || saved.Issues[0].Message != why {
		t.Errorf("saved: %+v", saved)
	}
	if list := answer[saidNodes](c, "mio_list_nodes", nil); list.Total != 2 || list.Nodes[0].Source != "机场" || !slices.Equal(list.Missing, []string{why}) {
		t.Errorf("nodes: %+v", list)
	}
	if got := c.refused("mio_publish", args{"revision": saved.Revision}); !strings.Contains(got, why) {
		t.Errorf("published: %q", got)
	}
}

// An agent can only refer to what the library has when it can see it, and
// one kept to a profile learns nothing of the rest.
func TestAgentLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	used := f.ruleSet(&v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: "+.ads.example.com\nads.example.net\n# 说明\nUSER-AGENT,x\n"})
	f.ruleSet(&v1.RuleSetSpec{Name: "私有", Kind: manualSet, Text: "DOMAIN,internal.example.com\n"})
	f.source(&v1.SourceSpec{Name: "自建", Kind: nodes, Prefix: "自建 ", ExcludeFilter: "乙", Nodes: "- {name: 甲, type: ss, server: secret.example.com, port: 8388, cipher: aes-128-gcm, password: hidden, udp: true}\n" +
		"- {name: 乙, type: ss, server: secret.example.com, port: 8388, cipher: aes-128-gcm, password: hidden}\n"})
	f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub2"})
	p := f.importProfile("Work", "rule-providers:\n  广告: {type: http, url: mio://rulesets/"+used.Id+"}\nrules:\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n")
	f.importProfile("Other", "rule-providers:\n  广告: {type: http, url: mio://rulesets/"+used.Id+"}\nrules:\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n")
	blank := f.template("Blank", "blank")

	reader := f.agentFor(reading, "")
	all := answer[saidLibrary](reader, "mio_list_library", nil)
	if len(all.Sources) != 2 || len(all.RuleSets) != 2 {
		t.Fatalf("library: %+v", all)
	}
	own, airport, ads := all.Sources[0], all.Sources[1], all.RuleSets[0]
	if own.Name != "自建" || !strings.HasPrefix(own.Ref, source.Scheme) || own.Kind != "nodes" || own.Status != "local" || own.Count != 1 || len(own.Users) != 0 {
		t.Errorf("source: %+v", own)
	}
	if airport = answer[saidEntry](f.agentFor(drafting, ""), "mio_refresh_library_entry", args{"ref": airport.Ref}); airport.Kind != "subscription" || airport.Status != "ok" ||
		airport.Count != 2 || airport.Used != 30 || airport.Total != 100 || airport.Expires == "" || airport.Updated == "" {
		t.Errorf("subscription: %+v", airport)
	}
	if ads.Name != "广告" || ads.Ref != ruleset.Ref(used.Id) || ads.Kind != "manual" || ads.Count != 2 || ads.Skipped != 1 || !slices.Equal(ads.Users, []string{"Work", "Other"}) {
		t.Errorf("rule set: %+v", ads)
	}

	// Entries tell what is in them, but no link and no password.
	inside := answer[saidEntry](reader, "mio_get_library_entry", args{"ref": own.Ref})
	if inside.Matches != 2 || len(inside.Nodes) != 2 || inside.Nodes[0].Name != "自建 甲" || inside.Nodes[0].Original != "甲" || !inside.Nodes[0].UDP ||
		inside.Nodes[0].Server != "secret.example.com" || inside.Nodes[0].Port != 8388 ||
		inside.Nodes[1].Name != "乙" || inside.Nodes[1].Excluded != "exclude-filter" || inside.Nodes[1].UDP {
		t.Errorf("source: %+v", inside)
	}
	rules := answer[saidEntry](reader, "mio_get_library_entry", args{"ref": ads.Ref})
	if rules.Matches != 2 || !slices.Equal(rules.Rules, []string{"DOMAIN-SUFFIX,ads.example.com", "DOMAIN,ads.example.net"}) ||
		len(rules.Reasons) != 1 || rules.Reasons[0].Count != 1 || !slices.Equal(rules.Reasons[0].Examples, []string{"USER-AGENT,x"}) {
		t.Errorf("rule set: %+v", rules)
	}
	if found := answer[saidEntry](reader, "mio_get_library_entry", args{"ref": ads.Ref, "query": "NET", "limit": 1}); found.Matches != 1 || found.Rules[0] != "DOMAIN,ads.example.net" {
		t.Errorf("search: %+v", found)
	}
	for _, v := range []any{all, airport, inside} {
		text, _ := json.Marshal(v)
		for _, secret := range []string{"hidden", f.upstream.URL} {
			if strings.Contains(string(text), secret) {
				t.Errorf("tells %q: %s", secret, text)
			}
		}
	}

	// What it lists is what a draft can refer to.
	saved := answer[saidReport](f.agentFor(drafting, ""), "mio_edit_draft", args{"profile": "Work", "revision": p.Info.DraftRev, "edits": []args{
		{"old_text": "rule-providers:\n", "new_text": "proxy-providers:\n  自建: {type: http, url: " + own.Ref + "}\nrule-providers:\n"},
		{"old_text": "MATCH,DIRECT", "new_text": "MATCH,自建 甲"},
	}})
	if saved.Errors != 0 || saved.Nodes != 1 {
		t.Errorf("draft with a source of the library: %+v", saved)
	}

	if none := answer[saidLibrary](f.agentFor(releasing, blank.Info.Id), "mio_list_library", nil); len(none.Sources) != 0 || len(none.RuleSets) != 0 {
		t.Errorf("another profile's key sees %+v", none)
	}
	one := f.agentFor(reading, p.Info.Id)
	seen := answer[saidLibrary](one, "mio_list_library", nil)
	if len(seen.Sources) != 1 || len(seen.RuleSets) != 1 || seen.RuleSets[0].Name != "广告" || !slices.Equal(seen.RuleSets[0].Users, []string{"Work"}) {
		t.Errorf("the profile's key sees %+v", seen)
	}
	hidden := all.RuleSets[1].Ref
	if got, want := one.refused("mio_get_library_entry", args{"ref": hidden}), "没有找到“"+hidden+"”，或者这个密钥不能访问它。请用 mio_list_library 查看可以使用的 ref"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	f.agentFor(inspecting, "").refused("mio_list_library", nil)
}

// Subscriptions and nodes of one's own come into the library, are changed
// there, and leave it.
func TestAgentSavesSources(t *testing.T) {
	f := newFixture(t)
	f.login()
	c := f.agentFor(drafting, "")
	save := func(in args) saidEntry { t.Helper(); return answer[saidEntry](c, "mio_save_source", in) }
	specOf := func(ref string) *v1.SourceSpec {
		t.Helper()
		for _, src := range call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources {
			if source.Ref(src.Id) == ref {
				return src.Spec
			}
		}
		t.Fatalf("no %s", ref)
		return nil
	}

	airport := save(args{"name": "机场", "url": publicName + "/sub2"})
	if airport.Status != "ok" || airport.Count != 2 || airport.Used != 30 || specOf(airport.Ref).ExcludeFilter == "" {
		t.Errorf("subscription: %+v", airport)
	}
	// Whatever becomes of a new link, the agent is told.
	if gone := save(args{"ref": airport.Ref, "url": publicName + "/gone", "name": "机场二"}); gone.Name != "机场二" || gone.Status != "stale" || gone.Count != 2 || gone.Error != "服务器返回 HTTP 404" {
		t.Errorf("moved: %+v", gone)
	}

	own := save(args{"name": "自建", "add_nodes": []string{"trojan://secret@a.example:443#甲", "{name: 乙, type: ss, server: b.example, port: 1, cipher: aes-128-gcm, password: x}"}})
	if own.Kind != "nodes" || own.Status != "local" || own.Count != 2 {
		t.Errorf("nodes: %+v", own)
	}
	own = save(args{"ref": own.Ref, "remove_nodes": []string{"甲"}, "add_nodes": []string{"trojan://other@c.example:443#甲"}})
	if text := specOf(own.Ref).Nodes; own.Count != 2 || !strings.HasPrefix(text, "- { name: 乙, type: ss") || strings.Contains(text, "a.example") || !strings.Contains(text, "c.example") {
		t.Errorf("%+v, nodes:\n%s", own, text)
	}
	// It does not take the password to move a node to another port.
	save(args{"ref": own.Ref, "change_nodes": []args{{"name": "甲", "set": args{"port": 8443, "udp": nil}}}})
	if text := specOf(own.Ref).Nodes; !strings.Contains(text, "server: c.example, port: 8443, ") || !strings.Contains(text, "password: other") {
		t.Errorf("nodes:\n%s", text)
	}
	if e := answer[saidEntry](c, "mio_get_library_entry", args{"ref": own.Ref, "query": "甲"}); len(e.Nodes) != 1 || e.Nodes[0].Server != "c.example" || e.Nodes[0].Port != 8443 {
		t.Errorf("changed: %+v", e)
	}

	for want, in := range map[string]args{
		"新建来源时，请在 url 和 add_nodes 中填写一项": {"name": "都没有"},
		"请填写名称":            {"url": publicName + "/sub2"},
		"没有要修改的内容":         {"ref": own.Ref},
		"“自建”是自建节点，没有订阅链接": {"ref": own.Ref, "url": publicName + "/sub2"},
		"“机场二”是订阅，不能修改其中的节点。可以用 exclude-filter 排除节点，或者新建自建节点": {"ref": airport.Ref, "remove_nodes": []string{"HK 01"}},
		"没有名为“丙”的节点":                     {"ref": own.Ref, "remove_nodes": []string{"丙"}},
		"节点“乙”：缺少服务器地址":                  {"ref": own.Ref, "change_nodes": []args{{"name": "乙", "set": args{"server": ""}}}},
		"节点名称“乙”重复":                      {"ref": own.Ref, "add_nodes": []string{"trojan://x@d.example:443#乙"}},
		"add_nodes 的第 2 项：没有识别到节点，请检查内容": {"ref": own.Ref, "add_nodes": []string{"trojan://x@d.example:443#丁", "这不是节点"}},
		"至少添加一个节点":                       {"ref": own.Ref, "remove_nodes": []string{"甲", "乙"}},
		"没有找到“mio://sources/none”，或者这个密钥不能访问它。请用 mio_list_library 查看可以使用的 ref": {"ref": "mio://sources/none", "name": "改名"},
	} {
		if got := c.refused("mio_save_source", in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	// A header may have a password for the old address in it.
	kept := f.source(&v1.SourceSpec{Name: "专线", Kind: subscription, Url: publicName + "/sub", Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"Bearer secret"}}}})
	save(args{"ref": source.Ref(kept.Id), "url": publicName + "/quiet"})
	if spec := specOf(source.Ref(kept.Id)); len(spec.Header) != 1 {
		t.Errorf("lost the header: %v", spec)
	}
	save(args{"ref": source.Ref(kept.Id), "url": "http://elsewhere.example/sub"})
	if spec := specOf(source.Ref(kept.Id)); len(spec.Header) != 0 {
		t.Errorf("another server gets the header: %v", spec)
	}

	p := f.importProfile("Work", "proxy-providers:\n  自建: {type: http, url: "+own.Ref+"}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n")
	if got, want := c.refused("mio_delete_library_entry", args{"ref": own.Ref}), "“Work”正在使用它，请先移除并发布"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := answer[struct{ Deleted string }](c, "mio_delete_library_entry", args{"ref": airport.Ref}); got.Deleted != "机场二" {
		t.Errorf("deleted: %+v", got)
	}
	// Devices would get a change at once, once what uses it is published.
	save(args{"ref": own.Ref, "name": "自建节点"})
	f.publish(p.Info.Id, p.Info.DraftRev)
	in := args{"ref": own.Ref, "remove_nodes": []string{"甲"}}
	if got, want := c.refused("mio_save_source", in), "“自建节点”正在用于已发布的配置“Work”，修改会直接影响设备。这个密钥不能发布，请用户在面板中修改"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if one := answer[saidEntry](f.agentFor(releasing, ""), "mio_save_source", in); one.Count != 1 {
		t.Errorf("changed: %+v", one)
	}
}

func TestAgentSavesRuleSets(t *testing.T) {
	f := newFixture(t)
	f.login()
	c := f.agentFor(drafting, "")
	save := func(in args) saidEntry { t.Helper(); return answer[saidEntry](c, "mio_save_rule_set", in) }
	ads := save(args{"name": "广告", "note": "拦截广告", "url": publicName + "/ads.txt"})
	if ads.Kind != "remote" || ads.Status != "ok" || ads.Count != 2 || ads.Note != "拦截广告" {
		t.Errorf("remote: %+v", ads)
	}
	own := save(args{"name": "公司", "add_rules": []string{"# 内部服务", "DOMAIN-SUFFIX,corp.example", "10.0.0.0/8"}})
	if own.Kind != "manual" || own.Count != 2 {
		t.Errorf("manual: %+v", own)
	}
	// Rules are the same however they are written.
	own = save(args{"ref": own.Ref, "add_rules": []string{"+.corp.example", "DOMAIN,git.example"}, "remove_rules": []string{"IP-CIDR,10.0.0.0/8"}})
	if got := answer[saidEntry](c, "mio_get_library_entry", args{"ref": own.Ref}); !slices.Equal(got.Rules, []string{"DOMAIN-SUFFIX,corp.example", "DOMAIN,git.example"}) {
		t.Errorf("rules: %v", got.Rules)
	}
	for want, in := range map[string]args{
		"新建规则集时，请在 url 和 add_rules 中填写一项":             {"name": "都没有"},
		"“公司”是自定义规则集，没有下载地址":                          {"ref": own.Ref, "url": publicName + "/ads.txt"},
		"“广告”是远程规则集，不能添加或删除其中的规则。可以在草稿中把规则写在引用它的规则前面": {"ref": ads.Ref, "add_rules": []string{"DOMAIN,a.example"}},
		"规则集中没有“DOMAIN,none.example”":                 {"ref": own.Ref, "remove_rules": []string{"DOMAIN,none.example"}},
		"“" + ads.Ref + "”是规则集，不是节点来源":                {"ref": ads.Ref, "name": "机场"},
	} {
		tool := "mio_save_rule_set"
		if strings.HasSuffix(want, "不是节点来源") {
			tool = "mio_save_source"
		}
		if got := c.refused(tool, in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := c.refused("mio_save_rule_set", args{"ref": own.Ref, "add_rules": []string{"USER-AGENT,x"}}); !strings.HasPrefix(got, "无法加入“USER-AGENT,x”：") {
		t.Errorf("refused with %q", got)
	}
	if got, want := c.refused("mio_refresh_library_entry", args{"ref": own.Ref}), "它直接写在 Mio 中，不需要更新"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	f.moreAds.Store(true)
	if more := answer[saidEntry](c, "mio_refresh_library_entry", args{"ref": ads.Ref}); more.Count != 3 {
		t.Errorf("refreshed: %+v", more)
	}
}

// A key for a single profile changes nothing that others have a part in.
func TestAgentOfOneProfileAndTheLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	own := f.ruleSet(&v1.RuleSetSpec{Name: "公司", Kind: manualSet, Text: "DOMAIN,a.example"})
	shared := f.ruleSet(&v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: "DOMAIN,ads.example"})
	const with = "rule-providers:\n  公司: {type: http, url: %1}\n  广告: {type: http, url: %2}\nrules:\n  - RULE-SET,公司,DIRECT\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n"
	p := f.importProfile("Work", strings.NewReplacer("%1", ruleset.Ref(own.Id), "%2", ruleset.Ref(shared.Id)).Replace(with))
	f.importProfile("秘密", "rule-providers:\n  广告: {type: http, url: "+ruleset.Ref(shared.Id)+"}\nrules:\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n")
	c := f.agentFor(releasing, p.Info.Id)
	add := []string{"DOMAIN,b.example"}
	if e := answer[saidEntry](c, "mio_save_rule_set", args{"ref": ruleset.Ref(own.Id), "add_rules": add}); e.Count != 2 {
		t.Errorf("its own: %+v", e)
	}
	got := c.refused("mio_save_rule_set", args{"ref": ruleset.Ref(shared.Id), "add_rules": add})
	if want := "其他配置也在使用“广告”，这个密钥只能访问一份配置，请用户在面板中修改"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	const why = "这个密钥只能访问一份配置。请把新的订阅、节点或规则集直接写在草稿里，并将 tidy 设为 true"
	for tool, in := range map[string]args{"mio_save_rule_set": {"name": "新的", "add_rules": add}, "mio_save_source": {"name": "新的", "url": publicName + "/sub2"}} {
		if got := c.refused(tool, in); got != why {
			t.Errorf("got %q, want %q", got, why)
		}
	}
}

// Whoever knows an address does not get what others have from there: it may
// lead inside, or come with a name that is nobody else's business.
func TestAgentOfOneProfileTidies(t *testing.T) {
	f := newFixture(t)
	f.login()
	inside, outside := f.upstream.URL+"/sub2", publicName+"/quiet"
	home := f.source(&v1.SourceSpec{Name: "家里", Kind: subscription, Url: inside})
	mum := f.source(&v1.SourceSpec{Name: "妈妈", Kind: subscription, Url: outside})
	provider := func(name, url string) string {
		return "proxy-providers:\n  " + name + ": {type: http, url: '" + url + "'}\n"
	}
	f.importProfile("别人", provider("a", source.Ref(home.Id))+"  b: {type: http, url: "+source.Ref(mum.Id)+"}\nrules:\n  - MATCH,DIRECT\n")
	mine := f.template("我的", "blank").Info
	single, all := f.agentFor(drafting, mine.Id), f.agentFor(drafting, "")
	save := func(rev int64, url string) args {
		return args{"profile": "我的", "revision": rev, "tidy": true, "yaml": provider("x", url) + "rules:\n  - MATCH,DIRECT\n"}
	}
	for _, dry := range []bool{true, false} {
		in := save(mine.DraftRev, inside)
		in["dry_run"] = dry
		if got, want := single.refused("mio_save_draft", in), "来源“x”：Agent 只能添加公网地址，内网地址请在面板中添加"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	r := answer[saidReport](single, "mio_save_draft", save(mine.DraftRev, outside))
	if r.Tidied == nil || len(r.Tidied.Sources) != 1 || !r.Tidied.Sources[0].New || r.Tidied.Sources[0].Name != "x" {
		t.Errorf("tidied: %+v", r.Tidied)
	}
	// From then on it is the profile's own.
	r = answer[saidReport](single, "mio_save_draft", save(r.Revision, outside))
	if r.Tidied == nil || !slices.Equal(r.Tidied.Sources, []saidMove{{Name: "x", Ref: r.Tidied.Sources[0].Ref}}) {
		t.Errorf("tidied again: %+v", r.Tidied)
	}
	// A key to all profiles sees all of them anyway.
	r = answer[saidReport](all, "mio_save_draft", save(r.Revision, inside))
	if r.Tidied == nil || !slices.Equal(r.Tidied.Sources, []saidMove{{Name: "家里", Ref: source.Ref(home.Id)}}) {
		t.Errorf("tidied for all: %+v", r.Tidied)
	}
}

// While an agent tries something out, which can take a while, nobody finds it
// in the library. The draft and what it needs get saved together or not at all.
func TestAgentTriesInPrivate(t *testing.T) {
	f := newFixture(t)
	f.login()
	asked, free := make(chan struct{}, 9), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked <- struct{}{}
		<-free
		io.WriteString(w, upstreamProxies)
	}))
	defer slow.Close()
	p := f.template("家里", "blank").Info
	text := "proxy-providers:\n  机场: {type: http, url: '" + slow.URL + "'}\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n"
	try := &v1.InspectRequest{Text: text, Wait: true, Adopt: &p.Name}
	tried := make(chan *v1.InspectResponse, 1)
	go func() {
		out, _ := f.Inspect(t.Context(), try)
		tried <- out
	}()
	<-asked
	if sources, sets := f.held(); sources+sets != 0 {
		t.Errorf("the library has %d sources and %d rule sets meanwhile", sources, sets)
	}
	// Someone else saves the same.
	saved := call(f, f.SaveDraft, &v1.SaveDraftRequest{Id: p.Id, Rev: p.DraftRev, Text: text, Adopt: true})
	ref := source.Ref(saved.Adopted.Sources.Created[0].Id)
	close(free)
	out := <-tried
	if out == nil || len(out.Inspection.Nodes) != 2 || len(out.Adopted.Sources.Created) != 1 || out.Adopted.Sources.Created[0].Id != "" {
		t.Errorf("tried: %v", out)
	}
	now := f.profile(p.Id)
	if sources, _ := f.held(); sources != 1 || !strings.Contains(now.Draft, ref) || now.Info.DraftRev != saved.Rev {
		t.Errorf("%d sources, revision %d, draft\n%s", sources, now.Info.DraftRev, now.Draft)
	}
	// Whoever is late gets the draft there is, and the library gets nothing.
	err := fail(f, f.SaveDraft, &v1.SaveDraftRequest{Id: p.Id, Rev: p.DraftRev, Text: strings.Replace(text, slow.URL, slow.URL+"/other", 1), Adopt: true}, connect.CodeAborted)
	if conflict := detail[*v1.DraftConflict](t, err); conflict.Rev != saved.Rev || conflict.Text != now.Draft {
		t.Errorf("conflict: %v", conflict)
	}
	if sources, _ := f.held(); sources != 1 {
		t.Errorf("a draft that came late left %d sources", sources)
	}
}

// Someone may talk an agent into adding an address. It gets to nothing in the
// network Mio is in that way.
func TestAgentsStayOutside(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Work", "blank").Info
	c := f.agentFor(releasing, "")
	const why = "Agent 只能添加公网地址，内网地址请在面板中添加"
	inside := f.upstream.URL + "/sub2"
	for tool, in := range map[string]args{
		"mio_save_source":   {"name": "机场", "url": inside},
		"mio_save_rule_set": {"name": "广告", "url": f.upstream.URL + "/ads.txt"},
	} {
		if got := c.refused(tool, in); got != why {
			t.Errorf("%s: got %q, want %q", tool, got, why)
		}
	}
	edit := []args{{"old_text": "proxy-providers: {}", "new_text": "proxy-providers:\n  机场: {type: http, url: '" + inside + "'}"}}
	if got, want := c.refused("mio_edit_draft", args{"profile": "Work", "revision": p.DraftRev, "tidy": true, "edits": edit}), "来源“机场”："+why; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := c.refused("mio_create_profile", args{"name": "新的", "yaml": "proxy-providers:\n  机场: {type: http, url: '" + inside + "'}\n"}), "来源“机场”："+why; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if sources, sets := f.held(); sources+sets != 0 {
		t.Errorf("left %d sources and %d rule sets", sources, sets)
	}

	// What someone added in the panel stays theirs, unless the agent changes
	// where it is from, and the other way around.
	outside := func(ref string) bool {
		t.Helper()
		id, _ := source.IDOf(ref)
		src, err := f.library.Sources.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return src.Spec.Outside
	}
	mine := f.source(&v1.SourceSpec{Name: "内网", Kind: subscription, Url: inside})
	ref := source.Ref(mine.Id)
	if answer[saidEntry](c, "mio_save_source", args{"ref": ref, "name": "内网机场"}); outside(ref) {
		t.Error("a new name made it the agent's")
	}
	if got := c.refused("mio_save_source", args{"ref": ref, "url": f.upstream.URL + "/quiet"}); got != why {
		t.Errorf("got %q, want %q", got, why)
	}
	if answer[saidEntry](c, "mio_save_source", args{"ref": ref, "url": publicName + "/quiet"}); !outside(ref) {
		t.Error("the agent's address may lead inside")
	}
	if answer[saidEntry](c, "mio_save_source", args{"ref": ref, "name": "机场"}); !outside(ref) {
		t.Error("a new name let it inside")
	}
	src := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources[0]
	src.Spec.Name = "机场二"
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: src.Spec}).Source
	if !outside(ref) {
		t.Error("the panel gave it a new name, and that let it inside")
	}
	src.Spec.Url = inside
	if call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: src.Spec}); outside(ref) {
		t.Error("the panel's address is not the panel's")
	}

	// Whoever looks at what the agent added sees the copy there is. Another
	// download would be one that may lead inside.
	set := answer[saidEntry](c, "mio_save_rule_set", args{"name": "广告", "url": publicName + "/ads.txt"})
	added := answer[saidEntry](c, "mio_save_source", args{"name": "公网", "url": publicName + "/sub2"}).Ref
	for _, src = range call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources {
		if source.Ref(src.Id) == added {
			break
		}
	}
	hits := f.hits.Load()
	if got := answer[saidEntry](c, "mio_get_library_entry", args{"ref": set.Ref}); got.Matches != 2 {
		t.Errorf("the agent sees %+v", got)
	}
	if got := answer[saidEntry](c, "mio_get_library_entry", args{"ref": source.Ref(src.Id)}); got.Matches != 2 {
		t.Errorf("the agent sees %+v", got)
	}
	if got := call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: src.Id, Spec: src.Spec}); len(got.Nodes) != 2 {
		t.Errorf("the panel sees %v", got)
	}
	ads := call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets[0]
	if got := call(f, f.PreviewRuleSet, &v1.PreviewRuleSetRequest{Id: ads.Id, Spec: ads.Spec}); got.Matched != 2 {
		t.Errorf("the panel sees %v", got)
	}
	if again := f.hits.Load() - hits; again != 0 {
		t.Errorf("%d more downloads to look at it", again)
	}
}

func TestAgentWrites(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank")
	id := p.Info.Id
	c := f.agentFor(releasing, "")
	const text = "mixed-port: 7821\nrules:\n  - MATCH,DIRECT\n"
	write := func(rev int64, yaml string) args { return args{"revision": rev, "yaml": yaml} }
	c.refused("mio_save_draft", write(p.Info.DraftRev, "rules: [\n"))
	for _, in := range []args{{"revision": p.Info.DraftRev}, {"revision": p.Info.DraftRev, "yaml": text, "version": 1}} {
		if got, want := c.refused("mio_save_draft", in), "请在 yaml 和 version 中填写一项"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	// A dry run finds mistakes, and leaves everything as it is.
	bad := answer[saidReport](c, "mio_save_draft", args{"revision": p.Info.DraftRev, "dry_run": true, "yaml": "rules:\n  - DOMAIN,a.com,Nowhere\n  - MATCH,Nobody\n"})
	if bad.Saved || bad.Errors != 2 || len(bad.Issues) != 2 || bad.Issues[1].Line != 3 || bad.Issues[1].Place != "rules[1]" || bad.Revision != p.Info.DraftRev {
		t.Errorf("mistakes: %+v", bad)
	}
	// The Geo databases cannot be had here, which is no fault of the text.
	geo := answer[saidReport](c, "mio_save_draft", args{"revision": p.Info.DraftRev, "dry_run": true, "yaml": "rules:\n  - GEOIP,cn,DIRECT\n  - MATCH,DIRECT\n"})
	if geo.Errors != 0 || len(geo.Issues) != 1 || geo.Issues[0].Place != "rules[0]" || !strings.HasPrefix(geo.Issues[0].Message, "GEO 数据库 mmdb 下载失败：") {
		t.Errorf("without a database: %+v", geo)
	}
	if f.profile(id).Draft != p.Draft {
		t.Error("a dry run changed the draft")
	}

	saved := answer[saidReport](c, "mio_save_draft", write(p.Info.DraftRev, text))
	if !saved.Saved || saved.Revision != p.Info.DraftRev+1 || saved.Members != nil {
		t.Fatalf("save: %+v", saved)
	}
	const conflict = "草稿已被修改，现在的 revision 是 2，请重新读取后再继续"
	for tool, in := range map[string]args{"mio_save_draft": write(1, text), "mio_publish": {"revision": 1}, "mio_edit_draft": {"revision": 1, "tidy": true}} {
		if got := c.refused(tool, in); got != conflict {
			t.Errorf("%s: got %q, want %q", tool, got, conflict)
		}
	}
	if got := f.profile(id); got.Info.Published != nil || got.Draft != text {
		t.Fatal("save published or changed the draft")
	}
	v := answer[saidVersion](c, "mio_publish", args{"revision": saved.Revision, "note": "approved"})
	if v.Version != 1 || v.Profile != "Draft" || v.Note != "approved" || v.Devices != 0 {
		t.Fatalf("publish: %+v", v)
	}
	if at, err := time.Parse(time.RFC3339, v.Published); err != nil || time.Since(at) > time.Minute {
		t.Errorf("published at %q: %v", v.Published, err)
	}
	if got, want := c.refused("mio_publish", args{"revision": saved.Revision}), "草稿和第 1 版相同，不需要发布"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if head, got := c.config(args{"version": 1}); got != text || head.Version != 1 || head.Revision != 0 {
		t.Errorf("published body: %+v\n%s", head, got)
	}

	// The panel can save a draft with errors. An agent is told where they are.
	draft := f.draft(id, saved.Revision, "rules:\n  - DOMAIN,a.com,Nowhere\n  - MATCH,DIRECT\n")
	if got, want := c.refused("mio_publish", args{"revision": draft.Rev}), "配置有 1 个错误，未发布\n- 第 2 行：出口“Nowhere”不存在"; got != want {
		t.Errorf("refused with %q, want %q", got, want)
	}
	// A version comes back as it was.
	back := answer[saidReport](c, "mio_save_draft", args{"revision": draft.Rev, "version": 1})
	if !back.Saved || back.Revision != draft.Rev+1 || f.profile(id).Draft != text {
		t.Errorf("restored: %+v", back)
	}
	if got, want := c.refused("mio_save_draft", args{"revision": back.Revision, "version": 7}), "配置“Draft”没有第 7 版，最新发布的是第 1 版"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAgentReads(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("Work", `proxies:
  - {name: 東京, type: http, server: server.example.org, port: 8080}
  - {name: 香港, type: ss, server: hk.example.org, port: 8080, cipher: aes-128-gcm, password: x, udp: true}
proxy-groups:
  - {name: Proxy, type: select, include-all: true, proxies: [Auto, DIRECT]}
  - {name: Auto, type: url-test, include-all: true, filter: 香港}
rules:
  - MATCH,Proxy
`)
	f.publish(p.Info.Id, p.Info.DraftRev)
	draft := f.draft(p.Info.Id, p.Info.DraftRev, "rules:\n  - MATCH,DIRECT\n")
	f.publish(p.Info.Id, draft.Rev)
	c := f.agentFor(reading, p.Info.Id)
	if guide := c.call("mio_config_guide", nil); !strings.Contains(textOf(guide.Content[0]), "\n## 规则\n") || guide.StructuredContent != nil {
		t.Errorf("guide: %.100s", textOf(guide.Content[0]))
	}
	versions := answer[struct{ Versions []saidVersion }](c, "mio_list_versions", nil).Versions
	if len(versions) != 2 || versions[0].Version != 2 {
		t.Errorf("versions: %+v", versions)
	}
	if _, first := c.config(args{"version": 1}); first != p.Draft {
		t.Error("incorrect historical version")
	}
	if _, second := c.config(args{"version": 2}); second != "rules:\n  - MATCH,DIRECT\n" {
		t.Error("incorrect latest version")
	}
	rev := f.draft(p.Info.Id, draft.Rev, p.Draft).Rev
	if r := answer[saidReport](c, "mio_inspect", nil); r.Nodes != 2 || r.Groups != 2 || r.Errors != 0 || r.Revision != rev || r.Version != 0 || r.Profile != "Work" {
		t.Errorf("draft: %+v", r)
	}
	if r := answer[saidReport](c, "mio_inspect", args{"version": 1}); r.Nodes != 2 || r.Version != 1 || r.Revision != 0 {
		t.Errorf("version 1: %+v", r)
	}
	if r := answer[saidReport](c, "mio_inspect", args{"version": 2}); r.Nodes != 0 || r.Version != 2 {
		t.Errorf("version 2: %+v", r)
	}

	if list := answer[saidNodes](c, "mio_list_nodes", args{"query": "香港", "limit": 1}); list.Total != 1 || len(list.Nodes) != 1 || list.Nodes[0].Name != "香港" ||
		!list.Nodes[0].UDP || list.Nodes[0].Type != "ss" || list.Nodes[0].Source != "Work" {
		t.Errorf("search: %+v", list)
	}
	if list := answer[saidNodes](c, "mio_list_nodes", args{"group": "Proxy", "offset": 1}); list.Total != 2 || len(list.Nodes) != 1 || list.Nodes[0].Name != "香港" ||
		!slices.Equal(list.Others, []string{"Auto", "DIRECT"}) {
		t.Errorf("members: %+v", list)
	}
	if list := answer[saidNodes](c, "mio_list_nodes", args{"group": "Auto", "source": "Work"}); list.Total != 1 || list.Others != nil {
		t.Errorf("members from a source: %+v", list)
	}
	for want, in := range map[string]args{"没有策略组“None”": {"group": "None"}, "proxy-providers 中没有“None”": {"source": "None"}, "limit 应为 1 到 500": {"limit": 501}} {
		if got := c.refused("mio_list_nodes", in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	c.refused("mio_save_draft", args{"yaml": "rules: []", "revision": rev})
}

// A long config comes in parts, and lines are found by what is in them.
func TestAgentReadsLongConfigs(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Work", "blank").Info
	text := "mixed-port: 7890\nrules:\n" + strings.Repeat("  - DOMAIN,example.com,DIRECT\n", 1200) + "  - MATCH,REJECT\n"
	f.draft(p.Id, p.DraftRev, text)
	c := f.agentFor(reading, "")
	head, first := c.config(nil)
	if head.Lines != 1203 || head.From != 1 || head.To != 500 || head.Sections["rules"] != 2 || strings.Count(first, "\n") != 500 {
		t.Errorf("first part: %+v, %d lines", head, strings.Count(first, "\n"))
	}
	all := first
	for head.To < head.Lines {
		var part string
		head, part = c.config(args{"offset": head.To + 1})
		all += part
	}
	if all != text {
		t.Errorf("%d bytes in parts, want %d", len(all), len(text))
	}
	if head, found := c.config(args{"search": "match"}); head.Matches != 1 || head.Shown != 1 || found != "1203:   - MATCH,REJECT\n" {
		t.Errorf("found %+v: %q", head, found)
	}
	if head, found := c.config(args{"search": "example", "offset": 100, "limit": 2}); head.Matches != 1200 || head.Shown != 2 || !strings.HasPrefix(found, "100: ") {
		t.Errorf("found %+v: %q", head, found)
	}
	for want, in := range map[string]args{"配置只有 1203 行": {"offset": 1204}, "limit 应为 1 到 2000": {"limit": 2001}} {
		if got := c.refused("mio_get_config", in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// Lines can be long.
	f.draft(p.Id, p.DraftRev+1, "rules:\n"+strings.Repeat("  - DOMAIN,example.com,DIRECT # "+strings.Repeat("x", 10_000)+"\n", 20))
	if head, part := c.config(nil); head.To >= head.Lines || len(part) > 64<<10 || len(part) < 50_000 {
		t.Errorf("%d bytes: %+v", len(part), head)
	}
}

func TestAgentEdits(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank")
	text := `# 家里的配置
rules:
  - name: 工作
    rules:
      - DOMAIN-SUFFIX,example.org,Proxy # 公司
      - rule: DOMAIN,old.example.net,DIRECT
        disabled: true
  - PROCESS-NAME,curl,DIRECT
  - MATCH,Proxy
proxy-groups:
  - {name: Proxy, type: select, proxies: [DIRECT, REJECT]}
`
	draft := f.draft(p.Info.Id, p.Info.DraftRev, text)
	c := f.agentFor(drafting, p.Info.Id)
	edit := func(rev int64, pairs ...string) args {
		var edits []args
		for i := 0; i < len(pairs); i += 2 {
			edits = append(edits, args{"old_text": pairs[i], "new_text": pairs[i+1]})
		}
		return args{"revision": rev, "edits": edits}
	}
	for want, in := range map[string]args{
		"第 2 处替换在草稿中找不到原文":              edit(draft.Rev, "PROCESS-NAME", "PROCESS-PATH", "no such text", ""),
		"第 1 处替换的原文出现了 3 次（第 6、8、11 行）": edit(draft.Rev, "DIRECT", "REJECT"),
		"第 5 行：出口“Nowhere”不存在":          edit(draft.Rev, "example.org,Proxy", "example.org,Nowhere"),
		"第 8 行：未知规则类型 PROCESS":          edit(draft.Rev, "PROCESS-NAME", "PROCESS"),
		"草稿已被修改":                        edit(draft.Rev-1, "PROCESS-NAME", "PROCESS-PATH"),
	} {
		if got := c.refused("mio_edit_draft", in); !strings.Contains(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	for _, n := range []int{0, 101} {
		in := edit(draft.Rev, slices.Repeat([]string{"curl", "curl"}, n)...)
		if got, want := c.refused("mio_edit_draft", in), "请提供 1 到 100 处替换"; got != want {
			t.Errorf("%d edits: %q, want %q", n, got, want)
		}
	}
	try := edit(draft.Rev, "example.org,Proxy", "example.org,Nowhere")
	try["dry_run"] = true
	if tried := answer[saidReport](c, "mio_edit_draft", try); tried.Saved || tried.Errors != 1 || tried.Issues[0].Line != 5 {
		t.Errorf("dry run: %+v", tried)
	}
	saved := answer[saidReport](c, "mio_edit_draft", edit(draft.Rev, "example.org", "example.com", "  - PROCESS-NAME,curl,DIRECT\n", ""))
	want := strings.Replace(strings.Replace(text, "example.org", "example.com", 1), "  - PROCESS-NAME,curl,DIRECT\n", "", 1)
	if got := f.profile(p.Info.Id); got.Draft != want || got.Info.DraftRev != saved.Revision || saved.Revision != draft.Rev+1 || saved.Rules != 2 {
		t.Errorf("saved %+v:\n%s", saved, got.Draft)
	}

	// The answer names the rule for those who may read it.
	in := args{"destination": "www.example.com"}
	if d := answer[saidDecision](c, "mio_resolve", in); d.Line != 5 || d.RuleGroup != "工作" || d.Rule != "DOMAIN-SUFFIX,example.com,Proxy" || !slices.Equal(d.Path, []string{"Proxy", "DIRECT"}) {
		t.Errorf("decision: %+v", d)
	}
	if d := answer[saidDecision](f.agentFor(inspecting, p.Info.Id), "mio_resolve", in); d.Line != 5 || d.RuleGroup != "" || d.Rule != "" || d.Path != nil {
		t.Errorf("decision without access to the text: %+v", d)
	}
}

func TestAgentResolves(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("Work", `hosts: {alias.example: git.corp.example, home.example: 192.168.1.2}
sub-rules:
  office:
    - DOMAIN-SUFFIX,other.example,REJECT
    - DOMAIN-SUFFIX,corp.example,DIRECT
proxies:
  - {name: 节点, type: http, server: a.example, port: 80}
proxy-groups:
  - {name: 空的, type: select, include-all: true, filter: 没有}
rules:
  - SUB-RULE,(NETWORK,tcp),office
  - DOMAIN,process.example,REJECT
  - PROCESS-NAME,curl,REJECT
  - DOMAIN,udp.example,节点
  - DOMAIN,empty.example,空的
`)
	c := f.agentFor(reading, p.Info.Id)
	resolve := func(destination, network string) saidDecision {
		t.Helper()
		return answer[saidDecision](c, "mio_resolve", args{"destination": destination, "network": network})
	}
	if d := resolve("git.corp.example", "tcp"); d.SubRules != "office" || d.Line != 5 || d.Rule != "DOMAIN-SUFFIX,corp.example,DIRECT" || d.Outbound != "DIRECT" || !d.Matched {
		t.Errorf("in sub-rules: %+v", d)
	}
	if d := resolve("alias.example", "tcp"); d.Host != "git.corp.example" || d.Outbound != "DIRECT" || !d.Matched {
		t.Errorf("by another name: %+v", d)
	}
	if d := resolve("home.example", "tcp"); !slices.Equal(d.Addresses, []string{"192.168.1.2"}) {
		t.Errorf("with an address: %+v", d)
	}
	// Without a rule, it goes out directly, unless one of those fits that only
	// the device can tell of.
	if d := resolve("www.example", "tcp"); d.Matched || d.Outbound != "DIRECT" || d.Rule != "" || d.Undecided != 1 || len(d.UndecidedRules) != 1 || d.UndecidedRules[0].Rule != "PROCESS-NAME,curl,REJECT" {
		t.Errorf("without a rule: %+v", d)
	}
	if d := resolve("udp.example", "udp"); d.Matched || d.Outbound != "DIRECT" || len(d.SkippedRules) != 1 || d.SkippedRules[0].Reason != "“节点”不支持 UDP" {
		t.Errorf("over UDP: %+v", d)
	}
	if d := resolve("empty.example", "tcp"); d.Outbound != "空的" || !slices.Equal(d.Path, []string{"空的", "DIRECT"}) {
		t.Errorf("to an empty group: %+v", d)
	}
	c.refused("mio_resolve", args{"destination": "www.example", "network": "icmp"})

	rev := p.Info.DraftRev
	for mode, outbound := range map[string]string{"direct": "DIRECT", "global": "GLOBAL"} {
		rev = f.draft(p.Info.Id, rev, "mode: "+mode+"\nrules:\n  - MATCH,REJECT\n").Rev
		if d := resolve("www.example", "tcp"); d.Matched || d.Outbound != outbound || d.Mode != mode {
			t.Errorf("mode %s: %+v", mode, d)
		}
	}
}

// What an agent knows of Clash configs has its nodes and rule sets in it. Mio
// moves them to the library when asked to.
func TestAgentTidies(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-groups:\n  - {name: P, type: select, include-all: true, proxies: [DIRECT]}\nrules:\n  - MATCH,P\n")
	c := f.agentFor(drafting, p.Id)
	edit := func(tidy bool, pairs ...string) args {
		in := args{"revision": draft.Rev, "tidy": tidy}
		var edits []args
		for i := 0; i < len(pairs); i += 2 {
			edits = append(edits, args{"old_text": pairs[i], "new_text": pairs[i+1]})
		}
		if len(edits) > 0 {
			in["edits"] = edits
		}
		return in
	}
	const more = "rule-providers:\n  广告: {type: inline, behavior: domain, payload: [+.ads.test]}\nproxies:\n  - {name: 甲, type: http, server: a.test, port: 80}\n  - trojan://secret@b.test:443#乙\n" +
		"proxy-groups:"
	pairs := []string{"proxy-groups:", more, "  - MATCH,P", "  - RULE-SET,广告,REJECT\n  - MATCH,P"}
	if got := c.refused("mio_edit_draft", edit(false, pairs...)); !strings.Contains(got, "请先移到规则库") || !strings.HasSuffix(got, "写在配置里的节点和规则集可以自动移到节点库和规则库：保存草稿时将 tidy 设为 true") {
		t.Errorf("not told what to do: %q", got)
	}
	// Mistakes come first, and leave the library as it is.
	if got, want := c.refused("mio_edit_draft", edit(true, append(pairs, "RULE-SET,广告,REJECT", "RULE-SET,广告,Nobody")...)),
		"配置有 1 个错误，未保存\n- 第 9 行：出口“Nobody”不存在"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// Those with the nodes of a subscription show once it has been downloaded.
	late := []string{"proxy-groups:", "proxy-providers:\n  机场: {type: http, url: '" + publicName + "/quiet'}\n" + more,
		"  - MATCH,P", "  - RULE-SET,广告,REJECT\n  - DOMAIN,x.test,HK 99\n  - MATCH,P"}
	if got := c.refused("mio_edit_draft", edit(true, late...)); !strings.HasPrefix(got, "配置有 1 个错误，未保存") || !strings.HasSuffix(got, "出口“HK 99”不存在") {
		t.Errorf("a node the subscription does not have: %q", got)
	}
	if sources, sets := f.held(); sources+sets != 0 {
		t.Errorf("a refused draft left %d sources and %d rule sets", sources, sets)
	}
	// A dry run says what would become of it, and leaves nothing.
	try := edit(true, pairs...)
	try["dry_run"] = true
	r := answer[saidReport](c, "mio_edit_draft", try)
	if r.Saved || r.Revision != draft.Rev || r.Errors != 0 || r.Nodes != 2 || r.Tidied == nil ||
		!slices.Equal(r.Tidied.Sources, []saidMove{{Name: "家里", New: true}}) || !slices.Equal(r.Tidied.RuleSets, []saidMove{{Name: "广告", New: true}}) {
		t.Errorf("tried: %+v %+v", r, r.Tidied)
	}
	try = edit(true, append(pairs, "RULE-SET,广告,REJECT", "RULE-SET,广告,Nobody")...)
	try["dry_run"] = true
	if r := answer[saidReport](c, "mio_edit_draft", try); r.Saved || r.Errors != 1 || r.Issues[0].Message != "出口“Nobody”不存在" {
		t.Errorf("tried with a mistake: %+v", r)
	}
	if sources, sets := f.held(); sources+sets != 0 {
		t.Errorf("a dry run left %d sources and %d rule sets", sources, sets)
	}
	r = answer[saidReport](c, "mio_edit_draft", edit(true, pairs...))
	if r.Errors != 0 || r.Nodes != 2 || r.Tidied == nil || len(r.Tidied.Sources) != 1 || len(r.Tidied.RuleSets) != 1 || r.Tidied.Removed != nil {
		t.Fatalf("tidied: %+v %+v", r, r.Tidied)
	}
	for _, m := range []saidMove{r.Tidied.Sources[0], r.Tidied.RuleSets[0]} {
		if e := answer[saidEntry](c, "mio_get_library_entry", args{"ref": m.Ref}); e.Name != m.Name || !m.New {
			t.Errorf("%+v is %+v", m, e)
		}
	}
	_, text := c.config(nil)
	if sources, sets := f.held(); sources != 1 || sets != 1 || strings.Contains(text, "a.test") || strings.Contains(text, "b.test") || strings.Contains(text, "ads.test") {
		t.Errorf("%d sources, %d rule sets, draft:\n%s", sources, sets, text)
	}
	if own := answer[saidLibrary](c, "mio_list_library", nil); len(own.Sources) != 1 || len(own.RuleSets) != 1 {
		t.Errorf("the profile's key sees %+v", own)
	}
	in := args{"destination": "x.ads.test"}
	if d := answer[saidDecision](c, "mio_resolve", in); d.Outbound != "REJECT" || d.Entry != "DOMAIN-SUFFIX,ads.test" {
		t.Errorf("decision: %+v", d)
	}
	if d := answer[saidDecision](f.agentFor(inspecting, p.Id), "mio_resolve", in); d.Outbound != "REJECT" || d.Entry != "" {
		t.Errorf("decision without access to the text: %+v", d)
	}

	// What someone pasted in the panel is put right with nothing else to
	// change. There is nothing left to do the next time.
	draft = f.draft(p.Id, r.Revision, "geox-url: {asn: 'https://geo.example/asn.mmdb'}\n"+text)
	if ins := answer[saidReport](c, "mio_inspect", nil); ins.Errors != 1 || ins.Issues[0].Fix != "保存草稿时将 tidy 设为 true" {
		t.Errorf("inspection: %+v", ins)
	}
	r = answer[saidReport](c, "mio_edit_draft", edit(true))
	if r.Errors != 0 || r.Tidied == nil || !slices.Equal(r.Tidied.Removed, []string{"geox-url"}) || r.Tidied.Sources != nil {
		t.Errorf("tidied: %+v %+v", r, r.Tidied)
	}
	draft.Rev = r.Revision
	if r = answer[saidReport](c, "mio_edit_draft", edit(true)); r.Tidied != nil {
		t.Errorf("tidied again: %+v", r.Tidied)
	}
}

// A name that is in many places is changed in one step.
func TestAgentReplacesAll(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-groups:\n  - {name: Old, type: select, proxies: [DIRECT]}\n  - {name: P, type: select, proxies: [Old]}\nrules:\n  - DOMAIN,a.com,Old\n  - MATCH,P\n")
	c := f.agentFor(drafting, p.Id)
	edit := func(edits ...args) args { return args{"revision": draft.Rev, "edits": edits} }
	if got := c.refused("mio_edit_draft", edit(args{"old_text": "Old", "new_text": "New"})); !strings.Contains(got, "replace_all") {
		t.Errorf("refused with %q", got)
	}
	grow := args{"old_text": "Old", "new_text": strings.Repeat("Old", 1000), "replace_all": true}
	if got := c.refused("mio_edit_draft", edit(grow, grow, grow)); !strings.Contains(got, "第 2 处替换后配置超过 8 MB") {
		t.Errorf("refused with %q", got)
	}
	answer[saidReport](c, "mio_edit_draft", edit(args{"old_text": "Old", "new_text": "New", "replace_all": true}))
	want := "proxy-groups:\n  - {name: New, type: select, proxies: [DIRECT]}\n  - {name: P, type: select, proxies: [New]}\nrules:\n  - DOMAIN,a.com,New\n  - MATCH,P\n"
	if _, got := c.config(nil); got != want {
		t.Errorf("got\n%s", got)
	}
}

// The panel can leave a draft with errors. An agent puts it right in as many
// steps as it takes, and adds none.
func TestAgentRepairs(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "rules:\n  - DOMAIN,a.com,Gone\n  - DOMAIN,b.com,Gone\n  - DOMAIN,c.com,Lost\n  - MATCH,DIRECT\n")
	c := f.agentFor(drafting, p.Id)
	edit := func(from, to string) args {
		return args{"revision": draft.Rev, "edits": []args{{"old_text": from, "new_text": to}}}
	}
	for _, tc := range []struct{ from, to, want string }{
		{"  - MATCH,DIRECT", "  - DOMAIN,d.com,Gone\n  - DOMAIN,e.com,Nobody", "配置有 2 个错误，未保存\n- 第 5 行：出口“Gone”不存在\n- 第 6 行：出口“Nobody”不存在"},
		{"rules:", "rules: [", "配置有 1 个错误，未保存\n- "},
	} {
		if got := c.refused("mio_edit_draft", edit(tc.from, tc.to)); !strings.HasPrefix(got, tc.want) {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	// The others move up in the list, which makes none of them new.
	for i, step := range []struct{ from, to string }{{"  - DOMAIN,a.com,Gone\n", ""}, {"b.com,Gone", "b.com,DIRECT"}, {"c.com,Lost", "c.com,DIRECT"}} {
		r := answer[saidReport](c, "mio_edit_draft", edit(step.from, step.to))
		if draft.Rev++; r.Errors != 2-i || r.Revision != draft.Rev {
			t.Errorf("step %d: %+v", i, r)
		}
	}

	// Nor does one become new that says how many there are, or on which line.
	draft = f.draft(p.Id, draft.Rev, "mode: rule\nmode: rule\nproxies:\n  - {name: a, type: direct}\n  - {name: b, type: direct}\n  - {name: c, type: direct}\nrules:\n  - MATCH,DIRECT\n")
	for i, step := range []struct{ from, to string }{
		{"mode: rule\nmode", "# 模式\nmode: rule\nmode"}, {"  - {name: b, type: direct}\n", ""},
		{"proxies:\n  - {name: a, type: direct}\n  - {name: c, type: direct}\n", ""}, {"mode: rule\nmode", "mode"},
	} {
		r := answer[saidReport](c, "mio_edit_draft", edit(step.from, step.to))
		if draft.Rev++; r.Errors != []int{2, 2, 1, 0}[i] {
			t.Errorf("step %d: %+v", i, r)
		}
	}
}

func TestAgentInspectionOmitsWhatIsInTheConfig(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Work", "blank")
	f.draft(p.Info.Id, p.Info.DraftRev, "rules:\n  - MATCH,PrivateLabel\n")
	if r := answer[saidReport](f.agentFor(inspecting, p.Info.Id), "mio_inspect", nil); r.Errors == 0 || r.Issues != nil || r.Members != nil {
		t.Errorf("without access to the text: %+v", r)
	}
	if r := answer[saidReport](f.agentFor(reading, p.Info.Id), "mio_inspect", nil); r.Errors == 0 || len(r.Issues) == 0 || r.Issues[0].Line != 2 || r.Issues[0].Place != "rules[0]" {
		t.Errorf("with access to the text: %+v", r)
	}
}

// From nothing to a device that gets a config, without the panel.
func TestAgentSetsUpEverything(t *testing.T) {
	f := newFixture(t)
	f.login()
	c := f.agentFor(releasing, "")
	if got, want := c.refused("mio_inspect", nil), "还没有配置"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	airport := answer[saidEntry](c, "mio_save_source", args{"name": "机场", "url": publicName + "/sub2"})
	made := answer[saidReport](c, "mio_create_profile", args{"name": "家里", "template": "blank", "sources": []string{airport.Ref}})
	if made.Profile != "家里" || made.Nodes != 2 || made.Errors != 0 || made.Revision != 1 || len(made.Members) != 1 || made.Members[0].Count != 2 {
		t.Errorf("profile: %+v", made)
	}
	phone := answer[saidDevice](c, "mio_save_device", args{"name": "手机"})
	if phone.Name != "手机" || phone.Profile != "家里" || !strings.HasPrefix(phone.URL, f.srv.URL+"/sub/") {
		t.Fatalf("device: %+v", phone)
	}
	if resp, body := f.get(strings.TrimPrefix(phone.URL, f.srv.URL)); resp.StatusCode != http.StatusOK || !strings.Contains(body, "HK 01") {
		t.Errorf("the device got %d:\n%s", resp.StatusCode, body)
	}
	list := answer[struct{ Devices []saidDevice }](c, "mio_list_devices", nil).Devices
	if len(list) != 1 || list[0].URL != phone.URL || list[0].Client == "" || list[0].Error != "" {
		t.Errorf("devices: %+v", list)
	}
	if p := answer[saidProfiles](c, "mio_list_profiles", nil).Profiles[0]; p.Published != 1 || p.Devices != 1 || p.Pending || p.Errors+p.Warnings != 0 {
		t.Errorf("profile: %+v", p)
	}

	copied := answer[saidReport](c, "mio_create_profile", args{"name": "公司", "copy_from": "家里"})
	if copied.Nodes != 2 || copied.Profile != "公司" {
		t.Errorf("copy: %+v", copied)
	}
	written := answer[saidReport](c, "mio_create_profile", args{"name": "旅行", "yaml": "proxies:\n  - trojan://secret@a.example:443#甲\nproxy-groups:\n  - {name: P, type: select, include-all: true}\nrules:\n  - MATCH,P\n"})
	if written.Nodes != 1 || written.Errors != 0 {
		t.Errorf("from YAML: %+v", written)
	}
	for want, in := range map[string]args{
		"请在 template、yaml 和 copy_from 中填写一项": {"name": "都没有"},
		"sources 只能和 template 一起使用":          {"name": "来源", "copy_from": "家里", "sources": []string{airport.Ref}},
		"已有同名的配置":                            {"name": "家里", "template": "blank"},
		"没有配置“没有”，或者这个密钥不能访问它。可以访问的配置有：“家里”、“公司”、“旅行”": {"name": "复制", "copy_from": "没有"},
	} {
		if got := c.refused("mio_create_profile", in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// A draft that cannot be published is of no use to a device.
	f.draft(f.profileNamed("旅行").Id, 1, "rules:\n  - MATCH,Nobody\n")
	if got, want := c.refused("mio_save_device", args{"profile": "旅行", "name": "平板"}), "配置有 1 个错误，未发布\n- 第 2 行：出口“Nobody”不存在"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if only := answer[struct{ Devices []saidDevice }](c, "mio_list_devices", args{"profile": "公司"}).Devices; len(only) != 0 {
		t.Errorf("devices of another profile: %+v", only)
	}
}

// Devices and profiles are changed and deleted as well, but for what a device
// still gets.
func TestAgentClearsUp(t *testing.T) {
	f := newFixture(t)
	f.login()
	c := f.agentFor(releasing, "")
	home, work := f.template("家里", "blank").Info, f.template("公司", "blank").Info
	for _, name := range []string{"手机", "平板", "平板"} {
		answer[saidDevice](c, "mio_save_device", args{"name": name, "profile": "家里"})
	}
	devices := func(of string) (names []string) {
		t.Helper()
		for _, d := range answer[struct{ Devices []saidDevice }](c, "mio_list_devices", args{"profile": of}).Devices {
			names = append(names, d.Name)
		}
		return names
	}
	was := answer[struct{ Devices []saidDevice }](c, "mio_list_devices", nil).Devices[0]
	moved := answer[saidDevice](c, "mio_save_device", args{"device": "手机", "name": "新手机", "profile": "公司"})
	if moved.ID != was.ID || moved.Name != "新手机" || moved.Profile != "公司" || moved.URL != was.URL {
		t.Errorf("moved: %+v, was %+v", moved, was)
	}
	other := answer[saidDevice](c, "mio_save_device", args{"device": was.ID, "new_url": true})
	if other.ID != was.ID || other.Name != "新手机" || other.Profile != "公司" || other.URL == was.URL {
		t.Errorf("at another address: %+v, was %+v", other, was)
	}
	for url, status := range map[string]int{was.URL: http.StatusNotFound, other.URL: http.StatusOK} {
		if resp, _ := f.get(strings.TrimPrefix(url, f.srv.URL)); resp.StatusCode != status {
			t.Errorf("%s: status %d, want %d", url, resp.StatusCode, status)
		}
	}
	for want, in := range map[string]args{
		"没有找到设备“手机”，请用 mio_list_devices 查看":                {"device": "手机", "name": "旧手机"},
		"有 2 台设备叫“平板”，请改用 ID 指定其中一台，由 mio_list_devices 返回": {"device": "平板", "new_url": true},
		"没有要修改的内容": {"device": "新手机"},
		"请填写设备名称":  {"profile": "家里"},
	} {
		if got := c.refused("mio_save_device", in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// A key for a single profile has nothing to do with the devices of others.
	if got, want := f.agentFor(releasing, home.Id).refused("mio_delete_device", args{"device": other.ID}), "没有找到设备“"+other.ID+"”，请用 mio_list_devices 查看"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	if got, want := c.refused("mio_delete_profile", args{"profile": "公司"}), "有 1 台设备正在使用“公司”，请先用 mio_save_device 为它们换一份配置，或用 mio_delete_device 删除"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := answer[struct{ Deleted string }](c, "mio_delete_device", args{"device": "新手机"}).Deleted; got != "新手机" || len(devices("公司")) != 0 {
		t.Errorf("deleted %q, left %v", got, devices("公司"))
	}
	// What was published takes a key that can publish.
	editor := f.agentFor(drafting, "")
	if got, want := editor.refused("mio_delete_profile", args{"profile": "公司"}), "“公司”已经发布过，这个密钥不能发布，请用户在面板中删除"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	answer[saidReport](editor, "mio_create_profile", args{"name": "试试", "template": "blank"})
	if got := answer[struct{ Name string }](editor, "mio_rename_profile", args{"profile": "试试", "name": " 旅行 "}).Name; got != "旅行" || f.profileNamed("旅行").Name != "旅行" {
		t.Errorf("renamed to %q", got)
	}
	if got, want := editor.refused("mio_rename_profile", args{"profile": "旅行", "name": "公司"}), "已有同名的配置"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for session, name := range map[session]string{editor: "旅行", c: "公司"} {
		if got := answer[struct{ Deleted string }](session, "mio_delete_profile", args{"profile": name}).Deleted; got != name {
			t.Errorf("deleted %q, want %q", got, name)
		}
	}
	if got, want := c.refused("mio_delete_profile", args{"profile": ""}), "请用 profile 指定要删除的配置"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if left := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles; len(left) != 1 || left[0].Id != home.Id || work.Id == home.Id || !slices.Equal(devices("家里"), []string{"平板", "平板"}) {
		t.Errorf("left: %v", left)
	}
}

func (f *fixture) profileNamed(name string) *v1.ProfileInfo {
	f.t.Helper()
	list := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles
	i := slices.IndexFunc(list, func(p *v1.ProfileInfo) bool { return p.Name == name })
	if i < 0 {
		f.t.Fatalf("no profile %q", name)
	}
	return list[i]
}
