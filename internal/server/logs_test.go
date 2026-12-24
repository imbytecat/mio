package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs records the log of a test as text.
func captureLogs(t *testing.T, level slog.Level) *lockedBuffer {
	t.Helper()
	out := &lockedBuffer{}
	if err := logs.Setup(out, level, "text"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logs.Setup(io.Discard, slog.LevelInfo, "text") })
	return out
}

// logged returns the attributes of the last entry with msg.
func logged(t *testing.T, msg string) map[string]string {
	t.Helper()
	entries := logs.Recent(0)
	for _, entry := range slices.Backward(entries) {
		if entry.Msg == msg {
			attrs := map[string]string{"level": entry.Level}
			for _, f := range entry.Attrs {
				attrs[f.Key] = f.Value
			}
			return attrs
		}
	}
	t.Errorf("not logged: %s", msg)
	return map[string]string{}
}

func TestEventsAreLoggedWithoutSecrets(t *testing.T) {
	out := captureLogs(t, slog.LevelDebug)
	f := newFixture(t)
	f.login()
	fail(f, f.Login, &v1.LoginRequest{Password: "wrong-s3cr3t"}, connect.CodeUnauthenticated)
	text := strings.Replace(f.profileYAML(), `/sub"`, `/sub?token=s3cr3t-query"`, 1)
	p := f.importProfile("家里", text).Info
	call(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: p.DraftRev, Note: "第一版"})
	link := f.link(p.Id, "手机")
	req, _ := http.NewRequest("GET", f.srv.URL+"/sub/"+link.Token, nil)
	req.Header.Set("User-Agent", "clash-verge/v2.0 (internal-ua-marker)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("device pull: %v %v", err, resp)
	}
	resp.Body.Close()
	if resp, _ := f.get("/sub/" + link.Token + "/geo/geosite"); resp.StatusCode != 200 {
		t.Fatalf("geo: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/NOSUCHTOKEN"); resp.StatusCode != 404 {
		t.Fatalf("unknown link: %d", resp.StatusCode)
	}

	// Publish a change, then go back to the first version.
	draft := f.draft(p.Id, p.DraftRev, text+"# 改动\n")
	f.publish(p.Id, draft.Rev)
	draft = f.draft(p.Id, draft.Rev, text)
	f.publish(p.Id, draft.Rev)
	rotated := call(f, f.RotateLink, &v1.RotateLinkRequest{Id: link.Id}).Link
	f.server.fetcher.Fetch(context.Background(), upstream.Request{Kind: upstream.KindRule, URL: f.upstream.URL + "/gone?token=s3cr3t-fail"})
	f.server.refreshPublished(context.Background())

	page := call(f, f.ListLogs, &v1.ListLogsRequest{})
	if page.Level != v1.LogLevel_LOG_LEVEL_DEBUG || len(page.Entries) == 0 {
		t.Fatalf("logs: %v", page)
	}
	panel, _ := json.Marshal(page)

	// Sign a second browser in, out again from the first, then change the password.
	jar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar}
	req = f.jsonRequest(rpc.SessionServiceLoginProcedure, `{"password":"correct horse"}`)
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")
	if resp, err = other.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("second login: %v %v", err, resp)
	}
	resp.Body.Close()
	sessions := call(f, f.ListSessions, &v1.ListSessionsRequest{}).Sessions
	var revoked string
	for _, session := range sessions {
		if !session.Current {
			revoked = session.Client.Name + " · " + session.Client.Os
			call(f, f.RevokeSession, &v1.RevokeSessionRequest{Id: session.Id})
		}
	}
	call(f, f.ChangePassword, &v1.ChangePasswordRequest{Current: "correct horse", Next: "battery staple"})
	base, _ := url.Parse(f.srv.URL)
	var cookie string
	for _, c := range f.client.Jar.Cookies(base) {
		cookie = c.Value
	}
	call(f, f.Logout, &v1.LogoutRequest{})

	origin := f.upstream.URL
	checks := map[string]map[string]string{
		"已设置管理员密码":            {"level": "info", "ip": "127.0.0.1"},
		"登录失败：密码不正确":          {"level": "warn", "ip": "127.0.0.1"},
		"已创建配置":               {"profile": "家里", "from": "yaml"},
		"已添加规则集":              {"ruleset": "广告", "ruleset_id": f.ads, "origin": origin},
		"订阅下载成功":              {"level": "info", "kind": "proxy", "source": origin, "status": "200"},
		"规则集下载成功":             {"source": origin},
		"GEO 数据库下载成功":         {"kind": "geo", "source": origin},
		"规则集下载失败":             {"level": "warn", "source": origin, "status": "404", "error": "上游返回 HTTP 404"},
		"已发布配置":               {"profile": "家里", "version": "2"},
		"已回滚配置":               {"profile": "家里", "version": "3", "restored": "1"},
		"已创建订阅链接":             {"link": "手机", "link_id": link.Id},
		"设备拉取配置":              {"link": "手机", "link_id": link.Id, "profile": "家里", "version": "1", "ip": "127.0.0.1", "client": "clash-verge"},
		"设备下载 GEO 数据库":        {"name": "geosite", "link": "手机", "profile": "家里"},
		"设备订阅链接无效":            {"level": "warn", "ip": "127.0.0.1"},
		"已更换订阅链接地址，旧地址失效":     {"link": "手机"},
		"后台刷新：所有缓存均在有效期内":     {"level": "debug"},
		"登录成功":                {"level": "info", "ip": "127.0.0.1", "device": revoked},
		"已注销登录会话":             {"level": "info", "device": revoked},
		"已修改管理员密码，其他浏览器已退出登录": {"level": "info", "ip": "127.0.0.1"},
		"已退出登录":               {"ip": "127.0.0.1"},
	}
	for msg, want := range checks {
		got := logged(t, msg)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", msg, k, got[k], v)
			}
		}
	}
	if got := logged(t, "订阅下载成功"); got["bytes"] == "" || got["duration"] == "" {
		t.Errorf("download: %v", got)
	}

	// Requests are recorded at debug level, excluding the log requests themselves.
	stored, _ := json.Marshal(logs.Recent(0))
	log := out.String()
	if !strings.Contains(log, "path=/sub/***/geo/geosite") || strings.Contains(log, rpc.SystemServiceListLogsProcedure) {
		t.Errorf("access log:\n%s", log)
	}
	secrets := []string{"internal-ua-marker", "Mozilla/5.0", "AppleWebKit/", "clash-verge/v2.0", "correct horse", "battery staple", "wrong-s3cr3t", "s3cr3t", "Bearer secret", f.code, link.Token, rotated.Token, "NOSUCHTOKEN", cookie}
	for _, where := range []string{log, string(stored), string(panel)} {
		for _, secret := range secrets {
			if secret != "" && strings.Contains(where, secret) {
				t.Fatalf("%q leaked into the log:\n%s", secret, where)
			}
		}
	}
}

