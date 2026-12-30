package server

import (
	"compress/gzip"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"go.yaml.in/yaml/v3"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
)

// geoYAML is a profile whose rules need the Geo databases.
func geoYAML(rules ...string) string {
	return "rules:\n  - " + strings.Join(append(rules, "MATCH,DIRECT"), "\n  - ") + "\n"
}

// A device gets its config, and the Geo databases from where it reaches Mio.
func TestDeviceDownloads(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	p := f.importProfile("家里", geoYAML("GEOSITE,openai,REJECT", "GEOIP,cn,DIRECT"))
	f.publish(p.Info.Id, p.Info.DraftRev)
	phone := f.device(p.Info.Id, "手机")
	visits := func() []*v1.Visit { return call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: phone.Id}).Visits }

	resp, body := f.get(f.path(phone))
	var file struct {
		Databases map[string]string `yaml:"geox-url"`
	}
	if err := yaml.Unmarshal([]byte(body), &file); err != nil || resp.StatusCode != 200 {
		t.Fatalf("%d %v\n%s", resp.StatusCode, err, body)
	}
	// Clients take the name and the interval from these, which therefore stay
	// as they are.
	for name, want := range map[string]string{
		"Content-Type": "text/yaml; charset=utf-8", "Content-Disposition": "attachment; filename*=UTF-8''%E5%AE%B6%E9%87%8C.yaml",
		"Profile-Update-Interval": "12", "Cache-Control": "no-store", "Subscription-Userinfo": "",
	} {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := slices.Sorted(maps.Keys(file.Databases)); !slices.Equal(got, slices.Sorted(slices.Values(geo.Names))) {
		t.Errorf("databases: %v", got)
	}
	for name, address := range file.Databases {
		path, ours := strings.CutPrefix(address, f.srv.URL)
		if !ours {
			t.Errorf("%s is at %s", name, address)
			continue
		}
		resp, body := f.get(path)
		if resp.StatusCode != 200 || body == "" || resp.Header.Get("ETag") == "" {
			t.Errorf("%s: %d %q", path, resp.StatusCode, body)
		}
		req, _ := http.NewRequest(http.MethodGet, address, nil)
		req.Header.Set("If-None-Match", resp.Header.Get("ETag"))
		again, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		again.Body.Close()
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("%s again: %d", path, again.StatusCode)
		}
	}
	databases := 2 * len(geo.Names)
	if list := visits(); len(list) != 1+databases || list[0].Kind != v1.VisitKind_VISIT_KIND_GEO || list[0].Error != "" ||
		list[databases].Kind != v1.VisitKind_VISIT_KIND_CONFIG || list[databases].Error != "" {
		t.Errorf("visits: %+v", list)
	}
	for _, name := range []string{"nope", "geosite.dat", "geosite-cn"} {
		if resp, _ := f.get(f.path(phone) + "/geo/" + name); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if list := visits(); len(list) != 4+databases || list[0].Error == "" {
		t.Errorf("visits after wrong names: %+v", list)
	}

	// Behind a proxy, the address is the one the device knows.
	for _, asked := range []struct{ host, forwarded, want string }{
		{"mio.example:8443", "", "mio.example:8443"},
		{"127.0.0.1:8787", "mio.example.org, inner.example", "mio.example.org"},
	} {
		req, _ := http.NewRequest(http.MethodGet, phone.Url, nil)
		req.Host = asked.host
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", asked.forwarded)
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if n := strings.Count(string(body), "https://"+asked.want+f.path(phone)+"/geo/"); n != len(geo.Names) {
			t.Errorf("behind a proxy at %s: %d addresses\n%s", asked.want, n, body)
		}
	}
}

