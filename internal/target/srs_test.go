package target

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/rule"
)

func TestGeoSet(t *testing.T) {
	for name, want := range map[string]string{
		"geosite-cn.srs":              "GEOSITE cn",
		"geosite-geolocation-!cn.srs": "GEOSITE geolocation-!cn",
		"geosite-google@cn.srs":       "GEOSITE google@cn",
		"geoip-telegram.srs":          "GEOIP telegram",
		"geosite-.srs":                "",
		"geoip-.srs":                  "",
		"geosite-cn":                  "",
		"cn.srs":                      "",
		"geosite":                     "",
		"../geosite-cn.srs":           "",
	} {
		kind, code, ok := GeoSet(name)
		if got := kind + " " + code; ok != (want != "") || ok && got != want {
			t.Errorf("%s: %s %v, want %q", name, got, ok, want)
		}
	}
}

// geoRules are the rules of a category of the tests' databases.
func geoRules(t *testing.T, kind, code string) []rule.Rule {
	t.Helper()
	rules, err := planned(t, completed(""), "").GeoRules(kind, code)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// What `sing-box rule-set compile` of 1.14.11 makes of the categories cn: of
//
//	{"version": 2, "rules": [{"domain": ["www.example.org"], "domain_suffix": ["cn", "baidu.com", "xn--fsqu00a.xn--fiqs8s"],
//	  "domain_keyword": ["taobao"], "domain_regex": ["^cdn\\d+\\.example\\.net$"]}]}
//	{"version": 2, "rules": [{"ip_cidr": ["1.0.1.0/24", "223.5.5.0/24", "2001:250::/35"]}]}
const (
	namesSet = "U1JTAnjaBMBBrsIgEADQob/5aTiAJ3BnmDRx4zHc4IqYTIGamgKttIEzjWvPp09AAwK6VgB00DAzv7W+AsCTP/p2foSYX8lekpUZcfX7NLtxmVQgRUOssnpE" +
		"Kn3py77mUalY5Z/43ygNlFpxuFsXjTsZ9JXCMnuD0W/HL/wCAAD//9DbJHU="
	addressSet = "U1JTAnjaYmRgY2SAAGYWRgZGBhDxn+U+KysDiPgvoMDIFMCABMAC8v+RAAMgAAD//xx9EQk="
)

func TestEncodeGeoSet(t *testing.T) {
	names, addresses := geoRules(t, "GEOSITE", "cn"), geoRules(t, "GEOIP", "cn")
	for _, c := range []struct {
		name  string
		rules []rule.Rule
		want  string
	}{
		{"names", names, namesSet},
		{"addresses", addresses, addressSet},
		// What is there already, or no client can read, makes no difference.
		{"more names", append(names, rule.Rule{Type: rule.Domain, Value: "baidu.com"}, rule.Rule{Type: rule.DomainSuffix, Value: "cn"},
			rule.Rule{Type: rule.DomainRegex, Value: "^(?=a)b$"}, rule.Rule{Type: rule.DomainSuffix}), namesSet},
		{"more addresses", append(addresses, rule.Rule{Type: rule.IPCIDR, Value: "1.0.1.128/25"}, rule.Rule{Type: rule.IPCIDR, Value: "x"}), addressSet},
	} {
		out, err := EncodeGeoSet(c.rules)
		if err != nil {
			t.Fatal(err)
		}
		want, err := base64.StdEncoding.DecodeString(c.want)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := unpacked(t, out), unpacked(t, want); !bytes.Equal(got, want) {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, want)
		}
	}
	// A rule without conditions would cost the device the whole config.
	out, err := EncodeGeoSet(geoRules(t, "GEOSITE", "lookahead"))
	if err != nil {
		t.Fatal(err)
	}
	if got := unpacked(t, out); !bytes.Equal(got, []byte{0}) {
		t.Errorf("nothing to match: %q", got)
	}
}

// unpacked is what is in a rule set.
func unpacked(t *testing.T, set []byte) []byte {
	t.Helper()
	body, ok := bytes.CutPrefix(set, []byte(setHeader))
	if !ok {
		t.Fatalf("no rule set: %q", set)
	}
	z, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The files as sing-box itself reads them.
func TestGeoSetsInSingBox(t *testing.T) {
	bin := kerneltest.SingBox.Program(t)
	for _, c := range []struct{ kind, code, in, out string }{
		{"GEOSITE", "cn", "cn a.cn baidu.com www.baidu.com www.example.org x-taobao-y.test cdn12.example.net a.xn--fsqu00a.xn--fiqs8s",
			"example.org a.www.example.org notbaidu.com cdn.example.net xn--fiqs8s com"},
		{"GEOIP", "cn", "1.0.1.0 1.0.1.255 223.5.5.5 2001:250::1 2001:250:1fff::1", "1.0.0.255 1.0.2.0 2001:250:2000::1"},
		{"GEOSITE", "lookahead", "", "b a.test"},
	} {
		set, err := EncodeGeoSet(geoRules(t, c.kind, c.code))
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "set.srs")
		if err := os.WriteFile(file, set, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, list := range []struct {
			items string
			want  bool
		}{{c.in, true}, {c.out, false}} {
			for item := range strings.FieldsSeq(list.items) {
				out, err := exec.Command(bin, "rule-set", "match", "-f", "binary", file, item).CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", c.code, err, out)
				}
				if got := bytes.Contains(out, []byte("match rules")); got != list.want {
					t.Errorf("%s %s: %s matches: %v", c.kind, c.code, item, got)
				}
			}
		}
	}
}
