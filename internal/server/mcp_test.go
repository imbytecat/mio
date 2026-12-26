package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/source"
)

type mcpBearer string

func (b mcpBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(req)
}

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

func (f *fixture) agent(secret string) *mcp.ClientSession {
	f.t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	session, err := c.Connect(f.t.Context(), &mcp.StreamableClientTransport{
		Endpoint: f.srv.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true,
		HTTPClient: &http.Client{Transport: mcpBearer(secret), Timeout: 8 * time.Second},
	}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { session.Close() })
	return session
}

func useTool[T any](t *testing.T, c *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	reply, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if reply.IsError {
		t.Fatalf("%s returned tool error: %v", name, reply.Content)
	}
	body, err := json.Marshal(reply.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var result T
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func deniedTool(t *testing.T, c *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	reply, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error()
	}
	if !reply.IsError {
		t.Errorf("%s unexpectedly succeeded", name)
		return ""
	}
	return reply.Content[0].(*mcp.TextContent).Text
}

func TestToolsThatCrashAreAnswered(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "mio"}, nil)
	addTool(server, auth.MCPInspect, auth.MCPInspect, "broken", "", func(context.Context, auth.MCPKey, struct{}) (struct{}, error) { panic("broken") })
	anyone := func(context.Context, string, *http.Request) (*mcpauth.TokenInfo, error) {
		return &mcpauth.TokenInfo{Extra: map[string]any{"key": auth.MCPKey{Access: auth.MCPInspect}}}, nil
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(mcpauth.RequireBearerToken(anyone, &mcpauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(handler))
	defer srv.Close()
	f := &fixture{t: t, srv: srv}
	if got := deniedTool(t, f.agent("any"), "broken", nil); got != logs.ErrCrash.Error() {
		t.Errorf("answer: %s", got)
	}
}

func TestMCPAccess(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("Work", "mixed-port: 7890\nrules:\n  - DOMAIN-SUFFIX,example.org,REJECT\n  - MATCH,DIRECT\n")
	other := f.template("Private", "blank")
	for _, tc := range []struct {
		access v1.McpAccess
		tools  int
	}{
		{v1.McpAccess_MCP_ACCESS_INSPECT, 6},
		{v1.McpAccess_MCP_ACCESS_READ, 9},
		{v1.McpAccess_MCP_ACCESS_EDIT, 12},
		{v1.McpAccess_MCP_ACCESS_PUBLISH, 13},
	} {
		issued := f.issueKey(tc.access, p.Info.Id)
		c := f.agent(issued.Secret)
		list, err := c.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		names := mapSlice(list.Tools, func(tool *mcp.Tool) string { return tool.Name })
		if len(names) != tc.tools || slices.Contains(names, "mio_publish") != (tc.access == v1.McpAccess_MCP_ACCESS_PUBLISH) {
			t.Fatalf("tools for %v: %v", tc.access, names)
		}
		profiles := useTool[agentProfiles](t, c, "mio_list_profiles", map[string]any{})
		if len(profiles.Profiles) != 1 || profiles.Profiles[0].ID != p.Info.Id {
			t.Fatal("unexpected profile list")
		}
		result := useTool[agentDecision](t, c, "mio_resolve", map[string]any{"profile_id": p.Info.Id, "destination": "www.example.org"})
		if !result.Matched || result.Outbound != "REJECT" || result.RuleNumber != 1 {
			t.Errorf("decision: %+v", result)
		}
		deniedTool(t, c, "mio_resolve", map[string]any{"profile_id": other.Info.Id, "destination": "www.example.org"})
		deniedTool(t, c, "mio_get_config", map[string]any{"profile_id": other.Info.Id})
		deniedTool(t, c, "mio_save_draft", map[string]any{"profile_id": other.Info.Id, "yaml": "rules: [MATCH,DIRECT]", "expected_revision": 1})
		if tc.access == v1.McpAccess_MCP_ACCESS_INSPECT {
			deniedTool(t, c, "mio_get_config", map[string]any{"profile_id": p.Info.Id})
		} else {
			cfg := useTool[agentConfig](t, c, "mio_get_config", map[string]any{"profile_id": p.Info.Id})
			if cfg.YAML != p.Draft || cfg.Revision != p.Info.DraftRev {
				t.Fatalf("draft mismatch: %v", tc.access)
			}
		}
		if tc.access < v1.McpAccess_MCP_ACCESS_PUBLISH {
			deniedTool(t, c, "mio_publish", map[string]any{"profile_id": p.Info.Id, "expected_revision": 1})
		}
		for _, name := range []string{"mio_install_update", "mio_create_key", "mio_list_devices", "mio_change_password"} {
			deniedTool(t, c, name, map[string]any{})
		}
	}
}

// What a key may do is decided again below the tools, for every operation there
// is: a new one is nobody's until it is listed.
func TestAgentPolicy(t *testing.T) {
	granted := map[string]auth.MCPAccess{
		rpc.ProfileServiceListProfilesProcedure: auth.MCPInspect, rpc.ProfileServiceGetProfileProcedure: auth.MCPInspect,
		rpc.ProfileServiceListProblemsProcedure: auth.MCPInspect,
		rpc.ProfileServiceListVersionsProcedure: auth.MCPInspect, rpc.ConfigServiceListTargetsProcedure: auth.MCPInspect,
		rpc.ConfigServiceInspectProcedure: auth.MCPInspect, rpc.ConfigServiceResolveProcedure: auth.MCPInspect,
		rpc.ProfileServiceGetVersionProcedure: auth.MCPRead, rpc.ConfigServiceCompileProcedure: auth.MCPRead,
		rpc.SourceServiceListSourcesProcedure: auth.MCPRead, rpc.RuleSetServiceListRuleSetsProcedure: auth.MCPRead,
		rpc.ConfigServiceAdoptProcedure: auth.MCPEdit, rpc.ProfileServiceSaveDraftProcedure: auth.MCPEdit,
		rpc.ProfileServicePublishProcedure: auth.MCPPublish,
	}
	var procedures []string
	protoregistry.GlobalFiles.RangeFilesByPackage("mio.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				procedures = append(procedures, "/"+string(service.FullName())+"/"+string(service.Methods().Get(j).Name()))
			}
		}
		return true
	})
	for procedure := range granted {
		if !slices.Contains(procedures, procedure) {
			t.Errorf("%s is no operation", procedure)
		}
	}
	for access := range keyAccess {
		run := agentPolicy(access)(func(context.Context, connect.Spec, connect.ServerStream) error { return nil })
		for _, procedure := range procedures {
			minimum, listed := granted[procedure]
			err := run(t.Context(), connect.Spec{Procedure: procedure}, nil)
			if allowed := listed && access >= minimum; allowed != (err == nil) || err != nil && connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("%s with access %v: %v", procedure, access, err)
			}
		}
	}
}