func TestDevices(t *testing.T) {
	f := newFixture(t)
	f.login()
	home, office := f.template("家里", "blank").Info, f.template("公司", "blank").Info
	if err := fail(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: home.Id, Name: " "}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "设备名称") {
		t.Error(err)
	}
	fail(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: "none", Name: "手机"}, connect.CodeNotFound)

	// The first device has the profile published, and so has one that gets
	// another profile.
	versions := func(profile string) int {
		return len(call(f, f.ListVersions, &v1.ListVersionsRequest{ProfileId: profile}).Versions)
	}
	phone := f.device(home.Id, " 手机 ")
	if n := versions(home.Id) + versions(office.Id); n != 1 {
		t.Errorf("%d versions with a device", n)
	}
	if phone.Name != "手机" || phone.ProfileId != home.Id || !strings.HasPrefix(phone.Url, f.srv.URL+"/sub/") || phone.LastVisit != nil {
		t.Errorf("created: %+v", phone)
	}
	// A link checker does not make it look as if the phone had its config.
	if resp, body := f.raw(http.MethodHead, f.path(phone), nil); resp.StatusCode != http.StatusOK || len(body) > 0 {
		t.Errorf("HEAD: %d %q", resp.StatusCode, body)
	}
	f.get(f.path(phone))
	devices := func(profile string) []*v1.Device {
		return call(f, f.ListDevices, &v1.ListDevicesRequest{ProfileId: profile}).Devices
	}
	if list := devices(home.Id); len(list) != 1 || list[0].Uses != 1 || list[0].LastVisit.GetVersion() != 1 {
		t.Errorf("devices: %+v", list)
	}
	// Another profile is a fresh start, on the same link.
	moved := call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: phone.Id, ProfileId: office.Id, Name: "手机"}).Device
	if moved.ProfileId != office.Id || moved.Url != phone.Url || moved.Uses != 0 || moved.LastVisit != nil {
		t.Errorf("moved: %+v", moved)
	}
	if len(devices(home.Id)) != 0 || len(devices(office.Id)) != 1 {
		t.Error("the device is not in the other profile")
	}
	if list := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles; len(list) != 2 || list[0].Devices != 0 || list[1].Devices != 1 {
		t.Errorf("profiles: %+v", list)
	}
	if resp, _ := f.get(f.path(phone)); resp.StatusCode != http.StatusOK || versions(office.Id) != 1 {
		t.Errorf("the other profile: %d with %d versions", resp.StatusCode, versions(office.Id))
	}
	f.device(office.Id, "电视")
	if n := versions(office.Id); n != 1 {
		t.Errorf("%d versions with two devices", n)
	}

	// There is no device for a profile that cannot be published.
	broken := f.importProfile("坏的", "rules:\n  - MATCH,nowhere\n").Info
	refused := detail[*v1.PublishDiagnostics](t, fail(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: broken.Id, Name: "电脑"}, connect.CodeFailedPrecondition))
	if errorsIn(refused.Diagnostics) != 1 || len(devices(broken.Id)) != 0 {
		t.Errorf("a broken profile: %v, %d devices", refused.Diagnostics, len(devices(broken.Id)))
	}
}

// Mihomo loads nothing of a config that names a GEOSITE category it cannot
// find, so such a config must not reach devices.
func TestUnknownGeoCategory(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	text := geoYAML("GEOSITE,opanai,REJECT", "GEOIP,xx,DIRECT")
	p := f.importProfile("家里", text)
	// Publishing waits for the databases, which nobody has asked for before.
	err := fail(f, f.Publish, &v1.PublishRequest{Id: p.Info.Id, Rev: p.Info.DraftRev}, connect.CodeFailedPrecondition)
	refused := detail[*v1.PublishDiagnostics](t, err)
	if len(refused.Diagnostics) != 2 || refused.Diagnostics[0].Message != "GEOSITE 分类“opanai”不存在，是否应为“openai”？" || refused.Diagnostics[0].Line != 2 ||
		refused.Diagnostics[1].Level != v1.Severity_SEVERITY_WARNING {
		t.Errorf("diagnostics: %+v", refused.Diagnostics)
	}
	if ins := f.inspect(text); len(ins.Diagnostics) != 2 {
		t.Errorf("the draft: %+v", ins.Diagnostics)
	}
	f.draft(p.Info.Id, p.Info.DraftRev, geoYAML("GEOSITE,openai,REJECT"))
	f.publish(p.Info.Id, p.Info.DraftRev+1)
}

