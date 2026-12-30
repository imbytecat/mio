package server

import (
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"go.yaml.in/yaml/v3"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
)

// getAs gets something the way a client does that says who it is.
func (f *fixture) getAs(client, path string) (*http.Response, string) {
	f.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, f.srv.URL+path, nil)
	req.Header.Set("User-Agent", client)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

// namesIn are the names of the nodes in what a client gets: a config, or links in
// Base64.
func namesIn(t *testing.T, body string) []string {
	t.Helper()
	var config struct{ Proxies []struct{ Name string } }
	if yaml.Unmarshal([]byte(body), &config) == nil && len(config.Proxies) > 0 {
		out := []string{}
		for _, p := range config.Proxies {
			out = append(out, p.Name)
		}
		return out
	}
	links, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("neither a config nor links: %.200s", body)
	}
	read, err := node.Parse(links)
	if err != nil || read.Format != node.Links || len(read.Skipped) > 0 {
		t.Fatalf("%v, %v:\n%s", err, read.Skipped, links)
	}
	return mapSlice(read.Nodes, func(n node.Node) string { return node.Str(n["name"]) })
}

const ownNodes = `# 家里的路由器
- {name: 回家, type: ss, server: home.example.net, port: 1080, cipher: aes-128-gcm, password: secret}
- {name: 落地, type: ss, server: 192.0.2.4, port: 443, cipher: aes-128-gcm, password: x, dialer-proxy: 回家}
- {name: 日本, type: ss, server: 192.0.2.5, port: 443, cipher: aes-128-gcm, password: x}
- {name: 旧路由器, type: ss, server: old.example.net, port: 1080, cipher: aes-128-gcm, password: x, disabled: true}
- {name: 直连, type: direct}
`

// Others get the nodes that are shared with them in what their client reads, and
// nothing else of whoever shares them.
func TestShares(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	airport := f.source(&v1.SourceSpec{Name: "我的机场", Kind: subscription, Url: f.upstream.URL + "/sub2", Prefix: "✈ ",
		Rename: []*v1.Rename{{Pattern: "^HK", Target: "香港"}}})
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: ownNodes})
	share := f.share(" 家人 ", &v1.SharedSource{Id: airport.Id, Without: []string{"US 01", "US 01"}}, &v1.SharedSource{Id: own.Id, Without: []string{"回家"}})
	if share.Name != "家人" || share.ProfileId != "" || share.Disabled || len(share.Sources) != 2 || !slices.Equal(share.Sources[0].Without, []string{"US 01"}) {
		t.Errorf("shared: %v", share)
	}

	const config, links = "mihomo", "links"
	want := []string{"✈ 香港 01", "日本"}
	for client, as := range map[string]string{
		"clash-verge/v2.4.0":                               config,
		"ClashMetaForAndroid/2.11.18.Meta":                 config,
		"mihomo.party/v1.8.6 (clash.meta)":                 config,
		"mihomo/1.19.36":                                   config,
		"FlClash/v0.8.90 clash-verge Platform/android":     config,
		"Stash/3.1.0 Clash/1.9.0":                          config,
		"NekoBox/Android/1.4.0 (Prefer ClashMeta Format)":  config,
		"HiddifyNext/2.5.7 (android) like ClashMeta v2ray": config,
		"v2rayN/7.15.0":                                    links,
		"v2rayNG/1.10.20":                                  links,
		"Shadowrocket/2615 CFNetwork/1568 Darwin/24.0.0":   links,
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0)":        links,
		"": links,
	} {
		resp, body := f.getAs(client, f.path(share))
		if got := namesIn(t, body); resp.StatusCode != http.StatusOK || !slices.Equal(got, want) {
			t.Errorf("%s: %d, %q, want %q", client, resp.StatusCode, got, want)
		}
		headers := map[string]string{"Content-Type": "text/yaml; charset=utf-8", "Content-Disposition": "attachment; filename*=UTF-8''%E5%AE%B6%E4%BA%BA.yaml",
			"Profile-Title": "base64:5a625Lq6", "Profile-Update-Interval": "12", "Subscription-Userinfo": ""}
		if as == links {
			headers["Content-Type"], headers["Content-Disposition"] = "text/plain; charset=utf-8", "attachment; filename*=UTF-8''%E5%AE%B6%E4%BA%BA"
		}
		for name, value := range headers {
			if got := resp.Header.Get(name); got != value {
				t.Errorf("%s: %s is %q, want %q", client, name, got, value)
			}
		}
		if last := call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: share.Id}).Visits[0]; last.Kind != v1.VisitKind_VISIT_KIND_NODES || last.Name != as || last.Error != "" || last.Version != 0 {
			t.Errorf("%s: %v", client, last)
		}
		text := body
		if as == links {
			decoded, _ := base64.StdEncoding.DecodeString(body)
			text = string(decoded)
		}
		for _, secret := range []string{f.upstream.URL, "我的机场", "自建", airport.Id, own.Id, "回家", "home.example.net", "落地", "旧路由器", "old.example.net", "直连", "US 01"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s gets to know %q:\n%s", client, secret, text)
			}
		}
	}
	// Whoever knows better says so.
	for asked, as := range map[string]string{"?format=links": links, "?format=mihomo": config, "?format=other": config} {
		if resp, _ := f.getAs("clash-verge/v2.4.0", f.path(share)+asked); strings.HasPrefix(resp.Header.Get("Content-Type"), "text/yaml") != (as == config) {
			t.Errorf("%s: %s", asked, resp.Header.Get("Content-Type"))
		}
	}
	if d := call(f, f.ListDevices, &v1.ListDevicesRequest{}).Devices; len(d) != 1 || d[0].Uses != 16 || d[0].LastVisit == nil {
		t.Errorf("shares: %v", d)
	}
	// The config works by itself: it has the Geo databases from where it is from.
	_, body := f.getAs("mihomo", f.path(share))
	if !strings.Contains(body, share.Url+"/geo/geosite") {
		t.Errorf("no Geo databases:\n%s", body)
	}
	if resp, got := f.getAs("mihomo", f.path(share)+"/geo/geosite"); resp.StatusCode != http.StatusOK || got != string(siteDatabase) {
		t.Errorf("a Geo database: %d, %d bytes", resp.StatusCode, len(got))
	}
}

