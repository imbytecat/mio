package server

import (
	"context"
	"encoding/base64"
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
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/geotest"
	"github.com/imbytecat/mio/internal/library"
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

// serversPage is what a service without subscriptions has, and findServers the
// script that gets it and makes nodes of it.
const (
	serversPage = `<!doctype html><title>Servers</title>
<table>
<tr><td>Hong Kong</td><td>hk.vpn.example</td><td>1080</td></tr>
<tr><td>United States</td><td>us.vpn.example</td><td>1081</td></tr>
</table>
`
	findServers = `const row = /<td>(.+?)<\/td><td>(.+?)<\/td><td>(\d+)<\/td>/g

async function main({ username, password }) {
  const page = await fetch('` + publicName + `/servers')
  const nodes = Array.from((await page.text()).matchAll(row), ([, name, server, port]) => ({
    name, type: 'socks5', server, port: Number(port), username, password,
  }))
  console.log(nodes.length, username)
  return nodes
}
`
)

// longPage has more than anyone looks at, which ends amid a character.
var longPage = "<p>" + strings.Repeat("节点", 200_000)

type fixture struct {
	rpc.SessionServiceClient
	rpc.McpKeyServiceClient
	rpc.SystemServiceClient
	rpc.ProfileServiceClient
	rpc.DeviceServiceClient
	rpc.SourceServiceClient
	rpc.RuleSetServiceClient
	rpc.ConfigServiceClient
	rpc.GeoServiceClient

	t        *testing.T
	server   *Server
	library  *library.Library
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

// siteDatabase is the GeoSite database f.geosite has the library use.
var siteDatabase = geotest.GeoSite(map[string][]string{"cn": {"domain:example.cn"}, "openai": {"domain:openai.com", "full:chat.example.com"}})

func newFixture(t *testing.T) *fixture { return newFixtureOn(t, t.TempDir()) }

// newFixtureOn goes on with the data in a directory.
func newFixtureOn(t *testing.T, dir string) *fixture {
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
			w.Header().Set("Content-Disposition", "attachment; filename=airport.yaml")
			io.WriteString(w, upstreamProxies)
		case "/sub2", "/sub3":
			if r.URL.Path == "/sub2" {
				w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=100; expire=4000000000")
			} else {
				w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=50")
			}
			io.WriteString(w, upstreamProxies)
		case "/quiet":
			io.WriteString(w, upstreamProxies)
		case "/servers":
			io.WriteString(w, serversPage)
		case "/long":
			io.WriteString(w, longPage)
		case "/ads.txt":
			io.WriteString(w, "+.ads.example\ntracker.example\n")
			if f.moreAds.Load() {
				io.WriteString(w, "+.new-ads.example\n")
			}
		case "/geosite.dat":
			w.Write(siteDatabase)
		case "/slow/geosite.dat":
			<-r.Context().Done()
		case "/geoip.dat":
			w.Write(geotest.GeoIP(map[string][]string{"cn": {"1.0.1.0/24"}}))
		case "/mmdb.dat", "/asn.dat":
			w.Write(geotest.MaxMind)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.upstream.Close)

	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := auth.New(st.DB())
	t.Cleanup(a.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Mio</title>")}, "assets/panel-1a2b.js": {Data: []byte("1")}}
	f.store = st
	f.library = library.New(st, upstream.New(ctx, st, &http.Client{Timeout: 5 * time.Second, Transport: offline{f.upstream}}))
	f.server = New(ctx, st, f.library, a, web, update.New("dev"), Options{})
	f.srv = httptest.NewServer(f.server.Handler())
	t.Cleanup(f.srv.Close)
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar, Timeout: 10 * time.Second}
	client := connect.NewClient(connecthttp.NewTransport(f.client, f.srv.URL+"/api"))
	f.SessionServiceClient = rpc.NewSessionServiceClient(client)
	f.McpKeyServiceClient = rpc.NewMcpKeyServiceClient(client)
	f.SystemServiceClient = rpc.NewSystemServiceClient(client)
	f.ProfileServiceClient = rpc.NewProfileServiceClient(client)
	f.DeviceServiceClient = rpc.NewDeviceServiceClient(client)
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

// path is where a device gets its config from on this server.
func (f *fixture) path(d *v1.Device) string { return strings.TrimPrefix(d.Url, f.srv.URL) }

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
	scripted     = v1.SourceKind_SOURCE_KIND_SCRIPT
	nodes        = v1.SourceKind_SOURCE_KIND_NODES
	manualSet    = v1.RuleSetKind_RULE_SET_KIND_MANUAL
	remoteSet    = v1.RuleSetKind_RULE_SET_KIND_REMOTE
	ready        = v1.SourceStatus_SOURCE_STATUS_OK
	staleState   = v1.SourceStatus_SOURCE_STATUS_STALE
	local        = v1.SourceStatus_SOURCE_STATUS_LOCAL
	failedState  = v1.SourceStatus_SOURCE_STATUS_ERROR
	missingState = v1.SourceStatus_SOURCE_STATUS_MISSING
	offState     = v1.SourceStatus_SOURCE_STATUS_DISABLED
	untriedState = v1.SourceStatus_SOURCE_STATUS_UNTRIED
)

// offline reaches the test's own servers only, so that no test depends on
// what the real Geo databases hold, or on there being a network. The upstream
// is at publicName as well, for those who may not add a private address.
type offline struct{ upstream *httptest.Server }

const publicName = "http://airport.example"

func (o offline) RoundTrip(r *http.Request) (*http.Response, error) {
	if "http://"+r.URL.Host == publicName {
		r = r.Clone(r.Context())
		r.URL.Host = o.upstream.Listener.Addr().String()
	}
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
func (f *fixture) device(profile, name string) *v1.Device {
	f.t.Helper()
	return call(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: profile, Name: name}).Device
}
func (f *fixture) share(name string, sources ...*v1.SharedSource) *v1.Device {
	f.t.Helper()
	return call(f, f.CreateDevice, &v1.CreateDeviceRequest{Name: name, Sources: sources}).Device
}

// problems says what is wrong with the published version of a profile, and
// where.
func (f *fixture) problems(id string) []string {
	f.t.Helper()
	one := call(f, f.ListProblems, &v1.ListProblemsRequest{ProfileId: id}).Profiles
	all := call(f, f.ListProblems, &v1.ListProblemsRequest{}).Profiles
	if i := slices.IndexFunc(all, func(p *v1.ProfileProblems) bool { return p.ProfileId == id }); i < 0 || !proto.Equal(all[i], one[0]) {
		f.t.Errorf("one says %v, all %v", one, all)
	}
	return mapSlice(one[0].Problems, func(d *v1.Diagnostic) string { return placeOf(d.Path) + ": " + d.Message })
}

// placeOf writes a path as people say it: proxy-groups[2].name.
func placeOf(path []*v1.PathSegment) string {
	var b strings.Builder
	for _, s := range path {
		if at, ok := s.Segment.(*v1.PathSegment_Index); ok {
			fmt.Fprintf(&b, "[%d]", at.Index)
			continue
		}
		if b.Len() > 0 {
			b.WriteString(".")
		}
		b.WriteString(s.GetKey())
	}
	return b.String()
}

// geo has the Geo databases come from the test's server, below a path.
func (f *fixture) geo(path string) {
	f.t.Helper()
	for _, name := range geo.Names {
		if err := f.store.SetGeoAddress(name, store.GeoAddress{URL: f.upstream.URL + path + "/" + name + ".dat"}); err != nil {
			f.t.Fatal(err)
		}
	}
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
	return f.ruleSet(&v1.RuleSetSpec{Name: name, Kind: remoteSet, Url: f.upstream.URL + path}).Id
}

// profileYAML is a config with a subscription of the node library and the
// rule library's sets of ads, downloaded, and of Google, written by hand.
func (f *fixture) profileYAML() string {
	f.t.Helper()
	if f.ads == "" {
		f.google = f.ruleSet(&v1.RuleSetSpec{Name: "谷歌", Kind: manualSet, Text: "+.google.com"}).Id
		f.ads = f.remote("广告", "/ads.txt")
		f.airport = f.source(&v1.SourceSpec{Name: "机场", Kind: subscription, Url: f.upstream.URL + "/sub",
			Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"Bearer secret"}}}, IntervalSeconds: 3600}).Id
	}
	return fmt.Sprintf(`mixed-port: 7890
proxy-providers:
  airport: {type: http, url: "%s"}
proxy-groups:
  - {name: Proxy, type: select, include-all: true}
  - {name: HK, type: url-test, use: [airport], filter: HK}
rule-providers:
  ads: {type: http, url: "%s"}
  google: {type: http, url: "%s"}
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,google,HK
  - MATCH,Proxy
`, source.Ref(f.airport), ruleset.Ref(f.ads), ruleset.Ref(f.google))
}

