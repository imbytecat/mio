package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/target"
)

// geoYAML is a profile whose rules need the Geo databases.
func geoYAML(rules ...string) string {
	return "rules:\n  - " + strings.Join(append(rules, "MATCH,DIRECT"), "\n  - ") + "\n"
}

// Each device gets its profile as its client reads it.
func TestDeviceTargets(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	p := f.importProfile("家里", geoYAML("GEOSITE,openai,REJECT", "GEOIP,cn,DIRECT"))
	f.publish(p.Info.Id, p.Info.DraftRev)
	phone := f.device(p.Info.Id, "手机", "sing-box")
	visits := func() []*v1.Visit { return call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: phone.Id}).Visits }

	resp, body := f.get("/sub/" + phone.Token)
	var file struct {
		Route struct {
			RuleSet []struct{ Tag, Type, Format, URL string } `json:"rule_set"`
		}
	}
	if err := json.Unmarshal([]byte(body), &file); err != nil || resp.StatusCode != 200 {
		t.Fatalf("sing-box: %d %v\n%s", resp.StatusCode, err, body)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), ".json") {
		t.Errorf("sing-box headers: %v", resp.Header)
	}
	if len(file.Route.RuleSet) != 2 {
		t.Fatalf("rule sets: %+v", file.Route.RuleSet)
	}
	// sing-box downloads the categories the rules name from Mio.
	for _, set := range file.Route.RuleSet {
		path, ours := strings.CutPrefix(set.URL, f.srv.URL)
		if set.Type != "remote" || set.Format != "binary" || !ours {
			t.Errorf("rule set: %+v", set)
			continue
		}
		resp, body := f.get(path)
		if resp.StatusCode != 200 || !strings.HasPrefix(body, "SRS") || resp.Header.Get("ETag") == "" {
			t.Errorf("%s: %d %q", path, resp.StatusCode, body)
		}
		req, _ := http.NewRequest(http.MethodGet, set.URL, nil)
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
	if list := visits(); len(list) != 1 || list[0].Name != "sing-box" || list[0].Error != "" {
		t.Errorf("visits, which leave out the categories: %+v", list)
	}
	for _, name := range []string{"geosite-nope.srs", "geosite-.srs", "asn-cn.srs", "geosite-cn.txt"} {
		if resp, _ := f.get("/sub/" + phone.Token + "/geo/" + name); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if list := visits(); len(list) != 5 || list[0].Error == "" {
		t.Errorf("visits after wrong names: %+v", list)
	}

	// Behind a proxy, the address is the one the device knows.
	for _, asked := range []struct{ host, forwarded, want string }{
		{"mio.example:8443", "", "mio.example:8443"},
		{"127.0.0.1:8787", "mio.example.org, inner.example", "mio.example.org"},
	} {
		req, _ := http.NewRequest(http.MethodGet, f.srv.URL+"/sub/"+phone.Token, nil)
		req.Host = asked.host
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", asked.forwarded)
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if n := strings.Count(string(body), "https://"+asked.want+"/sub/"+phone.Token+"/geo/"); n != 2 {
			t.Errorf("behind a proxy at %s: %d addresses\n%s", asked.want, n, body)
		}
	}

	// dae has them written out.
	router := f.device(p.Info.Id, "路由器", "dae")
	resp, body = f.get("/sub/" + router.Token)
	if resp.StatusCode != 200 || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), ".dae") {
		t.Errorf("dae: %d %v", resp.StatusCode, resp.Header)
	}
	for _, want := range []string{"openai.com", "chat.example.com", "1.0.1.0/24"} {
		if !strings.Contains(body, want) {
			t.Errorf("dae lacks %s:\n%s", want, body)
		}
	}

	// A device that changes to another client keeps its link.
	changed := call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: phone.Id, ProfileId: p.Info.Id, Name: "手机", Target: "mihomo"}).Device
	if resp, body := f.get("/sub/" + phone.Token); changed.Token != phone.Token || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), ".yaml") ||
		!strings.Contains(body, "rules:\n  - GEOSITE,openai,REJECT\n") {
		t.Errorf("after changing the client: %v\n%s", resp.Header, body)
	}
}

