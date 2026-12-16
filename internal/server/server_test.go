package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
	"github.com/imbytecat/mio/internal/upstream"
)

const upstreamProxies = `proxies:
  - {name: HK 01, type: ss, server: 1.1.1.1, port: 8388, cipher: aes-128-gcm, password: x}
  - {name: US 01, type: ss, server: 2.2.2.2, port: 8388, cipher: aes-128-gcm, password: x}
`

type fixture struct {
	t        *testing.T
	server   *Server
	store    *store.Store
	srv      *httptest.Server
	client   *http.Client
	code     string
	upstream *httptest.Server
	hits     atomic.Int32
	moreAds  atomic.Bool
	// The sets of the rule library and the subscription of the node
	// library profileYAML uses, once it has added them.
	ads, google, airport string
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t}
	f.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		switch r.URL.Path {
		case "/sub":
			if r.Header.Get("Authorization") != "Bearer secret" {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=1073741824; expire=4102444800")
			io.WriteString(w, upstreamProxies)
		case "/sub2", "/sub3":
			if r.URL.Path == "/sub2" {
				w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=100; expire=4000000000")
			} else {
				w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=50")
			}
			io.WriteString(w, upstreamProxies)
		case "/ads.txt":
			io.WriteString(w, "+.ads.example\ntracker.example\n")
			if f.moreAds.Load() {
				io.WriteString(w, "+.new-ads.example\n")
			}
		case "/geosite.dat":
			io.WriteString(w, "GEOSITE")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.upstream.Close)

	st, err := store.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := auth.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	fetcher := upstream.New(ctx, st, &http.Client{Timeout: 5 * time.Second})
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Mio</title>")}}
	f.store = st
	f.server = New(st, a, fetcher, web, update.New("dev"))
	f.srv = httptest.NewServer(f.server.Handler())
	t.Cleanup(f.srv.Close)
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar}
	if f.code, err = a.SetupCode(); err != nil {
		t.Fatal(err)
	}
	return f
}

// call sends JSON and decodes the JSON reply into out when given.
func (f *fixture) call(method, path string, body any, out any) int {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, f.srv.URL+path, reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			f.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, data)
		}
	}
	return resp.StatusCode
}

func (f *fixture) get(path string) (*http.Response, string) {
	f.t.Helper()
	resp, err := http.Get(f.srv.URL + path)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, string(data)
}

func (f *fixture) login() {
	f.t.Helper()
	if status := f.call("POST", "/api/setup", map[string]string{"code": f.code, "password": "correct horse"}, nil); status != 200 {
		f.t.Fatalf("setup: %d", status)
	}
}

// ruleSet adds a set to the rule library and returns its ID.
func (f *fixture) ruleSet(spec map[string]any) string {
	f.t.Helper()
	var set struct{ ID string }
	if code := f.call("POST", "/api/rulesets", spec, &set); code != 200 {
		f.t.Fatalf("add rule set %v: %d", spec["name"], code)
	}
	return set.ID
}

// source adds a source to the node library and returns its ID.
func (f *fixture) source(spec map[string]any) string {
	f.t.Helper()
	var src struct{ ID string }
	if code := f.call("POST", "/api/sources", spec, &src); code != 200 {
		f.t.Fatalf("add source %v: %d", spec["name"], code)
	}
	return src.ID
}

