package server

import (
	"context"
	"errors"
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

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/geotest"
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
	rpc.SessionServiceClient
	rpc.McpKeyServiceClient
	rpc.SystemServiceClient
	rpc.ProfileServiceClient
	rpc.SubscriptionServiceClient
	rpc.SourceServiceClient
	rpc.RuleSetServiceClient
	rpc.ConfigServiceClient
	rpc.GeoServiceClient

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

// siteDatabase is the Geo database profileYAML names.
var siteDatabase = geotest.GeoSite(map[string][]string{"cn": {"domain:example.cn"}})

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
			w.Write(siteDatabase)
		case "/small/geosite.dat":
			w.Write(geotest.GeoSite(map[string][]string{"cn": {"domain:example.cn"}, "openai": {"domain:openai.com", "full:chat.example.com"}}))
		case "/slow/geosite.dat":
			<-r.Context().Done()
		case "/small/geoip.dat":
			w.Write(geotest.GeoIP(map[string][]string{"cn": {"1.0.1.0/24"}}))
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
	fetcher := upstream.New(ctx, st, &http.Client{Timeout: 5 * time.Second, Transport: offline{}})
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Mio</title>")}}
	f.store = st
	f.server = New(ctx, st, a, fetcher, web, update.New("dev"))
	f.srv = httptest.NewServer(f.server.Handler())
	t.Cleanup(f.srv.Close)
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar, Timeout: 10 * time.Second}
	client := connect.NewClient(connecthttp.NewTransport(f.client, f.srv.URL+"/api"))
	f.SessionServiceClient = rpc.NewSessionServiceClient(client)
	f.McpKeyServiceClient = rpc.NewMcpKeyServiceClient(client)
	f.SystemServiceClient = rpc.NewSystemServiceClient(client)
	f.ProfileServiceClient = rpc.NewProfileServiceClient(client)
	f.SubscriptionServiceClient = rpc.NewSubscriptionServiceClient(client)
	f.SourceServiceClient = rpc.NewSourceServiceClient(client)
	f.RuleSetServiceClient = rpc.NewRuleSetServiceClient(client)
	f.ConfigServiceClient = rpc.NewConfigServiceClient(client)
	f.GeoServiceClient = rpc.NewGeoServiceClient(client)

	if f.code, err = a.SetupCode(); err != nil {
		t.Fatal(err)
	}
	return f
}

func call[Req, Res any](f *fixture, method func(context.Context, *Req) (*Res, error), req *Req) *Res {
	f.t.Helper()
	result, err := method(f.t.Context(), req)
	if err != nil {
		f.t.Fatalf("%T: %v", req, err)
	}
	return result
}

func fail[Req, Res any](f *fixture, method func(context.Context, *Req) (*Res, error), req *Req, want connect.Code) *connect.Error {
	f.t.Helper()
	_, err := method(f.t.Context(), req)
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != want {
		f.t.Fatalf("%T: got %v, want %v", req, err, want)
	}
	return ce
}

func detail[T any](t *testing.T, err *connect.Error) T {
	t.Helper()
	if len(err.Details()) != 1 {
		t.Fatalf("missing detail: %v", err)
	}
	msg, decodeErr := connectproto.UnmarshalErrorDetail(err.Details()[0])
	out, ok := any(msg).(T)
	if !ok || decodeErr != nil {
		t.Fatalf("detail %T: %v", msg, decodeErr)
	}
	return out
}