func TestLogsNeedLogin(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	fail(f, f.ListLogs, &v1.ListLogsRequest{}, connect.CodeUnauthenticated)
	stream, err := f.WatchLogs(t.Context(), &v1.WatchLogsRequest{})
	if err == nil {
		defer stream.Close()
		_, err = stream.Receive()
	}
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous stream: %v", err)
	}
	f.login()
	page := call(f, f.ListLogs, &v1.ListLogsRequest{})
	if page.Level != v1.LogLevel_LOG_LEVEL_INFO || len(page.Entries) != 1 || page.Entries[0].Msg != "已设置管理员密码" {
		t.Fatalf("logs: %v", page)
	}
	if next := call(f, f.ListLogs, &v1.ListLogsRequest{After: page.Entries[0].Seq}); len(next.Entries) != 0 {
		t.Errorf("after newest: %v", next)
	}
}

func TestWatchLogsResumeAndRevocation(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	jar, _ := cookiejar.New(nil)
	other := connect.NewClient(connecthttp.NewTransport(&http.Client{Jar: jar, Timeout: 5 * time.Second}, f.srv.URL+"/api"))
	call(f, rpc.NewSessionServiceClient(other).Login, &v1.LoginRequest{Password: "correct horse"})
	history := call(f, f.ListLogs, &v1.ListLogsRequest{}).Entries
	last := history[len(history)-1].Seq
	client := rpc.NewSystemServiceClient(other)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := client.WatchLogs(ctx, &v1.WatchLogsRequest{After: last})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	first, err := stream.Receive()
	if err != nil || len(first.Entries) != 0 {
		t.Fatalf("expected no repeated history: %v %v", first, err)
	}
	slog.Info("test stream", "url", "https://example.org/?private-marker")
	batch, err := stream.Receive()
	if err != nil || len(batch.Entries) != 1 || batch.Entries[0].Seq <= last || batch.Entries[0].Msg != "test stream" || strings.Contains(batch.String(), "private-marker") {
		t.Fatalf("batch: %v %v", batch, err)
	}
	call(f, f.RevokeOtherSessions, &v1.RevokeOtherSessionsRequest{})
	slog.Info("after revocation")
	if _, err := stream.Receive(); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("revoked stream: %v", err)
	}
}

func TestServerErrorsAreLogged(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	handler := rpcErrors(func(context.Context, connect.Spec, connect.ServerStream) error { return store.ErrStorage })
	err := handler(t.Context(), connect.Spec{Procedure: rpc.ProfileServiceListProfilesProcedure}, nil)
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatal(err)
	}
	if got := logged(t, "请求处理失败"); got["level"] != "error" || got["code"] != "internal" || got["procedure"] != rpc.ProfileServiceListProfilesProcedure || got["error"] != store.ErrStorage.Error() {
		t.Errorf("logged: %v", got)
	}

	f := newFixture(t)
	f.login()
	f.store.Close()
	resp, err := f.client.Do(f.jsonRequest(rpc.ProfileServiceListProfilesProcedure, "{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 500 {
		t.Errorf("api without a database: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/ANYTOKEN"); resp.StatusCode != 500 {
		t.Errorf("device link without a database: %d", resp.StatusCode)
	}
	for _, msg := range []string{"无法读写登录会话", "无法读取订阅链接"} {
		if got := logged(t, msg); got["level"] != "error" {
			t.Errorf("%s: %v", msg, got)
		}
	}
}