// profileYAML is a config with a subscription of the node library and the
// rule library's sets of ads, downloaded, and of Google, written by hand.
func (f *fixture) profileYAML() string {
	f.t.Helper()
	if f.ads == "" {
		f.google = f.ruleSet(map[string]any{"name": "谷歌", "kind": "manual", "behavior": "domain", "text": "+.google.com"})
		f.ads = f.ruleSet(map[string]any{"name": "广告", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt"})
		f.airport = f.source(map[string]any{"name": "机场", "kind": "subscription", "url": f.upstream.URL + "/sub",
			"header": map[string][]string{"Authorization": {"Bearer secret"}}, "interval": 3600})
	}
	return fmt.Sprintf(`mixed-port: 7890
geox-url:
  geosite: "%[1]s/geosite.dat"
proxy-providers:
  airport: {type: http, url: "%[4]s"}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
  - {name: HK, type: url-test, use: [airport], filter: HK}
rule-providers:
  ads: {type: http, url: "%[2]s"}
  google: {type: http, url: "%[3]s"}
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,google,HK
  - MATCH,Proxy
`, f.upstream.URL, ruleset.Ref(f.ads), ruleset.Ref(f.google), source.Ref(f.airport))
}

type inspection struct {
	Error       string       `json:"error"`
	Diagnostics []diagnostic `json:"diagnostics"`
	Providers   map[string]struct {
		Status string
		Error  string
		Count  int
		Usage  *struct{ Total int64 }
	} `json:"providers"`
	RuleSets map[string]struct {
		Status string
		Count  int
	} `json:"ruleSets"`
	Groups map[string]struct {
		Members []string
		Pending []string
	} `json:"groups"`
}

func TestSetupAndSessions(t *testing.T) {
	f := newFixture(t)
	var status struct{ SetupRequired, Authenticated bool }
	f.call("GET", "/api/session", nil, &status)
	if !status.SetupRequired || status.Authenticated {
		t.Fatalf("fresh install: %+v", status)
	}
	if code := f.call("GET", "/api/profiles", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("profiles without login: %d", code)
	}
	if code := f.call("POST", "/api/setup", map[string]string{"code": "wrong", "password": "correct horse"}, nil); code != http.StatusUnauthorized {
		t.Errorf("wrong setup code: %d", code)
	}
	if code := f.call("POST", "/api/setup", map[string]string{"code": f.code, "password": "short"}, nil); code != http.StatusBadRequest {
		t.Errorf("short password: %d", code)
	}
	f.login()
	if code := f.call("POST", "/api/setup", map[string]string{"code": f.code, "password": "another one"}, nil); code != http.StatusConflict {
		t.Errorf("second setup: %d", code)
	}
	f.call("GET", "/api/session", nil, &status)
	if !status.Authenticated {
		t.Fatal("not signed in after setup")
	}
	if code := f.call("POST", "/api/password", map[string]string{"current": "wrong password", "next": "new password!"}, nil); code != http.StatusBadRequest {
		// Not 401: the panel would read that as an expired session.
		t.Errorf("password change with wrong current: %d", code)
	}
	if code := f.call("POST", "/api/password", map[string]string{"current": "correct horse", "next": "new password!"}, nil); code != 200 {
		t.Errorf("password change: %d", code)
	}
	f.call("GET", "/api/session", nil, &status)
	if !status.Authenticated {
		t.Error("password change signed out the current browser")
	}
	f.call("DELETE", "/api/session", nil, nil)
	if code := f.call("GET", "/api/profiles", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("after logout: %d", code)
	}
	if code := f.call("POST", "/api/session", map[string]string{"password": "new password!"}, nil); code != 200 {
		t.Errorf("login: %d", code)
	}
	// A browser on another site cannot drive the API.
	req, _ := http.NewRequest("POST", f.srv.URL+"/api/profiles", strings.NewReader(`{"name":"x","template":"blank"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site request: %d", resp.StatusCode)
	}
}

func TestSessionManagementAPI(t *testing.T) {
	f := newFixture(t)
	if code := f.call("DELETE", "/api/sessions/others", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request returned %d", code)
	}
	f.login()
	otherJar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: otherJar}
	req, _ := http.NewRequest("POST", f.srv.URL+"/api/session", strings.NewReader(`{"password":"correct horse"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; test-marker) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36")
	resp, err := other.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("second login: %d", resp.StatusCode)
	}
	resp, err = f.client.Get(f.srv.URL + "/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.Header.Get("Cache-Control") != "no-store" || strings.Contains(string(data), "test-marker") {
		t.Fatal("unexpected session response")
	}
	var list []auth.Session
	if err := json.Unmarshal(data, &list); err != nil || len(list) != 2 || !list[0].Current || list[1].Client.OS != "Windows" || list[1].Client.Name != "Chrome" || list[1].Client.Version != "140" {
		t.Fatal("missing session metadata")
	}
	var result struct{ Revoked int }
	if code := f.call("DELETE", "/api/sessions/others", nil, &result); code != 200 || result.Revoked != 1 {
		t.Fatalf("bulk logout %d: %+v", code, result)
	}
	resp, err = other.Get(f.srv.URL + "/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("signed out session status %d", resp.StatusCode)
	}
	if code := f.call("GET", "/api/sessions", nil, &list); code != 200 || len(list) != 1 || !list[0].Current {
		t.Fatal("current browser should still be signed in")
	}
}

func TestProfileLifecycle(t *testing.T) {
	f := newFixture(t)
	f.login()

	var p struct {
		ID       string
		DraftRev int64
		Draft    string
	}
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "minimal"}, &p); code != 200 || p.DraftRev != 1 {
		t.Fatalf("create: %d %+v", code, p)
	}
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "坏的", "yaml": "rules: [\n"}, nil); code != http.StatusBadRequest {
		t.Errorf("invalid YAML import: %d", code)
	}

	// Saving the draft returns an inspection; downloads start in the background.
	var saved struct {
		Rev        int64
		Inspection inspection
	}
	text := f.profileYAML()
	if code := f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": 1}, &saved); code != 200 || saved.Rev != 2 {
		t.Fatalf("save: %d %+v", code, saved)
	}
	var ins inspection
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.call("POST", "/api/inspect", map[string]string{"text": text}, &ins)
		if ins.Providers["airport"].Status == "ok" && ins.RuleSets["ads"].Status == "ok" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a := ins.Providers["airport"]; a.Status != "ok" || a.Count != 2 || a.Usage == nil || a.Usage.Total != 1<<30 {
		t.Errorf("provider state: %+v", a)
	}
	if ins.RuleSets["ads"].Count != 2 {
		t.Errorf("rule set state: %+v", ins.RuleSets["ads"])
	}
	if hk := ins.Groups["HK"].Members; len(hk) != 1 || hk[0] != "HK 01" {
		t.Errorf("HK members: %v", hk)
	}

	// A stale editor gets the current draft back.
	var conflict struct {
		Rev  int64
		Text string
	}
	if code := f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": "x: 1", "rev": 1}, &conflict); code != http.StatusConflict || conflict.Rev != 2 || conflict.Text != text {
		t.Errorf("conflict: %d %+v", code, conflict.Rev)
	}

	// Errors block publishing.
	broken := text + "  - DOMAIN,x.com,Nowhere\n"
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": broken, "rev": 2}, nil)
	var refused struct {
		Error       string
		Diagnostics []struct{ Level, Message string }
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": 3}, &refused); code != http.StatusUnprocessableEntity || len(refused.Diagnostics) == 0 {
		t.Errorf("publish with errors: %d %+v", code, refused)
	}
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": 3}, nil)
	var version struct{ Number int }
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": 4, "note": "初版"}, &version); code != 200 || version.Number != 1 {
		t.Fatalf("publish: %d %+v", code, version)
	}

	var link store.Link
	if code := f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link); code != 200 {
		t.Fatalf("link: %d", code)
	}

	// Devices get the config compiled: subscriptions and rule lists built
	// in, upstream addresses and credentials kept here.
	resp, body := f.get("/sub/" + link.Token)
	if resp.StatusCode != 200 || !json.Valid([]byte(body)) || !strings.Contains(body, `"type":"inline"`) || !strings.Contains(body, `"HK 01"`) ||
		!strings.Contains(body, `"+.ads.example"`) || strings.Contains(body, "secret") || strings.Contains(body, f.upstream.URL) {
		t.Fatalf("compiled config: %d\n%s", resp.StatusCode, body)
	}
	// What the device asked for, and got. A new slice each time: decoding
	// into the old one keeps the fields an entry leaves out.
	visitsOf := func() (list []store.Visit) {
		f.call("GET", "/api/links/"+link.ID+"/visits", nil, &list)
		return list
	}
	visits := visitsOf()
	if len(visits) != 1 || visits[0].Kind != store.VisitConfig || visits[0].Name != "mihomo" || visits[0].Version != 1 ||
		visits[0].Error != "" || visits[0].Agent == "" || visits[0].IP == "" {
		t.Errorf("visits: %+v", visits)
	}
	if resp, _ := f.get("/sub/" + link.Token + "?format=surge"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown format: %d", resp.StatusCode)
	}
	if visits = visitsOf(); len(visits) != 2 || visits[0].Name != "surge" || visits[0].Version != 0 || !strings.Contains(visits[0].Error, "不支持输出格式") {
		t.Errorf("refused visit: %+v", visits)
	}
	if !resp.Uncompressed {
		t.Error("the config was not sent compressed")
	}
	if !strings.Contains(resp.Header.Get("Subscription-Userinfo"), "total=1073741824") {
		t.Errorf("usage header: %q", resp.Header.Get("Subscription-Userinfo"))
	}
	// Geo databases come from Mio's copy.
	geo := f.srv.URL + "/sub/" + link.Token + "/geo/"
	if !strings.Contains(body, `"geosite":"`+geo+`geosite"`) {
		t.Errorf("geox-url:\n%s", body)
	}
	if resp, body := f.get("/sub/" + link.Token + "/geo/geosite"); resp.StatusCode != 200 || body != "GEOSITE" {
		t.Errorf("geosite: %d %q", resp.StatusCode, body)
	}
	if resp, _ := f.get("/sub/" + link.Token + "/geo/nope"); resp.StatusCode != 404 {
		t.Errorf("unknown database: %d", resp.StatusCode)
	}
	// The panel sees the databases and Mio's copies.
	var dbs []geoDatabase
	f.call("GET", "/api/geo", nil, &dbs)
	i := slices.IndexFunc(dbs, func(d geoDatabase) bool { return d.Name == "geosite" && !d.Default })
	if len(dbs) != len(profile.GeoNames) || !dbs[0].Default || dbs[0].Name != "geoip" || i != 1 ||
		dbs[i].URL != f.upstream.URL+"/geosite.dat" || dbs[i].Fetched == 0 || dbs[i].Size != len("GEOSITE") || !slices.Equal(dbs[i].Profiles, []string{"家里"}) {
		t.Errorf("Geo databases: %+v", dbs)
	}
	hits := f.hits.Load()
	if code := f.call("POST", "/api/geo/refresh", map[string]string{"url": dbs[i].URL}, &dbs); code != 200 || f.hits.Load() != hits+1 {
		t.Errorf("refresh a Geo database: %d", code)
	}
	if code := f.call("POST", "/api/geo/refresh", map[string]string{"url": f.upstream.URL + "/other"}, nil); code != http.StatusBadRequest {
		t.Errorf("refresh an address no profile uses: %d", code)
	}
	if visits = visitsOf(); len(visits) != 4 ||
		visits[1].Kind != store.VisitGeo || visits[1].Name != "geosite" || visits[1].Error != "" || visits[0].Error != "指定的 GEO 数据库不存在" {
		t.Errorf("Geo visits: %+v", visits)
	}

	// The compiled file is reused until a download it was built from changes.
	compiled := f.server.files.links[fileKey{link.ID, "mihomo"}]
	f.get("/sub/" + link.Token)
	if f.server.files.links[fileKey{link.ID, "mihomo"}] != compiled {
		t.Error("compiled again without a change")
	}
	// Links choose a client with ?format=, Mihomo when they don't.
	if resp, again := f.get("/sub/" + link.Token + "?format=mihomo"); resp.StatusCode != 200 || again != body ||
		resp.Header.Get("Content-Type") != "text/yaml; charset=utf-8" || f.server.files.links[fileKey{link.ID, "mihomo"}] != compiled {
		t.Errorf("?format=mihomo: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, msg := f.get("/sub/" + link.Token + "?format=surge"); resp.StatusCode != http.StatusBadRequest || !strings.Contains(msg, "不支持输出格式「surge」，可用格式为 mihomo") {
		t.Errorf("unknown format: %d %q", resp.StatusCode, msg)
	}
	// Mio downloads outdated sources of published configs in the background.
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	hits = f.hits.Load()
	f.moreAds.Store(true)
	f.server.refreshPublished(t.Context())
	// The subscription, the rule list and the Geo database devices fetched.
	if n := f.hits.Load() - hits; n != 3 {
		t.Errorf("%d downloads in the background, want 3", n)
	}
	if _, body := f.get("/sub/" + link.Token); f.server.files.links[fileKey{link.ID, "mihomo"}] == compiled || !strings.Contains(body, "+.new-ads.example") {
		t.Errorf("not compiled again after a download changed:\n%s", body)
	}

	// A config that cannot be compiled is not published.
	gone := f.ruleSet(map[string]any{"name": "失效", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/missing.txt"})
	missing := strings.Replace(text, "rules:\n", "  gone: {type: http, url: "+ruleset.Ref(gone)+"}\nrules:\n  - RULE-SET,gone,DIRECT\n", 1)
	var draft struct{ Rev int64 }
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": missing, "rev": 4}, &draft)
	var refusedCompile struct{ Error string }
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, &refusedCompile); code != http.StatusUnprocessableEntity ||
		!strings.Contains(refusedCompile.Error, "规则集「gone」下载失败：上游返回 HTTP 404") {
		t.Errorf("publish without a rule list: %d %+v", code, refusedCompile)
	}
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": draft.Rev}, &draft)

	// Drafts never reach devices until published.
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text + "# 草稿\n", "rev": draft.Rev}, nil)
	if _, body = f.get("/sub/" + link.Token); strings.Contains(body, "# 草稿") {
		t.Error("draft leaked to devices")
	}

	var rotated store.Link
	f.call("POST", "/api/links/"+link.ID+"/rotate", nil, &rotated)
	if resp, _ := f.get("/sub/" + link.Token); resp.StatusCode != 404 {
		t.Errorf("old token after rotation: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/" + rotated.Token); resp.StatusCode != 200 {
		t.Errorf("new token: %d", resp.StatusCode)
	}

	var unpublished struct{ ID string }
	f.call("POST", "/api/profiles", map[string]string{"name": "空", "template": "blank"}, &unpublished)
	var link2 store.Link
	f.call("POST", "/api/profiles/"+unpublished.ID+"/links", map[string]string{"label": "x"}, &link2)
	if resp, _ := f.get("/sub/" + link2.Token); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("unpublished profile: %d", resp.StatusCode)
	}
}

