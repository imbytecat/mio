package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
)

// geoYAML is a profile whose rules need small Geo databases that are really
// there.
func (f *fixture) geoYAML(rules ...string) string {
	return fmt.Sprintf(`geox-url:
  geosite: "%[1]s/small/geosite.dat"
  geoip: "%[1]s/small/geoip.dat"
rules:
  - %[2]s
  - MATCH,DIRECT
`, f.upstream.URL, strings.Join(rules, "\n  - "))
}

func TestDeviceFormats(t *testing.T) {
	f := newFixture(t)
	f.login()
	p := f.importProfile("家里", f.geoYAML("GEOSITE,openai,REJECT", "GEOIP,cn,DIRECT"))
	f.publish(p.Info.Id, p.Info.DraftRev)
	link := f.link(p.Info.Id, "路由器")
	visits := func() []*v1.Visit { return call(f, f.ListVisits, &v1.ListVisitsRequest{LinkId: link.Id}).Visits }

	resp, body := f.get("/sub/" + link.Token + "?format=sing-box")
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
		if resp, _ := f.get("/sub/" + link.Token + "/geo/" + name); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if list := visits(); len(list) != 5 || list[0].Error == "" {
		t.Errorf("visits after wrong names: %+v", list)
	}

	// dae has them written out.
	resp, body = f.get("/sub/" + link.Token + "?format=dae")
	if resp.StatusCode != 200 || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), ".dae") {
		t.Errorf("dae: %d %v", resp.StatusCode, resp.Header)
	}
	for _, want := range []string{"openai.com", "chat.example.com", "1.0.1.0/24"} {
		if !strings.Contains(body, want) {
			t.Errorf("dae lacks %s:\n%s", want, body)
		}
	}
}

// Mihomo loads nothing of a config that names a GEOSITE category it cannot
// find, so such a config must not reach devices.
func TestUnknownGeoCategory(t *testing.T) {
	f := newFixture(t)
	f.login()
	text := f.geoYAML("GEOSITE,opanai,REJECT", "GEOIP,xx,DIRECT")
	p := f.importProfile("家里", text)
	// Publishing waits for the databases, which nobody has asked for before.
	err := fail(f, f.Publish, &v1.PublishRequest{Id: p.Info.Id, Rev: p.Info.DraftRev}, connect.CodeFailedPrecondition)
	refused := detail[*v1.PublishDiagnostics](t, err)
	if len(refused.Diagnostics) != 2 || refused.Diagnostics[0].Message != "GEOSITE 分类 opanai 不存在，是否应为 openai？" || refused.Diagnostics[0].Line != 5 ||
		refused.Diagnostics[1].Level != v1.Severity_SEVERITY_WARNING {
		t.Errorf("diagnostics: %+v", refused.Diagnostics)
	}
	if ins := f.inspect(text); len(ins.Diagnostics) != 2 {
		t.Errorf("the draft: %+v", ins.Diagnostics)
	}
	f.draft(p.Info.Id, p.Info.DraftRev, f.geoYAML("GEOSITE,openai,REJECT"))
	f.publish(p.Info.Id, p.Info.DraftRev+1)
}

// Problems come in the order of the text, whatever found them.
func TestDiagnosticsInOrder(t *testing.T) {
	f := newFixture(t)
	f.login()
	text := f.geoYAML("GEOSITE,opanai,REJECT", "MATCH,Gone") + "rule-providers:\n  a: {type: http, behavior: domain, url: 'mio://rulesets/none'}\nmode: fast\n"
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
	text := strings.ReplaceAll(f.geoYAML("GEOSITE,openai,REJECT"), "/small/", "/slow/")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	err := rpcErrors(func(context.Context, connect.Spec, connect.ServerStream) error {
		_, err := f.server.Compile(ctx, &v1.CompileRequest{Format: "dae", Text: text})
		return err
	})(ctx, connect.Spec{}, nil)
	if connect.CodeOf(err) != connect.CodeUnavailable || !strings.Contains(err.Error(), "GEO 数据库正在下载") {
		t.Errorf("got %v", err)
	}
	if slices.ContainsFunc(logs.Recent(0), func(e logs.Entry) bool { return e.Msg == "请求处理失败" }) {
		t.Error("logged as a failure")
	}
}

func TestPublishChecksFormats(t *testing.T) {
	f := newFixture(t)
	f.login()
	// Whoever has a section for a format uses it, and would get nothing.
	p := f.importProfile("家里", "rules:\n  - MATCH,DIRECT\ndae:\n  global: {lan_interface: \"a\\nb\"}\n")
	if err := fail(f, f.Publish, &v1.PublishRequest{Id: p.Info.Id, Rev: p.Info.DraftRev}, connect.CodeFailedPrecondition); !strings.Contains(err.Message(), "无法生成 dae 配置") {
		t.Errorf("a broken section: %v", err)
	}
	p = f.importProfile("宿舍", `proxies:
  - {name: A, type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: pw}
proxy-groups:
  - {name: G, type: url-test, proxies: [A], dae: {tcp_check_url: "a\nb"}}
rules:
  - MATCH,G
`)
	if err := fail(f, f.Publish, &v1.PublishRequest{Id: p.Info.Id, Rev: p.Info.DraftRev}, connect.CodeFailedPrecondition); !strings.Contains(err.Message(), "无法生成 dae 配置") {
		t.Errorf("a broken section of a group: %v", err)
	}
	// A database that cannot be had now is no fault of the profile.
	p = f.importProfile("公司", fmt.Sprintf("geox-url: {geosite: \"%s/missing.dat\"}\nrules:\n  - GEOSITE,cn,DIRECT\n  - MATCH,DIRECT\nsing-box: {}\ndae: {}\n", f.upstream.URL))
	f.publish(p.Info.Id, p.Info.DraftRev)
	link := f.link(p.Info.Id, "手机")
	if resp, body := f.get("/sub/" + link.Token + "?format=dae"); resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "GEO 数据库下载失败") {
		t.Errorf("dae without a database: %d %s", resp.StatusCode, body)
	}
}
