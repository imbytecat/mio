package geo

import (
	"net/netip"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/imbytecat/mio/internal/rule"
)

// msg writes a protobuf message of fields: numbers, texts and messages.
type msg []byte

func (m msg) num(field protowire.Number, v uint64) msg {
	return protowire.AppendVarint(protowire.AppendTag(m, field, protowire.VarintType), v)
}

func (m msg) data(field protowire.Number, v string) msg {
	return protowire.AppendString(protowire.AppendTag(m, field, protowire.BytesType), v)
}

func siteDomain(kind uint64, value string, attributes ...string) string {
	m := msg(nil).num(1, kind).data(2, value)
	for _, a := range attributes {
		m = m.data(3, string(msg(nil).data(1, a).num(2, 1)))
	}
	return string(m)
}

func category(code string, entries ...string) msg {
	m := msg(nil).data(1, code)
	for _, e := range entries {
		m = m.data(2, e)
	}
	return m
}

func geoFile(categories ...msg) []byte {
	var m msg
	for _, c := range categories {
		m = m.data(1, string(c))
	}
	return m
}

func block(ip string, bits uint64) string {
	return string(msg(nil).data(1, string(netip.MustParseAddr(ip).AsSlice())).num(2, bits))
}

var testSite = geoFile(
	category("CN",
		siteDomain(2, "Example.cn", "ads"),
		siteDomain(3, "full.test"),
		siteDomain(0, "keyword"),
		siteDomain(1, `^re[0-9]+\.test$`),
		siteDomain(2, "例子.测试", "ads", "CN"),
		siteDomain(9, "future.test"),
		// A keyword, as its kind is left out.
		string(msg(nil).data(2, "plain")),
	),
	category("empty"),
)

var testIP = geoFile(category("CN", block("1.0.1.0", 24), block("2001:db8::", 32), string(msg(nil).data(1, "abc").num(2, 8))), category("private", block("10.0.0.0", 8)))

func TestSite(t *testing.T) {
	g, err := LoadSite(testSite)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Codes(), []string{"cn", "empty"}) {
		t.Errorf("codes: %v", g.Codes())
	}
	rules := func(code string) (out []string) {
		list, err := g.Rules(code)
		if err != nil {
			t.Fatal(code, err)
		}
		for _, r := range list {
			out = append(out, r.Type+","+r.Value)
		}
		return out
	}
	all := []string{"DOMAIN-SUFFIX,example.cn", "DOMAIN,full.test", "DOMAIN-KEYWORD,keyword", `DOMAIN-REGEX,^re[0-9]+\.test$`,
		"DOMAIN-SUFFIX,xn--fsqu00a.xn--0zwm56d", "DOMAIN-KEYWORD,plain"}
	if got := rules("cn"); !slices.Equal(got, all) {
		t.Errorf("cn: %q", got)
	}
	if got := rules("CN@ads"); !slices.Equal(got, []string{all[0], all[4]}) {
		t.Errorf("cn@ads: %q", got)
	}
	if got := rules("cn@ads@cn"); !slices.Equal(got, []string{all[4]}) {
		t.Errorf("cn@ads@cn: %q", got)
	}
	if got := rules("empty"); len(got) != 0 {
		t.Errorf("empty: %q", got)
	}
	for _, tc := range []struct {
		code, host string
		want       bool
	}{
		{"cn", "www.example.cn", true}, {"cn", "notexample.cn", false}, {"cn", "sub.full.test", false}, {"cn", "re12.test", true},
		{"cn", "a.xn--fsqu00a.xn--0zwm56d", true}, {"!cn", "example.cn", false}, {"!cn", "other.test", true}, {"cn@ads", "full.test", false},
	} {
		if got, err := g.Match(tc.code, tc.host); err != nil || got != tc.want {
			t.Errorf("%s in %s: %v %v", tc.host, tc.code, got, err)
		}
	}
	if _, err := g.Match("us", "a.test"); err == nil || err.Error() != "未找到 GEOSITE 分类「us」" {
		t.Errorf("missing category: %v", err)
	}
}

func TestIP(t *testing.T) {
	g, err := LoadIP(testIP)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := g.Rules("cn")
	if want := []rule.Rule{{Type: rule.IPCIDR, Value: "1.0.1.0/24"}, {Type: rule.IPCIDR, Value: "2001:db8::/32"}}; err != nil || !slices.EqualFunc(rules, want, func(a, b rule.Rule) bool { return a.Type == b.Type && a.Value == b.Value }) {
		t.Errorf("cn: %+v %v", rules, err)
	}
	for ip, want := range map[string]bool{"1.0.1.9": true, "::ffff:1.0.1.9": true, "1.0.2.1": false, "2001:db8::1": true} {
		if got, err := g.Match("CN", netip.MustParseAddr(ip)); err != nil || got != want {
			t.Errorf("%s: %v %v", ip, got, err)
		}
	}
}

func TestCheck(t *testing.T) {
	maxMind := []byte("tree\xab\xcd\xefMaxMind.com\xe9metadata")
	files := map[string][]byte{"geosite": testSite, "geoip": testIP, "mmdb": maxMind, "asn": maxMind}
	for _, name := range Names {
		if err := Check(name, files[name]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for what, file := range map[string][]byte{"nothing": nil, "a page": []byte("<html>not found</html>"), "a cut file": testSite[:len(testSite)-3]} {
			if Check(name, file) == nil {
				t.Errorf("%s: took %s", name, what)
			}
		}
	}
	for name, other := range map[string]string{"geosite": "geoip", "geoip": "geosite", "mmdb": "geoip", "asn": "geosite"} {
		if Check(name, files[other]) == nil {
			t.Errorf("%s: took the file for %s", name, other)
		}
	}
}

func TestBroken(t *testing.T) {
	for name, file := range map[string][]byte{
		"empty":        nil,
		"text":         []byte("<html>not found</html>"),
		"cut":          testSite[:len(testSite)-3],
		"cut entry":    geoFile(category("cn", siteDomain(2, "a.test")[:5])),
		"not utf-8":    geoFile(category("cn", siteDomain(2, "\xff\xfe"))),
		"code in gb18": geoFile(category("\xd6\xd0")),
	} {
		if _, err := LoadSite(file); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := LoadIP(testIP[:len(testIP)-1]); err == nil {
		t.Error("cut geoip.dat: no error")
	}
}

func TestAddresses(t *testing.T) {
	const release = "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/"
	for name, tc := range map[string]struct {
		in   Addresses
		mmdb string
		same bool
	}{
		"none":               {nil, release + "geoip.metadb", true},
		"same release":       {Addresses{"mmdb": release + "country.mmdb"}, release + "country.mmdb", true},
		"another mmdb":       {Addresses{"mmdb": "https://a.test/country.mmdb"}, "https://a.test/country.mmdb", false},
		"files of their own": {Addresses{"mmdb": "https://a.test/a", "geoip": "https://b.test/b"}, "https://a.test/a", true},
	} {
		if got := tc.in.URL("mmdb"); got != tc.mmdb || tc.in.SameCountries() != tc.same {
			t.Errorf("%s: %s %v", name, got, tc.in.SameCountries())
		}
	}
	for _, name := range Names {
		if Addresses(nil).URL(name) == "" {
			t.Errorf("no address for %s", name)
		}
	}
}

func TestNearest(t *testing.T) {
	list := Categories{"cn": {}, "openai": {}, "geolocation-!cn": {}}
	for code, want := range map[string]string{"opanai": "openai", "geosite:cn": "cn", "cnn": "cn", "nothing-like-it": "", "x": ""} {
		if got := list.Nearest(code); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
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