// Mio forgets downloads no config uses anymore, and files of deleted links.
func TestPrune(t *testing.T) {
	f := newFixture(t)
	f.login()
	var p struct {
		ID       string
		DraftRev int64
	}
	f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "blank"}, &p)
	text := f.profileYAML()
	var draft struct{ Rev int64 }
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": p.DraftRev}, &draft)
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var kept, deleted store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &kept)
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "旧手机"}, &deleted)
	f.get("/sub/" + kept.Token)
	f.get("/sub/" + kept.Token + "/geo/geosite")
	f.get("/sub/" + deleted.Token)
	f.call("DELETE", "/api/links/"+deleted.ID, nil, nil)

	// The library keeps its lists current whether a profile uses them or
	// only a draft does, and forgets the ones deleted from it.
	more := f.ruleSet(map[string]any{"name": "更多", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt?more"})
	spare := f.ruleSet(map[string]any{"name": "备用", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt?spare"})
	old := f.ruleSet(map[string]any{"name": "旧的", "kind": "remote", "behavior": "domain", "url": f.upstream.URL + "/ads.txt?old"})
	for _, id := range []string{more, spare, old} {
		f.call("POST", "/api/rulesets/"+id+"/refresh", nil, nil)
	}
	f.call("DELETE", "/api/rulesets/"+old, nil, nil)
	withMore := strings.Replace(text, "rules:\n", "  more: {type: http, url: "+ruleset.Ref(more)+"}\nrules:\n  - RULE-SET,more,DIRECT\n", 1)
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": withMore, "rev": draft.Rev}, &draft)

	// All of it was last downloaded a week ago, like a subscription since
	// removed. A URL being typed failed just now.
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	week := time.Now().Add(-7 * 24 * time.Hour).Unix()
	f.store.PutSnapshot(&store.Snapshot{Key: "removed", URL: "https://removed.example/sub", Fetched: week, Attempted: week, Body: []byte("x")})
	f.store.FailSnapshot("typing", "https://exampl", time.Now().Unix(), "无法连接")
	downloads := func() string {
		rows, err := f.store.DB().Query(`SELECT url FROM upstream ORDER BY url`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var urls []string
		for rows.Next() {
			var u string
			rows.Scan(&u)
			urls = append(urls, strings.TrimPrefix(u, f.upstream.URL))
		}
		return strings.Join(urls, " ")
	}

	// A draft Mio cannot read may name anything, so nothing goes.
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": "rules: [\n", "rev": draft.Rev}, &draft)
	f.server.prune()
	if got := downloads(); !strings.Contains(got, "removed.example") {
		t.Errorf("pruned with an unreadable draft: %s", got)
	}
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": withMore, "rev": draft.Rev}, &draft)
	f.server.prune()
	if got, want := downloads(), "/ads.txt /ads.txt?more /ads.txt?spare /geosite.dat /sub https://exampl"; got != want {
		t.Errorf("downloads kept:\n got %s\nwant %s", got, want)
	}
	if f.server.files.links[fileKey{kept.ID, "mihomo"}] == nil || f.server.files.links[fileKey{deleted.ID, "mihomo"}] != nil {
		t.Errorf("compiled files: %v", f.server.files.links)
	}
}

func TestTools(t *testing.T) {
	f := newFixture(t)
	f.login()
	var res struct {
		Match *struct {
			Index  int
			Target string
		}
		Unknown []struct{ Index int }
	}
	text := "proxy-groups:\n  - {name: P, type: select, proxies: [DIRECT]}\nrules:\n  - DOMAIN-SUFFIX,google.com,P\n  - MATCH,DIRECT\n"
	if code := f.call("POST", "/api/resolve", map[string]string{"text": text, "target": "https://www.google.com"}, &res); code != 200 || res.Match == nil || res.Match.Target != "P" {
		t.Errorf("resolve: %d %+v", code, res.Match)
	}
	var converted struct {
		Format  string
		Proxies []struct{ YAML, Name, Type string }
		Skipped []node.Skipped
	}
	f.call("POST", "/api/convert", map[string]string{"text": "trojan://pw@example.com:443#Tokyo\n"}, &converted)
	if converted.Format != "节点链接" || len(converted.Proxies) != 1 || converted.Proxies[0].Name != "Tokyo" || !strings.HasPrefix(converted.Proxies[0].YAML, "{name: Tokyo, type: trojan") || converted.Skipped == nil || len(converted.Skipped) != 0 {
		t.Errorf("convert: %+v", converted)
	}
	converted.Skipped = nil
	f.call("POST", "/api/convert", map[string]string{"text": "trojan://pw@example.com:443#Tokyo\nhello\n"}, &converted)
	if len(converted.Proxies) != 1 || len(converted.Skipped) != 1 || converted.Skipped[0].Line != 2 || converted.Skipped[0].Text != "hello" || converted.Skipped[0].Reason == "" {
		t.Errorf("convert with a line that is not a node: %+v", converted)
	}
	var compiled struct {
		Text, Error string
		Bytes, Gzip int
	}
	f.call("POST", "/api/compile", map[string]string{"text": "rules:\n  - GEOSITE,cn,DIRECT\n"}, &compiled)
	if !strings.Contains(compiled.Text, "  geosite: http://") || !strings.Contains(compiled.Text, "/sub/<令牌>/geo/geosite") ||
		compiled.Bytes == 0 || compiled.Gzip == 0 {
		t.Errorf("compile preview: %+v", compiled)
	}
	var targets []struct {
		ID, Name, Install string
		NativeSettings    []string
	}
	if f.call("GET", "/api/targets", nil, &targets); len(targets) == 0 || targets[0].ID != "mihomo" || targets[0].Install == "" || len(targets[0].NativeSettings) == 0 {
		t.Errorf("targets: %+v", targets)
	}
	gone := f.source(map[string]any{"name": "失效", "kind": "subscription", "url": f.upstream.URL + "/gone"})
	text = fmt.Sprintf("proxy-providers:\n  a: {type: http, url: \"%s\"}\n", source.Ref(gone))
	if code := f.call("POST", "/api/compile", map[string]string{"text": text}, &compiled); code != 400 || !strings.Contains(compiled.Error, "「a」下载失败") {
		t.Errorf("compile preview without a download: %d %+v", code, compiled)
	}
}

func TestPanelAndHeaders(t *testing.T) {
	f := newFixture(t)
	resp, body := f.get("/rules")
	if resp.StatusCode != 200 || !strings.Contains(body, "<title>Mio</title>") {
		t.Errorf("SPA route: %d", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("CSP: %q", csp)
	}
	if resp, _ := f.get("/missing.js"); resp.StatusCode != 404 {
		t.Errorf("missing file: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/api/nothing"); resp.StatusCode != 404 {
		t.Errorf("unknown API: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/unknown-token"); resp.StatusCode != 404 {
		t.Errorf("unknown token: %d", resp.StatusCode)
	}
}

// Devices are shown the traffic and expiry of the subscription the profile
// chooses, all of them added up, or the first that reports them.
func TestUsageHeader(t *testing.T) {
	f := newFixture(t)
	f.login()
	var p struct {
		ID       string
		DraftRev int64
	}
	f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "blank"}, &p)
	plain := f.source(map[string]any{"name": "plain", "kind": "subscription", "url": f.upstream.URL + "/sub3"})
	main := f.source(map[string]any{"name": "main", "kind": "subscription", "url": f.upstream.URL + "/sub2", "prefix": "B "})
	text := fmt.Sprintf(`proxy-providers:
  plain: {type: http, url: "%s"}
  main: {type: http, url: "%s"}
proxy-groups:
  - {name: Proxy, type: select, use: [plain, main]}
rules:
  - MATCH,Proxy
`, source.Ref(plain), source.Ref(main))
	var draft struct{ Rev int64 }
	f.call("PUT", "/api/profiles/"+p.ID+"/draft", map[string]any{"text": text, "rev": p.DraftRev}, &draft)
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": draft.Rev}, nil); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var link store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link)
	usage := func(choice string) string {
		t.Helper()
		if code := f.call("PUT", "/api/profiles/"+p.ID+"/usage", map[string]string{"usage": choice}, nil); code != 200 {
			t.Fatalf("set usage %q: %d", choice, code)
		}
		resp, _ := f.get("/sub/" + link.Token)
		return resp.Header.Get("Subscription-Userinfo")
	}
	// In order: the choice stored last is checked below.
	for _, c := range []struct{ choice, want string }{
		{"", "upload=1; download=2; total=50"},
		{"main", "upload=10; download=20; total=100; expire=4000000000"},
		{"*", "upload=11; download=22; total=150; expire=4000000000"},
		{"gone", "upload=1; download=2; total=50"},
	} {
		if got := usage(c.choice); got != c.want {
			t.Errorf("usage %q: %q, want %q", c.choice, got, c.want)
		}
	}
	var got struct{ Usage string }
	if f.call("GET", "/api/profiles/"+p.ID, nil, &got); got.Usage != "gone" {
		t.Errorf("stored usage: %q", got.Usage)
	}
}