func TestSetupAndSessions(t *testing.T) {
	f := newFixture(t)
	status := call(f, f.GetSession, &v1.GetSessionRequest{})
	if !status.SetupRequired || status.Authenticated || !strings.HasSuffix(status.ResetCommand, "mio reset-password") {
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
	call(f, f.RevokeOtherSessions, &v1.RevokeOtherSessionsRequest{})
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
	other := f.template("公司", "blank").Info
	for _, err := range []*connect.Error{
		fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: " 家里 ", Input: &v1.CreateProfileRequest_CopyFrom{CopyFrom: p.Id}}, connect.CodeAlreadyExists),
		fail(f, f.RenameProfile, &v1.RenameProfileRequest{Id: other.Id, Name: "家里"}, connect.CodeAlreadyExists),
	} {
		if err.Message() != "已有同名的配置" {
			t.Error(err)
		}
	}
	// Nothing goes into the library for a profile that cannot be.
	fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "家里", Input: &v1.CreateProfileRequest_Yaml{Yaml: `proxies: [{name: HK, type: direct}]
rule-providers:
  广告: {type: http, behavior: domain, url: 'https://lists.example/ads.txt'}
rules: ['RULE-SET,广告,REJECT', 'MATCH,HK']
`}}, connect.CodeAlreadyExists)
	if n, sets := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources, call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets; len(n)+len(sets) != 0 {
		t.Errorf("left in the library: %v %v", n, sets)
	}
	text := f.profileYAML()
	saved := f.draft(p.Id, 1, text)
	if saved.Rev != 2 || saved.Inspection == nil {
		t.Fatalf("save: %v", saved)
	}
	var ins *v1.Inspection
	deadline := time.Now().Add(time.Minute)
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
	// Drafts end their lines in one way, whoever saves them.
	f.draft(p.Id, 2, strings.ReplaceAll(broken, "\n", "\r\n"))
	if got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.Draft; got != broken {
		t.Errorf("draft: %q", got)
	}
	refused := detail[*v1.PublishDiagnostics](t, fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: 3}, connect.CodeFailedPrecondition))
	if len(refused.Diagnostics) == 0 {
		t.Fatal("no publish diagnostics")
	}
	f.draft(p.Id, 3, text)
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: 4, Note: strings.Repeat("字", 201)}, connect.CodeInvalidArgument)
	note := strings.Repeat("字", 200)
	version := call(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: 4, Note: " " + note}).Version
	if version.Number != 1 || version.Note != note {
		t.Fatalf("publish: %v", version)
	}
	f.geo("")
	device := f.device(p.Id, "手机")
	// Devices get the config compiled: subscriptions and rule lists built
	// in, upstream addresses and credentials kept here.
	resp, body := f.get(f.path(device))
	if resp.StatusCode != 200 || !strings.Contains(body, "type: inline") || !strings.Contains(body, "proxies: [HK 01]") ||
		!strings.Contains(body, "- +.ads.example\n") ||
		strings.Contains(body, "secret") || strings.Contains(body, f.upstream.URL) {
		t.Fatalf("compiled config: %d\n%s", resp.StatusCode, body)
	}
	if !resp.Uncompressed {
		t.Error("the config was not sent compressed")
	}
	if resp.Header.Get("Content-Type") != "text/yaml; charset=utf-8" {
		t.Errorf("type: %q", resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(resp.Header.Get("Subscription-Userinfo"), "total=1073741824") {
		t.Errorf("usage header: %q", resp.Header.Get("Subscription-Userinfo"))
	}
	// Geo databases come from Mio's copy.
	if !strings.Contains(body, "  geosite: "+device.Url+"/geo/geosite\n") {
		t.Errorf("geox-url:\n%s", body)
	}
	if resp, body := f.get(f.path(device) + "/geo/geosite"); resp.StatusCode != 200 || body != string(siteDatabase) || resp.Header.Get("ETag") == "" {
		t.Errorf("geosite: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if resp, _ := f.get(f.path(device) + "/geo/" + strings.Repeat("x", 4000)); resp.StatusCode != 404 {
		t.Errorf("unknown database: %d", resp.StatusCode)
	}
	visits := call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: device.Id}).Visits
	if len(visits) != 3 || visits[2].Kind != v1.VisitKind_VISIT_KIND_CONFIG || visits[2].Name != "" || visits[2].Version != 1 ||
		visits[2].Error != "" || visits[2].Client == nil || visits[2].Ip == "" ||
		visits[1].Kind != v1.VisitKind_VISIT_KIND_GEO || visits[1].Name != "geosite" || visits[1].Error != "" ||
		visits[0].Error != "该 GEO 数据库不存在" || len(visits[0].Name) > 100 {
		t.Errorf("visits: %+v", visits)
	}
	// The device is known by the last config it asked for.
	if d := call(f, f.ListDevices, &v1.ListDevicesRequest{ProfileId: p.Id}).Devices[0]; d.Uses != 1 || d.LastVisit.GetVersion() != 1 || d.LastVisit.Kind != v1.VisitKind_VISIT_KIND_CONFIG {
		t.Errorf("device: %+v", d)
	}

	// What changes in the library reaches devices without publishing.
	f.moreAds.Store(true)
	call(f, f.RefreshRuleSet, &v1.RefreshRuleSetRequest{Id: f.ads})
	if _, body := f.get(f.path(device)); !strings.Contains(body, "+.new-ads.example") {
		t.Errorf("not compiled again after a download changed:\n%s", body)
	}

	// A config that cannot be compiled is not published.
	gone := f.remote("失效", "/missing.txt")
	missing := strings.Replace(text, "rules:\n", "  gone: {type: http, url: "+ruleset.Ref(gone)+"}\nrules:\n  - RULE-SET,gone,DIRECT\n", 1)
	draft := f.draft(p.Id, 4, missing)
	refused = detail[*v1.PublishDiagnostics](t, fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition))
	if !hasDiagnostic(refused.Diagnostics, v1.Severity_SEVERITY_ERROR, "规则集“失效”下载失败：服务器返回 HTTP 404，链接可能已失效") {
		t.Errorf("publish without a rule list: %v", refused)
	}
	draft = f.draft(p.Id, draft.Rev, text)
	f.draft(p.Id, draft.Rev, text+"# 草稿\n")
	if _, body = f.get(f.path(device)); strings.Contains(body, "# 草稿") {
		t.Error("draft leaked to devices")
	}

	rotated := call(f, f.RotateDevice, &v1.RotateDeviceRequest{Id: device.Id}).Device
	if resp, body := f.get(f.path(device)); resp.StatusCode != 404 || !strings.Contains(body, "链接无效") {
		t.Errorf("old token after rotation: %d %s", resp.StatusCode, body)
	}
	if resp, _ := f.get(f.path(rotated)); resp.StatusCode != 200 {
		t.Errorf("new token: %d", resp.StatusCode)
	}

	spare := f.device(p.Id, "x")
	if resp, _ := f.get(f.path(spare)); resp.StatusCode != 200 {
		t.Errorf("another device: %d", resp.StatusCode)
	}
	call(f, f.DeleteDevice, &v1.DeleteDeviceRequest{Id: spare.Id})
	if resp, _ := f.get(f.path(spare)); resp.StatusCode != 404 {
		t.Errorf("deleted device: %d", resp.StatusCode)
	}
}