// Links have no place for all that some nodes need. Whoever shares one of those
// gets to know that not everyone has it.
func TestNodesWithoutLinks(t *testing.T) {
	f := newFixture(t)
	f.login()
	f.geo("")
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: ownNodes + "- {name: 蜗牛, type: snell, server: 192.0.2.7, port: 443, psk: secret}\n"})
	share := f.share("朋友", &v1.SharedSource{Id: own.Id})
	want := map[string][]string{"mihomo": {}, "v2rayN": {}}
	for _, p := range call(f, f.PreviewSource, &v1.PreviewSourceRequest{Id: own.Id, Spec: own.Spec}).Nodes {
		if name := p.Node.Name; p.Dropped == 0 && p.Node.Type != "direct" {
			if want["mihomo"] = append(want["mihomo"], name); !p.MihomoOnly {
				want["v2rayN"] = append(want["v2rayN"], name)
			}
		} else if p.MihomoOnly {
			t.Errorf("%s is for nobody", name)
		}
	}
	if fmt.Sprint(want) != "map[mihomo:[回家 落地 日本 蜗牛] v2rayN:[回家 日本]]" {
		t.Errorf("told %q", want)
	}
	for client, want := range want {
		if _, body := f.getAs(client, f.path(share)); !slices.Equal(namesIn(t, body), want) {
			t.Errorf("%s gets %q, want %q", client, namesIn(t, body), want)
		}
	}
	var told []string
	for _, n := range answer[saidEntry](f.agentFor(releasing, ""), "mio_get_library_entry", args{"ref": source.Ref(own.Id)}).Nodes {
		if n.MihomoOnly {
			told = append(told, n.Name)
		}
	}
	if !slices.Equal(told, []string{"落地", "蜗牛"}) {
		t.Errorf("an agent is told %q", told)
	}
}

