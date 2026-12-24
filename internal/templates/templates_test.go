package templates

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/target"
)

// library is a rule library kept in memory.
type library struct {
	sets []profile.Item[ruleset.Spec]
}

func (l *library) add(name string, spec ruleset.Spec) (string, error) {
	spec.Name = name
	id := fmt.Sprintf("s%d", len(l.sets)+1)
	l.sets = append(l.sets, profile.Item[ruleset.Spec]{ID: id, Name: name, Spec: spec})
	return id, spec.Validate()
}

// ruleSet is what devices get from a set: a hand-written list as it is, a
// downloaded one as a small list of its behavior.
func (l *library) ruleSet(p profile.RuleProvider) (*profile.RuleSet, error) {
	id, _ := p.Library()
	i := slices.IndexFunc(l.sets, func(s profile.Item[ruleset.Spec]) bool { return s.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("no set %q", id)
	}
	spec := l.sets[i].Spec
	if spec.Kind == ruleset.Manual {
		return profile.InlineRuleSet(spec.Behavior, spec.Lines())
	}
	body := map[string]string{
		"domain":    "+.example.com\n",
		"ipcidr":    "192.0.2.0/24\n",
		"classical": "DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24,no-resolve\n",
	}[spec.Behavior]
	return profile.ParseRuleSet(spec.Behavior, []byte(body))
}

// adopted is a template as a profile made from it reads: its rules moved
// into the library.
func adopted(t *testing.T, l *library, tpl Template, body string) *profile.Config {
	t.Helper()
	out, err := profile.Adopt([]byte(body), profile.Library{
		Sets: profile.Shelf[ruleset.Spec]{Items: l.sets, Add: l.add},
		Sources: profile.Shelf[source.Spec]{Add: func(name string, _ source.Spec) (string, error) {
			return "", fmt.Errorf("%s writes nodes itself: %s", tpl.ID, name)
		}},
	})
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	if len(out.Settings) > 0 {
		t.Errorf("%s has settings of Mihomo outside its section: %v", tpl.ID, out.Settings)
	}
	c, err := profile.Parse(out.Text)
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	return c
}

func TestTemplatesAreValid(t *testing.T) {
	l := &library{}
	for _, tpl := range All {
		c := adopted(t, l, tpl, tpl.Body)
		for _, d := range c.Check(nil) {
			t.Errorf("%s line %d: %s %s", tpl.ID, d.Line, d.Level, d.Message)
		}
		if len(c.Groups) == 0 || len(c.Rules) == 0 {
			t.Errorf("%s: no groups or rules", tpl.ID)
		}
	}
	for _, set := range l.sets {
		if strings.HasSuffix(set.Name, " 2") {
			t.Errorf("templates give %s different rules", set.Name)
		}
		if set.Spec.Kind != ruleset.Manual {
			continue
		}
		rs, err := profile.InlineRuleSet(set.Spec.Behavior, set.Spec.Lines())
		if err != nil {
			t.Fatalf("%s: %v", set.Name, err)
		}
		for _, skip := range rs.Skipped {
			t.Errorf("%s leaves out %q: %s", set.Name, skip.Line, skip.Reason)
		}
	}
}

// Filters that pick a region use the region's pattern, so the panel shows
// them as that region.
func TestTemplatesUseRegionPatterns(t *testing.T) {
	for _, tpl := range All {
		c, err := profile.Parse([]byte(tpl.Body))
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range c.Groups {
			for _, f := range []string{g.Filter, g.ExcludeFilter} {
				for _, r := range node.Regions {
					if strings.HasPrefix(f, r.Flag) && f != r.Pattern {
						t.Errorf("%s: %s filters %s with %q, not node.Regions' %q", tpl.ID, g.Name, r.Name, f, r.Pattern)
					}
				}
			}
		}
	}
}

const sampleProvider = `proxy-providers:
  airport: {type: http, url: "mio://sources/airport"}
`

const sampleProxies = `proxies:
  - {name: 香港 01, type: ss, server: 1.1.1.1, port: 8388, cipher: aes-128-gcm, password: x}
  - {name: Japan 02, type: trojan, server: example.com, port: 443, password: x, sni: example.com}
`

func TestTemplatesInMihomo(t *testing.T)  { readTemplates(t, target.Mihomo, kerneltest.Mihomo) }
func TestTemplatesInSingBox(t *testing.T) { readTemplates(t, target.SingBox, kerneltest.SingBox) }
func TestTemplatesInDae(t *testing.T)     { readTemplates(t, target.Dae, kerneltest.Dae) }

// readTemplates has a kernel read what Mio makes of every template, with
// nodes and the very Geo databases the template points at.
func readTemplates(t *testing.T, format *target.Target, kernel kerneltest.Kernel) {
	kernel.Program(t)
	l := &library{}
	for _, tpl := range All {
		c := adopted(t, l, tpl, strings.Replace(tpl.Body, "proxy-providers: {}\n", sampleProvider, 1))
		geo := map[string][]byte{}
		for _, name := range profile.GeoNames {
			geo[name] = kerneltest.Download(t, c.GeoURL(name))
		}
		mio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write(geo[path.Base(r.URL.Path)])
		}))
		defer mio.Close()
		src := profile.Sources{
			ProxyNodes: func(profile.ProxyProvider) ([]node.Node, error) {
				r, err := node.Parse([]byte(sampleProxies))
				return r.Nodes, err
			},
			RuleSet: l.ruleSet,
			GeoSite: func() (*profile.GeoSite, error) { return profile.LoadGeoSite(geo["geosite"]) },
			GeoIP:   func() (*profile.GeoIP, error) { return profile.LoadGeoIP(geo["geoip"]) },
			GeoBase: mio.URL,
		}
		for _, d := range c.CheckSources(src) {
			t.Errorf("%s line %d: %s %s", tpl.ID, d.Line, d.Level, d.Message)
		}
		plan, err := c.Plan(src)
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		out, _, err := format.Render(plan)
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		if err := kernel.Check(t, t.TempDir(), out); err != nil {
			t.Errorf("%s: %v", tpl.ID, err)
		}
	}
}
