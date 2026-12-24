package profile

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCheckSources(t *testing.T) {
	src := Sources{
		GeoSite: func() (*GeoSite, error) { return LoadGeoSite(testSite) },
		GeoIP:   func() (*GeoIP, error) { return LoadGeoIP(testIP) },
	}
	check := func(src Sources, text string) string {
		t.Helper()
		c, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range c.CheckSources(src) {
			out = append(out, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
		}
		return strings.Join(out, "\n")
	}
	rules := `
rules:
  - GEOSITE,cn,DIRECT
  - GEOSITE,!CN@ads,DIRECT
  - GEOSITE,cn@nothing-has-it,DIRECT
  - GEOIP,lan,DIRECT
  - GEOIP,private,DIRECT
  - rule: GEOSITE,turned-off,DIRECT
    disabled: true
  - name: 组
    rules:
      - AND,((NETWORK,udp),(OR,((GEOSITE,emptty),(GEOIP,xx)))),DIRECT
      - SRC-GEOIP,cnn,DIRECT
      - GEOSITE,nothing-like-it,DIRECT
  - MATCH,DIRECT
`
	if got, want := check(src, rules), `
error 12 [rules 6 rules 0] GEOSITE 分类 emptty 不存在，是否应为 empty？
warning 12 [rules 6 rules 0] GEOIP 分类 xx 不存在
warning 13 [rules 6 rules 1] GEOIP 分类 cnn 不存在，是否应为 cn？
error 14 [rules 6 rules 2] GEOSITE 分类 nothing-like-it 不存在`[1:]; got != want {
		t.Errorf("rules:\n%s", got)
	}
	if got := check(src, rules+"mihomo: {geodata-mode: true}\n"); strings.Contains(got, "warning") {
		t.Errorf("Mihomo reads countries from geoip.dat:\n%s", got)
	}

	dns := `
x: &shared
  nameserver-policy:
    "geosite:cn,cm": 223.5.5.5
dns:
  <<: *shared
  enhanced-mode: fake-ip
  fake-ip-filter: ["*.lan", "geosite:cnn"]
  fallback: 1.1.1.1
  fallback-filter:
    geosite: [cn, "geosite:cn"]
    geoip-code: us
`
	if got, want := check(src, dns), `
error 4 [dns nameserver-policy geosite:cn,cm] GEOSITE 分类 cm 不存在
error 8 [dns fake-ip-filter 1] GEOSITE 分类 cnn 不存在，是否应为 cn？
error 11 [dns fallback-filter geosite 1] GEOSITE 分类 geosite:cn 不存在，是否应为 cn？
warning 12 [dns fallback-filter geoip-code] GEOIP 分类 us 不存在`[1:]; got != want {
		t.Errorf("dns:\n%s", got)
	}
	// What a client does not look at does no harm, and neither does what Mio
	// cannot know.
	for _, text := range []string{
		"geox-url: {mmdb: 'https://example.com/country.mmdb'}\nrules: ['GEOIP,xx,DIRECT']",
		"dns: {enhanced-mode: redir-host, fake-ip-filter: ['geosite:xx']}",
		"dns: {fallback-filter: {geosite: [xx], geoip-code: xx}}",
		"dns: {enhanced-mode: fake-ip, fake-ip-filter: [example.com]}",
	} {
		if got := check(src, text); got != "" {
			t.Errorf("%s: %s", text, got)
		}
	}
	if got := check(src, "dns: {enhanced-mode: fake-ip, fake-ip-filter-mode: rule, fake-ip-filter: ['GEOSITE,cnn,real-ip', 'MATCH,fake-ip']}"); !strings.Contains(got, "[dns fake-ip-filter 0] GEOSITE 分类 cnn 不存在") {
		t.Errorf("rules of names: %s", got)
	}

	// The file with the countries is another one here, of the same release.
	together := "geox-url: {mmdb: '" + strings.Replace(DefaultGeoURL("geoip"), "geoip.dat", "country.mmdb", 1) + "'}\nrules: ['GEOIP,xx,DIRECT']"
	if got := check(src, together); got != "warning 2 [rules 0] GEOIP 分类 xx 不存在" {
		t.Errorf("with a file of the same release: %s", got)
	}
	own := "geox-url: {mmdb: 'https://example.com/a', geoip: 'https://example.com/b'}\nrules: ['GEOIP,xx,DIRECT']"
	if got := check(src, own); got != "warning 2 [rules 0] GEOIP 分类 xx 不存在" {
		t.Errorf("with a geoip.dat of its own: %s", got)
	}

	missing := Sources{
		GeoSite: func() (*GeoSite, error) { return nil, errors.New("正在下载") },
		GeoIP:   func() (*GeoIP, error) { return nil, errors.New("正在下载") },
	}
	if got := check(missing, rules+dns); got != "" {
		t.Errorf("without databases: %s", got)
	}
	// A database is only asked for when something is looked up in it.
	if got := check(Sources{}, "rules: ['GEOIP,LAN,DIRECT', 'MATCH,DIRECT']"); got != "" {
		t.Error(got)
	}
}

// Mihomo refuses a config that looks for names in a set of addresses.
func TestCheckNamesInSets(t *testing.T) {
	c := mustParse(t, `rule-providers:
  names: {type: http, url: mio://rulesets/names}
  addresses: {type: http, url: mio://rulesets/addresses}
  pending: {type: http, url: mio://rulesets/pending}
dns:
  enhanced-mode: fake-ip
  fake-ip-filter: ['rule-set:names,pending', 'rule-set:addresses']
  nameserver-policy: {'rule-set:names,addresses': 1.1.1.1}
rules: ['RULE-SET,addresses,DIRECT', 'MATCH,DIRECT']
`)
	got := messages(c.CheckSources(Sources{RuleSet: func(p RuleProvider) (*RuleSet, error) {
		switch p.Name {
		case "names":
			return ParseRuleSet("domain", []byte("a.test\n"))
		case "addresses":
			return ParseRuleSet("ipcidr", []byte("10.0.0.0/8\n"))
		}
		return nil, errors.New("正在下载")
	}}))
	if want := []string{
		"error: 规则集 addresses 只包含 IP 地址，不能用在 dns.nameserver-policy 中匹配域名",
		"error: 规则集 addresses 只包含 IP 地址，不能用在 dns.fake-ip-filter 中匹配域名",
	}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"", "abc", 3}, {"opanai", "openai", 1}, {"kitten", "sitting", 3}, {"cn", "cnn", 1}, {"abc", "cba", 2}} {
		if got := distance(tc.a, tc.b); got != tc.want {
			t.Errorf("%q to %q: %d", tc.a, tc.b, got)
		}
		if got := distance(tc.b, tc.a); got != tc.want {
			t.Errorf("%q to %q: %d", tc.b, tc.a, got)
		}
	}
}