// Whatever becomes of the nodes, those who have a link get them as they are now.
func TestSharesStayUpToDate(t *testing.T) {
	f := newFixture(t)
	f.login()
	const text = "- {name: 回家, type: ss, server: home.example.net, port: 1080, cipher: aes-128-gcm, password: x}\n" +
		"- {name: 日本, type: ss, server: 192.0.2.5, port: 443, cipher: aes-128-gcm, password: x}\n"
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: text})
	share := f.share("朋友", &v1.SharedSource{Id: own.Id, Without: []string{"回家"}})
	has := func(when string, want ...string) {
		t.Helper()
		for _, client := range []string{"mihomo", "v2rayN"} {
			resp, body := f.getAs(client, f.path(share))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s, %s: %d %s", when, client, resp.StatusCode, body)
			}
			if got := namesIn(t, body); !slices.Equal(got, want) {
				t.Errorf("%s, %s: %q, want %q", when, client, got, want)
			}
		}
	}
	has("at first", "日本")
	save := func(text string) {
		t.Helper()
		spec := own.Spec
		spec.Nodes = text
		own = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: own.Id, Rev: own.Rev, Spec: spec}).Source
	}
	save(text + "- {name: 新加坡, type: ss, server: 192.0.2.6, port: 443, cipher: aes-128-gcm, password: x}\n")
	has("one more", "日本", "新加坡")
	save(strings.NewReplacer("name: 日本", "name: 东京", "name: 回家", "name: 家里").Replace(text))
	has("with other names", "东京")
	save(strings.NewReplacer("name: 回家", "name: 日本", "name: 日本", "name: 回家").Replace(text))
	has("names that change places", "回家")

	// From now on they get less.
	share = call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: share.Id, Name: share.Name, Sources: []*v1.SharedSource{{Id: own.Id, Without: []string{"回家"}}}}).Device
	has("another choice", "日本")
	if share.Uses != 8 {
		t.Errorf("%d uses", share.Uses)
	}
}

// What goes wrong is for the one to know who can do something about it.
func TestSharesThatFail(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	good := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: ownNodes})
	bad := f.source(&v1.SourceSpec{Name: "打不开的机场", Kind: subscription, Url: f.upstream.URL + "/gone?token=secret"})
	gets := func(share *v1.Device, client string, status int, says, reason string) {
		t.Helper()
		resp, body := f.getAs(client, f.path(share))
		if resp.StatusCode != status || strings.TrimSpace(body) != says {
			t.Errorf("%s: %d %s, want %d %s", client, resp.StatusCode, body, status, says)
		}
		visit := call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: share.Id}).Visits[0]
		if visit.Error != reason || visit.Kind != v1.VisitKind_VISIT_KIND_NODES {
			t.Errorf("%s: %v, want %s", client, visit, reason)
		}
	}
	const later = "节点暂不可用，请稍后重试"
	broken := f.share("朋友", &v1.SharedSource{Id: bad.Id})
	for _, client := range []string{"mihomo", "v2rayN"} {
		gets(broken, client, http.StatusBadGateway, later, "来源“打不开的机场”下载失败：服务器返回 HTTP 404，链接可能已失效")
	}
	if got := logged(t, "无法提供分享的节点"); got["share"] != "朋友" || got["share_id"] != broken.Id || got["format"] != "links" || got["error"] == "" {
		t.Errorf("logged: %v", got)
	}
	// There is no reason to keep back what works.
	some := f.share("家人", &v1.SharedSource{Id: bad.Id}, &v1.SharedSource{Id: good.Id, Without: []string{"回家"}})
	for _, client := range []string{"mihomo", "v2rayN"} {
		if resp, body := f.getAs(client, f.path(some)); resp.StatusCode != http.StatusOK || !slices.Equal(namesIn(t, body), []string{"日本"}) {
			t.Errorf("%s gets nothing: %d %s", client, resp.StatusCode, body)
		}
	}
	if got := logged(t, "已提供分享的节点"); got["share"] != "家人" || got["format"] != "links" {
		t.Errorf("logged: %v", got)
	}
	none := f.share("同事", &v1.SharedSource{Id: good.Id, Without: []string{"回家", "日本"}})
	for _, client := range []string{"mihomo", "v2rayN"} {
		gets(none, client, http.StatusBadGateway, later, "没有可用的节点")
	}

	// Some nodes are for Mihomo alone.
	own := f.source(&v1.SourceSpec{Name: "SSH", Kind: nodes, Nodes: "- {name: 服务器, type: ssh, server: 192.0.2.7, port: 22, username: me, password: x}"})
	special := f.share("室友", &v1.SharedSource{Id: own.Id})
	gets(special, "v2rayN", http.StatusNotAcceptable, "节点仅支持使用 Mihomo 内核的客户端", "节点仅支持使用 Mihomo 内核的客户端")
	if resp, body := f.getAs("mihomo", f.path(special)); resp.StatusCode != http.StatusOK || !slices.Equal(namesIn(t, body), []string{"服务器"}) {
		t.Errorf("for Mihomo: %d %s", resp.StatusCode, body)
	}
}

