package profile

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/mihomotest"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Mihomo has the last word on what devices get.

// reader has Mihomo read files, with the Geo databases of the tests.
type reader struct {
	// dir keeps what it downloads, from geoBase.
	dir, geoBase string
	// few is the number of rules from which on sets are taken apart.
	few int
}

func newReader(t *testing.T) reader {
	t.Helper()
	mihomotest.Program(t)
	mio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) == "geosite" {
			w.Write(geoSite)
		} else {
			w.Write(geoIP)
		}
	}))
	t.Cleanup(mio.Close)
	return reader{t.TempDir(), mio.URL, fewRules}
}

// reads returns what Mihomo has against the file of a profile.
func (r reader) reads(t *testing.T, text string) error {
	t.Helper()
	return mihomotest.Check(t, r.dir, []byte(unchecked(t, text, r.geoBase)))
}

// datFiles has Mihomo read the Geo databases in the one form geotest builds.
const datFiles = "geodata-mode: true\n"

func TestProfilesInMihomo(t *testing.T) {
	r := newReader(t)
	for name, text := range profiles(t) {
		if err := r.reads(t, datFiles+text); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCasesInMihomo(t *testing.T) {
	r := newReader(t)
	_, cases := readCases(t)
	for _, c := range cases {
		if err := r.reads(t, completed(c.input)); err != nil {
			t.Errorf("%s: %v", c.title, err)
		}
	}
}

// Mihomo takes rule sets in one piece and in several, wherever they are used.
func TestSetsInMihomo(t *testing.T) {
	r := newReader(t)
	rules := strings.Replace(setUses, `fake-ip-filter: ["rule-set:all", "rule-set:nets", "+.lan", "rule-set:names,rest"]`,
		`fake-ip-filter-mode: rule
  fake-ip-filter: ["RULE-SET,all,real-ip", "RULE-SET,nets,real-ip", "MATCH,fake-ip"]`, 1)
	for _, n := range []int{1, 1000} {
		splitAt(t, n)
		for name, text := range map[string]string{"settings": setUses, "rules": rules, "names": `
rule-providers: {"smile :)": {type: inline, payload: [a.test, 10.0.0.0/8]}}
rules: ["RULE-SET,smile :),G", "MATCH,G"]
dns: {enable: true, enhanced-mode: fake-ip, nameserver: [223.5.5.5], fake-ip-filter: ["rule-set:smile :)"]}
`,
			// Even one without rules, as long as something names it.
			"empty": `
rule-providers: {x: {type: inline, payload: []}}
rules: ["RULE-SET,x,G", "MATCH,G"]
dns: {enable: true, nameserver: [223.5.5.5], nameserver-policy: {"rule-set:x": 1.1.1.1}}
tun: {route-address-set: [x]}
`} {
			if err := r.reads(t, completed(text)); err != nil {
				t.Errorf("%s, sets of %d apart: %v", name, n, err)
			}
		}
	}
}

// examples are texts of every syntax, all of them as they should be.
var examples = map[*syntax][]string{
	urlText:       {"https://example.com/a.zip", "http://example.com:8080"},
	originText:    {"https://example.com", "*"},
	pathText:      {"/dns-query"},
	folderText:    {"ui", "a/b"},
	loginText:     {"user:pass"},
	statusText:    {"204", "200/204", "200-299", "*"},
	addressText:   {"127.0.0.1", "::1"},
	prefixText:    {"192.168.0.0/16", "fc00::/7"},
	listenText:    {"127.0.0.1:9191", ":9191", "[::1]:9191"},
	bindText:      {"*", "192.168.0.1", "::1"},
	hijackText:    {"any:53", "tcp://any:53", "8.8.8.8:53"},
	macText:       {"00:11:22:33:44:55"},
	card6Text:     {"fdfe:dcba:9876::1/126"},
	pool4Text:     {"198.18.0.1/16"},
	pool6Text:     {"fdfe:dcba:9876::1/64"},
	portsText:     {"443", "8000-9000"},
	uidRangeText:  {"1000:2000"},
	portRangeText: {"8000:9000"},
	manyPortsText: {"7899", "80,443", "8000-9000"},
	hostText:      {"192.0.2.1", "other.test", "lan"},
	domainText:    {"a.test", "+.b.test", "*.c.test"},
	serverText:    {"223.5.5.5", "tls://dns.alidns.com:853", "https://doh.pub/dns-query#G", "quic://1.1.1.1", "system", "dhcp://en0", "rcode://success"},
	bootstrapText: {"223.5.5.5", "tls://1.1.1.1:853", "system"},
	namesText:     {"a.test,+.b.test", "geosite:cn,private", "rule-set:names"},
	nameText:      {"+.lan", "geosite:private", "rule-set:names"},
	sniffedText:   {"+.lan", "Mijia Cloud", "geosite:private", "rule-set:names"},
	fakeRuleText:  {"DOMAIN-SUFFIX,lan,real-ip", "RULE-SET,names,fake-ip", "MATCH,fake-ip"},
	placesText:    {"192.168.0.0/16", "geoip:private", "rule-set:nets"},
	setText:       {"nets"},
	countryText:   {"CN", "private"},
	categoryText:  {"gfw", "cn", "geolocation-!cn"},
	outboundText:  {"G", "A", "DIRECT"},
	tunnelText:    {"tcp/udp,127.0.0.1:6553,8.8.8.8:53,G", "tcp,127.0.0.1:6666,rds.mysql.com:3306"},
	rulesText:     {"inner"},
}

// Values that go into every setting, and those that go into the ones that are
// written in some way. Most take a few of them.
var (
	triedValues = []string{"true", `"true"`, "yes", "5", `"5"`, "0", "-1", "1.5", "0x10", "70000", "5000000000", "abc", `""`, "2020-01-01",
		"[x, {no: such}]", "{no: {such: value}}"}
	triedTexts = []string{"Always", "30s", "192.168.0.1", "192.168.0.0/16", "443-80", "80/90", "+.a.com", ".a.com", "a.*.com", "a*b.com", "+.",
		"a b", "200,204", `"8.8.8.8:0"`, `"http://a.com,1.1.1.1"`, `"geosite:cn"`, `"GEOSITE:!cn"`, `"geoip:cn"`, `"rule-set:names"`,
		`"rule-set:nets"`, `"rule-set:"`, `"any:53"`, `"1:2"`, `"a:b"`, "/a", "../x", "https://"}
)

// place puts a value at a path of a tree. A number stands for the only item
// of a list.
func place(n *yaml.Node, value *yaml.Node, path ...any) {
	if path[0] == "proxy-groups" {
		// Every group gets the setting, but for the names.
		for i, g := range tree.Lookup(n, "proxy-groups").Content {
			if path[1] != "name" || i == 0 {
				place(g, value, path[1:]...)
			}
		}
		return
	}
	for i, key := range path {
		next := value
		if i+1 < len(path) {
			next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if _, item := path[i+1].(int); item {
				next = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			}
		}
		if key, ok := key.(string); !ok {
			if n.Kind != yaml.SequenceNode {
				*n = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			}
			if i+1 < len(path) && len(n.Content) > 0 {
				next = n.Content[0]
			}
			n.Content = []*yaml.Node{next}
		} else {
			if was := tree.Lookup(n, key); i+1 < len(path) && was != nil {
				next = was
			}
			tree.Set(n, key, next)
		}
		n = next
	}
}

// aSetting is one that has a single value, or a list of these.
type aSetting struct {
	path []any
	is   scalar
	// key says that it is the name of an entry, which has this value.
	key *yaml.Node
}

// each goes through the settings of a form.
func each(f form, beside *yaml.Node, path []any, fn func(aSetting)) {
	switch f := f.(type) {
	case block:
		for _, key := range slices.Sorted(maps.Keys(f)) {
			of, _ := f.at(beside, key)
			each(of, tree.Lookup(beside, key), behind(path, key), fn)
		}
	case partly:
		each(f.block, tree.Items(beside)[0], path, fn)
	case entries:
		key := "a.test"
		if f.key != nil {
			if key = "TLS"; f.key != snifferText {
				key = examples[f.key][0]
			}
			value := tree.NewMapping()
			if _, ok := f.of.(block); !ok {
				value = tree.Text("223.5.5.5")
			}
			fn(aSetting{path, as(f.key), value})
		}
		each(f.of, tree.Lookup(beside, key), behind(path, key), fn)
	case list:
		if f.orOne {
			each(f.of, nil, path, fn)
		}
		each(f.of, beside, behind(path, 0), fn)
	case either:
		each(f.text, nil, path, fn)
		each(f.block, beside, path, fn)
	case scalar:
		fn(aSetting{path: path, is: f})
	}
}

// goodValues has them for settings that go together with others.
var goodValues = map[string][]string{
	"tun.mtu":                 {"1500", "9000", "65535"},
	"dns.fake-ip-filter-mode": {"blacklist", "whitelist"},
	"listeners 第 1 项的 type":   {"socks", "http", "mixed"},
	"group name":              {"G"},
	"group type":              groupTypes,
	"group proxies 第 1 项":     {"A", "DIRECT"},
	"group use 第 1 项":         nil,
	"group default-selected":  {"B"},
	"group empty-fallback":    {"A", "REJECT"},
	"group hash-key":          nil,
}

// good are values a setting surely takes.
func (s aSetting) good(name string) []string {
	if list, ok := goodValues[name]; ok {
		return list
	}
	switch s.is.kind {
	case aSwitch:
		return []string{"true", "false"}
	case aNumber:
		return []string{"7", fmt.Sprint(s.is.most)}
	}
	if s.is.is == nil {
		return []string{"x"}
	}
	if list, ok := examples[s.is.is]; ok {
		return list
	}
	// One of a few words.
	return strings.FieldsFunc(s.is.is.name, func(r rune) bool { return r == ' ' || r == '、' || r == '或' })
}

const allSettings = `
geodata-mode: true
mixed-port: 7890
external-controller: 127.0.0.1:9090
secret: x
tun: {enable: true}
dns: {enable: true, enhanced-mode: fake-ip, nameserver: [223.5.5.5], proxy-server-nameserver: [223.5.5.5], fallback: [8.8.8.8]}
sniffer: {enable: true, sniff: {HTTP: {}, TLS: {}, QUIC: {}}}
listeners: [{name: in, type: socks, port: 7891}]
tunnels: [{network: [tcp], address: "127.0.0.1:7892", target: "a.test:80"}]
rule-providers:
  names: {type: inline, behavior: domain, payload: [a.test]}
  nets: {type: inline, behavior: ipcidr, payload: [10.0.0.0/8]}
sub-rules: {inner: ["DOMAIN,a.test,A"]}
proxies:
  - {name: A, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: p, udp: true}
  - {name: B, type: ss, server: 192.0.2.2, port: 1, cipher: aes-128-gcm, password: p, udp: true}
proxy-groups:
  - {name: G, type: select, proxies: [A, B]}
  - {name: Fastest, type: url-test, proxies: [A, B]}
  - {name: First, type: fallback, proxies: [A, B]}
  - {name: Steady, type: load-balance, strategy: consistent-hashing, proxies: [A, B]}
  - {name: Turns, type: load-balance, strategy: round-robin, proxies: [A, B]}
rules: ["RULE-SET,names,G", "RULE-SET,nets,G,no-resolve", "SUB-RULE,(NETWORK,udp),inner", "MATCH,G"]
`

// stricterThan has what Mio refuses although Mihomo takes it: mistakes that only
// show when something does not work, if ever. Without values, Mihomo does not
// look at such a text before it needs it.
var stricterThan = map[*syntax][]string{
	urlText: nil, originText: nil, loginText: nil, listenText: nil, bindText: nil, hijackText: nil, macText: nil,
	uidRangeText: nil, portRangeText: nil, setText: nil, outboundText: nil, rulesText: nil,

	statusText:    {"0x10"},
	card6Text:     {"192.168.0.0/16"},
	portsText:     {"0"},
	manyPortsText: {"0", "0x10"},
	hostText:      {"1.5", "192.168.0.0/16", "+.a.com", "a.*.com", "a*b.com", `"8.8.8.8:0"`, `"http://a.com,1.1.1.1"`},
	domainText:    noNames,
	namesText:     noNames,
	nameText:      noNames,
	sniffedText:   noNames,
	serverText:    noServers,
	bootstrapText: noServers,
}

var (
	noNames = []string{"5", `"5"`, "0", "1.5", "70000", "5000000000", `""`, "192.168.0.1", "192.168.0.0/16", "80/90", "a b", "a*b.com", "+.", "200,204",
		`"8.8.8.8:0"`, `"http://a.com,1.1.1.1"`, `"geosite:cn"`, `"GEOSITE:!cn"`, `"geoip:cn"`, `"rule-set:names"`, `"rule-set:nets"`, `"rule-set:"`,
		`"any:53"`, `"1:2"`, `"a:b"`, "/a", "../x", "https://"}
	noServers = []string{"5", `"5"`, "0", "-1", "1.5", "0x10", "70000", "5000000000", "2020-01-01", "30s", "443-80", "80/90", "+.a.com", ".a.com",
		"a.*.com", "a*b.com", "+.", "200,204", `"8.8.8.8:0"`, `"http://a.com,1.1.1.1"`, `"1:2"`, "/a", "../x", "https://"}
)

// strict reports whether Mio may refuse a value without Mihomo doing so.
func (s aSetting) strict(name, v string) bool {
	switch {
	case s.is.kind == aNumber:
		// Too much for some devices, or for the setting, or cut off.
		return slices.Contains([]string{"-1", "1.5", "70000", "5000000000"}, v) || name == "tun.mtu"
	case strings.HasPrefix(v, "{"), strings.HasPrefix(v, "["):
		return true
	}
	list, ok := stricterThan[s.is.is]
	return ok && (list == nil || slices.Contains(list, v))
}

// What Mio says about every setting, by its table, is what Mihomo does: it has
// to take what Mio takes, and the other way round.
func TestSettingsInMihomo(t *testing.T) {
	r := newReader(t)
	// Mihomo reads what Mio refuses as it is written.
	asItIs := func(t *testing.T, dir, config string) error {
		return mihomotest.Check(t, dir, []byte("geox-url: {geoip: "+r.geoBase+"/geoip, geosite: "+r.geoBase+"/geosite}\n"+config))
	}
	if err := asItIs(t, r.dir, allSettings); err != nil {
		t.Fatal(err)
	}
	try := func(name string, s aSetting) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := r
			r.dir = t.TempDir()
			good, more := s.good(name), triedValues
			if s.is.is != nil {
				more = slices.Concat(more, triedTexts)
			}
			for i, v := range slices.Concat(good, more) {
				value := tree.Text(v)
				if i >= len(good) || s.is.kind != aText {
					value = parsed(t, v)
				}
				root := parsed(t, allSettings)
				if name == "sniffer.sniffing 第 1 项" || name == "sniffer.port-whitelist 第 1 项" {
					// These only count without it.
					place(root, tree.NewMapping(), "sniffer", "sniff")
				}
				switch {
				case s.key == nil:
					place(root, value, s.path...)
				case value.Kind != yaml.ScalarNode:
					continue
				default:
					place(root, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{value, s.key}}, s.path...)
				}
				written, err := yaml.Marshal(root)
				if err != nil {
					t.Fatal(err)
				}
				config := string(written)
				var says []string
				mistaken := false
				for _, d := range mustParse(t, config).Place(nil).Check(sources(r.geoBase)) {
					if d.Fix != FixAdopt {
						says = append(says, d.Level+": "+d.Message)
						mistaken = mistaken || d.Level == "error"
					}
				}
				switch {
				case mistaken && i < len(good):
					t.Errorf("%s: %v", v, says)
				case mistaken && s.strict(name, v):
				case mistaken:
					if asItIs(t, r.dir, config) == nil {
						t.Errorf("%s: %v, but Mihomo takes it", v, says)
					}
				case name == "listeners 第 1 项的 type" && i >= len(good):
					// Mihomo may know more of them than Mio, which says so.
				default:
					if err := r.reads(t, config); err != nil {
						t.Errorf("%s: Mio takes it (%v), but %v", v, says, err)
					}
				}
			}
		})
	}
	each(settings, parsed(t, allSettings), nil, func(s aSetting) { try(joined(s.path...), s) })
	each(groupSettings, nil, []any{"proxy-groups"}, func(s aSetting) {
		// Mihomo never gets to see a group that is switched off.
		if name := joined(s.path[1:]...); name != disabled {
			try("group "+name, s)
		}
	})
}