func (f *fixture) jsonRequest(method, body string) *http.Request {
	f.t.Helper()
	req, err := http.NewRequest("POST", f.srv.URL+"/api"+method, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	return req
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

const (
	subscription = v1.SourceKind_SOURCE_KIND_SUBSCRIPTION
	nodes        = v1.SourceKind_SOURCE_KIND_NODES
	manualSet    = v1.RuleSetKind_RULE_SET_KIND_MANUAL
	remoteSet    = v1.RuleSetKind_RULE_SET_KIND_REMOTE
	domain       = v1.RuleBehavior_RULE_BEHAVIOR_DOMAIN
	classical    = v1.RuleBehavior_RULE_BEHAVIOR_CLASSICAL
	ipcidr       = v1.RuleBehavior_RULE_BEHAVIOR_IPCIDR
	ready        = v1.SourceStatus_SOURCE_STATUS_OK
	staleState   = v1.SourceStatus_SOURCE_STATUS_STALE
	local        = v1.SourceStatus_SOURCE_STATUS_LOCAL
	failedState  = v1.SourceStatus_SOURCE_STATUS_ERROR
)

// offline reaches the test's own servers only, so that no test depends on
// what the real Geo databases hold, or on there being a network.
type offline struct{}

func (offline) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "127.0.0.1" {
		return nil, errors.New("tests stay offline")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (f *fixture) login() {
	f.t.Helper()
	call(f, f.Setup, &v1.SetupRequest{Code: f.code, Password: "correct horse"})
}
func (f *fixture) template(name, template string, ids ...string) *v1.Profile {
	f.t.Helper()
	return call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: name, Input: &v1.CreateProfileRequest_Template{Template: &v1.TemplateSelection{Id: template, SourceIds: ids}}}).Profile
}
func (f *fixture) importProfile(name, text string) *v1.Profile {
	f.t.Helper()
	return call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: name, Input: &v1.CreateProfileRequest_Yaml{Yaml: text}}).Profile
}
func (f *fixture) draft(id string, rev int64, text string) *v1.SaveDraftResponse {
	f.t.Helper()
	return call(f, f.SaveDraft, &v1.SaveDraftRequest{Id: id, Rev: rev, Text: text})
}
func (f *fixture) publish(id string, rev int64) *v1.VersionInfo {
	f.t.Helper()
	return call(f, f.Publish, &v1.PublishRequest{Id: id, Rev: rev}).Version
}
func (f *fixture) link(profile, label string) *v1.SubscriptionLink {
	f.t.Helper()
	return call(f, f.CreateLink, &v1.CreateLinkRequest{ProfileId: profile, Label: label}).Link
}

// compiled is the file Mio keeps for a link.
func (f *fixture) compiled(link string) *compiledFile {
	file, _ := f.server.files.Load(fileKey{link, "mihomo"})
	out, _ := file.(*compiledFile)
	return out
}
func (f *fixture) ruleSet(spec *v1.RuleSetSpec) *v1.RuleSet {
	f.t.Helper()
	return call(f, f.CreateRuleSet, &v1.CreateRuleSetRequest{Spec: spec}).RuleSet
}
func (f *fixture) source(spec *v1.SourceSpec) *v1.Source {
	f.t.Helper()
	return call(f, f.CreateSource, &v1.CreateSourceRequest{Spec: spec}).Source
}
func (f *fixture) inspect(text string) *v1.Inspection {
	f.t.Helper()
	return call(f, f.Inspect, &v1.InspectRequest{Text: text}).Inspection
}
func (f *fixture) remote(name, path string) string {
	f.t.Helper()
	return f.ruleSet(&v1.RuleSetSpec{Name: name, Kind: remoteSet, Behavior: domain, Url: f.upstream.URL + path}).Id
}

// profileYAML is a config with a subscription of the node library and the
// rule library's sets of ads, downloaded, and of Google, written by hand.
func (f *fixture) profileYAML() string {
	f.t.Helper()
	if f.ads == "" {
		f.google = f.ruleSet(&v1.RuleSetSpec{Name: "谷歌", Kind: manualSet, Behavior: domain, Text: "+.google.com"}).Id
		f.ads = f.remote("广告", "/ads.txt")
		f.airport = f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub",
			Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"Bearer secret"}}}, IntervalSeconds: 3600}).Id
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

