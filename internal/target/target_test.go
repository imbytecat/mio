package target

import (
	"encoding/json"
	cli "flag"
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/geotest"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

var update = cli.Bool("update", false, "write the golden files anew")

// The Geo databases the tests use.
var (
	geoSite = geotest.GeoSite(map[string][]string{
		"private":         {"domain:lan", "domain:home.arpa", "full:localhost"},
		"cn":              {"domain:cn", "domain:baidu.com", "full:www.example.org", "keyword:taobao", `regexp:^cdn\d+\.example\.net$`, "domain:例子.中国"},
		"geolocation-!cn": {"domain:google.com", "domain:github.com", "full:ads.example.net @ads", `regexp:^r\d+\.googlevideo\.com$`},
		"gfw":             {"domain:google.com", "domain:facebook.com"},
		"empty":           {},
		// No client reads these.
		"lookahead": {`regexp:^(?=a)b$`},
	})
	geoIP = geotest.GeoIP(map[string][]string{
		"private":  {"10.0.0.0/8", "127.0.0.0/8", "192.168.0.0/16", "fc00::/7"},
		"cn":       {"1.0.1.0/24", "223.5.5.0/24", "2001:250::/35"},
		"telegram": {"91.108.4.0/22", "2001:67c:4e8::/48"},
	})
)

const geoBase = "https://mio.example.com/sub/TOKEN/geo"

// planned works out a profile that is all in one text, nodes and rule sets
// included.
func planned(t testing.TB, text, geoBase string) *profile.Plan {
	t.Helper()
	c, err := profile.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	found := c.Place(nil).Check()
	for _, target := range All {
		found = append(found, target.Check(c)...)
	}
	for _, d := range found {
		// Such a text only has what would move into the libraries.
		if d.Level == "error" && d.Fix != profile.FixAdopt && d.Path[0] != "rules" {
			t.Errorf("line %d: %s", d.Line, d.Message)
		}
	}
	return unchecked(t, text, geoBase)
}

// unchecked is the plan of a text whatever is wrong with it.
func unchecked(t testing.TB, text, geoBase string) *profile.Plan {
	t.Helper()
	c, err := profile.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Place(nil).Plan(sources(geoBase))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// sources have the rule sets as a text has them, and small Geo databases.
func sources(geoBase string) profile.Sources {
	return profile.Sources{
		RuleSet: func(p profile.RuleProvider) (*ruleset.Set, error) { return ruleset.ReadLines(p.Payload), nil },
		GeoSite: func() (*geo.Site, error) { return geo.LoadSite(geoSite) },
		GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(geoIP) },
		GeoBase: geoBase,
	}
}

// render writes a profile for a target.
func render(t testing.TB, target *Target, text string) (string, []Note) {
	t.Helper()
	out, notes, err := target.Render(planned(t, text, geoBase))
	if err != nil {
		t.Fatal(err)
	}
	return string(out), notes
}

// listed writes notes with a line for each.
func listed(notes []Note) string {
	var b strings.Builder
	for _, n := range notes {
		place := strings.TrimSuffix(fmt.Sprintln(n.Path...), "\n")
		fmt.Fprintf(&b, "%s [%s] %s\n", n.Kind, place, n.Message)
	}
	return b.String()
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

func TestProfiles(t *testing.T) {
	for name, text := range profiles(t) {
		var notes strings.Builder
		for _, target := range All {
			out, list := render(t, target, text)
			golden(t, name+strings.Replace("."+target.ID+target.Ext, ".dae.dae", ".dae", 1), out)
			fmt.Fprintf(&notes, "%s\n%s\n", target.Name, listed(list))
			again, _ := render(t, target, text)
			if again != out {
				t.Errorf("%s: %s is different each time", name, target.Name)
			}
		}
		golden(t, name+".notes.txt", notes.String())
	}
}

// Comments are for those who edit a profile. Devices get none, whatever the
// form of their file.
func TestNoComments(t *testing.T) {
	quoted := regexp.MustCompile(`'[^'\n]*'|"[^"\n]*"`)
	var commented func(n *yaml.Node) bool
	commented = func(n *yaml.Node) bool {
		return n.HeadComment+n.LineComment+n.FootComment != "" || slices.ContainsFunc(n.Content, commented)
	}
	for name, text := range profiles(t) {
		for _, target := range All {
			out, _ := render(t, target, text)
			switch target {
			case Dae:
				if strings.Contains(quoted.ReplaceAllString(out, ""), "#") {
					t.Errorf("%s: comments for dae", name)
				}
			case SingBox:
				if !json.Valid([]byte(out)) {
					t.Errorf("%s: no JSON for sing-box", name)
				}
				fallthrough
			default:
				if commented(parsed(t, out)) {
					t.Errorf("%s: comments for %s", name, target.Name)
				}
			}
		}
	}
}

// Mihomo gets YAML as people write it: settings first, in blocks, with every
// name as it is.
func TestMihomoIsPlainYAML(t *testing.T) {
	out, notes := render(t, Mihomo, profiles(t)["native"])
	if len(notes) > 0 {
		t.Errorf("notes: %v", notes)
	}
	root := parsed(t, out)
	var keys []string
	for i := 0; i < len(root.Content); i += 2 {
		keys = append(keys, root.Content[i].Value)
	}
	// Some of the settings come from the section, behind the rest.
	first := slices.IndexFunc(keys, func(key string) bool { return slices.Contains(profile.EntryKeys, key) })
	if want := []string{"proxies", "proxy-groups", "rule-providers", "rules"}; !slices.Equal(keys[first:], want) || !slices.Contains(keys[:first], "sniffer") {
		t.Errorf("keys in the order %v", keys)
	}
	for _, line := range []string{"  - name: 选择", "    icon: \"https://example.com/选择.png\"", "  - MATCH,选择"} {
		if !strings.Contains(out, "\n"+line+"\n") {
			t.Errorf("no line %q", line)
		}
	}
	// The section has the last word, and may take settings away.
	if tree.Lookup(root, "mode") != nil || tree.Lookup(tree.Lookup(root, "tun"), "stack").Value != "mips" {
		t.Error("the section is not laid over the rest")
	}
	// Nothing happens to text in other scripts, wherever it is.
	out, _ = render(t, Mihomo, `
proxies: [{name: "🇭🇰 香港 01", type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: "密码: #1"}]
proxy-groups: [{name: "🚀 节点选择", type: select, proxies: ["🇭🇰 香港 01"]}]
rules: ["MATCH,🚀 节点选择"]
`)
	if strings.Contains(out, `\U`) || strings.Contains(out, `\u`) || strings.Count(out, "🇭🇰 香港 01") != 2 || strings.Count(out, "🚀 节点选择") != 2 {
		t.Errorf("names are not as written:\n%s", out)
	}
	if got := tree.Lookup(tree.Lookup(parsed(t, out), "proxies").Content[0], "password").Value; got != "密码: #1" {
		t.Errorf("password %q", got)
	}
}

func TestLookup(t *testing.T) {
	for id, want := range map[string]*Target{"mihomo": Mihomo, "sing-box": SingBox, "dae": Dae, "singbox": nil, "Mihomo": nil, "": nil} {
		got, ok := Lookup(id)
		if got != want || ok != (want != nil) {
			t.Errorf("%q: %v %v", id, got, ok)
		}
	}
	// The sections profiles can have are those of the targets.
	if len(All) != len(profile.Sections) {
		t.Errorf("%d targets, sections %v", len(All), profile.Sections)
	}
	for i, target := range All {
		if target.ID != profile.Sections[i] {
			t.Errorf("target %s, section %s", target.ID, profile.Sections[i])
		}
	}
}

// What the panel makes its forms from.
func TestDeclarations(t *testing.T) {
	kinds := []string{Switch, Choice, Text, Number, List}
	check := func(id string, settings []Setting) {
		seen := map[string]bool{}
		for _, s := range settings {
			path := strings.Join(s.Path, ".")
			if seen[path] || path == "" || s.Label == "" || !slices.Contains(kinds, s.Kind) {
				t.Errorf("%s: %q is there twice or lacks something", id, path)
			}
			seen[path] = true
			switch s.Kind {
			case Choice:
				if len(s.Options) < 2 || !slices.ContainsFunc(s.Options, func(o Option) bool { return o.Value == s.Default }) {
					t.Errorf("%s: %s has no option %q", id, path, s.Default)
				}
				for _, o := range s.Options {
					if o.Label == "" {
						t.Errorf("%s: %s has an option without a label", id, path)
					}
				}
			case Switch:
				if s.Default != "true" && s.Default != "false" {
					t.Errorf("%s: %s is %q by default", id, path, s.Default)
				}
			default:
				// What the field shows while it is empty.
				if s.Default == "" {
					t.Errorf("%s: %s has no example", id, path)
				}
			}
			if s.Kind != Choice && len(s.Options) > 0 {
				t.Errorf("%s: %s has options", id, path)
			}
		}
	}
	for _, target := range All {
		if target.Name == "" || target.ContentType == "" || !strings.HasPrefix(target.Ext, ".") {
			t.Errorf("%s lacks something", target.ID)
		}
		var all []Setting
		for _, group := range target.Settings {
			if group.Title == "" || len(group.Settings) == 0 {
				t.Errorf("%s: group %q", target.ID, group.Title)
			}
			all = append(all, group.Settings...)
		}
		check(target.ID, all)
		check(target.ID+" groups", target.GroupSettings)
	}
	for _, target := range All {
		if target.Name == "" || target.Clients == "" {
			t.Errorf("%s says too little about itself", target.ID)
		}
		// A device takes its config in from a link, or by a command.
		ways := target.Link + target.Code + target.Command
		if (target.Link == "") == (target.Command == "") || (target.Link == "") != (target.Code == "") {
			t.Errorf("%s: %q", target.ID, ways)
		}
		left := strings.NewReplacer("{address}", "", "{url}", "", "{name}", "").Replace(ways)
		if left == ways || strings.ContainsAny(left, "{}") {
			t.Errorf("%s has placeholders nobody fills in: %q", target.ID, ways)
		}
	}
}

// A section has the last word, and only that of the target has a say.
func TestSections(t *testing.T) {
	const text = `
log-level: info
proxies: [{name: A, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: p}]
proxy-groups:
  - {name: G, type: url-test, proxies: [A], interval: 300, mihomo: {interval: 1, lazy: true}, sing-box: {interval: 2s}, dae: {check_interval: 3s}}
rules: ["MATCH,G"]
mihomo: {log-level: debug}
sing-box: {log: {level: trace}}
dae: {global: {log_level: warn}}
`
	for target, want := range map[*Target][]string{
		Mihomo:  {"log-level: debug", "interval: 1,", "lazy: true"},
		SingBox: {`"level": "trace"`, `"interval": "2s"`},
		Dae:     {"log_level: warn", "check_interval: 3s"},
	} {
		out, _ := render(t, target, text)
		for _, part := range want {
			if !strings.Contains(out, part) {
				t.Errorf("%s: no %q in\n%s", target.ID, part, out)
			}
		}
		for _, id := range profile.Sections {
			if strings.Contains(out, id+":") || strings.Contains(out, `"`+id+`":`) {
				t.Errorf("%s: section %s is in\n%s", target.ID, id, out)
			}
		}
	}
}

// A section may change what is not there, which adds nothing.
func TestSectionsChange(t *testing.T) {
	const text = `
proxies: [{name: A, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: p}]
proxy-groups: [{name: G, type: select, proxies: [A]}]
rules: ["MATCH,G"]
mihomo:
  proxies: [{name: Gone, tfo: true}, {name: A, tfo: true}]
  proxy-groups: [{name: Gone, lazy: false}, {name: G, icon: there}]
  listeners: [{name: L, type: socks, port: 2}]
sing-box:
  inbounds: [{tag: Gone, mtu: 1}]
  outbounds: [{tag: Gone, default: A}, {tag: G, default: A}]
  dns: {servers: [{tag: Gone, server: 1.1.1.1}]}
`
	for target, want := range map[*Target][]string{
		Mihomo:  {"tfo: true", "icon: there", "name: L"},
		SingBox: {`"default": "A"`},
	} {
		out, _ := render(t, target, text)
		for _, part := range want {
			if !strings.Contains(out, part) {
				t.Errorf("%s: no %q in\n%s", target.ID, part, out)
			}
		}
		if strings.Contains(out, "Gone") {
			t.Errorf("%s has what is not there:\n%s", target.ID, out)
		}
	}
}

// What a config means and what clients get of it takes neither a database nor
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
	look("github.com/imbytecat/mio/internal/target")
	if len(seen) < 20 {
		t.Errorf("only %d packages seen", len(seen))
	}
}

func TestNotes(t *testing.T) {
	var n notes
	n.lost("a", "rules", 1)
	n.changed("b")
	n.lost("a", "rules", 2)
	n.changed("a")
	if got, want := listed(n.list), "lost [rules 1] a\nchanged [] b\n"; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	n = notes{target: Dae}
	r := n.refused()
	r.report("", "条规则")
	if len(n.list) > 0 {
		t.Error("nothing refused is worth a note")
	}
	r.add("A", unable("WireGuard 节点"), "proxies")
	r.add("B", unable("证书指纹"), "proxies")
	r.add("C", lacking("前置代理不可用"))
	for _, name := range []string{"D", "E", "F"} {
		r.add(name, unable("WireGuard 节点"))
	}
	r.report("", "个节点")
	want := `lost [proxies] dae 不支持 WireGuard 节点，已去掉 4 个节点：A、D、E 等
lost [proxies] dae 不支持证书指纹，已去掉 1 个节点：B
lost [] 前置代理不可用，已去掉 1 个节点：C
`
	if got := listed(n.list); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}
