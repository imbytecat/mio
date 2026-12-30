package templates

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/mihomotest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// parsed is a template as a profile made from it starts: nothing in it goes
// into the library.
func parsed(t *testing.T, tpl Template, body string) *profile.Config {
	t.Helper()
	out, err := profile.Adopt([]byte(body), profile.Library{
		Sets: profile.Shelf[ruleset.Spec]{Add: func(_, name string, _ ruleset.Spec) (it profile.Item[ruleset.Spec], err error) {
			return it, fmt.Errorf("it adds the rule set %s", name)
		}},
		Sources: profile.Shelf[source.Spec]{Add: func(_, name string, _ source.Spec) (it profile.Item[source.Spec], err error) {
			return it, fmt.Errorf("it adds the source %s", name)
		}},
	})
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	if string(out.Text) != body || len(out.Removed) > 0 {
		t.Errorf("%s does not stay as it is, without %v:\n%s", tpl.ID, out.Removed, out.Text)
	}
	c, err := profile.Parse(out.Text)
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	return c
}

// Nothing is wrong with a profile that only has a node of no known region.
func TestTemplatesAreValid(t *testing.T) {
	unavailable := errors.New("not at hand")
	src := profile.Sources{
		GeoSite: func() (*geo.Site, error) { return nil, unavailable },
		GeoIP:   func() (*geo.IP, error) { return nil, unavailable },
	}
	for _, tpl := range All {
		body := strings.Replace(tpl.Body, "proxy-providers: {}", "proxy-providers: {home: {type: http, url: mio://sources/home}}", 1)
		c := parsed(t, tpl, body)
		home := node.Node{"name": "家里", "type": "ss", "server": "192.0.2.1", "port": 1, "cipher": "aes-128-gcm", "password": "x", "udp": true}
		for _, d := range c.Place(map[string][]node.Node{"home": {home}}).Check(src) {
			t.Errorf("%s line %d: %s %s", tpl.ID, d.Line, d.Level, d.Message)
		}
		if len(c.Groups) == 0 || len(c.Rules) == 0 {
			t.Errorf("%s: no groups or rules", tpl.ID)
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
	for _, tpl := range All {
		c := parsed(t, tpl, strings.Replace(tpl.Body, "proxy-providers: {}\n", sampleProvider, 1))
		src := profile.Sources{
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