func TestSetupAndSessions(t *testing.T) {
	f := newFixture(t)
	status := call(f, f.GetSession, &v1.GetSessionRequest{})
	if !status.SetupRequired || status.Authenticated {
		t.Fatalf("fresh install: %v", status)
	}
	fail(f, f.ListProfiles, &v1.ListProfilesRequest{}, connect.CodeUnauthenticated)
	fail(f, f.Setup, &v1.SetupRequest{Code: "wrong", Password: "correct horse"}, connect.CodeUnauthenticated)
	fail(f, f.Setup, &v1.SetupRequest{Code: f.code, Password: "short"}, connect.CodeInvalidArgument)
	f.login()
	fail(f, f.Setup, &v1.SetupRequest{Code: f.code, Password: "another one"}, connect.CodeAlreadyExists)
	if !call(f, f.GetSession, &v1.GetSessionRequest{}).Authenticated {
		t.Fatal("not signed in after setup")
	}
	fail(f, f.ChangePassword, &v1.ChangePasswordRequest{Current: "wrong password", Next: "new password!"}, connect.CodePermissionDenied)
	call(f, f.ChangePassword, &v1.ChangePasswordRequest{Current: "correct horse", Next: "new password!"})
	if !call(f, f.GetSession, &v1.GetSessionRequest{}).Authenticated {
		t.Fatal("password change signed out current browser")
	}
	call(f, f.Logout, &v1.LogoutRequest{})
	fail(f, f.ListProfiles, &v1.ListProfilesRequest{}, connect.CodeUnauthenticated)
	call(f, f.Login, &v1.LoginRequest{Password: "new password!"})

	req := f.jsonRequest(rpc.ProfileServiceCreateProfileProcedure, `{"name":"x","template":{"id":"blank"}}`)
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
	fail(f, f.RevokeOtherSessions, &v1.RevokeOtherSessionsRequest{}, connect.CodeUnauthenticated)
	f.login()
	jar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar}
	req := f.jsonRequest(rpc.SessionServiceLoginProcedure, `{"password":"correct horse"}`)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; test-marker) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36")
	resp, err := other.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("second login: %d", resp.StatusCode)
	}
	resp, err = f.client.Do(f.jsonRequest(rpc.SessionServiceListSessionsProcedure, "{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.Header.Get("Cache-Control") != "no-store" || strings.Contains(string(data), "test-marker") {
		t.Fatal("unexpected session response")
	}
	var result v1.ListSessionsResponse
	if err := protojson.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	list := result.Sessions
	if len(list) != 2 || !list[0].Current || list[1].Client.Os != "Windows" || list[1].Client.Name != "Chrome" || list[1].Client.Version != "140" {
		t.Fatal("missing session metadata")
	}
	if n := call(f, f.RevokeOtherSessions, &v1.RevokeOtherSessionsRequest{}).Revoked; n != 1 {
		t.Fatalf("revoked %d sessions", n)
	}
	resp, err = other.Do(f.jsonRequest(rpc.SessionServiceListSessionsProcedure, "{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("signed out session status %d", resp.StatusCode)
	}
	if list := call(f, f.ListSessions, &v1.ListSessionsRequest{}).Sessions; len(list) != 1 || !list[0].Current {
		t.Fatal("current browser should still be signed in")
	}
}

func TestProfileLifecycle(t *testing.T) {
	f := newFixture(t)
	f.login()

	p := f.template("家里", "minimal").Info
	if p.DraftRev != 1 {
		t.Fatalf("first revision: %d", p.DraftRev)
	}
	fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "坏的", Input: &v1.CreateProfileRequest_Yaml{Yaml: "rules: [\n"}}, connect.CodeInvalidArgument)
	text := f.profileYAML()
	saved := f.draft(p.Id, 1, text)
	if saved.Rev != 2 || saved.Inspection == nil {
		t.Fatalf("save: %v", saved)
	}
	var ins *v1.Inspection
	deadline := time.Now().Add(5 * time.Second)
	for {
		ins = f.inspect(text)
		if ins.Providers["airport"].Status == ready && ins.RuleSets["ads"].Status == ready || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a := ins.Providers["airport"]; a.Status != ready || a.Count != 2 || a.Usage == nil || a.Usage.Total != 1<<30 {
		t.Errorf("provider state: %+v", a)
	}
	if ins.RuleSets["ads"].Count != 2 {
		t.Errorf("rule set state: %+v", ins.RuleSets["ads"])
	}
	if hk := ins.Groups["HK"].Members; len(hk) != 1 || hk[0] != "HK 01" {
		t.Errorf("HK members: %v", hk)
	}

	// A stale editor gets the current draft back.
	conflict := detail[*v1.DraftConflict](t, fail(f, f.SaveDraft, &v1.SaveDraftRequest{Id: p.Id, Rev: 1, Text: "x: 1"}, connect.CodeAborted))
	if conflict.Rev != 2 || conflict.Text != text {
		t.Errorf("conflict: %v", conflict)
	}
	broken := text + "  - DOMAIN,x.com,Nowhere\n"
	f.draft(p.Id, 2, broken)
	refused := detail[*v1.PublishDiagnostics](t, fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: 3}, connect.CodeFailedPrecondition))
	if len(refused.Diagnostics) == 0 {
		t.Fatal("no publish diagnostics")
	}
	f.draft(p.Id, 3, text)
	version := call(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: 4, Note: "初版"}).Version
	if version.Number != 1 {
		t.Fatalf("publish: %v", version)
	}
	link := f.link(p.Id, "手机")
	// Devices get the config compiled: subscriptions and rule lists built
	// in, upstream addresses and credentials kept here.
	resp, body := f.get("/sub/" + link.Token)
	if resp.StatusCode != 200 || !strings.Contains(body, "type: inline") || !strings.Contains(body, "proxies: [HK 01]") ||
		!strings.Contains(body, "- +.ads.example\n") ||
		strings.Contains(body, "secret") || strings.Contains(body, f.upstream.URL) {
		t.Fatalf("compiled config: %d\n%s", resp.StatusCode, body)
	}
	visitsOf := func() []*v1.Visit {
		return call(f, f.ListVisits, &v1.ListVisitsRequest{LinkId: link.Id}).Visits
	}
	visits := visitsOf()
	if len(visits) != 1 || visits[0].Kind != v1.VisitKind_VISIT_KIND_CONFIG || visits[0].Name != "mihomo" || visits[0].Version != 1 ||
		visits[0].Error != "" || visits[0].Client == nil || visits[0].Ip == "" {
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
	if !strings.Contains(body, "  geosite: "+geo+"geosite\n") {
		t.Errorf("geox-url:\n%s", body)
	}
	if resp, body := f.get("/sub/" + link.Token + "/geo/geosite"); resp.StatusCode != 200 || body != string(siteDatabase) || resp.Header.Get("ETag") == "" {
		t.Errorf("geosite: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if resp, _ := f.get("/sub/" + link.Token + "/geo/nope"); resp.StatusCode != 404 {
		t.Errorf("unknown database: %d", resp.StatusCode)
	}
	// The panel sees the databases and Mio's copies.
	dbs := call(f, f.ListGeoDatabases, &v1.ListGeoDatabasesRequest{}).Databases
	i := slices.IndexFunc(dbs, func(d *v1.GeoDatabase) bool { return d.Name == "geosite" && !d.IsDefault })
	if len(dbs) != len(profile.GeoNames) || !dbs[0].IsDefault || dbs[0].Name != "geoip" || i != 1 ||
		dbs[i].Url != f.upstream.URL+"/geosite.dat" || dbs[i].Fetched == 0 || dbs[i].Size != int64(len(siteDatabase)) || !slices.Equal(dbs[i].Profiles, []string{"家里"}) {
		t.Errorf("Geo databases: %+v", dbs)
	}
	hits := f.hits.Load()
	call(f, f.RefreshGeoDatabase, &v1.RefreshGeoDatabaseRequest{Url: dbs[i].Url})
	if f.hits.Load() != hits+1 {
		t.Error("expected one Geo refresh")
	}
	fail(f, f.RefreshGeoDatabase, &v1.RefreshGeoDatabaseRequest{Url: f.upstream.URL + "/other"}, connect.CodeInvalidArgument)
	if visits = visitsOf(); len(visits) != 4 ||
		visits[1].Kind != v1.VisitKind_VISIT_KIND_GEO || visits[1].Name != "geosite" || visits[1].Error != "" || visits[0].Error != "指定的 GEO 数据库不存在" {
		t.Errorf("Geo visits: %+v", visits)
	}

	// The compiled file is reused until a download it was built from changes.
	f.get("/sub/" + link.Token)
	compiled := f.compiled(link.Id)
	f.get("/sub/" + link.Token)
	if f.compiled(link.Id) != compiled {
		t.Error("compiled again without a change")
	}
	// Links choose a client with ?format=, Mihomo when they don't.
	if resp, again := f.get("/sub/" + link.Token + "?format=mihomo"); resp.StatusCode != 200 || again != body ||
		resp.Header.Get("Content-Type") != "text/yaml; charset=utf-8" || f.compiled(link.Id) != compiled {
		t.Errorf("?format=mihomo: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, msg := f.get("/sub/" + link.Token + "?format=surge"); resp.StatusCode != http.StatusBadRequest || !strings.Contains(msg, "不支持输出格式「surge」，可用格式为 mihomo、sing-box、dae") {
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
	if _, body := f.get("/sub/" + link.Token); f.compiled(link.Id) == compiled || !strings.Contains(body, "+.new-ads.example") {
		t.Errorf("not compiled again after a download changed:\n%s", body)
	}

	// A config that cannot be compiled is not published.
	gone := f.remote("失效", "/missing.txt")
	missing := strings.Replace(text, "rules:\n", "  gone: {type: http, url: "+ruleset.Ref(gone)+"}\nrules:\n  - RULE-SET,gone,DIRECT\n", 1)
	draft := f.draft(p.Id, 4, missing)
	refusedCompile := fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)
	if !strings.Contains(refusedCompile.Message(), "规则集「gone」下载失败：上游返回 HTTP 404") {
		t.Errorf("publish without a rule list: %v", refusedCompile)
	}
	draft = f.draft(p.Id, draft.Rev, text)
	f.draft(p.Id, draft.Rev, text+"# 草稿\n")
	if _, body = f.get("/sub/" + link.Token); strings.Contains(body, "# 草稿") {
		t.Error("draft leaked to devices")
	}

	rotated := call(f, f.RotateLink, &v1.RotateLinkRequest{Id: link.Id}).Link
	if resp, _ := f.get("/sub/" + link.Token); resp.StatusCode != 404 {
		t.Errorf("old token after rotation: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/" + rotated.Token); resp.StatusCode != 200 {
		t.Errorf("new token: %d", resp.StatusCode)
	}

	unpublished := f.template("空", "blank")
	link2 := f.link(unpublished.Info.Id, "x")
	if resp, _ := f.get("/sub/" + link2.Token); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("unpublished profile: %d", resp.StatusCode)
	}
}

// Mio forgets downloads no config uses anymore, and files of deleted links.
func TestPrune(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("家里", "blank").Info
	text := f.profileYAML()
	draft := f.draft(p.Id, p.DraftRev, text)
	f.publish(p.Id, draft.Rev)
	kept := f.link(p.Id, "手机")
	deleted := f.link(p.Id, "旧手机")
	f.get("/sub/" + kept.Token)
	f.get("/sub/" + kept.Token + "/geo/geosite")
	f.get("/sub/" + deleted.Token)
	call(f, f.DeleteLink, &v1.DeleteLinkRequest{Id: deleted.Id})

	// The library keeps its lists current whether a profile uses them or
	// only a draft does, and forgets the ones deleted from it.
	more := f.remote("更多", "/ads.txt?more")
	spare := f.remote("备用", "/ads.txt?spare")
	old := f.remote("旧的", "/ads.txt?old")
	for _, id := range []string{more, spare, old} {
		call(f, f.RefreshRuleSet, &v1.RefreshRuleSetRequest{Id: id})
	}
	call(f, f.DeleteRuleSet, &v1.DeleteRuleSetRequest{Id: old})
	withMore := strings.Replace(text, "rules:\n", "  more: {type: http, url: "+ruleset.Ref(more)+"}\nrules:\n  - RULE-SET,more,DIRECT\n", 1)
	draft = f.draft(p.Id, draft.Rev, withMore)

	// All of it was last downloaded a week ago, like a subscription since
	// removed. A URL being typed failed just now.
	if _, err := f.store.DB().Exec(`UPDATE upstream SET fetched = fetched - 7 * 86400, attempted = attempted - 7 * 86400`); err != nil {
		t.Fatal(err)
	}
	week := time.Now().Add(-7 * 24 * time.Hour).Unix()
	f.store.PutSnapshot(&store.Snapshot{Key: "removed", Fetched: week, Attempted: week, Body: []byte("x")})
	f.store.FailSnapshot("typing", time.Now().Unix(), "无法连接")
	names := map[string]string{"removed": "removed", "typing": "typing", geoRequest(f.upstream.URL + "/geosite.dat").Key(): "geosite"}
	for _, path := range []string{"/ads.txt", "/ads.txt?more", "/ads.txt?spare", "/ads.txt?old"} {
		names[ruleset.Spec{URL: f.upstream.URL + path}.Request().Key()] = path
	}
	if airport, err := f.server.sources.Get(f.airport); err != nil {
		t.Fatal(err)
	} else {
		names[airport.Spec.Request().Key()] = "airport"
	}
	downloads := func() string {
		var left []string
		for key, name := range names {
			if _, err := f.store.SnapshotInfo(key); err == nil {
				left = append(left, name)
			}
		}
		slices.Sort(left)
		return strings.Join(left, " ")
	}

	// A draft Mio cannot read may name anything, so nothing goes.
	draft = f.draft(p.Id, draft.Rev, "rules: [\n")
	f.server.prune()
	if got, want := downloads(), "/ads.txt /ads.txt?more /ads.txt?old /ads.txt?spare airport geosite removed typing"; got != want {
		t.Errorf("pruned with an unreadable draft:\n got %s\nwant %s", got, want)
	}
	f.draft(p.Id, draft.Rev, withMore)
	f.server.prune()
	if got, want := downloads(), "/ads.txt /ads.txt?more /ads.txt?spare airport geosite typing"; got != want {
		t.Errorf("downloads kept:\n got %s\nwant %s", got, want)
	}
	if f.compiled(kept.Id) == nil || f.compiled(deleted.Id) != nil {
		t.Error("the compiled files are not those of the links there are")
	}
}

func TestTools(t *testing.T) {
	f := newFixture(t)
	f.login()
	text := "proxy-groups:\n  - {name: P, type: select, proxies: [DIRECT]}\nrules:\n  - DOMAIN-SUFFIX,google.com,P\n  - MATCH,DIRECT\n"
	res := call(f, f.Resolve, &v1.ResolveRequest{Text: text, Target: "https://www.google.com"})
	if res.Match == nil || res.Match.Target != "P" {
		t.Errorf("resolve: %v", res.Match)
	}
	converted := call(f, f.ConvertNodes, &v1.ConvertNodesRequest{Text: "trojan://pw@example.com:443#Tokyo\n"})
	if converted.Format != "节点链接" || len(converted.Proxies) != 1 || converted.Proxies[0].Name != "Tokyo" || !strings.HasPrefix(converted.Proxies[0].Yaml, "{name: Tokyo, type: trojan") || len(converted.Skipped) != 0 {
		t.Errorf("convert: %+v", converted)
	}
	converted = call(f, f.ConvertNodes, &v1.ConvertNodesRequest{Text: "trojan://pw@example.com:443#Tokyo\nhello\n"})
	if len(converted.Proxies) != 1 || len(converted.Skipped) != 1 || converted.Skipped[0].Line != 2 || converted.Skipped[0].Text != "hello" || converted.Skipped[0].Reason == "" {
		t.Errorf("convert with a line that is not a node: %+v", converted)
	}
	compiled := call(f, f.Compile, &v1.CompileRequest{Text: "rules:\n  - GEOSITE,cn,DIRECT\n"})
	if !strings.Contains(compiled.Text, "  geosite: http://") || !strings.Contains(compiled.Text, "/sub/<令牌>/geo/geosite") ||
		compiled.Bytes == 0 || compiled.Gzip == 0 {
		t.Errorf("compile preview: %+v", compiled)
	}
	targets := call(f, f.ListTargets, &v1.ListTargetsRequest{}).Targets
	if len(targets) != 3 || targets[0].Id != "mihomo" || targets[0].Install == "" || targets[0].Extension != ".yaml" {
		t.Errorf("targets: %+v", targets)
	}
	for _, target := range targets {
		for _, g := range target.Settings {
			for _, set := range append(g.Settings, target.GroupSettings...) {
				if len(set.Path) == 0 || set.Label == "" || set.Kind == 0 || (set.Kind == v1.SettingKind_SETTING_KIND_CHOICE) != (len(set.Options) > 0) {
					t.Errorf("%s: %+v", target.Id, set)
				}
			}
		}
	}
	gone := f.source(&v1.SourceSpec{Name: "失效", Kind: subscription, Url: f.upstream.URL + "/gone"}).Id
	text = fmt.Sprintf("proxy-providers:\n  a: {type: http, url: \"%s\"}\n", source.Ref(gone))
	if err := fail(f, f.Compile, &v1.CompileRequest{Text: text}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "「a」下载失败") {
		t.Errorf("compile preview: %v", err)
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
	p := f.template("家里", "blank").Info
	plain := f.source(&v1.SourceSpec{Name: "plain", Kind: subscription, Url: f.upstream.URL + "/sub3"}).Id
	main := f.source(&v1.SourceSpec{Name: "main", Kind: subscription, Url: f.upstream.URL + "/sub2", Prefix: "B "}).Id
	text := fmt.Sprintf(`proxy-providers:
  plain: {type: http, url: "%s"}
  main: {type: http, url: "%s"}
proxy-groups:
  - {name: Proxy, type: select, use: [plain, main]}
rules:
  - MATCH,Proxy
`, source.Ref(plain), source.Ref(main))
	draft := f.draft(p.Id, p.DraftRev, text)
	f.publish(p.Id, draft.Rev)
	link := f.link(p.Id, "手机")
	usage := func(choice string) string {
		t.Helper()
		call(f, f.SetProfileUsage, &v1.SetProfileUsageRequest{Id: p.Id, Usage: choice})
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
	got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.Info
	if got.Usage != "gone" {
		t.Errorf("stored usage: %q", got.Usage)
	}
}
