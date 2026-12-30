package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// samples has a directory for each format the database has had, made by the
// first Mio with it: the database and a backup as SQL, the files its devices
// got, and in access.json what everyone gets in with.
const samples = "../store/testdata"

var record = flag.Bool("update", false, "make a sample of a new format, and write the files of devices anew")

type access struct {
	Password string
	// Session is the cookie of a browser.
	Session string
	// Devices has the path in the link of each.
	Devices map[string]string
	// Keys has those of agents, each named after what it may do.
	Keys map[string]string
}

// Whoever updates goes on with all they had: they are still signed in, devices
// get the same as before, agents get in, and everything can be edited.
func TestFormats(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var format int
	if err := st.DB().QueryRow(`PRAGMA user_version`).Scan(&format); err != nil {
		t.Fatal(err)
	}
	latest := filepath.Join(samples, fmt.Sprintf("format-%d", format))
	if _, err := os.Stat(latest); errors.Is(err, fs.ErrNotExist) && *record {
		makeSample(t, latest)
	} else if err != nil {
		t.Errorf("format %d has no sample yet, -update makes one", format)
	}
	dirs, _ := filepath.Glob(filepath.Join(samples, "format-*"))
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) { goesOn(t, dir) })
	}
}

func goesOn(t *testing.T, sample string) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(sample, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var had access
	if err := json.Unmarshal(read("access.json"), &had); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "mio.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(string(read("database.sql")))
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	f := newFixtureOn(t, dir)
	// It goes by what was downloaded before.
	f.upstream.Close()

	served := func(when string) {
		t.Helper()
		for name, path := range had.Devices {
			resp, got := f.get(path)
			got = strings.ReplaceAll(got, f.srv.URL, "http://mio.example")
			if file := filepath.Join(sample, name+".yaml"); *record && resp.StatusCode == 200 {
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if want := string(read(name + ".yaml")); resp.StatusCode != 200 || got != want {
				t.Errorf("%s, %s: status %d, got\n%s\nwant\n%s", when, name, resp.StatusCode, got, want)
			}
		}
	}
	served("after the update")
	if resp, text := f.get(had.Devices["电脑"] + "/geo/geosite"); resp.StatusCode != 200 || text != string(siteDatabase) {
		t.Errorf("Geo database: status %d, %d bytes", resp.StatusCode, len(text))
	}

	home, _ := url.Parse(f.srv.URL)
	f.client.Jar.SetCookies(home, []*http.Cookie{{Name: "mio", Value: had.Session}})
	if !call(f, f.GetSession, &v1.GetSessionRequest{}).Authenticated {
		t.Error("the browser is signed out")
	}
	f.client.Jar, _ = cookiejar.New(nil)
	call(f, f.Login, &v1.LoginRequest{Password: had.Password})

	keys := call(f, f.ListMcpKeys, &v1.ListMcpKeysRequest{}).Keys
	if len(keys) != len(had.Keys) {
		t.Errorf("%d keys, there were %d", len(keys), len(had.Keys))
	}
	for _, key := range keys {
		if may := strings.TrimPrefix(key.Access.String(), "MCP_ACCESS_"); !strings.EqualFold(may, key.Name) {
			t.Errorf("the key %q may %s", key.Name, may)
		}
		checkMCPStatus(t, http.DefaultClient, f.mcpRequest(had.Keys[key.Name]), 200)
	}

	for _, s := range call(f, f.ListSources, &v1.ListSourcesRequest{}).Sources {
		call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: s.Id, Rev: s.Rev, Spec: s.Spec})
	}
	for _, s := range call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}).RuleSets {
		call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: s.Id, Rev: s.Rev, Spec: s.Spec})
	}
	for _, p := range call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles {
		saved := f.draft(p.Id, p.DraftRev, f.profile(p.Id).Draft)
		f.publish(p.Id, saved.Rev)
	}
	served("after publishing again")
}

