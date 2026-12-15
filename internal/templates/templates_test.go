package templates

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/mihomo"
)

func TestTemplatesAreValid(t *testing.T) {
	for _, tpl := range All {
		c, err := mihomo.Parse([]byte(tpl.Body))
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

// TestTemplatesLoadInMihomo renders every template in every link mode and
// asks a real Mihomo binary to load the result. Set MIO_TEST_KERNEL to the
// binary (mise run test:kernel does this).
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
	// Give every template a subscription, so each mode has a provider to rewrite.
	withProvider := func(body string) string {
		return strings.Replace(body, "proxy-providers: {}\n", sampleProvider, 1)
	}
	for _, tpl := range All {
		for _, mode := range []string{"mirror", "inline", "direct"} {
			c, err := mihomo.Parse([]byte(withProvider(tpl.Body)))
			if err != nil {
				t.Fatal(err)
			}
			out, err := c.Render(mihomo.RenderOptions{
				Mode: mode, Base: "https://mio.example/sub/TOKEN", Header: " kernel test",
				ProxyBody: func(mihomo.ProxyProvider) []byte { return []byte(sampleProxies) },
				RuleBody: func(p mihomo.RuleProvider) []byte {
					if p.Behavior == "ipcidr" {
						return []byte("192.0.2.0/24\n")
					}
					if p.Behavior == "domain" {
						return []byte("+.example.com\n")
					}
					return []byte("DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24,no-resolve\n")
				},
			})
			if err != nil {
				t.Fatalf("%s/%s: %v", tpl.ID, mode, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			cmd := exec.CommandContext(ctx, bin, "-t", "-d", home, "-f", "-")
			cmd.Stdin = bytes.NewReader(out)
			result, err := cmd.CombinedOutput()
			cancel()
			if err != nil {
				t.Errorf("%s/%s rejected by Mihomo: %v\n%s", tpl.ID, mode, err, result)
			}
		}
	}
}