// An agent gets one answer, so it waits for what Mio has never downloaded, and
// learns of what does not come.
func TestMCPWaitsForDownloads(t *testing.T) {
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
	c := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_PUBLISH, p.Id).Secret)
	if report := useTool[agentReport](t, c, "mio_inspect", map[string]any{"profile_id": p.Id}); report.Nodes != 2 || report.Errors != 0 {
		t.Errorf("inspection: %+v", report)
	}

	// The upstream of another source is down, which is no fault of the text.
	gone := f.source(&v1.SourceSpec{Name: "失效", Kind: subscription, Url: f.upstream.URL + "/gone"}).Id
	text = strings.Replace(text, "proxy-groups:", "  失效: {type: http, url: "+source.Ref(gone)+"}\nproxy-groups:", 1)
	const why = "来源「失效」下载失败：上游返回 HTTP 404"
	saved := useTool[agentReport](t, c, "mio_save_draft", map[string]any{"profile_id": p.Id, "yaml": text, "expected_revision": draft.Rev})
	if saved.Revision != draft.Rev+1 || saved.Errors != 1 || saved.Issues[0].Message != why {
		t.Errorf("saved: %+v", saved)
	}
	if list := useTool[agentNodes](t, c, "mio_list_nodes", map[string]any{"profile_id": p.Id}); list.Total != 2 || list.Nodes[0].Provider != "机场" ||
		!slices.Equal(list.Missing, []string{why}) {
		t.Errorf("nodes: %+v", list)
	}
	if got := deniedTool(t, c, "mio_publish", map[string]any{"profile_id": p.Id, "expected_revision": saved.Revision}); !strings.Contains(got, why) {
		t.Errorf("published: %q", got)
	}
}