// makeSample has a new Mio keep one of everything, and writes that down.
func makeSample(t *testing.T, dir string) {
	f := newFixture(t)
	f.login()
	for _, name := range []string{"geoip", "mmdb", "asn"} {
		if err := f.store.SetGeoAddress(name, store.GeoAddress{URL: publicName + "/" + name + ".dat"}); err != nil {
			t.Fatal(err)
		}
	}
	airport := f.source(&v1.SourceSpec{Key: "airport", Name: "机场", Kind: subscription, Url: publicName + "/sub", IntervalSeconds: 7200,
		Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"Bearer secret"}}},
		Filter: "HK|US", ExcludeFilter: "过期", ExcludeType: "http|socks5", Rename: []*v1.Rename{{Pattern: `^(\w+) 0*(\d+)$`, Target: "$1 $2"}},
		Flag: v1.FlagMode_FLAG_MODE_ADD, Prefix: "机场 ", Suffix: " 专线", Set: map[string]bool{"udp": true, "tfo": false}}).Id
	own := f.source(&v1.SourceSpec{Name: "自建节点", Kind: nodes, Nodes: `# 家里的路由器
- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: "1234"}
- name: 落地
  type: trojan
  server: 192.0.2.4
  port: 443
  password: pw
  dialer-proxy: 回家
- {name: 旧路由器, type: socks5, server: old.example.net, port: 1080, disabled: true}
`}).Id
	broken := f.source(&v1.SourceSpec{Name: "打不开的机场", Kind: subscription, Url: "http://127.0.0.1:9/sub", Proxy: "socks5://127.0.0.1:9"}).Id
	vpn := f.source(&v1.SourceSpec{Name: "VPN", Kind: scripted, IntervalSeconds: 86400,
		Script: findServers, Variables: map[string]*v1.Variable{"username": {Value: "me"}, "password": {Value: "p@ss 词", Secret: true}}}).Id
	spare := f.source(&v1.SourceSpec{Name: "备用节点", Kind: nodes, Nodes: "- {name: 备用, type: socks5, server: spare.example.net, port: 1080}\n"})
	off := proto.CloneOf(spare.Spec)
	off.Disabled = true
	call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: spare.Id, Rev: spare.Rev, Spec: off})
	call(f, f.ReorderSources, &v1.ReorderSourcesRequest{Ids: []string{own, vpn, spare.Id, airport, broken}})
	ads := f.ruleSet(&v1.RuleSetSpec{Name: "广告", Kind: remoteSet, Url: publicName + "/ads.txt", IntervalSeconds: 43200, Note: "每 12 小时更新"}).Id
	office := f.ruleSet(&v1.RuleSetSpec{Key: "Office.LAN@work", Name: "公司内网, 不走代理", Kind: manualSet, Text: "# 办公室\nDOMAIN-SUFFIX,corp.example.com\nIP-CIDR,10.0.0.0/8,no-resolve\n" +
		"# 其他写法\nwiki.example.net\n+.files.example.net\n.lab.example.net\nfull:mail.example.net\nkeyword:intranet"}).Id
	call(f, f.ReorderRuleSets, &v1.ReorderRuleSetsRequest{Ids: []string{office, ads}})
	agent := f.agentFor(releasing, "")
	answer[struct{}](agent, "mio_save_source", args{"name": "Agent 添加的机场", "url": publicName + "/quiet"})
	answer[struct{}](agent, "mio_save_source", args{"name": "Agent 经代理添加的机场", "url": "https://airport.example/sub", "settings": args{"proxy": "http://proxy.example:3128"}})
	answer[struct{}](agent, "mio_save_rule_set", args{"name": "Agent 添加的规则", "url": publicName + "/ads.txt"})
	answer[struct{}](agent, "mio_save_geo_database", args{"database": "geosite", "url": publicName + "/geosite.dat"})
	for _, key := range call(f, f.ListMcpKeys, &v1.ListMcpKeysRequest{}).Keys {
		call(f, f.RevokeMcpKey, &v1.RevokeMcpKeyRequest{Id: key.Id})
	}

	first := f.template("家里", "blank", airport, own).Info
	f.publish(first.Id, first.DraftRev)
	written := fmt.Sprintf(`# 公司的电脑
mixed-port: 7891
mode: rule
x-test: &test {type: url-test, interval: 300} # 几个策略组共用
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]
  nameserver-policy: {"rule-set:内网": "10.0.0.53#节点选择"}
proxy-providers:
  机场:
    type: http
    url: %s
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: %s, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: %s, override: {additional-prefix: "VPN "}}
  备用节点: {type: http, url: %s}
  暂时不用: {type: http, url: %s, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: %s}
  内网: {type: http, url: %s}
rules:
  - RULE-SET,广告,REJECT
  - name: 工作
    note: 公司的服务固定使用香港
    rules:
      - RULE-SET,内网,DIRECT
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - DOMAIN-SUFFIX,example.org,旧的
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: ['DST-PORT,3074,备用']}
`, source.Ref(airport), source.Ref(own), source.Ref(vpn), source.Ref(spare.Id), source.Ref(broken), ruleset.Ref(ads), ruleset.Ref(office))
	second := f.importProfile("公司", written).Info
	call(f, f.Publish, &v1.PublishRequest{Id: second.Id, Rev: second.DraftRev, Note: "第一版"})
	// Before there were IDs, the keys were names. Those configs go on as well.
	second.DraftRev = f.draft(second.Id, second.DraftRev, strings.Replace(written, "port: 7891", "port: 7890", 1)).Rev
	f.publish(second.Id, second.DraftRev)
	// What only the draft has makes no difference to devices.
	f.draft(second.Id, second.DraftRev, "# 还没有发布\n"+f.profile(second.Id).Draft)
	call(f, f.SetProfileUsage, &v1.SetProfileUsageRequest{Id: second.Id, Usage: &v1.UsageChoice{Choice: &v1.UsageChoice_SourceId{SourceId: airport}}})

	had := access{Password: "correct horse", Devices: map[string]string{}, Keys: map[string]string{}}
	for name, profile := range map[string]string{"手机": first.Id, "电脑": second.Id} {
		had.Devices[name] = f.path(f.device(profile, name))
		f.get(had.Devices[name])
		f.get(had.Devices[name] + "/geo/geosite")
	}
	// Others get nodes, in what they ask for.
	shared := []*v1.SharedSource{{Id: airport, Without: []string{"US 01"}}, {Id: own, Without: []string{"回家"}}, {Id: vpn}, {Id: broken}}
	had.Devices["家人"] = f.path(f.share("家人", shared...)) + "?format=mihomo"
	had.Devices["朋友"] = f.path(f.share("朋友", shared...)) + "?format=links"
	for _, name := range []string{"家人", "朋友"} {
		f.get(had.Devices[name])
	}
	for name, d := range map[string]*v1.Device{"旧手机": f.device(first.Id, "旧手机"), "以前的室友": f.share("以前的室友", &v1.SharedSource{Id: vpn})} {
		call(f, f.UpdateDevice, &v1.UpdateDeviceRequest{Id: d.Id, Name: name, ProfileId: d.ProfileId, Sources: d.Sources, Disabled: true})
	}
	for name, may := range map[string]v1.McpAccess{"inspect": inspecting, "read": reading, "edit": drafting, "publish": releasing} {
		req := &v1.CreateMcpKeyRequest{Name: name, Access: may, LifetimeDays: new(int32), Scope: &v1.CreateMcpKeyRequest_ProfileId{ProfileId: first.Id}}
		if may == releasing {
			req.Scope = &v1.CreateMcpKeyRequest_AllProfiles{AllProfiles: true}
		}
		had.Keys[name] = call(f, f.CreateMcpKey, req).Issued.Secret
	}
	home, _ := url.Parse(f.srv.URL)
	for _, cookie := range f.client.Jar.Cookies(home) {
		if cookie.Name == "mio" {
			had.Session = cookie.Value
		}
	}
	neverEnds(t, f.store.DB())

	backup, err := f.store.Export()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backup)
	db, err := sql.Open("sqlite", backup)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	about, err := json.MarshalIndent(had, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"database.sql": dump(t, f.store.DB()), "backup.sql": dump(t, db), "access.json": string(about) + "\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// neverEnds keeps the sessions of a sample from running out.
func neverEnds(t *testing.T, db *sql.DB) {
	t.Helper()
	var data []byte
	if err := db.QueryRow(`SELECT data FROM sessions`).Scan(&data); err != nil {
		t.Fatal(err)
	}
	_, values, err := scs.GobCodec{}.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if data, err = (scs.GobCodec{}).Encode(time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC), values); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE sessions SET data = ?, expiry = julianday('2200-01-01')`, data); err != nil {
		t.Fatal(err)
	}
}

// dump writes a database as the SQL that makes it.
func dump(t *testing.T, db *sql.DB) string {
	t.Helper()
	list := func(query string, args ...any) (out []string) {
		t.Helper()
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	const made = ` FROM sqlite_schema WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' `
	out := list(`SELECT 'PRAGMA user_version = ' || user_version FROM pragma_user_version`)
	out = append(out, list(`SELECT sql`+made+`ORDER BY type DESC, name`)...)
	for _, table := range list(`SELECT name` + made + `AND type = 'table' ORDER BY name`) {
		values := list(`SELECT group_concat('quote(' || name || ')', ' || '', '' || ') FROM pragma_table_info(?)`, table)[0]
		out = append(out, list(`SELECT 'INSERT INTO `+table+` VALUES(' || `+values+` || ')' FROM `+table+` ORDER BY rowid`)...)
	}
	return strings.Join(out, ";\n") + ";\n"
}