// A subscription is no config, whatever client it is for. What it has is for
// the library.
func TestOnlyNodes(t *testing.T) {
	f := newFixture(t)
	f.login()
	const links = "trojan://pw@example.com:443#Tokyo\ntrojan://pw@example.com:443#Osaka\n"
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, links) }))
	defer served.Close()
	for want, req := range map[string]*v1.CreateProfileRequest{
		"内容是节点订阅（节点链接，2 个节点），不是配置文件":     {Input: &v1.CreateProfileRequest_Yaml{Yaml: base64.StdEncoding.EncodeToString([]byte(links))}},
		"内容是节点订阅（节点链接，2 个节点），不是配置文件 ":    {Input: &v1.CreateProfileRequest_Url{Url: served.URL}},
		"内容是节点订阅（Surge，1 个节点），不是配置文件":    {Input: &v1.CreateProfileRequest_Yaml{Yaml: "[Proxy]\nA = trojan, example.com, 443, password=pw\n"}},
		"内容是节点订阅（sing-box，1 个节点），不是配置文件": {Input: &v1.CreateProfileRequest_Yaml{Yaml: `{"outbounds": [{"type": "trojan", "tag": "A", "server": "example.com", "server_port": 443, "password": "pw", "tls": {"enabled": true}}], "dns": {"final": "a"}}`}},
		"内容是节点订阅（Mihomo，1 个节点），不是配置文件":   {Input: &v1.CreateProfileRequest_Yaml{Yaml: "port: 7890\nproxies:\n  - {name: A, type: trojan, server: example.com, port: 443, password: pw}\n"}},
	} {
		req.Name = "家里"
		err := fail(f, f.CreateProfile, req, connect.CodeInvalidArgument)
		if n := detail[*v1.OnlyNodes](t, err).Count; err.Message() != strings.TrimSpace(want) || !strings.Contains(want, fmt.Sprintf("%d 个节点", n)) {
			t.Errorf("got %v (%d), want %s", err, n, want)
		}
	}
	// Nor is what a server says that has none.
	const page = "<!DOCTYPE html>\n<script>\n  mode: 'dark',\n</script>\n"
	if err := fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "家里", Input: &v1.CreateProfileRequest_Yaml{Yaml: page}}, connect.CodeInvalidArgument); err.Message() != "内容是网页，不是配置文件" {
		t.Errorf("a page: %v", err)
	}
	for text, want := range map[string]string{
		"{\"code\": 401,\n  \"msg\": \"expired\"}": `{"code": 401, "msg": "expired"}`,
		"message: token expired\n":                 "message: token expired",
		"error code: 1020":                         "error code: 1020",
		"{}":                                       "{}",
		"Forbidden":                                "Forbidden",
		"DOMAIN,a.com\nDOMAIN,b.com":               "DOMAIN,a.com DOMAIN,b.com",
		"error: no plan: expired":                  "error: no plan: expired",
		"# " + strings.Repeat("页", 200):            "# " + strings.Repeat("页", 98) + "…",
	} {
		err := fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "家里", Input: &v1.CreateProfileRequest_Yaml{Yaml: text}}, connect.CodeInvalidArgument)
		if err.Message() != "内容不是配置文件："+want || len(err.Details()) > 0 {
			t.Errorf("%q: %v", text, err)
		}
	}
	for i, text := range []string{
		"proxies:\n  - {name: A, type: trojan, server: example.com, port: 443, password: pw}\nrules: ['MATCH,A']\n",
		"# trojan://pw@example.com:443#Tokyo\nrules:\n  - MATCH,DIRECT\n",
		"mixed-port: 7890\n",
		"unified-delay: true\n",
	} {
		f.importProfile(fmt.Sprint(i), text)
	}
}