// An agent can only refer to what the library has when it can see it, and
// one kept to a profile learns nothing of the rest.
func TestMCPLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	used := call(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: &v1.RuleSetSpec{
		Name: "广告", Kind: manualSet, Text: "+.ads.example.com\nads.example.net\n",
	}}).RuleSet
	call(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: &v1.RuleSetSpec{
		Name: "私有", Kind: manualSet, Text: "DOMAIN,internal.example.com\n",
	}})
	call(f, f.CreateSource, &v1.CreateSourceRequest{Spec: &v1.SourceSpec{
		Name: "自建", Kind: nodes, Nodes: "- {name: 甲, type: ss, server: secret.example.com, port: 8388, cipher: aes-128-gcm, password: hidden}\n",
	}})
	p := f.importProfile("Work", "rule-providers:\n  广告: {type: http, url: mio://rulesets/"+used.Id+"}\nrules:\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n")

	all := useTool[agentLibrary](t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_READ, "").Secret), "mio_list_library", map[string]any{})
	if len(all.Sources) != 1 || len(all.RuleSets) != 2 {
		t.Fatalf("library: %+v", all)
	}
	if s := all.Sources[0]; s.Name != "自建" || !strings.HasPrefix(s.URL, "mio://sources/") || s.Kind != "nodes" || s.Status != "local" || s.Count != 1 {
		t.Errorf("source: %+v", s)
	}
	if s := all.RuleSets[0]; s != (agentResource{"广告", "mio://rulesets/" + used.Id, "manual", agentResourceState{Status: "local", Count: 2}}) {
		t.Errorf("rule set: %+v", s)
	}
	raw, _ := json.Marshal(all)
	for _, secret := range []string{"secret.example.com", "hidden", "ads.example"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("tells %q", secret)
		}
	}

	// What it lists is what a draft can refer to.
	editor := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_EDIT, "").Secret)
	saved := useTool[agentReport](t, editor, "mio_edit_draft", map[string]any{
		"profile_id": p.Info.Id, "expected_revision": p.Info.DraftRev, "edits": []map[string]string{
			{"old_text": "rule-providers:\n", "new_text": "proxy-providers:\n  自建: {type: http, url: " + all.Sources[0].URL + "}\nrule-providers:\n"},
			{"old_text": "MATCH,DIRECT", "new_text": "MATCH,甲"},
		},
	})
	if saved.Errors != 0 || saved.Nodes != 1 {
		t.Errorf("draft with a source of the library: %+v", saved)
	}

	own := useTool[agentLibrary](t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_PUBLISH, f.template("Other", "blank").Info.Id).Secret), "mio_list_library", map[string]any{})
	if len(own.Sources) != 0 || len(own.RuleSets) != 0 {
		t.Errorf("another profile's key sees %+v", own)
	}
	own = useTool[agentLibrary](t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_READ, p.Info.Id).Secret), "mio_list_library", map[string]any{})
	if len(own.Sources) != 1 || len(own.RuleSets) != 1 || own.RuleSets[0].Name != "广告" {
		t.Errorf("the profile's key sees %+v", own)
	}
	deniedTool(t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, "").Secret), "mio_list_library", map[string]any{})
}