// Problems come in the order of the text, whatever found them.
func TestDiagnosticsInOrder(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	text := geoYAML("GEOSITE,opanai,REJECT", "MATCH,Gone") + "rule-providers:\n  a: {type: http, url: 'mio://rulesets/none'}\nmode: fast\n"
	var lines []int32
	for _, d := range f.inspect(text).Diagnostics {
		lines = append(lines, d.Line)
	}
	if len(lines) < 4 || !slices.IsSorted(lines) {
		t.Errorf("lines %v", lines)
	}
}

// A Geo database that cannot be had is no fault of a profile, and devices may
// have one from before. So they get their config, and whoever looks after them
// is told.
func TestMissingDatabase(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("/nowhere")
	const message = "GEO 数据库 geosite 下载失败：服务器返回 HTTP 404，链接可能已失效。缺少该数据库的设备无法加载配置"
	p := f.importProfile("家里", geoYAML("GEOSITE,cn,DIRECT"))
	found := call(f, f.Inspect, &v1.InspectRequest{Text: p.Draft, Wait: true}).Inspection.Diagnostics
	if len(found) != 1 || found[0].Level != v1.Severity_SEVERITY_WARNING || placeOf(found[0].Path) != "rules[0]" || found[0].Message != message {
		t.Errorf("before publishing: %v", found)
	}
	f.publish(p.Info.Id, p.Info.DraftRev)
	if got := f.problems(p.Info.Id); !slices.Equal(got, []string{"rules[0]: " + message}) {
		t.Errorf("problems: %q", got)
	}
	phone := f.device(p.Info.Id, "手机")
	if resp, body := f.get(f.path(phone)); resp.StatusCode != http.StatusOK || !strings.Contains(body, "- GEOSITE,cn,DIRECT\n") {
		t.Errorf("a device got %d %s", resp.StatusCode, body)
	}
	if resp, body := f.get(f.path(phone) + "/geo/geosite"); resp.StatusCode != http.StatusBadGateway || body != "GEO 数据库下载失败：服务器返回 HTTP 404，链接可能已失效\n" {
		t.Errorf("the database: %d %s", resp.StatusCode, body)
	}
}

// Whoever publishes waits a little for a database that is on its way. A device
// does not: it gets the database from Mio later anyway.
func TestDatabaseOnItsWay(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("/slow")
	f.server.patience = 50 * time.Millisecond
	p := f.importProfile("家里", geoYAML("GEOSITE,cn,DIRECT"))
	found := call(f, f.Inspect, &v1.InspectRequest{Text: p.Draft, Wait: true}).Inspection.Diagnostics
	if len(found) != 1 || found[0].Level != v1.Severity_SEVERITY_WARNING || !strings.HasPrefix(found[0].Message, "GEO 数据库 geosite 正在下载") {
		t.Errorf("before publishing: %v", found)
	}
	f.publish(p.Info.Id, p.Info.DraftRev)
	if got := f.problems(p.Info.Id); len(got) != 0 {
		t.Errorf("problems: %q", got)
	}
	f.server.patience = time.Minute
	start := time.Now()
	resp, _ := f.get(f.path(f.device(p.Info.Id, "手机")))
	if took := time.Since(start); resp.StatusCode != http.StatusOK || took > f.server.patience/2 {
		t.Errorf("a device got %d after %v", resp.StatusCode, took)
	}
}