// A profile can start as a config from elsewhere, with its sources and rule sets
// going into the library, or as a copy of another the way it is being edited.
func TestCreateFrom(t *testing.T) {
	f := newFixture(t)
	f.login()
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `proxy-providers:
  机场: {type: http, url: '`+f.upstream.URL+`/quiet', interval: 3600}
proxy-groups:
  - {name: 自动, type: url-test, use: [机场]}
rule-providers:
  广告: {type: http, behavior: domain, format: text, url: '`+f.upstream.URL+`/ads.txt'}
rules: ['RULE-SET,广告,REJECT', 'MATCH,自动']
`)
	}))
	defer served.Close()
	p := call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "家里", Input: &v1.CreateProfileRequest_Url{Url: served.URL + "/config.yaml?token=secret"}}).Profile
	sources, sets := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources, call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets
	if len(sources) != 1 || sources[0].Spec.Url != f.upstream.URL+"/quiet" || len(sets) != 1 || sets[0].Spec.Url != f.upstream.URL+"/ads.txt" {
		t.Fatalf("in the library: %v %v", sources, sets)
	}
	if !strings.Contains(p.Draft, source.Ref(sources[0].Id)) || !strings.Contains(p.Draft, ruleset.Ref(sets[0].Id)) {
		t.Errorf("the draft uses something else:\n%s", p.Draft)
	}
	f.publish(p.Info.Id, p.Info.DraftRev)

	const edited = "# 还没写完\nrules:\n  - MATCH,DIRECT\n"
	f.draft(p.Info.Id, p.Info.DraftRev, edited)
	twin := call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "副本", Input: &v1.CreateProfileRequest_CopyFrom{CopyFrom: p.Info.Id}}).Profile
	if twin.Draft != edited || twin.Info.Published != nil {
		t.Errorf("copy: %v", twin)
	}
}