func TestMCPWrite(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank")
	id := p.Info.Id
	key := f.issueKey(v1.McpAccess_MCP_ACCESS_PUBLISH, "")
	c := f.agent(key.Secret)
	change := map[string]any{"profile_id": id, "expected_revision": p.Info.DraftRev, "yaml": "rules: [\n"}
	deniedTool(t, c, "mio_save_draft", change)
	change["yaml"] = "mixed-port: 7821\nrules:\n  - MATCH,DIRECT\n"
	report := useTool[agentReport](t, c, "mio_validate_draft", map[string]any{"profile_id": id, "yaml": change["yaml"]})
	if report.Errors != 0 || report.Revision != p.Info.DraftRev {
		t.Fatalf("validation: %+v", report)
	}
	saved := useTool[agentReport](t, c, "mio_save_draft", change)
	if saved.Revision != p.Info.DraftRev+1 {
		t.Fatalf("save: %+v", saved)
	}
	deniedTool(t, c, "mio_save_draft", change)
	deniedTool(t, c, "mio_publish", map[string]any{"profile_id": id, "expected_revision": p.Info.DraftRev})
	if got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: id}).Profile; got.Info.Published != nil || got.Draft != change["yaml"] {
		t.Fatal("save published or changed the draft")
	}
	pub := map[string]any{"profile_id": id, "expected_revision": saved.Revision, "note": "approved"}
	v := useTool[versionSummary](t, c, "mio_publish", pub)
	if v.Number != 1 {
		t.Fatal("publish")
	}
	deniedTool(t, c, "mio_publish", pub)
	got := useTool[agentConfig](t, c, "mio_get_config", map[string]any{"profile_id": id, "version": 1})
	if got.YAML != change["yaml"] {
		t.Error("published body differs")
	}
	// The panel can save a draft with errors. An agent is told where they are.
	draft := f.draft(id, saved.Revision, "rules:\n  - DOMAIN,a.com,Nowhere\n  - MATCH,DIRECT\n")
	said := deniedTool(t, c, "mio_publish", map[string]any{"profile_id": id, "expected_revision": draft.Rev})
	if want := "配置有 1 个错误，未发布\n- 第 2 行：出口「Nowhere」不存在"; said != want {
		t.Errorf("refused with %q, want %q", said, want)
	}
}

func TestMCPReadingProfileVersionsAndNodes(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("Work", `proxies:
  - {name: 東京, type: http, server: server.example.org, port: 8080}
  - {name: 香港, type: http, server: hk.example.org, port: 8080}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
rules:
  - MATCH,Proxy
`)
	f.publish(p.Info.Id, p.Info.DraftRev)
	draft := f.draft(p.Info.Id, p.Info.DraftRev, "rules:\n  - MATCH,DIRECT\n")
	f.publish(p.Info.Id, draft.Rev)
	session := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_READ, p.Info.Id).Secret)
	args := map[string]any{"profile_id": p.Info.Id}
	if guide := useTool[agentGuide](t, session, "mio_config_guide", map[string]any{}); !strings.Contains(guide.Markdown, "## 规则\n") {
		t.Errorf("guide: %.100s", guide.Markdown)
	}
	targets := useTool[agentTargets](t, session, "mio_list_targets", map[string]any{})
	if len(targets.Targets) != 3 || targets.Targets[0].ID != "mihomo" {
		t.Fatal("unexpected targets")
	}
	if i := slices.IndexFunc(targets.Targets[0].Settings, func(s agentSetting) bool { return slices.Equal(s.Path, []string{"dns", "cache-algorithm"}) }); i < 0 ||
		targets.Targets[0].Settings[i].Kind != "choice" || !slices.Equal(targets.Targets[0].Settings[i].Values, []string{"lru", "arc"}) {
		t.Errorf("settings: %+v", targets.Targets[0].Settings)
	}
	if i := slices.IndexFunc(targets.Targets[0].GroupSettings, func(s agentSetting) bool { return slices.Equal(s.Path, []string{"hash-key"}) }); i < 0 ||
		!slices.Equal(targets.Targets[0].GroupSettings[i].Groups, []string{"consistent-hashing", "sticky-sessions"}) {
		t.Errorf("settings of groups: %+v", targets.Targets[0].GroupSettings)
	}
	versions := useTool[agentVersions](t, session, "mio_list_versions", args)
	if len(versions.Versions) != 2 || versions.Versions[0].Number != 2 {
		t.Error("unexpected version list")
	}
	first := useTool[agentConfig](t, session, "mio_get_config", map[string]any{"profile_id": p.Info.Id, "version": 1})
	if first.YAML != p.Draft {
		t.Fatal("incorrect historical version")
	}
	second := useTool[agentConfig](t, session, "mio_get_config", map[string]any{"profile_id": p.Info.Id, "version": 2})
	if second.YAML == first.YAML {
		t.Error("incorrect latest version")
	}
	f.draft(p.Info.Id, draft.Rev, p.Draft)
	report := useTool[agentReport](t, session, "mio_inspect", args)
	if report.Nodes != 2 || report.Groups != 1 || report.Errors != 0 || report.Revision != draft.Rev+1 {
		t.Errorf("draft inspection: %+v", report)
	}
	published := useTool[agentReport](t, session, "mio_inspect", map[string]any{"profile_id": p.Info.Id, "published": true})
	if published.Nodes != 0 || published.Version != 2 {
		t.Errorf("published inspection: %+v", published)
	}
	items := useTool[agentNodes](t, session, "mio_list_nodes", map[string]any{"profile_id": p.Info.Id, "query": "香港", "limit": 1})
	if items.Total != 1 || len(items.Nodes) != 1 || items.Nodes[0].Name != "香港" {
		t.Errorf("node search: %+v", items)
	}
	deniedTool(t, session, "mio_list_nodes", map[string]any{"profile_id": p.Info.Id, "limit": 101})
	deniedTool(t, session, "mio_save_draft", map[string]any{"profile_id": p.Info.Id, "yaml": "rules: []", "expected_revision": draft.Rev + 1})
}

