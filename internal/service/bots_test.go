package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"
)

func createBot(t *testing.T, panel testPanel, scope string) string {
	t.Helper()
	var response struct{ Key string }
	body := panel.admin("POST", "/api/bots", map[string]string{"scope": scope, "label": "fixture-" + scope}, 200)
	if err := json.Unmarshal(body, &response); err != nil || response.Key == "" {
		t.Fatal("bot key missing", err)
	}
	return response.Key
}

func connectBot(t *testing.T, endpoint, key string) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: oauth2.NewClient(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: key}))}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if got := session.InitializeResult().ProtocolVersion; got != mcpProtocol {
		t.Fatalf("negotiated %q", got)
	}
	return session
}

func TestBotPermissionsAndPreviewOwnership(t *testing.T) {
	s := setup(t)
	panel := newTestPanel(t, s)
	server := httptest.NewServer(panel.h)
	t.Cleanup(server.Close)
	endpoint := server.URL + "/mcp"
	readKey := createBot(t, panel, "read")
	reader := connectBot(t, endpoint, readKey)
	editor := connectBot(t, endpoint, createBot(t, panel, "routing"))
	adminKey := createBot(t, panel, "admin")
	admin := connectBot(t, endpoint, adminKey)
	list := panel.admin("GET", "/api/bots", nil, 200)
	var records []bot
	if bytes.Contains(list, []byte(readKey)) || json.Unmarshal(list, &records) != nil || len(records) != 3 {
		t.Fatal("unexpected key metadata")
	}
	panel.request("GET", "/api/document", adminKey, nil, 401)
	panel.admin("POST", "/mcp", nil, 401)
	ctx := t.Context()
	for client, want := range map[*mcp.ClientSession][]string{
		reader: {"resolve", "state"},
		editor: {"apply", "preview", "resolve", "state"},
		admin:  {"apply", "configuration", "create_link", "delete_link", "links", "nodes", "preview", "refresh", "resolve", "state"},
	} {
		tools, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range tools.Tools {
			names = append(names, tool.Name)
			if tool.Name == "apply" && (tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
				t.Fatal("missing destructive action annotation")
			}
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Fatalf("got tools %v, want %v", names, want)
		}
	}
	call := func(client *mcp.ClientSession, name string, input any) any {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		if err != nil {
			t.Fatal(name, err)
		}
		if result.IsError {
			t.Fatal(name, result.GetError())
		}
		return result.StructuredContent
	}
	reject := func(client *mcp.ClientSession, name string, input any) {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		if err == nil && !result.IsError {
			t.Fatalf("unexpected success for %s", name)
		}
	}
	groupInput := map[string]any{"base": 1, "proxyGroup": map[string]any{"action": "create", "group": map[string]any{"name": "Balance", "type": "load-balance", "strategy": "sticky-sessions", "hash-key": "in-user", "prepend": []string{"DIRECT"}, "lazy": false}}}
	reject(editor, "preview", groupInput)
	if preview := call(admin, "preview", groupInput).(map[string]any); preview["key"] == "" {
		t.Fatal("missing group preview")
	}
	reject(reader, "configuration", nil)
	reject(reader, "nodes", map[string]string{"kind": "providers", "name": "feed"})
	reject(editor, "nodes", map[string]string{"kind": "providers", "name": "feed"})
	reject(editor, "configuration", nil)
	reject(editor, "create_link", linkRequest{Base: 1, Name: "routing", Kind: "templates", Label: "test"})
	reject(editor, "preview", map[string]any{"base": 1, "restore": 1})
	reject(editor, "preview", map[string]any{"base": 1, "ruleSet": map[string]string{"section": "Local", "target": "DIRECT", "url": "https://rules.example", "format": "surge"}})
	reject(admin, "refresh", map[string]string{"typo": "unexpected full refresh"})
	reject(admin, "preview", map[string]any{"base": 1, "override": map[string]string{"host": "work.example"}})
	change := map[string]any{"base": 1, "override": map[string]any{"host": "bot.example", "target": "REJECT", "track": true}}
	reject(reader, "preview", change)
	preview := call(editor, "preview", change).(map[string]any)
	args := map[string]any{"key": preview["key"]}
	reject(admin, "apply", args)
	panel.admin("POST", "/api/apply", args, 409)
	resolve := func() any {
		return call(reader, "resolve", map[string]string{"host": "bot.example"}).(map[string]any)["target"]
	}
	if resolve() != "" {
		t.Fatal("draft published early")
	}
	call(editor, "apply", args)
	if resolve() != "REJECT" {
		t.Fatal("published change missing")
	}
	reject(editor, "apply", args)
	config := call(admin, "configuration", nil).(string)
	if strings.Contains(config, "track:") || !strings.Contains(config, "bot.example") {
		t.Fatal("command flags leaked or change missing")
	}
	link := call(admin, "create_link", linkRequest{Base: 2, Kind: "templates", Name: "routing", Label: "friend"}).(map[string]any)
	if !strings.HasPrefix(link["url"].(string), server.URL+"/templates/routing?token=") {
		t.Fatal("link has wrong origin")
	}
	panel.request("GET", link["url"].(string), "", nil, 200)
	if state := call(reader, "state", nil).(map[string]any); state["links"] != nil {
		t.Fatal("state leaked links")
	}
	if list := call(admin, "links", nil).([]any); len(list) != 1 || list[0].(map[string]any)["token"] != nil {
		t.Fatal("link metadata wrong")
	}
	call(admin, "delete_link", map[string]any{"id": link["id"]})
	panel.request("GET", link["url"].(string), "", nil, 401)
	panel.admin("DELETE", "/api/bots/"+records[0].ID, nil, 200)
	panel.request("POST", "/mcp", readKey, nil, 401)
	reject(reader, "state", nil)
	call(editor, "state", nil)
}

func TestMCPTransport(t *testing.T) {
	s := setup(t)
	panel := newTestPanel(t, s)
	key := createBot(t, panel, "read")
	panel.request("GET", "/openapi.json", "", nil, 404)
	panel.request("POST", "/api/automation/state", key, nil, 404)
	panel.request("GET", "/mcp", key, nil, 405)
	panel.request("POST", "/mcp", "", nil, 401)
	for _, tc := range []struct {
		header, value string
		want          int
	}{
		{"Origin", "null", 403}, {"Origin", "https://other.example", 403},
		{"Content-Type", "text/plain", 415}, {"Accept", "application/json", 400},
		{"MCP-Protocol-Version", "2025-11-25", 400},
	} {
		r := httptest.NewRequest("POST", "https://mio.example/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set(tc.header, tc.value)
		w := httptest.NewRecorder()
		panel.h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s=%s: got HTTP %d, want %d", tc.header, tc.value, w.Code, tc.want)
		}
	}
}
