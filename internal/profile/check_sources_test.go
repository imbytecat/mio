package profile

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/ruleset"
)

func TestCheckSources(t *testing.T) {
	src := Sources{
		GeoSite: func() (*geo.Site, error) { return geo.LoadSite(testSite) },
		GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(testIP) },
	}
	check := func(src Sources, text string) string {
		t.Helper()
		var out []string
		for _, d := range mustParse(t, text).Place(nil).Check(src) {
			if strings.Contains(d.Message, " 分类“") {
				out = append(out, fmt.Sprintf("%s %d %v %s", d.Level, d.Line, d.Path, d.Message))
			}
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
error 12 [rules 6 rules 0] GEOSITE 分类“emptty”不存在，是否应为“empty”？
warning 12 [rules 6 rules 0] GEOIP 分类“xx”不存在
warning 13 [rules 6 rules 1] GEOIP 分类“cnn”不存在，是否应为“cn”？
error 14 [rules 6 rules 2] GEOSITE 分类“nothing-like-it”不存在`[1:]; got != want {
		t.Errorf("rules:\n%s", got)
	}
	if got := check(src, rules+"geodata-mode: true\n"); strings.Contains(got, "warning") {
		t.Errorf("Mihomo reads countries from geoip.dat:\n%s", got)
	}

	dns := `
x: &shared
  nameserver-policy:
    "geosite:cn,cm": 223.5.5.5
dns:
  <<: *shared
  enable: true
  enhanced-mode: fake-ip
  fake-ip-filter: ["*.lan", "geosite:cnn"]
  fallback: 1.1.1.1
  fallback-filter:
    geosite: [cn, "geosite:cn"]
    geoip-code: us
`
	if got, want := check(src, dns), `
error 4 [dns nameserver-policy geosite:cn,cm] GEOSITE 分类“cm”不存在
error 9 [dns fake-ip-filter 1] GEOSITE 分类“cnn”不存在，是否应为“cn”？
error 12 [dns fallback-filter geosite 1] GEOSITE 分类“geosite:cn”不存在，是否应为“cn”？
warning 13 [dns fallback-filter geoip-code] GEOIP 分类“us”不存在`[1:]; got != want {
		t.Errorf("dns:\n%s", got)
	}
	// What a client does not look at does no harm, and neither does what Mio
	// cannot know.
	for _, text := range []string{
		"dns: {enhanced-mode: redir-host, fake-ip-filter: ['geosite:xx']}",
		"dns: {fallback-filter: {geosite: [xx], geoip-code: xx}}",
		"dns: {enhanced-mode: fake-ip, fake-ip-filter: [example.com]}",
	} {
		if got := check(src, text); got != "" {
			t.Errorf("%s: %s", text, got)
		}
	}
	// The sniffer goes by names as well, and by addresses.
	if got, want := check(src, `
sniffer:
  force-domain: ["geosite:cnn", +.example.com]
  skip-domain: ["geosite:cn", Mijia Cloud, "GEOSITE:cm"]
  skip-dst-address: ["geoip:cn,xx", 10.0.0.0/8]
`), `
error 3 [sniffer force-domain 0] GEOSITE 分类“cnn”不存在，是否应为“cn”？
error 4 [sniffer skip-domain 2] GEOSITE 分类“cm”不存在
warning 5 [sniffer skip-dst-address 0] GEOIP 分类“xx”不存在`[1:]; got != want {
		t.Errorf("sniffer:\n%s", got)
	}
	if got := check(src, "dns: {enhanced-mode: fake-ip, fake-ip-filter-mode: rule, fake-ip-filter: ['GEOSITE,cnn,real-ip', 'MATCH,fake-ip']}"); !strings.Contains(got, "[dns fake-ip-filter 0] GEOSITE 分类“cnn”不存在") {
		t.Errorf("rules of names: %s", got)
	}

	// Devices may have other countries than Mio, unless they read the same file.
	other := src
	other.OtherCountries = true
	if got := check(other, "rules: ['GEOIP,xx,DIRECT']"); got != "" {
		t.Errorf("with other countries: %s", got)
	}
	if got := check(other, "rules: ['GEOIP,xx,DIRECT']\ngeodata-mode: true"); got != "error 1 [rules 0] GEOIP 分类“xx”不存在" {
		t.Errorf("with the same file: %s", got)
	}

	if got := check(nothingYet, rules+dns); got != "" {
		t.Errorf("without databases: %s", got)
	}
	// A database is only asked for when something is looked up in it.
	if got := check(Sources{}, "rules: ['GEOIP,LAN,DIRECT', 'MATCH,DIRECT']"); got != "" {
		t.Error(got)
	}
}

// A set that a setting goes by has to have what the setting looks for.
func TestCheckSetsInSettings(t *testing.T) {
	c := mustParse(t, `rule-providers:
  names: {type: http, url: mio://rulesets/names}
  addresses: {type: http, url: mio://rulesets/addresses}
  only-names: {type: http, url: mio://rulesets/only-names}
  pending: {type: http, url: mio://rulesets/pending}
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-filter: ['rule-set:names,pending', 'rule-set:addresses', "rule-set:gone"]
  nameserver: [1.1.1.1]
  nameserver-policy: {'rule-set:names,addresses': 1.1.1.1}
tun: {enable: true, route-exclude-address-set: [addresses, names, only-names, pending, lost]}
rules: ['RULE-SET,addresses,DIRECT', 'MATCH,DIRECT']
`)
	got := messages(c.Place(nil).Check(Sources{RuleSet: func(p RuleProvider) (*ruleset.Set, error) {
		switch p.Name {
		case "names":
			return ruleset.ReadLines([]string{"a.test", "10.0.0.0/8"}), nil
		case "only-names":
			return ruleset.ReadLines([]string{"a.test"}), nil
		case "addresses":
			return ruleset.ReadLines([]string{"10.0.0.0/8"}), nil
		}
		return nil, errors.New("正在下载")
	}}))
	if want := []string{
		"warning: dns.fake-ip-filter 第 2 项：规则集“addresses”只包含 IP 地址，不会匹配任何域名",
		"error: dns.fake-ip-filter 第 3 项：规则集“gone”不存在",
		"warning: dns.nameserver-policy.rule-set:names,addresses：规则集“addresses”只包含 IP 地址，不会匹配任何域名",
		"warning: tun.route-exclude-address-set 第 3 项：规则集“only-names”不包含 IP 网段，在这里不起作用",
		"error: tun.route-exclude-address-set 第 5 项：规则集“lost”不存在",
	}; !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNeeds(t *testing.T) {
	for text, want := range map[string]string{
		"rules: ['MATCH,DIRECT']": "[]",
		"rules: ['GEOIP,LAN,DIRECT', 'GEOIP,private,DIRECT', 'GEOIP,cn,DIRECT']":                         "[{mmdb 1 [rules 1]}]",
		"rules: ['GEOIP,!cn,DIRECT']\ngeodata-mode: true":                                                "[{geoip 1 [rules 0]}]",
		"rules: ['AND,((NETWORK,udp),(GEOSITE,cn)),DIRECT', 'GEOSITE,cn,DIRECT', 'SRC-IP-ASN,1,DIRECT']": "[{geosite 1 [rules 0]} {asn 1 [rules 2]}]",
		"rules: [{rule: 'GEOSITE,cn,DIRECT', disabled: true}, 'GEOSITE']":                                "[]",
		"sub-rules: {a: ['IP-ASN,1,DIRECT']}":                                                            "[{asn 1 [sub-rules a 0]}]",
		"dns: {nameserver-policy: {'geosite:cn': system}}":                                               "[{geosite 1 [dns nameserver-policy geosite:cn]}]",
		"dns: {fallback: [8.8.8.8]}":                                                                     "[{mmdb 1 [dns fallback]}]",
		"dns: {fallback: [8.8.8.8], fallback-filter: {geoip: false}}":                                    "[]",
		"dns: {fallback: [], fallback-filter: {geoip: true, geosite: [gfw]}}":                            "[]",
		"dns: {fallback: [8.8.8.8], fallback-filter: {geoip: true, geosite: [gfw]}}":                     "[{geosite 1 [dns fallback-filter geosite 0]} {mmdb 1 [dns fallback]}]",
		"sniffer: {force-domain: ['geosite:cn'], skip-dst-address: ['geoip:cn']}":                        "[{geosite 1 [sniffer force-domain 0]} {mmdb 1 [sniffer skip-dst-address 0]}]",
	} {
		if got := fmt.Sprint(mustParse(t, text).Needs()); got != want {
			t.Errorf("%s\nneeds %s, want %s", text, got, want)
		}
	}
}