// A draft can be long, but not endless.
func TestDraftSize(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("家里", "blank").Info
	long := "# " + strings.Repeat("x", maxDraftBytes)
	for _, err := range []*connect.Error{
		fail(f, f.SaveDraft, &v1.SaveDraftRequest{Id: p.Id, Rev: p.DraftRev, Text: long}, connect.CodeInvalidArgument),
		fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "长", Input: &v1.CreateProfileRequest_Yaml{Yaml: long}}, connect.CodeInvalidArgument),
	} {
		if err.Message() != "配置文件过大" {
			t.Error(err)
		}
	}
	f.draft(p.Id, p.DraftRev, long[:maxDraftBytes])
}

// A version that was right when it was published can be wrong after a change in
// the library, which shows wherever there is something about the profile.
func TestPublishedProblems(t *testing.T) {
	f := newFixture(t)
	f.login()
	spec := &v1.SourceSpec{Name: "自建", Kind: nodes, Nodes: "- {name: 甲, type: direct}\n- {name: 乙, type: direct}\n"}
	src := f.source(spec)
	using := func(name, group string) *v1.SaveDraftResponse {
		p := f.template(name, "blank").Info
		draft := f.draft(p.Id, p.DraftRev, "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.Id)+"}\nproxy-groups:\n  - {name: P, type: select, "+group+"}\nrules:\n  - MATCH,P\n")
		f.publish(p.Id, draft.Rev)
		return draft
	}
	draft := using("家里", "proxies: [甲, 乙]")
	using("公司", "include-all: true, filter: 甲")
	list := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles
	p, other := list[0], list[1]
	problems := func(want ...string) {
		t.Helper()
		if got := f.problems(p.Id); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	const gone = "proxy-groups[0].proxies[0]: 策略组“P”的成员“甲”不存在"
	problems()
	spec.Nodes = "- {name: 乙, type: direct}\n"
	call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec})
	problems(gone)
	// Nothing is wrong with a group that is empty now, but nobody expects what
	// comes of it.
	if got := f.problems(other.Id); !slices.Equal(got, []string{"proxy-groups[0].proxies: 策略组“P”没有成员，经过该策略组的连接将直连"}) {
		t.Errorf("a group that has lost all its nodes: %q", got)
	}
	call(f, f.DeleteProfile, &v1.DeleteProfileRequest{Id: other.Id})
	// Devices have not lost what is still there.
	if resp, body := f.get(f.path(f.device(p.Id, "手机"))); resp.StatusCode != http.StatusOK || !strings.Contains(body, "{name: P, type: select, proxies: [乙]}") {
		t.Errorf("%d\n%s", resp.StatusCode, body)
	}
	draft = f.draft(p.Id, draft.Rev, "rules:\n  - MATCH,DIRECT\n")
	problems(gone)
	f.publish(p.Id, draft.Rev)
	problems()
	// A backup has other versions with the same numbers.
	if _, err := f.store.DB().Exec(`UPDATE versions SET body = 'rules: ["MATCH,没有"]', hash = 'other' WHERE profile = ? AND number = 2`, p.Id); err != nil {
		t.Fatal(err)
	}
	problems("rules[0]: 策略“没有”不存在")

	// Devices lack a database, until Mio has it.
	f.geo("/nowhere")
	p = f.template("路由器", "blank").Info
	draft = f.draft(p.Id, p.DraftRev, geoYAML("IP-ASN,13335,REJECT"))
	f.publish(p.Id, draft.Rev)
	problems("rules[0]: GEO 数据库 asn 下载失败：服务器返回 HTTP 404，链接可能已失效。缺少该数据库的设备无法加载配置")
	call(f, f.UpdateGeoDatabase, &v1.UpdateGeoDatabaseRequest{Name: "asn", Url: f.upstream.URL + "/asn.dat"})
	problems()
}

