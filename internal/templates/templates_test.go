package templates

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// library is a rule library kept in memory, which takes sets with the same
// rules for one another like Mio's.
type library struct {
	sets []ruleset.Set
	// renamed counts the sets given a number to tell them apart.
	renamed int
}

func (l *library) add(spec ruleset.Spec) (string, string, error) {
	spec.Clean()
	if err := spec.Validate(); err != nil {
		return "", "", err
	}
	for _, s := range l.sets {
		if s.Same(spec) {
			return s.ID, s.Name, nil
		}
	}
	base := spec.Name
	for i := 2; slices.ContainsFunc(l.sets, func(s ruleset.Set) bool { return s.Name == spec.Name }); i++ {
		spec.Name = fmt.Sprintf("%s %d", base, i)
		l.renamed++
	}
	id := fmt.Sprintf("s%d", len(l.sets)+1)
	l.sets = append(l.sets, ruleset.Set{ID: id, Spec: spec})
	return id, spec.Name, nil
}

// ruleSet is what devices get from a set: a hand-written list as it is, a
// downloaded one as a small list of its behavior.
func (l *library) ruleSet(id string) (*profile.RuleSet, error) {
	i := slices.IndexFunc(l.sets, func(s ruleset.Set) bool { return s.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("no set %s", id)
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
	out, err := profile.Adopt([]byte(body), profile.Library{AddSet: l.add, AddSource: func(spec source.Spec) (string, string, error) {
		return "", "", fmt.Errorf("%s writes nodes itself: %s", tpl.ID, spec.Name)
	}})
	if err != nil {
		t.Fatalf("%s: %v", tpl.ID, err)
	}
	c, err := profile.Parse(out)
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
	if l.renamed > 0 {
		t.Errorf("sets share names: %+v", l.sets)
	}
	for _, set := range l.sets {
		if set.Kind != ruleset.Manual {
			continue
		}
		rs, err := profile.InlineRuleSet(set.Behavior, set.Lines())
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

// TestTemplatesLoadInMihomo compiles every template and asks a real Mihomo
// binary to load the result. Set MIO_TEST_KERNEL to the binary (mise run
// test:kernel does this).
func TestTemplatesLoadInMihomo(t *testing.T) {
	bin := os.Getenv("MIO_TEST_KERNEL")
	if bin == "" {
		t.Skip("MIO_TEST_KERNEL not set")
	}
	// Geo databases are downloaded once and reused across runs.
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(cache, "mio-kernel-test")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	// Stands in for Mio's Geo endpoint: sends Mihomo on to where the
	// template gets each database.
	var geo map[string]string
	mio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, geo[path.Base(r.URL.Path)], http.StatusFound)
	}))
	defer mio.Close()
	// Give every template a subscription of the library to build in.
	withProvider := func(body string) string {
		return strings.Replace(body, "proxy-providers: {}\n", sampleProvider, 1)
	}
	l := &library{}
	for _, tpl := range All {
		c := adopted(t, l, tpl, withProvider(tpl.Body))
		// Before compiling, which points geox-url at Mio.
		geo = map[string]string{}
		for _, name := range profile.GeoNames {
			geo[name] = c.GeoURL(name)
		}
		out, err := c.Compile(profile.Sources{
			ProxyNodes: func(profile.ProxyProvider) ([]node.Node, error) {
				r, err := node.Parse([]byte(sampleProxies))
				return r.Nodes, err
			},
			RuleSet: l.ruleSet,
			GeoBase: mio.URL + "/sub/TOKEN/geo",
		}, false)
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		cmd := exec.CommandContext(ctx, bin, "-t", "-d", home, "-f", "-")
		cmd.Stdin = bytes.NewReader(out)
		result, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Errorf("%s rejected by Mihomo: %v\n%s", tpl.ID, err, result)
		}
	}
}
