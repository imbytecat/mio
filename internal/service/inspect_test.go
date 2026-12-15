package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

func inspectionState() *state {
	return &state{
		doc: &engine.Document{
			Sources: []engine.Source{
				{Name: "local", Title: "手动", Adapter: "nodes", Role: "first", Label: "A", Params: map[string]any{
					"text": "trojan://fixture-password@first.example:443#Tokyo\nunknown://broken.example/entry",
				}},
				{Name: "remote", Title: "远程", Adapter: "clash", Role: "exit", Exclude: []string{"Hide"}, Params: map[string]any{"url": "https://fixture.example/nodes?key=fixture-token"}},
				{Name: "empty", Adapter: "clash", Role: "first", Params: map[string]any{"url": "https://fixture.example/empty"}},
			},
			Subscriptions: []engine.Subscription{{Name: "all", Policy: "custom", Sources: []string{"remote", "empty", "local"}}},
			Roles:         []engine.Role{{Name: "first"}, {Name: "exit", Via: "Hop"}},
			Pools:         []engine.Pool{{Name: "starts", Roles: []string{"first"}}, {Name: "all"}},
			Groups: []engine.Group{
				{Name: "Hop", Type: "url-test", Pool: "starts"},
				{Name: "Choose", Type: "select", Pool: "all", Prepend: []string{"DIRECT"}, Append: []string{"REJECT"}},
			},
			Policies: []engine.Policy{{Name: "default"}, {Name: "custom", Groups: map[string]engine.Options{
				"Choose": {Prepend: []string{"Hop"}, Append: []string{}},
			}}},
			Fallback: engine.Fallback{China: "DIRECT", Other: "Choose"},
		},
		snapshots: map[string]snapshot{"remote": {Saved: 123, Failure: "上游返回 HTTP 503", Body: `proxies:
  - {name: Tokyo @A, type: http, server: endpoint.example, port: '8080', username: fixture-user, password: fixture-password, dialer-proxy: Original}
  - {name: Hide, type: ss}
  - {name: Choose, type: vless, server: '2001:db8::1', port: 8443, uuid: fixture-uuid}
  - {name: Choose, type: future, server: 'https://fixture.example/secret', port: {password: fixture-secret}}
`}},
	}
}

func inspectionRequest(name string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue("name", name)
	return r
}

func TestInspectMergedNodes(t *testing.T) {
	s := &Service{current: inspectionState()}
	r := inspectionRequest("all")
	r.SetPathValue("kind", "subscriptions")
	data, err := s.inspectNodes(r)
	if err != nil {
		t.Fatal(err)
	}
	got := data.(nodeInspection)
	want := []engine.NodeInfo{
		{Name: "Tokyo @A", Type: "http", Server: "endpoint.example", Port: "8080", Source: "remote", Role: "exit", Via: "Hop"},
		{Name: "Choose [remote]", Type: "vless", Server: "2001:db8::1", Port: "8443", Source: "remote", Role: "exit", Via: "Hop"},
		{Name: "Choose [remote 2]", Type: "future", Source: "remote", Role: "exit", Via: "Hop"},
		{Name: "Tokyo @A [local]", Type: "trojan", Server: "first.example", Port: "443", Source: "local", Role: "first"},
	}
	if !slices.Equal(got.Nodes, want) {
		t.Errorf("wrong nodes: %+v", got.Nodes)
	}
	if len(got.Sources) != 3 || got.Sources[0] != (inspectedSource{Name: "remote", Title: "远程", Count: 3, Saved: 123, Failure: "上游返回 HTTP 503"}) ||
		got.Sources[1].Name != "empty" || !strings.Contains(got.Sources[1].Failure, "刷新") ||
		got.Sources[2] != (inspectedSource{Name: "local", Title: "手动", Count: 1, Skipped: 1}) {
		t.Errorf("wrong source results: %+v", got.Sources)
	}
	groups := []engine.GroupInfo{
		{Name: "Hop", Type: "url-test", Mode: "自动测速", Automatic: true, Proxies: []string{"Tokyo @A [local]"}},
		{Name: "Choose", Type: "select", Mode: "手动选择", Proxies: []string{"Hop", "Tokyo @A", "Choose [remote]", "Choose [remote 2]", "Tokyo @A [local]"}},
	}
	if !reflect.DeepEqual(got.Groups, groups) {
		t.Errorf("wrong policy or pool: %+v", got.Groups)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"fixture-", "fixture.example", "username", "password", "uuid", "://"} {
		if strings.Contains(string(body), private) {
			t.Errorf("private field in inspection: %q", private)
		}
	}
}

func TestInspectProvider(t *testing.T) {
	v := inspectionState()
	v.doc.Roles[1].Via = ""
	got, err := v.inspectNodes("providers", "remote")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 3 || got.Nodes[0].Via != "Original" || got.Nodes[1].Name != "Choose" || got.Nodes[2].Name != "Choose [remote]" || len(got.Groups) != 0 || got.Groups == nil {
		t.Errorf("provider must preserve upstream dialers and reserve no group names: %+v", got)
	}
	empty, err := v.inspectNodes("providers", "empty")
	if err != nil || empty.Nodes == nil || len(empty.Nodes) != 0 || len(empty.Sources) != 1 || !strings.Contains(empty.Sources[0].Failure, "刷新") {
		t.Errorf("expected empty node list with refresh guidance: %+v, %v", empty, err)
	}
	if _, err := v.inspectNodes("rules", "remote"); err != missing {
		t.Errorf("unrelated kind returned %v", err)
	}
}

func TestInspectSavedConfigAndURL(t *testing.T) {
	v := inspectionState()
	v.doc.RuleSets = []engine.RuleSet{{Name: "sites", URL: "https://fixture.example/sites", Format: "domain"}}
	v.doc.Sections = []engine.Section{{Name: "route", Routes: []engine.Route{{Set: "sites", Target: "Choose"}}}}
	v.snapshots["sites"] = snapshot{Body: "saved.example"}
	v.doc.Overrides = []engine.Override{{Host: "expired.example", Target: "DIRECT", ExpiresAt: 10}, {Host: "active.example", Target: "REJECT"}}
	if _, err := v.rules(1); err != nil {
		t.Fatal(err)
	}
	s := &Service{current: v}
	data, err := s.inspectConfig(inspectionRequest("all"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Proxies []engine.Node
		Rules   []string
	}
	if err := yaml.Unmarshal([]byte(data.(string)), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Proxies) != 4 || config.Proxies[0]["password"] != "fixture-password" || config.Proxies[0]["dialer-proxy"] != "Hop" || config.Proxies[3]["name"] != "Tokyo @A [local]" {
		t.Error("config must contain the full, merged proxy settings")
	}
	if !slices.Equal(config.Rules, []string{"DOMAIN,active.example,REJECT", "DOMAIN,saved.example,Choose", "GEOIP,CN,DIRECT", "MATCH,Choose"}) {
		t.Errorf("unexpected rule order or expiry: %v", config.Rules)
	}
	if url, err := s.sourceURL(inspectionRequest("remote")); err != nil || url != "https://fixture.example/nodes?key=fixture-token" {
		t.Error("explicit URL request did not return the saved address", err)
	}
	if _, err := s.sourceURL(inspectionRequest("local")); err == nil {
		t.Error("local nodes must not have an upstream URL")
	}
}