func TestTools(t *testing.T) {
	f := newFixture(t)
	f.login()
	text := "proxy-groups:\n  - {name: P, type: select, proxies: [DIRECT]}\nrules:\n  - DOMAIN-SUFFIX,google.com,P\n  - MATCH,DIRECT\n"
	res := call(f, f.Resolve, &v1.ResolveRequest{Text: text, Destination: "https://www.google.com"})
	if res.Match == nil || res.Match.Outbound != "P" {
		t.Errorf("resolve: %v", res.Match)
	}
	converted := call(f, f.ConvertNodes, &v1.ConvertNodesRequest{Text: "trojan://pw@example.com:443#Tokyo\n"})
	if converted.Format != "节点链接" || len(converted.Proxies) != 1 || converted.Proxies[0].Name != "Tokyo" || !strings.HasPrefix(converted.Proxies[0].Yaml, "{name: Tokyo, type: trojan") || len(converted.Skipped) != 0 {
		t.Errorf("convert: %+v", converted)
	}
	// What people see in names they also see in the YAML of the node.
	converted = call(f, f.ConvertNodes, &v1.ConvertNodesRequest{Text: "trojan://pw@example.com:443#%F0%9F%87%AD%F0%9F%87%B0%20%E9%A6%99%E6%B8%AF\n"})
	if len(converted.Proxies) != 1 || !strings.HasPrefix(converted.Proxies[0].Yaml, "{name: 🇭🇰 香港, type: trojan, ") {
		t.Errorf("convert an emoji: %+v", converted)
	}
	converted = call(f, f.ConvertNodes, &v1.ConvertNodesRequest{Text: "trojan://pw@example.com:443#Tokyo\nhello\n"})
	if len(converted.Proxies) != 1 || len(converted.Skipped) != 1 || converted.Skipped[0].Line != 2 || converted.Skipped[0].Text != "hello" || converted.Skipped[0].Reason == "" {
		t.Errorf("convert with a line that is not a node: %+v", converted)
	}
	read := call(f, f.ConvertRules, &v1.ConvertRulesRequest{Text: `- DOMAIN,a.com
- name: 国内
  note: 说明
  disabled: true
  rules:
    - GEOIP,CN,Reject-Drop,no-resolve # 备注
    - {rule: 'DOMAIN,b.com,P', disabled: true}
- USER-AGENT,Foo*,P
`})
	want := &v1.ConvertRulesResponse{
		Parts: []*v1.ConvertedRules{
			{Rules: []*v1.ConvertedRule{{Type: "DOMAIN", Value: "a.com"}}},
			{Group: "国内", Note: "说明", Disabled: true, Rules: []*v1.ConvertedRule{
				{Type: "GEOIP", Value: "CN", Options: []string{"no-resolve"}, Outbound: "Reject-Drop", Builtin: "REJECT-DROP", Note: "备注"},
				{Type: "DOMAIN", Value: "b.com", Outbound: "P", Disabled: true},
			}},
		},
		Skipped: []*v1.SkippedRules{{Kind: v1.SkipKind_SKIP_KIND_UNSUPPORTED, Reason: "不支持按 User-Agent 匹配", Count: 1, Lines: []string{"USER-AGENT,Foo*,P"}}},
	}
	if !proto.Equal(read, want) {
		t.Errorf("rules: %v\nwant %v", read, want)
	}
	compiled := call(f, f.Compile, &v1.CompileRequest{Text: "rules:\n  - GEOSITE,cn,DIRECT\n"})
	if !strings.Contains(compiled.Text, "  geosite: http://") || !strings.Contains(compiled.Text, "/sub/<令牌>/geo/geosite") ||
		compiled.Bytes == 0 || compiled.Gzip == 0 {
		t.Errorf("compile preview: %+v", compiled)
	}
	gone := f.source(&v1.SourceSpec{Name: "失效", Kind: subscription, Url: f.upstream.URL + "/gone"}).Id
	text = fmt.Sprintf("proxy-providers:\n  a: {type: http, url: \"%s\"}\n", source.Ref(gone))
	if err := fail(f, f.Compile, &v1.CompileRequest{Text: text}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "“失效”下载失败") {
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
	if resp, body := f.get("/assets/panel-1a2b.js"); body != "1" || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %q, %v", body, resp.Header)
	}
	for _, path := range []string{"/missing.js", "/assets/missing.js", "/assets/", "/assets", "/api/nothing", "/sub/unknown-token"} {
		if resp, _ := f.get(path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	other := New(t.Context(), nil, nil, nil, fstest.MapFS{"index.html": {Data: []byte("<title>Mio</title>")}}, nil, Options{})
	if resp, _ := f.get("/api/nothing"); resp.Header.Get("Mio-Panel") != f.server.panel || f.server.panel == other.panel {
		t.Errorf("which panel there is: %v, another one: %s", resp.Header, other.panel)
	}
}

func TestParseAddress(t *testing.T) {
	for given, want := range map[string]string{
		"":                           "",
		"https://mio.example.com":    "https://mio.example.com",
		"https://Mio.Example.com/":   "https://mio.example.com",
		"http://192.168.1.2:8787":    "http://192.168.1.2:8787",
		"http://[fd00::1]:8787":      "http://[fd00::1]:8787",
		"mio.example.com":            "格式有误",
		"mio.example.com:8787":       "格式有误",
		"ftp://mio.example.com":      "格式有误",
		"https://":                   "格式有误",
		"https://mio.example.com/a":  "格式有误",
		"https://mio.example.com/?a": "格式有误",
		"https://me@mio.example.com": "格式有误",
		"https://mio\"}, x: y":       "格式有误",
	} {
		got, err := ParseAddress(given)
		if err != nil {
			got = err.Error()
		}
		if got != want && (want != "格式有误" || !strings.Contains(got, want)) {
			t.Errorf("%q: %q, want %q", given, got, want)
		}
	}
}

// Once someone said where people reach Mio, links begin with that, whoever
// asks, and a proxy may ask for Mio by any name.
func TestConfiguredAddress(t *testing.T) {
	const address = "https://mio.example.org"
	f := newFixture(t)
	f.login()
	p := f.template("家里", "minimal").Info
	srv := httptest.NewServer(New(t.Context(), f.store, f.library, f.server.auth, f.server.web, f.server.updates, Options{Address: address}).Handler())
	defer srv.Close()
	client := connect.NewClient(connecthttp.NewTransport(f.client, srv.URL+"/api"))

	device, err := rpc.NewDeviceServiceClient(client).CreateDevice(t.Context(), &v1.CreateDeviceRequest{ProfileId: p.Id, Name: "手机"})
	if err != nil || !strings.HasPrefix(device.Device.Url, address+"/sub/") {
		t.Fatalf("%v, %v", device, err)
	}
	key, err := rpc.NewMcpKeyServiceClient(client).CreateMcpKey(t.Context(), &v1.CreateMcpKeyRequest{Name: "Codex", Access: v1.McpAccess_MCP_ACCESS_READ, LifetimeDays: new(int32(30)), Scope: &v1.CreateMcpKeyRequest_AllProfiles{AllProfiles: true}})
	if err != nil || key.Issued.Url != address+"/mcp" {
		t.Fatalf("%v, %v", key, err)
	}
	resp, err := http.Get(srv.URL + strings.TrimPrefix(device.Device.Url, address))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if n := strings.Count(string(body), device.Device.Url+"/geo/"); n != len(geo.Names) {
		t.Errorf("%d addresses of databases\n%s", n, body)
	}

	for origin, want := range map[string]int{address: http.StatusOK, "https://other.example.org": http.StatusForbidden} {
		req := f.jsonRequest(rpc.SessionServiceGetSessionProcedure, "{}")
		req.URL.Host = srv.Listener.Addr().String()
		req.Header.Set("Origin", origin)
		req.Host = "mio:8787"
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("a page of %s: %d, want %d", origin, resp.StatusCode, want)
		}
	}
}

// Devices are shown the traffic and expiry of the subscription the profile
// chooses, all of them added up, or the first that reports them.
func TestUsageHeader(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.template("家里", "blank").Info
	add := func(name, path string) string {
		return f.source(&v1.SourceSpec{Name: name, Kind: subscription, Url: f.upstream.URL + path, Prefix: name + " "}).Id
	}
	silent, plain, main, spare := add("silent", "/quiet"), add("plain", "/sub3"), add("main", "/sub2"), add("spare", "/sub2")
	// The main one is there twice, as two groups of nodes.
	text := fmt.Sprintf(`proxy-providers:
  silent: {type: http, url: "%s"}
  plain: {type: http, url: "%s"}
  main: {type: http, url: "%s", override: {additional-suffix: a}}
  again: {type: http, url: "%s", override: {additional-suffix: b}}
proxy-groups:
  - {name: Proxy, type: select, use: [silent, plain, main, again]}
rules:
  - MATCH,Proxy
`, source.Ref(silent), source.Ref(plain), source.Ref(main), source.Ref(main))
	draft := f.draft(p.Id, p.DraftRev, text)
	f.publish(p.Id, draft.Rev)
	device := f.device(p.Id, "手机")
	header := func(d *v1.Device) string {
		t.Helper()
		resp, body := f.get(f.path(d))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
		return resp.Header.Get("Subscription-Userinfo")
	}
	sum := &v1.UsageChoice{Choice: &v1.UsageChoice_Sum{Sum: true}}
	of := func(id string) *v1.UsageChoice {
		return &v1.UsageChoice{Choice: &v1.UsageChoice_SourceId{SourceId: id}}
	}
	for _, c := range []struct {
		name   string
		choice *v1.UsageChoice
		want   string
	}{
		{"automatic", nil, "upload=1; download=2; total=50"},
		{"main", of(main), "upload=10; download=20; total=100; expire=4000000000"},
		// Whoever wants to see one that says nothing sees nothing.
		{"silent", of(silent), ""},
		// The profile does not use this one any more.
		{"spare", of(spare), "upload=1; download=2; total=50"},
		{"sum", sum, "upload=11; download=22; total=150; expire=4000000000"},
	} {
		call(f, f.SetProfileUsage, &v1.SetProfileUsageRequest{Id: p.Id, Usage: c.choice})
		if got := header(device); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.Info.Usage; !proto.Equal(got, c.choice) {
			t.Errorf("%s is stored as %v", c.name, got)
		}
	}
	fail(f, f.SetProfileUsage, &v1.SetProfileUsageRequest{Id: p.Id, Usage: of("gone")}, connect.CodeNotFound)

	// A copy of the profile shows the same.
	twin := call(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "副本", Input: &v1.CreateProfileRequest_CopyFrom{CopyFrom: p.Id}}).Profile
	if !proto.Equal(twin.Info.Usage, sum) || twin.Draft != text {
		t.Errorf("copy: %+v", twin)
	}
}

// The expiry of several subscriptions is that of the first to end, whatever
// the order they come in. One without an expiry does not end.
func TestSumUsage(t *testing.T) {
	infos := []string{"upload=1; download=2; total=3", "upload=1; total=5; expire=300", "download=4; expire=200", "expire=250"}
	const want = "upload=2; download=6; total=8; expire=200"
	for range infos {
		infos = append(infos[1:], infos[0])
		if got := sumUsage(infos); got != want {
			t.Errorf("%q: %q, want %q", infos, got, want)
		}
	}
}