func TestMCPEdit(t *testing.T) {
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
	c := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_EDIT, p.Info.Id).Secret)
	edit := func(rev int64, pairs ...string) map[string]any {
		var edits []map[string]any
		for i := 0; i < len(pairs); i += 2 {
			edits = append(edits, map[string]any{"old_text": pairs[i], "new_text": pairs[i+1]})
		}
		return map[string]any{"profile_id": p.Info.Id, "expected_revision": rev, "edits": edits}
	}
	for want, args := range map[string]map[string]any{
		"第 2 处替换在草稿中找不到原文":     edit(draft.Rev, "PROCESS-NAME", "PROCESS-PATH", "no such text", ""),
		"第 1 处替换的原文出现了 3 次":    edit(draft.Rev, "DIRECT", "REJECT"),
		"第 5 行：出口「Nowhere」不存在": edit(draft.Rev, "example.org,Proxy", "example.org,Nowhere"),
		"第 8 行：未知规则类型 PROCESS": edit(draft.Rev, "PROCESS-NAME", "PROCESS"),
		"草稿版本已变化":              edit(draft.Rev-1, "PROCESS-NAME", "PROCESS-PATH"),
	} {
		if got := deniedTool(t, c, "mio_edit_draft", args); !strings.Contains(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	for _, n := range []int{0, maxEdits + 1} {
		args := edit(draft.Rev, slices.Repeat([]string{"curl", "curl"}, n)...)
		if got, want := deniedTool(t, c, "mio_edit_draft", args), "请提供 1 到 100 处替换"; got != want {
			t.Errorf("%d edits: %q, want %q", n, got, want)
		}
	}
	saved := useTool[agentReport](t, c, "mio_edit_draft", edit(draft.Rev, "example.org", "example.com", "  - PROCESS-NAME,curl,DIRECT\n", ""))
	want := strings.Replace(strings.Replace(text, "example.org", "example.com", 1), "  - PROCESS-NAME,curl,DIRECT\n", "", 1)
	if got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Info.Id}).Profile; got.Draft != want || got.Info.DraftRev != saved.Revision || saved.Revision != draft.Rev+1 {
		t.Errorf("saved %+v:\n%s", saved, got.Draft)
	}

	// The answer names the rule for those who may read it.
	args := map[string]any{"profile_id": p.Info.Id, "destination": "www.example.com"}
	if d := useTool[agentDecision](t, c, "mio_resolve", args); d.RuleNumber != 1 || d.Line != 5 || d.Group != "工作" || d.Rule != "DOMAIN-SUFFIX,example.com,Proxy" {
		t.Errorf("decision: %+v", d)
	}
	reader := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, p.Info.Id).Secret)
	if d := useTool[agentDecision](t, reader, "mio_resolve", args); d.Line != 5 || d.Group != "" || d.Rule != "" {
		t.Errorf("decision without access to the text: %+v", d)
	}

	// What a client lacks.
	args = map[string]any{"profile_id": p.Info.Id, "target": "dae", "yaml": "rules:\n  - IN-PORT,7890,DIRECT\n  - MATCH,DIRECT\n"}
	report := useTool[agentReport](t, c, "mio_validate_draft", args)
	if len(report.Clients) != 2 || report.Clients[0].Target != "mihomo" || len(report.Clients[0].Differences) != 0 || report.Clients[1].Target != "dae" ||
		!slices.ContainsFunc(report.Clients[1].Differences, func(d agentDifference) bool { return d.Kind == "lost" && d.Place == "rules[0]" }) {
		t.Errorf("clients: %+v", report.Clients)
	}
	deniedTool(t, reader, "mio_inspect", map[string]any{"profile_id": p.Info.Id, "target": "dae"})
	if got := deniedTool(t, c, "mio_inspect", map[string]any{"profile_id": p.Info.Id, "target": "surge"}); !strings.Contains(got, "不支持客户端「surge」") {
		t.Errorf("an unknown client: %q", got)
	}
	// Mistakes are told all the same when there can be no file.
	args["yaml"] = "rules:\n  - DOMAIN,a.com,Nowhere\n  - MATCH,Nobody\n"
	if report := useTool[agentReport](t, c, "mio_validate_draft", args); report.Errors != 2 || len(report.Issues) != 2 || report.Issues[1].Line != 3 {
		t.Errorf("mistakes with a client: %+v", report)
	}
	// The Geo databases cannot be had here, which is no fault of the text.
	args["yaml"] = "rules:\n  - GEOIP,cn,DIRECT\n  - MATCH,DIRECT\n"
	if report := useTool[agentReport](t, c, "mio_validate_draft", args); report.Errors != 0 || len(report.Issues) != 1 ||
		report.Issues[0].Place != "dae" || !strings.HasPrefix(report.Issues[0].Message, "无法生成 dae 配置：GEO 数据库下载失败：") {
		t.Errorf("without a database: %+v", report)
	}
}

