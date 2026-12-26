package profile

import (
	cli "flag"
	"go/build"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/geotest"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

var update = cli.Bool("update", false, "write the golden files anew")

// The Geo databases of the profiles in testdata.
var (
	geoSite = geotest.GeoSite(map[string][]string{
		"private":         {"domain:lan", "domain:home.arpa", "full:localhost"},
		"cn":              {"domain:cn", "domain:baidu.com", "full:www.example.org", "keyword:taobao", `regexp:^cdn\d+\.example\.net$`, "domain:例子.中国"},
		"geolocation-!cn": {"domain:google.com", "domain:github.com", "full:ads.example.net @ads", `regexp:^r\d+\.googlevideo\.com$`},
		"gfw":             {"domain:google.com", "domain:facebook.com"},
		"empty":           {},
		"lookahead":       {`regexp:^(?=a)b$`},
	})
	geoIP = geotest.GeoIP(map[string][]string{
		"private":  {"10.0.0.0/8", "127.0.0.0/8", "192.168.0.0/16", "fc00::/7"},
		"cn":       {"1.0.1.0/24", "223.5.5.0/24", "2001:250::/35"},
		"telegram": {"91.108.4.0/22", "2001:67c:4e8::/48"},
	})
)

const geoBase = "https://mio.example.com/sub/TOKEN/geo"

// sources have the rule sets as a text has them, and small Geo databases.
func sources(geoBase string) Sources {
	return Sources{
		RuleSet: func(p RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines(p.Payload), nil },
		GeoSite: func() (*geo.Site, error) { return geo.LoadSite(geoSite) },
		GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(geoIP) },
		GeoBase: geoBase,
	}
}

// write writes the file of a profile that is all in one text, nodes and rule
// sets included.
func write(t testing.TB, text, geoBase string) string {
	t.Helper()
	p := mustParse(t, text).Place(nil)
	for _, d := range p.Check(sources(geoBase)) {
		// Such a text only has what would move into the libraries.
		if d.Level == "error" && d.Fix != FixAdopt && d.Path[0] != "rules" {
			t.Errorf("line %d: %s", d.Line, d.Message)
		}
	}
	return unchecked(t, text, geoBase)
}

// unchecked is the file of a text whatever is wrong with it.
func unchecked(t testing.TB, text, geoBase string) string {
	t.Helper()
	out, err := mustParse(t, text).Place(nil).Write(sources(geoBase))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// settled is a text the way profiles keep it: with its nodes and rule sets in
// the libraries, and what those have for it.
func settled(t testing.TB, text string) (*Placed, Sources) {
	t.Helper()
	l := &library{}
	a, err := Adopt([]byte(text), l.lib())
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	return l.place(mustParse(t, string(a.Text))), l.supply()
}

// golden compares with a file, which -update writes.
func golden(t *testing.T, name, got string) {
	t.Helper()
	file := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got == string(want) {
		return
	}
	a, b := strings.Split(string(want), "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	t.Errorf("%s, line %d:\n%s\nwant\n%s\n(-update writes the file anew)", name, i+1,
		strings.Join(b[i:min(i+5, len(b))], "\n"), strings.Join(a[i:min(i+5, len(a))], "\n"))
}

// profiles are the texts of testdata, by name.
func profiles(t testing.TB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range []string{"everyday", "bare", "router", "native"} {
		text, err := os.ReadFile(filepath.Join("testdata", name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		out[name] = string(text)
	}
	return out
}

func parsed(t testing.TB, text string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	return doc.Content[0]
}

func TestProfiles(t *testing.T) {
	for name, text := range profiles(t) {
		out := write(t, text, geoBase)
		golden(t, name+".mihomo.yaml", out)
		if again := write(t, text, geoBase); again != out {
			t.Errorf("%s is different each time", name)
		}
	}
}

// Comments and anchors are for those who edit a profile. Devices get none.
func TestNothingForEditors(t *testing.T) {
	var noted func(n *yaml.Node) bool
	noted = func(n *yaml.Node) bool {
		return n.HeadComment+n.LineComment+n.FootComment+n.Anchor != "" || n.Kind == yaml.AliasNode || slices.ContainsFunc(n.Content, noted)
	}
	texts := profiles(t)
	texts["anchored"] = `
x-names: &names [A, DIRECT] # used
secret: &secret abc
authentication: &all [&one "a:b"]
proxies: [&node {name: A, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: *secret}]
proxy-groups:
  - &group {name: G, type: select, proxies: *names}
  - {<<: *group, name: H, hidden: &yes true}
rules: &rules [&last "MATCH,G"]
`
	for name, text := range texts {
		if !strings.Contains(text, "#") {
			t.Errorf("%s has no comment that could go", name)
		}
		if out := write(t, text, geoBase); noted(parsed(t, out)) {
			t.Errorf("%s: comments or anchors for a device\n%s", name, out)
		}
	}
}

// Devices get YAML as people write it: settings first, in blocks, with every
// name as it is.
func TestFileIsPlainYAML(t *testing.T) {
	out := write(t, profiles(t)["native"], geoBase)
	root := parsed(t, out)
	var keys []string
	for i := 0; i < len(root.Content); i += 2 {
		keys = append(keys, root.Content[i].Value)
	}
	want := []string{"mode", "unified-delay", "tcp-concurrent", "find-process-mode", "tun", "dns", "sniffer", "listeners", "tunnels", "ntp",
		"geox-url", "proxies", "proxy-groups", "rule-providers", "rules", "sub-rules"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys in the order %v", keys)
	}
	for _, line := range []string{"  - name: Auto", "    hidden: true", "  - MATCH,选择", "  guests:", "    - SUB-RULE,(NETWORK,udp),quic"} {
		if !strings.Contains(out, "\n"+line+"\n") {
			t.Errorf("no line %q", line)
		}
	}
	// Nothing happens to text in other scripts, wherever it is.
	out = write(t, `
proxies: [{name: "🇭🇰 香港 01", type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: "密码: #1"}]
proxy-groups: [{name: "🚀 节点选择", type: select, proxies: ["🇭🇰 香港 01"]}]
rules: ["MATCH,🚀 节点选择"]
`, geoBase)
	if strings.Contains(out, `\U`) || strings.Contains(out, `\u`) || strings.Count(out, "🇭🇰 香港 01") != 2 || strings.Count(out, "🚀 节点选择") != 2 {
		t.Errorf("names are not as written:\n%s", out)
	}
	if got := tree.Lookup(tree.Lookup(parsed(t, out), "proxies").Content[0], "password").Value; got != "密码: #1" {
		t.Errorf("password %q", got)
	}
}

// What a config means and what devices get of it takes neither a database nor
// a network.
func TestDependencies(t *testing.T) {
	seen := map[string]bool{}
	var look func(path string)
	look = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		if path == "net/http" || path == "database/sql" {
			t.Errorf("something here depends on %s", path)
		}
		dir, ours := strings.CutPrefix(path, "github.com/imbytecat/mio/internal/")
		if !ours {
			return
		}
		pkg, err := build.ImportDir("../"+dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range pkg.Imports {
			if in, ours := strings.CutPrefix(path, "github.com/imbytecat/mio/internal/"); ours && strings.HasPrefix(dir, "yaml/") && !strings.HasPrefix(in, "yaml/") {
				t.Errorf("reading and writing YAML depends on %s", in)
			}
			look(path)
		}
	}
	look("github.com/imbytecat/mio/internal/profile")
	if len(seen) < 20 {
		t.Errorf("only %d packages seen", len(seen))
	}
}
