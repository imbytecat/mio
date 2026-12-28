package server

import (
	"bytes"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
)

func (f *fixture) mcpRequest(secret string) *http.Request {
	f.t.Helper()
	r, err := http.NewRequest("POST", f.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err != nil {
		f.t.Fatal(err)
	}
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	return r
}

func checkMCPStatus(t *testing.T, client *http.Client, req *http.Request, want int) {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("%s: status %d want %d", req.URL.Path, resp.StatusCode, want)
	}
	if req.URL.Path == "/mcp" && want != http.StatusForbidden {
		if !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") || resp.Header.Get("Mcp-Session-Id") != "" {
			t.Error("MCP request should be stateless and uncached")
		}
		if want == http.StatusUnauthorized && !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
			t.Error("missing bearer challenge")
		}
	}
}

func TestMCPKeyLifecycle(t *testing.T) {
	out := captureLogs(t, slog.LevelDebug)
	f := newFixture(t)
	f.login()
	p := f.template("Work", "blank")
	issued := f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, p.Info.Id)
	key := issued.Key
	if key.Id == "" || key.Name != "Local agent" || key.ProfileId != p.Info.Id || key.Access != v1.McpAccess_MCP_ACCESS_INSPECT || key.LastUsed != 0 || key.Expires-key.Created != 90*86400 || key.Expired {
		t.Fatal("invalid initial key metadata")
	}
	if !strings.HasPrefix(issued.Secret, key.Prefix) || len(issued.Secret)-len(key.Prefix) < 30 {
		t.Fatal("invalid public key prefix")
	}
	var stored []byte
	if err := f.store.DB().QueryRow("SELECT digest FROM mcp_keys WHERE id=?", key.Id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256([]byte(issued.Secret))
	if !bytes.Equal(stored, expected[:]) {
		t.Fatal("expected only a digest in storage")
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(issued.Secret), 200)
	list := call(f, f.ListMcpKeys, &v1.ListMcpKeysRequest{})
	if len(list.Keys) != 1 || list.Keys[0].LastUsed == 0 || strings.Contains(list.String(), issued.Secret) {
		t.Fatal("unexpected key listing")
	}
	client := f.agent(issued.Secret)
	rotated := call(f, f.RotateMcpKey, &v1.RotateMcpKeyRequest{Id: key.Id}).Issued
	if rotated.Secret == issued.Secret || rotated.Key.Prefix == key.Prefix || rotated.Key.Id != key.Id || rotated.Key.Access != key.Access || rotated.Key.ProfileId != key.ProfileId || rotated.Key.LastUsed != 0 || rotated.Key.Expires-rotated.Key.Created != 90*86400 {
		t.Fatal("rotation should preserve scope and duration")
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(issued.Secret), 401)
	if _, err := client.ListTools(t.Context(), nil); err == nil {
		t.Fatal("old connection retained access")
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(rotated.Secret), 200)
	call(f, f.RevokeMcpKey, &v1.RevokeMcpKeyRequest{Id: key.Id})
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(rotated.Secret), 401)
	fail(f, f.RotateMcpKey, &v1.RotateMcpKeyRequest{Id: key.Id}, connect.CodeNotFound)
	if len(call(f, f.ListMcpKeys, &v1.ListMcpKeysRequest{}).Keys) != 0 {
		t.Error("revoked key still listed")
	}
	if strings.Contains(out.String(), issued.Secret) || strings.Contains(out.String(), rotated.Secret) {
		t.Error("secret in logs")
	}
}

// A reverse proxy passes on the name Mio is known by, which is not that of
// this computer.
func TestMCPBehindProxy(t *testing.T) {
	f := newFixture(t)
	f.login()
	secret := f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, "").Secret
	for bearer, want := range map[string]int{secret: http.StatusOK, "wrong": http.StatusUnauthorized} {
		req := f.mcpRequest(bearer)
		req.Host = "mio.example.org"
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%d, want %d", resp.StatusCode, want)
		}
	}
}