// There is one file for all devices. Each has its own address of the Geo
// databases in it, however the profile and the address are written.
func TestOneFileForDevices(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("家里", "{mixed-port: 7890, rules: ['DOMAIN,a.example,REJECT', 'MATCH,DIRECT']}").Info
	f.publish(p.Id, p.DraftRev)
	phone, tablet := f.device(p.Id, "手机"), f.device(p.Id, "平板")
	for _, asked := range []struct {
		device                *v1.Device
		host, forwarded, base string
	}{
		{phone, "mio.example", "", "http://mio.example"},
		{tablet, "mio.example", "", "http://mio.example"},
		{phone, "[fd00::1]:8787", "", "http://[fd00::1]:8787"},
		{tablet, "mio.example", "a, b", "http://a"},
		{phone, "mio.example", "a\"}], x: y #", "http://mio.example"},
	} {
		for _, encoding := range []string{"gzip", "identity"} {
			req, _ := http.NewRequest(http.MethodGet, asked.device.Url, nil)
			req.Host = asked.host
			req.Header.Set("X-Forwarded-Host", asked.forwarded)
			req.Header.Set("Accept-Encoding", encoding)
			resp, err := f.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var from io.Reader = resp.Body
			if resp.Header.Get("Content-Encoding") == "gzip" {
				if from, err = gzip.NewReader(resp.Body); err != nil {
					t.Fatal(err)
				}
			} else if encoding == "gzip" {
				t.Error("not compressed")
			}
			body, err := io.ReadAll(from)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			var read struct {
				Databases map[string]string `yaml:"geox-url"`
			}
			if err := yaml.Unmarshal(body, &read); err != nil {
				t.Fatalf("%v\n%s", err, body)
			}
			want := asked.base + f.path(asked.device) + "/geo/geosite"
			if read.Databases["geosite"] != want || strings.Contains(string(body), geoBase) {
				t.Errorf("asked at %s: no %s in\n%s", asked.host, want, body)
			}
		}
	}
	c, _ := profile.Parse([]byte(call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.PublishedBody))
	one, _ := f.server.deliver(t.Context(), c, asConfig)
	if other, _ := f.server.deliver(t.Context(), c, asConfig); one == nil || one != other {
		t.Error("written again")
	}
}

// nowhere is where an answer goes that only costs what it takes to write it.
type nowhere struct {
	header http.Header
	length int
}

func (n *nowhere) Header() http.Header         { return n.header }
func (n *nowhere) WriteHeader(int)             {}
func (n *nowhere) Write(b []byte) (int, error) { n.length += len(b); return len(b), nil }

// Once there is a file, however many devices that ask for it at once, none has
// its own copy in memory, nor the config or the Geo database.
func TestManyDevices(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	var text strings.Builder
	text.WriteString("rules:\n  - GEOSITE,openai,REJECT\n")
	for i := range 5000 {
		fmt.Fprintf(&text, "  - DOMAIN,host%d.example,DIRECT\n", i)
	}
	text.WriteString("  - MATCH,DIRECT\n")
	p := f.importProfile("家里", text.String()).Info
	f.publish(p.Id, p.DraftRev)
	handler := f.server.Handler()
	ask := func(path, encoding string, least int) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", encoding)
		to := &nowhere{header: http.Header{}}
		if handler.ServeHTTP(to, req); to.length < least {
			t.Errorf("%s: %d bytes", path, to.length)
		}
	}
	// They also ask at once for the first time.
	var all sync.WaitGroup
	for _, name := range []string{"电脑", "平板", "路由器"} {
		d := f.device(p.Id, name)
		for range 3 {
			all.Go(func() { ask(f.path(d), "gzip", 5000) })
		}
	}
	all.Wait()
	phone := f.device(p.Id, "手机")
	for _, asked := range []struct {
		path, encoding string
		least, most    int
	}{
		{"", "gzip", 5000, 90_000},
		{"", "identity", text.Len(), text.Len()},
		{"/geo/geosite", "identity", len(siteDatabase), 90_000},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		const devices = 50
		for range devices {
			all.Go(func() { ask(f.path(phone)+asked.path, asked.encoding, asked.least) })
		}
		all.Wait()
		runtime.ReadMemStats(&after)
		if each := int(after.TotalAlloc-before.TotalAlloc) / devices; each > asked.most {
			t.Errorf("%+v: %d bytes of memory for each device", asked, each)
		}
	}
}

