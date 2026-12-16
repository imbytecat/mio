package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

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
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Msg == msg {
			attrs := map[string]string{"level": entries[i].Level}
			for _, f := range entries[i].Attrs {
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
	if code := f.call("POST", "/api/session", map[string]string{"password": "wrong-s3cr3t"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}

	text := strings.Replace(f.profileYAML(), `/sub"`, `/sub?token=s3cr3t-query"`, 1)
	var p struct {
		ID       string
		DraftRev int64
	}
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "家里", "yaml": text}, &p); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": p.DraftRev, "note": "第一版"}, nil); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var link store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link)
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
	var draft struct{ Rev int64 }
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text + "# 改动\n", "rev": p.DraftRev}, &draft)
	f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil)
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": draft.Rev}, &draft)
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != 200 {
		t.Fatalf("roll back: %d", code)
	}

	var rotated store.Link
	f.call("POST", "/api/links/"+link.ID+"/rotate", nil, &rotated)
	f.server.fetcher.Fetch(context.Background(), upstream.Request{Kind: upstream.KindRule, URL: f.upstream.URL + "/gone?token=s3cr3t-fail"})
	f.server.refreshPublished(context.Background())

	var page struct {
		Level   string
		Entries []logs.Entry
	}
	if code := f.call("GET", "/api/logs", nil, &page); code != 200 || page.Level != "debug" || len(page.Entries) == 0 {
		t.Fatalf("logs: %d %s %d", code, page.Level, len(page.Entries))
	}
	panel, _ := json.Marshal(page)

	// Sign a second browser in, out again from the first, then change the password.
	jar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar}
	req, _ = http.NewRequest("POST", f.srv.URL+"/api/session", strings.NewReader(`{"password":"correct horse"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")
	if resp, err := other.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("second login: %v %v", err, resp)
	}
	var sessions []struct {
		ID      string
		Device  string
		Current bool
	}
	f.call("GET", "/api/sessions", nil, &sessions)
	var revoked string
	for _, s := range sessions {
		if !s.Current {
			revoked = s.Device
			f.call("DELETE", "/api/sessions/"+s.ID, nil, nil)
		}
	}
	if code := f.call("POST", "/api/password", map[string]string{"current": "correct horse", "next": "battery staple"}, nil); code != 200 {
		t.Fatalf("change password: %d", code)
	}
	base, _ := url.Parse(f.srv.URL)
	var cookie string
	for _, c := range f.client.Jar.Cookies(base) {
		cookie = c.Value
	}
	f.call("DELETE", "/api/session", nil, nil)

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
		"已创建订阅链接":             {"link": "手机", "link_id": link.ID},
		"设备拉取配置":              {"link": "手机", "link_id": link.ID, "profile": "家里", "version": "1", "ip": "127.0.0.1", "client": "clash-verge"},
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

	// Requests are recorded at debug level, the log page's own polling aside.
	stored, _ := json.Marshal(logs.Recent(0))
	log := out.String()
	if !strings.Contains(log, "path=/sub/***/geo/geosite") || strings.Contains(log, "path=/api/logs") {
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
	if code := f.call("GET", "/api/logs", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("without login: %d", code)
	}
	f.login()
	var page struct {
		Level   string
		Entries []logs.Entry
	}
	if code := f.call("GET", "/api/logs", nil, &page); code != 200 || page.Level != "info" || len(page.Entries) != 1 || page.Entries[0].Msg != "已设置管理员密码" {
		t.Fatalf("logs: %d %+v", code, page)
	}
	f.call("GET", fmt.Sprintf("/api/logs?after=%d", page.Entries[0].Seq), nil, &page)
	if page.Entries == nil || len(page.Entries) != 0 {
		t.Errorf("after the newest: %+v", page.Entries)
	}
}

func TestServerErrorsAreLogged(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	rec := httptest.NewRecorder()
	(&Server{}).serve(func(http.ResponseWriter, *http.Request) (any, error) {
		return nil, store.ErrStorage
	})(rec, httptest.NewRequest("GET", "/api/profiles", nil))
	if rec.Code != 500 {
		t.Fatalf("status: %d", rec.Code)
	}
	if got := logged(t, "请求处理失败"); got["level"] != "error" || got["status"] != "500" || got["path"] != "/api/profiles" || got["error"] != store.ErrStorage.Error() {
		t.Errorf("logged: %v", got)
	}

	f := newFixture(t)
	f.login()
	f.store.Close()
	if code := f.call("GET", "/api/profiles", nil, nil); code != 500 {
		t.Errorf("api without a database: %d", code)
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