func TestMCPCredentialsAreIndependent(t *testing.T) {
	f := newFixture(t)
	f.login()
	issued := f.issueKey(v1.McpAccess_MCP_ACCESS_PUBLISH, "")
	// Browser cookies are not MCP credentials. Bearer keys do not log in to the panel.
	checkMCPStatus(t, f.client, f.mcpRequest(""), 401)
	checkMCPStatus(t, f.client, f.mcpRequest("invalid"), 401)
	client := &http.Client{Transport: mcpBearer(issued.Secret)}
	checkMCPStatus(t, client, f.jsonRequest(rpc.McpKeyServiceListMcpKeysProcedure, "{}"), 401)
	checkMCPStatus(t, client, f.jsonRequest(rpc.ProfileServiceListProfilesProcedure, "{}"), 401)
	backup, _ := http.NewRequest("GET", f.srv.URL+"/api/backup", nil)
	checkMCPStatus(t, client, backup, 401)
	r := f.mcpRequest(issued.Secret)
	r.Header.Set("Origin", "https://other.example")
	checkMCPStatus(t, http.DefaultClient, r, 403)
	call(f, f.Logout, &v1.LogoutRequest{})
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(issued.Secret), 200)
	call(f, f.Login, &v1.LoginRequest{Password: "correct horse"})
	call(f, f.ChangePassword, &v1.ChangePasswordRequest{Current: "correct horse", Next: "longer password"})
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(issued.Secret), 401)
	second := f.issueKey(v1.McpAccess_MCP_ACCESS_READ, "")
	if err := auth.ResetPassword(f.store.DB(), "new administrator password"); err != nil {
		t.Fatal(err)
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(second.Secret), 401)
}

func TestMCPProfileDeletionAndRestore(t *testing.T) {
	f := newFixture(t)
	f.login()
	work := f.template("Work", "blank")
	personal := f.template("Personal", "blank")
	one := f.issueKey(v1.McpAccess_MCP_ACCESS_READ, work.Info.Id)
	two := f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, personal.Info.Id)
	all := f.issueKey(v1.McpAccess_MCP_ACCESS_INSPECT, "")
	resp, data := f.raw("GET", "/api/backup", nil)
	for _, issued := range []*v1.IssuedMcpKey{one, two, all} {
		if resp.StatusCode != 200 || bytes.Contains(data, []byte(issued.Key.Prefix)) || bytes.Contains(data, []byte(issued.Key.Id)) {
			t.Fatal("MCP credentials in downloaded backup")
		}
	}
	call(f, f.DeleteProfile, &v1.DeleteProfileRequest{Id: work.Info.Id})
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(one.Secret), 401)
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(two.Secret), 200)
	if resp, _ := f.raw("POST", "/api/backup", data); resp.StatusCode != 200 {
		t.Fatalf("restore status %d", resp.StatusCode)
	}
	// What was revoked stays so. Agents that could use what is still there go on.
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(one.Secret), 401)
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(two.Secret), 200)
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(all.Secret), 200)
}

func TestMCPKeyValidationAndExpiry(t *testing.T) {
	f := newFixture(t)
	f.login()
	req := &v1.CreateMcpKeyRequest{Name: "Test", Access: v1.McpAccess_MCP_ACCESS_INSPECT, LifetimeDays: new(int32(30))}
	fail(f, f.CreateMcpKey, req, connect.CodeInvalidArgument)
	req.Scope = &v1.CreateMcpKeyRequest_ProfileId{ProfileId: "missing"}
	fail(f, f.CreateMcpKey, req, connect.CodeNotFound)
	req.Scope = &v1.CreateMcpKeyRequest_AllProfiles{AllProfiles: true}
	req.LifetimeDays = nil
	fail(f, f.CreateMcpKey, req, connect.CodeInvalidArgument)
	req.LifetimeDays = new(int32(-1))
	fail(f, f.CreateMcpKey, req, connect.CodeInvalidArgument)
	req.LifetimeDays = new(int32(0))
	req.Access = 999
	fail(f, f.CreateMcpKey, req, connect.CodeInvalidArgument)
	req.Access = v1.McpAccess_MCP_ACCESS_EDIT
	permanent := call(f, f.CreateMcpKey, req).Issued
	if permanent.Key.Expires != 0 || permanent.Key.Expired {
		t.Fatal("invalid permanent key expiry")
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(permanent.Secret), 200)
	issued := f.issueKey(v1.McpAccess_MCP_ACCESS_READ, "")
	if _, err := f.store.DB().Exec("UPDATE mcp_keys SET created=created-?,expires=expires-? WHERE id=?", 91*86400, 91*86400, issued.Key.Id); err != nil {
		t.Fatal(err)
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(issued.Secret), 401)
	list := call(f, f.ListMcpKeys, &v1.ListMcpKeysRequest{})
	for _, k := range list.Keys {
		if k.Id == issued.Key.Id && (!k.Expired || k.LastUsed != 0) {
			t.Fatal("expired key marked active")
		}
	}
	renewed := call(f, f.RotateMcpKey, &v1.RotateMcpKeyRequest{Id: issued.Key.Id}).Issued
	if renewed.Key.Expires < time.Now().Unix()+89*86400 {
		t.Fatal("renewal did not extend expiry")
	}
	checkMCPStatus(t, http.DefaultClient, f.mcpRequest(renewed.Secret), 200)
}