func TestWhatCanBeShared(t *testing.T) {
	f := newFixture(t)
	f.login()
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: ownNodes})
	p := f.template("家里", "blank").Info
	all := []*v1.SharedSource{{Id: own.Id}}
	for want, req := range map[string]*v1.CreateDeviceRequest{
		"分享名称不能为空":            {Name: " ", Sources: all},
		"请选择要分享的节点":           {Name: "朋友"},
		"请选择配置或节点来源，不能同时选择":   {Name: "朋友", ProfileId: p.Id, Sources: all},
		"所选节点来源不在节点库中，可能已被删除": {Name: "朋友", Sources: []*v1.SharedSource{{Id: "nothing"}}},
		"节点来源重复":              {Name: "朋友", Sources: []*v1.SharedSource{{Id: own.Id}, {Id: own.Id, Without: []string{"回家"}}}},
	} {
		if err := fail(f, f.CreateDevice, req, connect.CodeInvalidArgument); err.Message() != want {
			t.Errorf("%v: %s, want %s", req, err.Message(), want)
		}
	}
	share, phone := f.share("朋友", all...), f.device(p.Id, "手机")
	for _, req := range []*v1.UpdateDeviceRequest{{Id: share.Id, Name: "朋友", ProfileId: p.Id}, {Id: phone.Id, Name: "手机", Sources: all}} {
		if err := fail(f, f.UpdateDevice, req, connect.CodeInvalidArgument); err.Message() != "设备和分享不能互相转换" {
			t.Errorf("%v: %s", req, err.Message())
		}
	}
	if list := call(f, f.ListDevices, &v1.ListDevicesRequest{}).Devices; len(list) != 1 || list[0].Id != share.Id {
		t.Errorf("shares: %v", list)
	}
	if list := call(f, f.ListDevices, &v1.ListDevicesRequest{ProfileId: p.Id}).Devices; len(list) != 1 || list[0].Id != phone.Id {
		t.Errorf("devices: %v", list)
	}
	// Nobody deletes by accident what others use.
	if got := call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources[0]; !slices.Equal(got.Shares, []string{"朋友"}) || len(got.Users) != 0 {
		t.Errorf("used by: %v, %v", got.Users, got.Shares)
	}
	if err := fail(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: own.Id}, connect.CodeFailedPrecondition); !strings.Contains(err.Message(), "朋友") {
		t.Error(err)
	}
	call(f, f.DeleteDevice, &v1.DeleteDeviceRequest{Id: share.Id})
	if resp, _ := f.get(f.path(share)); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted: %d", resp.StatusCode)
	}
	call(f, f.DeleteSource, &v1.DeleteSourceRequest{Id: own.Id})
}

// Devices and shares can be stopped for a while.
func TestStoppedDevices(t *testing.T) {
	captureLogs(t, slog.LevelInfo)
	f := newFixture(t)
	f.login()
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: ownNodes})
	share, phone := f.share("朋友", &v1.SharedSource{Id: own.Id}), f.device(f.template("家里", "blank").Info.Id, "手机")
	for kind, d := range map[string]*v1.Device{"分享": share, "设备": phone} {
		set := func(off bool) *v1.Device {
			return call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: d.Id, Name: d.Name, ProfileId: d.ProfileId, Sources: d.Sources, Disabled: off}).Device
		}
		if resp, _ := f.get(f.path(d)); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", kind, resp.StatusCode)
		}
		if now := set(true); !now.Disabled || now.Url != d.Url || now.Uses != 1 {
			t.Errorf("stopped: %v", now)
		}
		for _, path := range []string{"", "/geo/geosite"} {
			if resp, body := f.get(f.path(d) + path); resp.StatusCode != http.StatusForbidden || body != "此"+kind+"已停用\n" {
				t.Errorf("%s%s: %d %s", kind, path, resp.StatusCode, body)
			}
		}
		if visits := call(f, f.ListVisits, &v1.ListVisitsRequest{DeviceId: d.Id}).Visits; len(visits) != 3 || visits[1].Error != "此"+kind+"已停用" {
			t.Errorf("visits: %v", visits)
		}
		logged(t, "已停用"+kind)
		if now := set(false); now.Disabled || now.Uses != 1 {
			t.Errorf("not stopped any more: %v", now)
		}
		if resp, _ := f.get(f.path(d)); resp.StatusCode != http.StatusOK {
			t.Errorf("%s again: %d", kind, resp.StatusCode)
		}
		logged(t, "已启用"+kind)
	}
}
