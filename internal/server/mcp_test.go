package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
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
		result := useTool[agentDecision](t, c, "mio_resolve", map[string]any{"profile_id": p.Info.Id, "target": "www.example.org"})
		if !result.Matched || result.Policy != "REJECT" || result.RuleNumber != 1 {
			t.Errorf("decision: %+v", result)
		}
		deniedTool(t, c, "mio_resolve", map[string]any{"profile_id": other.Info.Id, "target": "www.example.org"})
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
		for _, name := range []string{"mio_install_update", "mio_create_key", "mio_list_links", "mio_change_password"} {
			deniedTool(t, c, name, map[string]any{})
		}
	}
}

// An agent can only refer to what the library has when it can see it, and
// one kept to a profile learns nothing of the rest.
func TestMCPLibrary(t *testing.T) {
	f := newFixture(t)
	f.login()
	used := call(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: &v1.RuleSetSpec{
		Name: "广告", Kind: v1.RuleSetKind_RULE_SET_KIND_MANUAL, Behavior: v1.RuleBehavior_RULE_BEHAVIOR_DOMAIN, Text: "+.ads.example.com\nads.example.net\n",
	}}).RuleSet
	call(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: &v1.RuleSetSpec{
		Name: "私有", Kind: v1.RuleSetKind_RULE_SET_KIND_MANUAL, Behavior: v1.RuleBehavior_RULE_BEHAVIOR_CLASSICAL, Text: "DOMAIN,internal.example.com\n",
	}})
	call(f, f.CreateSource, &v1.CreateSourceRequest{Spec: &v1.SourceSpec{
		Name: "自建", Kind: v1.SourceKind_SOURCE_KIND_NODES, Nodes: "- {name: 甲, type: ss, server: secret.example.com, port: 8388, cipher: aes-128-gcm, password: hidden}\n",
	}})
	p := f.importProfile("Work", "rule-providers:\n  广告: {type: http, url: mio://rulesets/"+used.Id+"}\nrules:\n  - RULE-SET,广告,REJECT\n  - MATCH,DIRECT\n")

	all := useTool[agentLibrary](t, f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_READ, "").Secret), "mio_list_library", map[string]any{})
	if len(all.Sources) != 1 || len(all.RuleSets) != 2 {
		t.Fatalf("library: %+v", all)
	}
	if s := all.Sources[0]; s.Name != "自建" || !strings.HasPrefix(s.URL, "mio://sources/") || s.Kind != "nodes" || s.Status != "local" || s.Count != 1 {
		t.Errorf("source: %+v", s)
	}
	if s := all.RuleSets[0]; s != (agentResource{Name: "广告", URL: "mio://rulesets/" + used.Id, Kind: "manual", Behavior: "domain", Status: "local", Count: 2}) {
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
	if want := "配置有 1 个错误，未发布\n- 第 2 行：出口 Nowhere 不存在"; said != want {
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
	if i := slices.IndexFunc(targets.Targets[0].Settings, func(s agentSetting) bool { return s.Key == "dns.cache-algorithm" }); i < 0 ||
		targets.Targets[0].Settings[i].Kind != "choice" || !slices.Equal(targets.Targets[0].Settings[i].Values, []string{"lru", "arc"}) {
		t.Errorf("settings: %+v", targets.Targets[0].Settings)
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
		"第 5 行：出口 Nowhere 不存在": edit(draft.Rev, "example.org,Proxy", "example.org,Nowhere"),
		"第 8 行：未知规则类型 PROCESS": edit(draft.Rev, "PROCESS-NAME", "PROCESS"),
		"草稿版本已变化":              edit(draft.Rev-1, "PROCESS-NAME", "PROCESS-PATH"),
		"请提供至少一处替换":            edit(draft.Rev),
	} {
		if got := deniedTool(t, c, "mio_edit_draft", args); !strings.Contains(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	saved := useTool[agentReport](t, c, "mio_edit_draft", edit(draft.Rev, "example.org", "example.com", "  - PROCESS-NAME,curl,DIRECT\n", ""))
	want := strings.Replace(strings.Replace(text, "example.org", "example.com", 1), "  - PROCESS-NAME,curl,DIRECT\n", "", 1)
	if got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Info.Id}).Profile; got.Draft != want || got.Info.DraftRev != saved.Revision || saved.Revision != draft.Rev+1 {
		t.Errorf("saved %+v:\n%s", saved, got.Draft)
	}

	// The answer names the rule for those who may read it.
	args := map[string]any{"profile_id": p.Info.Id, "target": "www.example.com"}
	if d := useTool[agentDecision](t, c, "mio_resolve", args); d.RuleNumber != 1 || d.Line != 5 || d.Group != "工作" || d.Rule != "DOMAIN-SUFFIX,example.com,Proxy" {
		t.Errorf("decision: %+v", d)
	}
	reader := f.agent(f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, p.Info.Id).Secret)
	if d := useTool[agentDecision](t, reader, "mio_resolve", args); d.Line != 5 || d.Group != "" || d.Rule != "" {
		t.Errorf("decision without access to the text: %+v", d)
	}

	// What a format lacks.
	args = map[string]any{"profile_id": p.Info.Id, "format": "dae", "yaml": "rules:\n  - IN-PORT,7890,DIRECT\n  - MATCH,DIRECT\n"}
	report := useTool[agentReport](t, c, "mio_validate_draft", args)
	if !slices.ContainsFunc(report.Differences, func(d agentDifference) bool { return d.Kind == "lost" && d.Place == "rules[0]" }) {
		t.Errorf("differences: %+v", report.Differences)
	}
	deniedTool(t, reader, "mio_inspect", map[string]any{"profile_id": p.Info.Id, "format": "dae"})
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