// What an agent knows of Clash configs has its nodes, rule sets and settings in
// other places. Mio moves them there when asked to.
func TestMCPTidy(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("家里", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-groups:\n  - {name: P, type: select, include-all: true, proxies: [DIRECT]}\nrules:\n  - MATCH,P\n")
	c := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_EDIT, p.Id).Secret)
	edit := func(tidy bool, pairs ...string) map[string]any {
		args := map[string]any{"profile_id": p.Id, "expected_revision": draft.Rev, "tidy": tidy}
		var edits []map[string]any
		for i := 0; i < len(pairs); i += 2 {
			edits = append(edits, map[string]any{"old_text": pairs[i], "new_text": pairs[i+1]})
		}
		if len(edits) > 0 {
			args["edits"] = edits
		}
		return args
	}
	library := func() (sources, sets int) {
		return len(call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources), len(call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets)
	}
	const more = "rule-providers:\n  广告: {type: inline, behavior: domain, payload: [+.ads.test]}\nproxies:\n  - {name: 甲, type: http, server: a.test, port: 80}\n  - trojan://secret@b.test:443#乙\n" +
		"unified-delay: true\nproxy-groups:"
	pairs := []string{"proxy-groups:", more, "  - MATCH,P", "  - RULE-SET,广告,REJECT\n  - MATCH,P"}
	if got := deniedTool(t, c, "mio_edit_draft", edit(false, pairs...)); !strings.Contains(got, "请先导入规则库") || !strings.Contains(got, "将 tidy 设为 true") {
		t.Errorf("not told what to do: %q", got)
	}
	// Mistakes come first, and leave the library as it is.
	if got, want := deniedTool(t, c, "mio_edit_draft", edit(true, append(pairs, "RULE-SET,广告,REJECT", "RULE-SET,广告,Nobody")...)),
		"配置有 1 个错误，未保存\n- 第 10 行：出口「Nobody」不存在"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if sources, sets := library(); sources+sets != 0 {
		t.Errorf("a refused draft left %d sources and %d rule sets", sources, sets)
	}
	report := useTool[agentReport](t, c, "mio_edit_draft", edit(true, pairs...))
	if report.Errors != 0 || report.Nodes != 2 || report.Tidied == nil || !slices.Equal(report.Tidied.Sources, []string{"家里"}) ||
		!slices.Equal(report.Tidied.RuleSets, []string{"广告"}) || !slices.Equal(report.Tidied.Settings, []string{"unified-delay"}) {
		t.Errorf("tidied: %+v %+v", report, report.Tidied)
	}
	text := useTool[agentConfig](t, c, "mio_get_config", map[string]any{"profile_id": p.Id}).YAML
	if sources, sets := library(); sources != 1 || sets != 1 || strings.Contains(text, "a.test") || strings.Contains(text, "b.test") || strings.Contains(text, "ads.test") || !strings.Contains(text, "mihomo:\n  unified-delay: true") {
		t.Errorf("%d sources, %d rule sets, draft:\n%s", sources, sets, text)
	}
	if own := useTool[agentLibrary](t, c, "mio_list_library", map[string]any{}); len(own.Sources) != 1 || len(own.RuleSets) != 1 {
		t.Errorf("the profile's key sees %+v", own)
	}
	args := map[string]any{"profile_id": p.Id, "destination": "x.ads.test"}
	if d := useTool[agentDecision](t, c, "mio_resolve", args); d.Outbound != "REJECT" || d.Entry != "DOMAIN-SUFFIX,ads.test" {
		t.Errorf("decision: %+v", d)
	}
	if d := useTool[agentDecision](t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, p.Id).Secret), "mio_resolve", args); d.Outbound != "REJECT" || d.Entry != "" {
		t.Errorf("decision without access to the text: %+v", d)
	}

	// What someone pasted in the panel is put right with nothing else to
	// change. There is nothing left to do the next time.
	draft = f.draft(p.Id, report.Revision, "tcp-concurrent: true\n"+text)
	if ins := useTool[agentReport](t, c, "mio_inspect", map[string]any{"profile_id": p.Id}); ins.Errors != 1 || ins.Issues[0].Fix != "tidy" {
		t.Errorf("inspection: %+v", ins)
	}
	report = useTool[agentReport](t, c, "mio_edit_draft", edit(true))
	if report.Errors != 0 || report.Tidied == nil || !slices.Equal(report.Tidied.Settings, []string{"tcp-concurrent"}) || report.Tidied.Sources != nil {
		t.Errorf("tidied: %+v %+v", report, report.Tidied)
	}
	draft.Rev = report.Revision
	if report = useTool[agentReport](t, c, "mio_edit_draft", edit(true)); report.Tidied != nil {
		t.Errorf("tidied again: %+v", report.Tidied)
	}
}

