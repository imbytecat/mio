package templates

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
)

func TestTemplatesAreValid(t *testing.T) {
	for _, tpl := range All {
		c, err := profile.Parse([]byte(tpl.Body))
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		for _, d := range c.Check() {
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
  airport:
    type: http
    url: "https://airport.example/sub"
    interval: 3600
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
	// Give every template a subscription to build in.
	withProvider := func(body string) string {
		return strings.Replace(body, "proxy-providers: {}\n", sampleProvider, 1)
	}
	for _, tpl := range All {
		c, err := profile.Parse([]byte(withProvider(tpl.Body)))
		if err != nil {
			t.Fatal(err)
		}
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
			RuleBody: func(p profile.RuleProvider) ([]byte, error) {
				switch p.Behavior {
				case "ipcidr":
					return []byte("192.0.2.0/24\n"), nil
				case "domain":
					return []byte("+.example.com\n"), nil
				}
				return []byte("DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24,no-resolve\n"), nil
			},
			GeoBase: mio.URL + "/sub/TOKEN/geo",
		}, " kernel test")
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