func TestDevices(t *testing.T) {
	f := newFixture(t)
	f.login()
	home, office := f.template("家里", "blank").Info, f.template("公司", "blank").Info
	f.publish(home.Id, home.DraftRev)
	for want, req := range map[string]*v1.CreateDeviceRequest{
		"设备名称":        {ProfileId: home.Id, Name: " ", Target: "mihomo"},
		"请选择设备使用的客户端": {ProfileId: home.Id, Name: "手机", Target: "surge"},
	} {
		if err := fail(f, f.CreateDevice, req, connect.CodeInvalidArgument); !strings.Contains(err.Message(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	fail(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: home.Id, Name: "手机"}, connect.CodeInvalidArgument)
	fail(f, f.CreateDevice, &v1.CreateDeviceRequest{ProfileId: "none", Name: "手机", Target: "mihomo"}, connect.CodeNotFound)

	phone := f.device(home.Id, " 手机 ", "mihomo")
	if phone.Name != "手机" || phone.Target != "mihomo" || phone.ProfileId != home.Id || phone.Token == "" || phone.LastVisit != nil {
		t.Errorf("created: %+v", phone)
	}
	// A link checker does not make it look as if the phone had its config.
	if resp, body := f.raw(http.MethodHead, "/sub/"+phone.Token, nil); resp.StatusCode != http.StatusOK || len(body) > 0 {
		t.Errorf("HEAD: %d %q", resp.StatusCode, body)
	}
	f.get("/sub/" + phone.Token)
	devices := func(profile string) []*v1.Device {
		return call(f, f.ListDevices, &v1.ListDevicesRequest{ProfileId: profile}).Devices
	}
	if list := devices(home.Id); len(list) != 1 || list[0].Uses != 1 || list[0].LastVisit.GetName() != "mihomo" {
		t.Errorf("devices: %+v", list)
	}
	// Another profile is a fresh start, on the same link.
	moved := call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: phone.Id, ProfileId: office.Id, Name: "手机", Target: "mihomo"}).Device
	if moved.ProfileId != office.Id || moved.Token != phone.Token || moved.Uses != 0 || moved.LastVisit != nil {
		t.Errorf("moved: %+v", moved)
	}
	if len(devices(home.Id)) != 0 || len(devices(office.Id)) != 1 {
		t.Error("the device is not in the other profile")
	}
	if list := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles; len(list) != 2 || list[0].Devices != 0 || list[1].Devices != 1 {
		t.Errorf("profiles: %+v", list)
	}
	if resp, _ := f.get("/sub/" + phone.Token); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("the other profile is not published, got %d", resp.StatusCode)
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
	if len(refused.Diagnostics) != 2 || refused.Diagnostics[0].Message != "GEOSITE 分类「opanai」不存在，是否应为「openai」？" || refused.Diagnostics[0].Line != 2 ||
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

// A preview that came too early for a database is worth another try, which
// is nothing for the log.
func TestCompileBeforeDownload(t *testing.T) {
	f := newFixture(t)
	captureLogs(t, slog.LevelInfo)
	f.geo("/slow")
	f.server.patience = 50 * time.Millisecond
	err := rpcErrors(func(ctx context.Context, _ connect.Spec, _ connect.ServerStream) error {
		_, err := f.server.Compile(ctx, &v1.CompileRequest{Target: "dae", Text: geoYAML("GEOSITE,openai,REJECT")})
		return err
	})(t.Context(), connect.Spec{}, nil)
	if connect.CodeOf(err) != connect.CodeUnavailable || !strings.Contains(err.Error(), "GEO 数据库正在下载") {
		t.Errorf("got %v", err)
	}
	if slices.ContainsFunc(logs.Recent(0), func(e logs.Entry) bool { return e.Msg == "请求处理失败" }) {
		t.Error("logged as a failure")
	}
}

// A version that some device could not get is not published.
func TestPublishChecksTargets(t *testing.T) {
	f := newFixture(t)
	f.login()
	// Whoever has a section for a client uses it, and would get nothing.
	const broken = "rules:\n  - MATCH,DIRECT\ndae:\n  global: {lan_interface: \"a\\nb\"}\n"
	refused := func(name, text, place, message string) {
		t.Helper()
		p := f.importProfile(name, text)
		saved := f.draft(p.Info.Id, p.Info.DraftRev, p.Draft)
		err := fail(f, f.Publish, &v1.PublishRequest{Id: p.Info.Id, Rev: saved.Rev}, connect.CodeFailedPrecondition)
		found := detail[*v1.PublishDiagnostics](t, err).Diagnostics
		if len(found) != 1 || found[0].Level != v1.Severity_SEVERITY_ERROR ||
			placeOf(found[0].Path) != place || !strings.HasPrefix(found[0].Message, message) {
			t.Errorf("%s is refused for %v", name, found)
		}
		if early := saved.Inspection.Diagnostics; !slices.EqualFunc(early, found, func(a, b *v1.Diagnostic) bool { return proto.Equal(a, b) }) {
			t.Errorf("%s: whoever edits it sees %v", name, early)
		}
	}
	const grouped = `proxies:
  - {name: A, type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: pw}
proxy-groups:
  - {name: G, type: url-test, proxies: [A], dae: %s}
rules:
  - MATCH,G
`
	refused("家里", broken, "dae", "无法生成 dae 配置：")
	refused("宿舍", fmt.Sprintf(grouped, `{udp_check_dns: "a\nb"}`), "dae", "无法生成 dae 配置：")
	// Where Mio knows what is wrong, it says so there, and that is all.
	refused("老家", fmt.Sprintf(grouped, `{tcp_check_url: "a\nb"}`), "proxy-groups[0].dae.tcp_check_url", "策略组「G」的 dae.tcp_check_url 需要是网址")
	refused("学校", "rules:\n  - MATCH,DIRECT\nsing-box:\n  outbounds+: [{type: direct, tag: Out, detour: Nobody}]\n",
		"sing-box.outbounds+[0].detour", "sing-box 部分使用的出口「Nobody」不存在")
	// No file follows from what is wrong for all of them.
	refused("工厂", "proxy-groups:\n  - {name: G, type: select, proxies: [DIRECT]}\n  - {name: G, type: select, proxies: [REJECT]}\nrules:\n  - MATCH,G\nsing-box: {log: {level: info}}\n",
		"proxy-groups[1].name", "策略组「G」与策略组重名")
	// So does whoever has a device with such a client.
	p := f.importProfile("书房", "rules:\n  - MATCH,DIRECT\ndae: {}\n")
	targets := func() string {
		c, err := profile.Parse([]byte(p.Draft))
		if err != nil {
			t.Fatal(err)
		}
		list, err := f.server.targetsOf(c, p.Info.Id)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(mapSlice(list, func(t *target.Target) string { return t.ID }), " ")
	}
	if got := targets(); got != "dae" {
		t.Errorf("targets without a device: %s", got)
	}
	f.device(p.Info.Id, "手机", "sing-box")
	f.device(p.Info.Id, "平板", "sing-box")
	if got := targets(); got != "sing-box dae" {
		t.Errorf("targets with devices: %s", got)
	}
	// A database that cannot be had now is no fault of the profile. Its devices
	// get nothing all the same, which shows.
	f.geo("/missing")
	p = f.importProfile("公司", "rules:\n  - GEOSITE,cn,DIRECT\n  - MATCH,DIRECT\n")
	f.publish(p.Info.Id, p.Info.DraftRev)
	if got := f.problems(p.Info.Id); len(got) != 0 {
		t.Errorf("a client that looks into the database itself: %v", got)
	}
	router := f.device(p.Info.Id, "路由器", "dae")
	if resp, body := f.get("/sub/" + router.Token); resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "GEO 数据库下载失败") {
		t.Errorf("dae without a database: %d %s", resp.StatusCode, body)
	}
	if got := f.problems(p.Info.Id); !slices.Equal(got, []string{"dae: 无法生成 dae 配置：GEO 数据库下载失败：上游返回 HTTP 404"}) {
		t.Errorf("problems: %q", got)
	}
}