// A name that is in many places is changed in one step.
func TestMCPReplaceAll(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "proxy-groups:\n  - {name: Old, type: select, proxies: [DIRECT]}\n  - {name: P, type: select, proxies: [Old]}\nrules:\n  - DOMAIN,a.com,Old\n  - MATCH,P\n")
	c := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_EDIT, p.Id).Secret)
	edit := func(edits ...map[string]any) map[string]any {
		return map[string]any{"profile_id": p.Id, "expected_revision": draft.Rev, "edits": edits}
	}
	if got := deniedTool(t, c, "mio_edit_draft", edit(map[string]any{"old_text": "Old", "new_text": "New"})); !strings.Contains(got, "replace_all") {
		t.Errorf("refused with %q", got)
	}
	grow := map[string]any{"old_text": "Old", "new_text": strings.Repeat("Old", 1000), "replace_all": true}
	if got := deniedTool(t, c, "mio_edit_draft", edit(grow, grow, grow)); !strings.Contains(got, "第 2 处替换后配置超过 8 MB") {
		t.Errorf("refused with %q", got)
	}
	useTool[agentReport](t, c, "mio_edit_draft", edit(map[string]any{"old_text": "Old", "new_text": "New", "replace_all": true}))
	want := "proxy-groups:\n  - {name: New, type: select, proxies: [DIRECT]}\n  - {name: P, type: select, proxies: [New]}\nrules:\n  - DOMAIN,a.com,New\n  - MATCH,P\n"
	if got := useTool[agentConfig](t, c, "mio_get_config", map[string]any{"profile_id": p.Id}).YAML; got != want {
		t.Errorf("got\n%s", got)
	}
}