// A file is only kept for what the library had when it was written. One that
// changes meanwhile has the next device get another.
func TestLibraryChangesMeanwhile(t *testing.T) {
	f := newFixture(t)
	f.login()
	set := f.ruleSet(&v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: "+.old.example"})
	c, err := profile.Parse([]byte("rule-providers:\n  ads: {type: http, url: " + ruleset.Ref(set.Id) + "}\nrules:\n  - RULE-SET,ads,REJECT\n  - MATCH,DIRECT\n"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		var written sync.WaitGroup
		for range 3 {
			written.Go(func() { f.server.written(f.library, c, asConfig) })
		}
		now := fmt.Sprintf("+.new%d.example", i)
		set = call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: set.Id, Rev: set.Rev, Spec: &v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: now}}).RuleSet
		written.Wait()
		file, err := f.server.deliver(t.Context(), c, asConfig)
		if err != nil {
			t.Fatal(err)
		}
		if text, err := io.ReadAll(fileFor(file, "https://mio.test/sub/x").Plain()); err != nil || !strings.Contains(string(text), now) {
			t.Fatalf("devices get what is gone:\n%s", text)
		}
	}
}

// The Geo databases belong to the library, not to a profile.
func TestGeoDatabases(t *testing.T) {
	f := newFixture(t)
	f.login()
	databases := func() map[string]*v1.GeoDatabase {
		out := map[string]*v1.GeoDatabase{}
		for _, d := range call(f, f.ListGeoDatabases, &v1.ListGeoDatabasesRequest{}).Databases {
			out[d.Name] = d
		}
		return out
	}
	if d := databases()["geosite"]; len(databases()) != len(geo.Names) || d.Url != d.DefaultUrl || d.Url == "" || d.Fetched != 0 {
		t.Errorf("databases: %+v", databases())
	}
	// An address is taken over once there is a database to be had from it.
	def := databases()["geosite"].Url
	for want, req := range map[string]*v1.UpdateGeoDatabaseRequest{
		"http:// 或 https://": {Name: "geosite", Url: "ftp://example.org/geosite.dat"},
		"HTTP 404":           {Name: "geosite", Url: f.upstream.URL + "/nothing.dat"},
		"内容不是 GeoSite 数据库":   {Name: "geosite", Url: f.upstream.URL + "/geoip.dat"},
		"该 GEO 数据库不存在":       {Name: "nope", Url: f.upstream.URL + "/geosite.dat"},
	} {
		if err := fail(f, f.UpdateGeoDatabase, req, connect.CodeInvalidArgument); !strings.Contains(err.Message(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	if d := databases()["geosite"]; d.Url != def {
		t.Errorf("moved to an address without a database: %+v", d)
	}
	d := call(f, f.UpdateGeoDatabase, &v1.UpdateGeoDatabaseRequest{Name: "geosite", Url: " " + f.upstream.URL + "/geosite.dat "}).Database
	if d.Url != f.upstream.URL+"/geosite.dat" || d.DefaultUrl != def || d.Fetched == 0 || d.Size != int64(len(siteDatabase)) {
		t.Errorf("moved: %+v", d)
	}
	if codes := call(f, f.ListGeoSiteCodes, &v1.ListGeoSiteCodesRequest{}); !slices.Equal(codes.Codes, []string{"cn", "openai"}) || codes.Error != "" {
		t.Errorf("categories: %+v", codes)
	}
	hits := f.hits.Load()
	call(f, f.RefreshGeoDatabase, &v1.RefreshGeoDatabaseRequest{Name: "geosite"})
	if n := f.hits.Load() - hits; n != 1 {
		t.Errorf("%d downloads for a refresh", n)
	}
	fail(f, f.RefreshGeoDatabase, &v1.RefreshGeoDatabaseRequest{Name: "nope"}, connect.CodeInvalidArgument)
	// The tests cannot reach the default address.
	if err := fail(f, f.UpdateGeoDatabase, &v1.UpdateGeoDatabaseRequest{Name: "geosite"}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "无法使用该地址") {
		t.Errorf("back to the default: %v", err)
	}
}
