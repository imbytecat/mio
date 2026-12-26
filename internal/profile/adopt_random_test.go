package profile

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Adopting has to follow however people write YAML: random configs with
// settings of all kinds, in block and flow style, with anchors, merge keys,
// also at the top, comments and sections, come to the same on Mihomo as
// before, with all that is said about what is still there.
func TestAdoptRandomConfigs(t *testing.T) {
	seeds := uint64(3000)
	for seed := range seeds {
		text := randomConfig(seed)
		was, err := openDraft([]byte(text))
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, text)
		}
		before, ok := meaning(was.Config)
		if !ok {
			// Keys it has twice, which are an error.
			continue
		}
		out, err := Adopt([]byte(text), (&library{}).lib())
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, text)
		}
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d: %s\n%s\n-----\n%s", seed, fmt.Sprintf(format, args...), text, out.Text)
		}
		got, err := Parse(out.Text)
		if err != nil {
			fail("%v", err)
		}
		if after, _ := meaning(got); !reflect.DeepEqual(before, after) {
			fail("meaning changed:\n%v\n%v", before, after)
		}
		gone, shared := overruled(was.written), holders(was.written)
		for key, value := range tree.Pairs(was.written) {
			if tree.Lookup(got.written, key.Value) == nil && !slices.Contains(out.Settings, key.Value) {
				gone += comment.Of(key) + comment.Of(value)
			}
			if shared[key.Value] {
				gone += overruled(value)
			}
		}
		if groups := tree.Follow(tree.Lookup(was.written, "proxy-groups")); groups != nil {
			for _, g := range groups.Content {
				gone += overruled(g)
			}
		}
		for _, said := range regexp.MustCompile(`# c\d+`).FindAllString(text, -1) {
			if n := strings.Count(string(out.Text)+"\n", said+"\n"); n > 1 || n == 0 && !strings.Contains(gone, said+"\n") {
				fail("%d times %s", n, said)
			}
		}
		for _, d := range got.Place(nil).Check() {
			if d.Fix != "" {
				fail("left %v %s", d.Path, d.Message)
			}
		}
		if again, err := Adopt(out.Text, refuse(t)); err != nil || string(again.Text) != string(out.Text) {
			fail("not stable: %v\n-----\n%s", err, again.Text)
		}
	}
}

// overruled is what is said about settings that Mihomo's section gives as
// well: only those there count.
func overruled(m *yaml.Node) string {
	all, err := tree.Plain(m)
	if err != nil {
		return ""
	}
	return repeated(m, tree.Lookup(all, mihomoSection))
}

func repeated(m, over *yaml.Node) string {
	said := ""
	for key, value := range tree.Pairs(m) {
		if over != nil && tree.IsMerge(key) {
			// It is about what the key gives, which may be one of them.
			said += comment.Of(key) + comment.Lines(value.LineComment)
		} else if other := tree.Follow(tree.Lookup(over, key.Value)); other != nil {
			if other.Kind == yaml.MappingNode && tree.Follow(value).Kind == yaml.MappingNode {
				said += repeated(tree.Follow(value), other)
			} else {
				said += comment.Of(key) + comment.Of(value)
			}
		}
	}
	return said
}

// meaning is what the settings of a config come to on Mihomo.
func meaning(c *Config) (map[string]any, bool) {
	root, ok := decodeMap(c.root)
	if !ok {
		return nil, false
	}
	for key := range holders(c.written) {
		delete(root, key)
	}
	groups, _ := root["proxy-groups"].([]any)
	for _, key := range EntryKeys {
		delete(root, key)
	}
	laySection(root)
	for _, g := range groups {
		if g, ok := g.(map[string]any); ok {
			laySection(g)
		}
	}
	root["proxy-groups"] = groups
	return root, true
}

// laySection lays Mihomo's section over the settings around it.
func laySection(m map[string]any) {
	section, _ := m[mihomoSection].(map[string]any)
	delete(m, mihomoSection)
	lay(m, section)
}