// The panel can leave a draft with errors. An agent puts it right in as many
// steps as it takes, and adds none.
func TestMCPRepair(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Draft", "blank").Info
	draft := f.draft(p.Id, p.DraftRev, "rules:\n  - DOMAIN,a.com,Gone\n  - DOMAIN,b.com,Gone\n  - DOMAIN,c.com,Lost\n  - MATCH,DIRECT\n")
	c := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_EDIT, p.Id).Secret)
	edit := func(from, to string) map[string]any {
		return map[string]any{"profile_id": p.Id, "expected_revision": draft.Rev, "edits": []map[string]any{{"old_text": from, "new_text": to}}}
	}
	for _, tc := range []struct{ from, to, want string }{
		{"  - MATCH,DIRECT", "  - DOMAIN,d.com,Gone\n  - DOMAIN,e.com,Nobody", "配置有 2 个错误，未保存\n- 第 5 行：出口「Gone」不存在\n- 第 6 行：出口「Nobody」不存在"},
		{"rules:", "rules: [", "配置有 1 个错误，未保存\n- "},
	} {
		if got := deniedTool(t, c, "mio_edit_draft", edit(tc.from, tc.to)); !strings.HasPrefix(got, tc.want) {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	// The others move up in the list, which makes none of them new.
	for i, step := range []struct{ from, to string }{{"  - DOMAIN,a.com,Gone\n", ""}, {"b.com,Gone", "b.com,DIRECT"}, {"c.com,Lost", "c.com,DIRECT"}} {
		report := useTool[agentReport](t, c, "mio_edit_draft", edit(step.from, step.to))
		if draft.Rev++; report.Errors != 2-i || report.Revision != draft.Rev {
			t.Errorf("step %d: %+v", i, report)
		}
	}

	// Nor does one become new that says how many there are, or on which line.
	draft = f.draft(p.Id, draft.Rev, "mode: rule\nmode: rule\nproxies:\n  - {name: a, type: direct}\n  - {name: b, type: direct}\n  - {name: c, type: direct}\nrules:\n  - MATCH,DIRECT\n")
	for i, step := range []struct{ from, to string }{
		{"mode: rule\nmode", "# 模式\nmode: rule\nmode"}, {"  - {name: b, type: direct}\n", ""},
		{"proxies:\n  - {name: a, type: direct}\n  - {name: c, type: direct}\n", ""}, {"mode: rule\nmode", "mode"},
	} {
		report := useTool[agentReport](t, c, "mio_edit_draft", edit(step.from, step.to))
		if draft.Rev++; report.Errors != []int{2, 2, 1, 0}[i] {
			t.Errorf("step %d: %+v", i, report)
		}
	}
}

// A report has room for so much, and errors come first.
func TestMCPReportOrder(t *testing.T) {
	list := slices.Repeat([]*v1.Diagnostic{{Level: v1.Severity_SEVERITY_WARNING, Line: 1, Message: "w"}}, maxIssues)
	list = append(list, &v1.Diagnostic{Level: v1.Severity_SEVERITY_ERROR, Line: 2, Message: "e"})
	report := reportOf(&v1.Inspection{Diagnostics: list}, true)
	if report.Errors != 1 || report.Warnings != maxIssues || len(report.Issues) != maxIssues || report.Issues[0].Message != "e" {
		t.Errorf("%d errors, %d warnings, issues %+v", report.Errors, report.Warnings, report.Issues)
	}
}

func TestMCPInspectionOmitsDiagnosticContent(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("Work", "blank")
	f.draft(p.Info.Id, p.Info.DraftRev, "rules:\n  - MATCH,PrivateLabel\n")
	args := map[string]any{"profile_id": p.Info.Id}
	summary := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, p.Info.Id).Secret)
	r := useTool[agentReport](t, summary, "mio_inspect", args)
	if r.Errors == 0 || len(r.Issues) != 0 {
		t.Fatalf("summary exposed diagnostic details: %v", r)
	}
	reader := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_READ, p.Info.Id).Secret)
	r = useTool[agentReport](t, reader, "mio_inspect", args)
	if r.Errors == 0 || len(r.Issues) == 0 || r.Issues[0].Line != 2 || r.Issues[0].Place != "rules[0]" {
		t.Fatalf("expected diagnostics for a key with YAML access: %+v", r)
	}
}
