package profile

import (
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// tells has a test say of texts whether they are something.
func tells(t *testing.T, what string, is func(string) bool, yes, no []string) {
	t.Helper()
	for _, text := range yes {
		if !is(text) {
			t.Errorf("%s: %q is one", what, text)
		}
	}
	for _, text := range no {
		if is(text) {
			t.Errorf("%s: %q is none", what, text)
		}
	}
}

func TestSecrets(t *testing.T) {
	tells(t, "key", func(key string) bool { return isCredentialKey(plainKey(key)) },
		[]string{"password", "obfs-password", "uuid", "psk", "pre_shared_key", "private-key", "auth-str", "Authorization", "Cookie",
			"X-Api-Key", "access_token", "users"},
		[]string{"public-key", "public_key", "hash-key", "key_path", "skip-auth-prefixes", "auth_user", "url", "server", "User-Agent",
			"tolerance"})
	// A switch is none, unless it is a text.
	tells(t, "value", func(value string) bool {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte("auth: "+value), &doc); err != nil {
			t.Fatal(err)
		}
		return isCredential("auth", tree.Lookup(doc.Content[0], "auth"))
	},
		[]string{`"true"`, "yes!", "0123", "[true]"},
		[]string{"true", "False", "TRUE", "~", `""`, "[]"})
	tells(t, "token", looksRandom,
		[]string{"4f9d2c7be81a4f6d9c0b7a53", "aB3dE5fG7hJ9kL2mN4pQ", "q8w3e7r1t5y9u2i4o6p0", "c3VwZXIgc2VjcmV0IHRva2VuIDEyMw==",
			"3f2504e0-4f89-41d3-9a0c-0305e82c3301"},
		[]string{"geosite-category-ads-all", "ACL4SSR_Online_Full_NoAuto", "ui/metacubexd-v1-18-5", "release-2024-12-24-build5",
			"LoyalsoldierV2rayRulesDat", "chrome", "10.0.0.0/8", "节点选择"})
	tells(t, "link", func(link string) bool { return aboutLink(link) != "" },
		[]string{"https://example.com/list?token=abc", "https://me:pass@example.com/list",
			"https://sub.example.com/link/aB3dE5fG7hJ9kL2mN4pQ", "ss://YWVzOmh1bnRlcjI@1.2.3.4:443"},
		[]string{"https://www.gstatic.com/generate_204", "https://cdn.jsdelivr.net/gh/a/b@0123456789abcdef0123456789abcdef01234567/x.mrs",
			"https://raw.githubusercontent.com/a/b/0123456789abcdef0123456789abcdef01234567/x.txt",
			"https://github.com/MetaCubeX/metacubexd/archive/refs/heads/gh-pages.zip", "mio://sources/", "not a link"})
	tells(t, "DNS server", func(server string) bool { return aboutServer(server) != "" },
		[]string{"https://dns.nextdns.io/abc123", "tls://abc123.dns.nextdns.io", "https://d.adguard-dns.com/dns-query/abc123",
			"https://abc.cloudflare-gateway.com/dns-query", "https://1.1.1.1/dns-query#ecs=1.2.3.0/24"},
		[]string{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query", "tls://dns.google",
			"https://dns.cloudflare.com/dns-query#PROXY", "223.5.5.5", "system", "dhcp://en0"})
	tells(t, "comment", notesSecret,
		[]string{"a: b # password: hunter2", "# 密码：hunter2", `# {"type":"trojan","password":"hunter2"}`, "# token=abc"},
		[]string{"password: hunter2", "a: b # 密码在别处", "# 令牌：", "# key", "# name: 香港", "a#password: x"})
	for link, want := range map[string]string{
		"https://me:p@ss@example.com/a@b": "https://example.com/a@b",
		"quic+x://me@example.com":         "quic+x://example.com",
		"https://example.com/a@b":         "https://example.com/a@b",
		"https://example.com?a@b":         "https://example.com?a@b",
		"me@example.com":                  "me@example.com",
	} {
		if got := withoutLogin(link); got != want {
			t.Errorf("%s without its login: %s", link, got)
		}
	}
}
