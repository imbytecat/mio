package templates

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/mihomotest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// library is a rule library kept in memory.
type library struct {
	sets []profile.Item[ruleset.Spec]
}

func (l *library) add(wanted, name string, spec ruleset.Spec) (profile.Item[ruleset.Spec], error) {
	spec.Name = name
	spec, key := spec.Keyed(func(key string) bool {
		return slices.ContainsFunc(l.sets, func(it profile.Item[ruleset.Spec]) bool { return it.Key == key })
	}, wanted)
	it := profile.Item[ruleset.Spec]{ID: fmt.Sprintf("s%d", len(l.sets)+1), Key: key, Name: name, Spec: spec}
	l.sets = append(l.sets, it)
	return it, spec.Validate()
}

// ruleSet is what devices get from a set: a hand-written list as it is, a
// downloaded one as a small list.
func (l *library) ruleSet(p profile.RuleProvider) (*ruleset.Set, error) {
	id, _ := p.Library()
	i := slices.IndexFunc(l.sets, func(s profile.Item[ruleset.Spec]) bool { return s.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("no set %q", id)
	}
	if spec := l.sets[i].Spec; spec.Kind == ruleset.Manual {
		return spec.Local(), nil
	}
	return ruleset.Read([]byte("DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24,no-resolve\n"))
}

// adopted is a template as a profile made from it reads: its rules moved
// into the library.
func adopted(t *testing.T, l *library, tpl Template, body string) *profile.Config {
	t.Helper()
	out, err := profile.Adopt([]byte(body), profile.Library{
		Sets: profile.Shelf[ruleset.Spec]{Items: l.sets, Add: l.add},
		Sources: profile.Shelf[source.Spec]{Add: func(_, name string, _ source.Spec) (it profile.Item[source.Spec], err error) {
			return it, fmt.Errorf("%s writes nodes itself: %s", tpl.ID, name)
		}},
	})
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	if len(out.Removed) > 0 {
		t.Errorf("%s has settings a profile has no place for: %v", tpl.ID, out.Removed)
	}
	c, err := profile.Parse(out.Text)
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	return c
}

// Nothing is wrong with a profile that only has a node of no known region.
func TestTemplatesAreValid(t *testing.T) {
	l := &library{}
	unavailable := errors.New("not at hand")
	src := profile.Sources{
		RuleSet: l.ruleSet,
		GeoSite: func() (*geo.Site, error) { return nil, unavailable },
		GeoIP:   func() (*geo.IP, error) { return nil, unavailable },
	}
	for _, tpl := range All {
		body := strings.Replace(tpl.Body, "proxy-providers: {}", "proxy-providers: {home: {type: http, url: mio://sources/home}}", 1)
		c := adopted(t, l, tpl, body)
		home := node.Node{"name": "家里", "type": "ss", "server": "192.0.2.1", "port": 1, "cipher": "aes-128-gcm", "password": "x", "udp": true}
		for _, d := range c.Place(map[string][]node.Node{"home": {home}}).Check(src) {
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
		for _, skip := range set.Spec.Local().Skipped {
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
  - {name: 香港 01, type: ss, server: 1.1.1.1, port: 8388, cipher: aes-128-gcm, password: x, udp: true}
  - {name: Japan 02, type: trojan, server: example.com, port: 443, password: x, sni: example.com, udp: true}
`

// Mihomo reads what Mio makes of every template, with nodes and the very Geo
// databases Mio downloads.
func TestTemplatesInMihomo(t *testing.T) {
	mihomotest.Program(t)
	files := map[string][]byte{}
	for _, name := range geo.Names {
		files[name] = mihomotest.Download(t, geo.Default(name))
	}
	mio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(files[path.Base(r.URL.Path)])
	}))
	defer mio.Close()
	sample, err := node.Parse([]byte(sampleProxies))
	if err != nil {
		t.Fatal(err)
	}
	l := &library{}
	for _, tpl := range All {
		c := adopted(t, l, tpl, strings.Replace(tpl.Body, "proxy-providers: {}\n", sampleProvider, 1))
		src := profile.Sources{
			RuleSet: l.ruleSet,
			GeoSite: func() (*geo.Site, error) { return geo.LoadSite(files["geosite"]) },
			GeoIP:   func() (*geo.IP, error) { return geo.LoadIP(files["geoip"]) },
			GeoBase: mio.URL,
		}
		p := c.Place(map[string][]node.Node{"airport": sample.Nodes})
		for _, d := range p.Check(src) {
			t.Errorf("%s line %d: %s %s", tpl.ID, d.Line, d.Level, d.Message)
		}
		out, err := p.Write(src)
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		mihomotest.Accepts(t, tpl.ID, out)
	}
}