// Whether the devices of a profile can have it is a matter of the library too,
// which changes after publishing.
func TestClientLosesItsNodes(t *testing.T) {
	f := newFixture(t)
	f.login()
	spec := &v1.SourceSpec{Name: "自建", Kind: nodes, Nodes: "- {name: A, type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: pw}\n"}
	src := f.source(spec)
	p := f.importProfile("家里", "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.Id)+"}\nproxy-groups:\n  - {name: P, type: select, proxies: [A]}\nrules:\n  - MATCH,P\n").Info
	router := f.device(p.Id, "路由器", "dae")
	f.publish(p.Id, p.DraftRev)
	if resp, body := f.get("/sub/" + router.Token); resp.StatusCode != http.StatusOK || len(f.problems(p.Id)) != 0 {
		t.Fatalf("published: %d %s", resp.StatusCode, body)
	}
	spec.Nodes = "- {name: A, type: wireguard, server: 192.0.2.1, port: 51820, ip: 10.0.0.2, private-key: eCtXsJZ27+4PbhDkHnB923tkUn2Gj59wZw5wFA75MnU=, public-key: Cr8hWlKvtDt7nrvf+f0brNQQzabAqrjfBvas9pmowjo=}\n"
	call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: spec})
	resp, body := f.get("/sub/" + router.Token)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("dae has no WireGuard, got %d\n%s", resp.StatusCode, body)
	}
	if want := "dae: 无法生成 dae 配置：" + strings.TrimSpace(body); !slices.Equal(f.problems(p.Id), []string{want}) {
		t.Errorf("problems: %q, want %q", f.problems(p.Id), want)
	}
	draft := f.draft(p.Id, p.DraftRev, call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.Draft+"# 再发布\n")
	fail(f, f.Publish, &v1.PublishRequest{Id: p.Id, Rev: draft.Rev}, connect.CodeFailedPrecondition)
	// A computer gets it as before.
	f.device(p.Id, "电脑", "sing-box")
	if got := f.problems(p.Id); len(got) != 1 {
		t.Errorf("with another client: %q", got)
	}
}