func lay(base, over map[string]any) {
	for key, value := range over {
		inner, ok := value.(map[string]any)
		if at, has := base[key].(map[string]any); ok && has {
			lay(at, inner)
		} else {
			base[key] = value
		}
	}
}

func randomConfig(seed uint64) string {
	r := rand.New(rand.NewPCG(seed, 7))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	chance := func(n int) bool { return r.IntN(n) == 0 }
	var b strings.Builder
	comments := 0
	said := func() string {
		comments++
		return fmt.Sprintf("# c%d", comments)
	}
	blank := func() {
		if chance(3) {
			b.WriteString("\n")
		}
		if chance(4) {
			b.WriteString(said() + "\n")
		}
		if chance(9) {
			b.WriteString("\n")
		}
	}
	comment := func() string {
		if chance(5) {
			return " " + said()
		}
		return ""
	}
	var anchors []string
	groupKeys := []string{"hidden: true", "lazy: false", "icon: https://a.test/x.png", "timeout: 2000", "interval: 300", "tolerance: 50",
		"url: https://cp.test/204", "expected-status: 204", "include-all: true", "filter: 'a|b'", "mihomo: {max-failed-times: 3}", "mihomo: {hidden: false, icon: y}", "dae: {policy: fixed(0)}"}
	mapping := func(first []string, keys []string, indent string, flow bool, n int) string {
		var parts []string
		parts = append(parts, first...)
		seen := map[string]bool{}
		for range n {
			k := keys[r.IntN(len(keys))]
			if name := k[:strings.Index(k, ":")]; !seen[name] {
				seen[name] = true
				parts = append(parts, k)
			}
		}
		if chance(4) {
			r.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
		}
		if flow {
			return "{" + strings.Join(parts, ", ") + "}" + comment()
		}
		var out []string
		for _, p := range parts {
			if chance(8) {
				out = append(out, indent+said())
			}
			if chance(12) {
				out = append(out, "")
			}
			out = append(out, indent+p+comment())
		}
		return strings.Join(out, "\n")
	}
	blocks := []func(){
		func() { b.WriteString("mixed-port: 7890" + comment() + "\n") },
		func() { b.WriteString("tcp-concurrent: true" + comment() + "\n") },
		func() { b.WriteString("unified-delay: true\n") },
		func() { b.WriteString("mode: rule\n") },
		func() {
			b.WriteString("listeners:\n  - {name: a, users: &u [x]}\n" + pick("", "\n") + "  - name: b\n    users: *u\n")
		},
		func() { b.WriteString("text: |\n  one\n\n    two\n  three\n") },
		func() {
			b.WriteString("profile: " + pick("{store-selected: true, tracing: 1}", "{tracing: 1}", "{store-fake-ip: true}") + "\n")
		},
		func() {
			keys := []string{"enable: true", "cache-algorithm: arc", "ipv6: false", "nameserver: [1.1.1.1]", "fallback-filter: {geoip: true, x: 1}", "nameserver-policy: {a.test: 1.1.1.1}"}
			if chance(2) {
				b.WriteString("dns: " + mapping(nil, keys, "", true, 1+r.IntN(5)) + "\n")
			} else {
				b.WriteString("dns:" + comment() + "\n" + mapping(nil, keys, "  ", false, 1+r.IntN(5)) + "\n")
			}
		},
		func() {
			b.WriteString("sniffer:" + comment() + "\n  enable: true\n  sniff:" + comment() + "\n    HTTP: " + pick("{ports: [80]}", "{}", "") + comment() + "\n    TLS:" + comment() + "\n      ports: [443]\n" +
				pick("", "  parse-pure-ip: true\n", "  "+said()+"\n  skip-domain:\n    - a.test\n\n    - b.test\n"))
		},
		func() {
			// Whole sections written somewhere else.
			b.WriteString("shared: &shared" + pick(" {enable: true, cache-algorithm: arc}", "\n  enable: true"+comment()+"\n  x: 1") + "\n" + pick("", "\n") + "dns: *shared\n")
		},
		func() {
			b.WriteString("own: &own {tcp-concurrent: false, dns: {x: 1}}\nmihomo: *own\n")
		},
		func() {
			b.WriteString("mihomo:" + pick("\n  tcp-concurrent: false\n", " {dns: {cache-algorithm: lru}, ntp: {enable: true}}\n", "\n  dns:\n    x: 1"+comment()+"\n\n  geodata-mode: true\n"))
		},
		func() {
			name := fmt.Sprintf("p%d", len(anchors))
			var merge []string
			if len(anchors) > 0 && chance(2) {
				merge = []string{"<<: *" + anchors[r.IntN(len(anchors))]}
			}
			if chance(2) {
				b.WriteString(name + ": &" + name + " " + mapping(append(merge, "type: select"), groupKeys, "", true, r.IntN(4)) + "\n")
			} else {
				b.WriteString(name + ": &" + name + comment() + "\n" + mapping(append(merge, "type: select"), groupKeys, "  ", false, r.IntN(4)) + "\n")
			}
			anchors = append(anchors, name)
		},
	}
	order := r.Perm(len(blocks))
	for _, i := range order[:2+r.IntN(len(blocks)-2)] {
		blank()
		blocks[i]()
	}
	if chance(3) {
		blank()
		blocks[len(blocks)-1]()
	}
	blank()
	b.WriteString("proxy-groups:" + comment() + "\n")
	indent := pick("  ", "", "    ")
	for i := range 1 + r.IntN(4) {
		first := []string{fmt.Sprintf("name: G%d", i)}
		if len(anchors) > 0 {
			switch r.IntN(4) {
			case 0:
				first = append(first, "<<: *"+anchors[r.IntN(len(anchors))])
			case 1:
				first = append(first, "<<: [*"+anchors[r.IntN(len(anchors))]+", *"+anchors[r.IntN(len(anchors))]+"]")
			case 2:
				if chance(4) {
					first = append(first, "<<: {type: select, lazy: true}")
				}
			}
		}
		if len(first) == 1 {
			first = append(first, "type: select")
		}
		if chance(5) {
			b.WriteString(indent + said() + "\n")
		}
		if chance(2) {
			anchor := ""
			if chance(5) {
				anchor = fmt.Sprintf("&g%d ", i)
			}
			b.WriteString(indent + "- " + anchor + mapping(first, groupKeys, "", true, r.IntN(4)) + "\n")
			if anchor != "" && chance(2) {
				anchors = append(anchors, fmt.Sprintf("g%d", i))
			}
		} else {
			text := mapping(first, groupKeys, indent+"  ", false, r.IntN(4))
			lines := strings.SplitN(text, "\n", 2)
			if strings.TrimSpace(lines[0]) == "" || strings.HasPrefix(strings.TrimSpace(lines[0]), "#") {
				b.WriteString(indent + "-\n" + text + "\n")
			} else {
				b.WriteString(indent + "- " + strings.TrimPrefix(text, indent+"  ") + "\n")
			}
		}
		if chance(4) {
			b.WriteString("\n")
		}
		if chance(9) {
			b.WriteString(indent + said() + "\n")
		}
	}
	blank()
	if chance(2) {
		b.WriteString("proxies:\n  - {name: n1, type: ss, server: a.test, port: 1, cipher: aes-128-gcm, password: x}\n")
	}
	blank()
	b.WriteString("rules:\n" + pick("", "  - DOMAIN,a.test,G0\n") + "  - MATCH,G0\n")
	blank()
	if chance(4) {
		blocks[r.IntN(2)*6+1]()
	}
	if len(anchors) > 0 && chance(6) {
		blank()
		b.WriteString("<<: *" + anchors[r.IntN(len(anchors))] + "\n")
	}
	return b.String()
}