// There is one file for all devices with a client. Each has its own address of
// the Geo databases in it, however the profile and the address are written.
func TestOneFileForDevices(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	p := f.importProfile("家里", "{mixed-port: 7890, rules: ['GEOSITE,openai,REJECT', 'MATCH,DIRECT']}").Info
	f.publish(p.Id, p.DraftRev)
	for _, client := range []string{"mihomo", "sing-box"} {
		phone, tablet := f.device(p.Id, "手机", client), f.device(p.Id, "平板", client)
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
				req, _ := http.NewRequest(http.MethodGet, f.srv.URL+"/sub/"+asked.device.Token, nil)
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
				var read map[string]any
				if err := yaml.Unmarshal(body, &read); err != nil {
					t.Fatalf("%s: %v\n%s", client, err, body)
				}
				want := asked.base + "/sub/" + asked.device.Token + "/geo/geosite"
				if got := fmt.Sprint(read); !strings.Contains(got, want) || strings.Contains(string(body), geoBase) {
					t.Errorf("%s asked at %s: no %s in\n%s", client, asked.host, want, body)
				}
			}
		}
		c, _ := profile.Parse([]byte(call(f, f.GetProfile, &v1.GetProfileRequest{Id: p.Id}).Profile.PublishedBody))
		format, _ := target.Lookup(client)
		one, _ := f.server.deliver(t.Context(), format, c)
		if other, _ := f.server.deliver(t.Context(), format, c); one == nil || one != other {
			t.Errorf("%s: written again", client)
		}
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
	// The files for all the clients are written from one config.
	var all sync.WaitGroup
	for _, client := range target.All {
		d := f.device(p.Id, client.ID, client.ID)
		for range 3 {
			all.Go(func() { ask("/sub/"+d.Token, "gzip", 5000) })
		}
	}
	all.Wait()
	phone := f.device(p.Id, "手机", "mihomo")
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
			all.Go(func() { ask("/sub/"+phone.Token+asked.path, asked.encoding, asked.least) })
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
			written.Go(func() { f.server.file(library.AtHand, target.Mihomo, c) })
		}
		now := fmt.Sprintf("+.new%d.example", i)
		set = call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: set.Id, Rev: set.Rev, Spec: &v1.RuleSetSpec{Name: "广告", Kind: manualSet, Text: now}}).RuleSet
		written.Wait()
		file, err := f.server.deliver(t.Context(), target.Mihomo, c)
		if err != nil {
			t.Fatal(err)
		}
		if text, err := io.ReadAll(file.at("https://mio.test", "x").Plain()); err != nil || !strings.Contains(string(text), now) {
			t.Fatalf("devices get what is gone:\n%s", text)
		}
	}
}

// Someone who waits for a download keeps nobody else waiting.
func TestWaitingAlone(t *testing.T) {
	f := newFixture(t)
	f.geo("/slow")
	c, err := profile.Parse([]byte(geoYAML("GEOSITE,openai,REJECT")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	waited := make(chan error, 1)
	go func() {
		_, err := f.server.file(ctx, target.Dae, c)
		waited <- err
	}()
	pending := func(err error) bool {
		missing, ok := errors.AsType[library.NoDatabase](err)
		return ok && missing.Underway()
	}
	for f.hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := f.server.file(library.AtHand, target.Dae, c); !pending(err) {
		t.Errorf("at once: %v", err)
	}
	select {
	case err := <-waited:
		t.Errorf("gave up, or had to be waited for: %v", err)
	default:
		cancel()
		if err := <-waited; !pending(err) {
			t.Errorf("after waiting: %v", err)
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
		"HTTP 或 HTTPS":     {Name: "geosite", Url: "ftp://example.org/geosite.dat"},
		"HTTP 404":         {Name: "geosite", Url: f.upstream.URL + "/nothing.dat"},
		"内容不是 GeoSite 数据库": {Name: "geosite", Url: f.upstream.URL + "/geoip.dat"},
		"指定的 GEO 数据库不存在":   {Name: "nope", Url: f.upstream.URL + "/geosite.dat"},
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
	if err := fail(f, f.UpdateGeoDatabase, &v1.UpdateGeoDatabaseRequest{Name: "geosite"}, connect.CodeInvalidArgument); !strings.Contains(err.Message(), "无法使用这个地址") {
		t.Errorf("back to the default: %v", err)
	}
}
