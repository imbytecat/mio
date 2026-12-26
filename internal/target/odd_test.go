package target

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Whatever a profile says, and wherever it says it, Mio has an answer: it is
// read, checked, tried out, written and tidied without a panic. One without
// errors still says the same once it is tidied.
func TestOddProfiles(t *testing.T) {
	m := newMuddler(t)
	fine := 0
	for seed := range uint64(600) {
		text := m.muddled(rand.New(rand.NewPCG(seed, 1)))
		valid, failure := failureOf(text)
		if failure != "" {
			t.Errorf("seed %d: %s\n%s", seed, failure, text)
		}
		if valid {
			fine++
		}
	}
	if fine < 80 {
		t.Errorf("only %d profiles have no errors", fine)
	}
}

// So are nodes of every kind, whether they have a name of their own or share
// one with something else, like the groups without any.
func TestOddNames(t *testing.T) {
	texts := []string{"type: direct", "type: dns", "type: reject", "type: rematch, target-rematch-name: x", "type: nothing"}
	for _, c := range nodesInCases {
		texts = append(texts, nodesInText(c.node))
	}
	for _, text := range texts {
		var n map[string]any
		if err := yaml.Unmarshal([]byte("{"+text+"}"), &n); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		// Without a name, a node has that of its server.
		for _, name := range []any{nil, "DIRECT", "G"} {
			n["name"], n["port"] = name, 443
			if delete(n, "server"); name != nil {
				n["server"] = "a.example.com"
			}
			nodes, err := yaml.Marshal(map[string]any{"proxies": []any{n}})
			if err != nil {
				t.Fatal(err)
			}
			text := completed(string(nodes) + "proxy-groups: [{name: G, type: select, include-all: true, proxies: [DIRECT]}, {type: select, proxies: [G]}]\n")
			if _, failure := failureOf(text); failure != "" {
				t.Errorf("%s\n%s", failure, text)
			}
		}
	}
}

// failureOf is what goes wrong when everything is done with a text that is
// done with a profile.
func failureOf(text string) (valid bool, failure string) {
	defer func() {
		if v := recover(); v != nil {
			failure = fmt.Sprintf("%v\n%s", v, debug.Stack())
		}
	}()
	c, err := profile.Parse([]byte(text))
	if err != nil {
		return false, ""
	}
	said, valid := outcome(c, &shelves{})
	if _, err := profile.UseSources([]byte(text), []profile.Item[source.Spec]{{ID: "1", Name: "G"}, {ID: "2", Name: "新"}}); valid && err != nil {
		return valid, "using sources: " + err.Error()
	}
	for _, tidy := range []func([]byte, profile.Library) (*profile.Adopted, error){profile.Adopt, profile.Import} {
		lib := &shelves{}
		tidied, err := tidy([]byte(text), lib.library())
		if !valid {
			continue
		}
		if err != nil {
			return valid, "tidying: " + err.Error()
		}
		c, err := profile.Parse(tidied.Text)
		if err != nil {
			return valid, "reading what was tidied: " + err.Error()
		}
		if now, _ := outcome(c, lib); now != said {
			return valid, fmt.Sprintf("tidied into\n%s\nit says\n%s\ninstead of\n%s", tidied.Text, now, said)
		}
	}
	return valid, ""
}

// outcome does with a config what is done before and after publishing. It
// tells where some connections go, and what dae gets, which has all rules and
// nodes written out; and whether the config has no errors but what tidying is
// for.
func outcome(c *profile.Config, lib *shelves) (said string, valid bool) {
	src := lib.supply()
	placed := c.Place(lib.nodes(c))
	found := slices.Concat(placed.Check(), c.CheckSources(src))
	for _, target := range All {
		found = append(found, target.Check(c)...)
	}
	valid = !slices.ContainsFunc(found, func(d profile.Diagnostic) bool { return d.Level == "error" && d.Fix != profile.FixAdopt })
	var b strings.Builder
	for _, q := range []rule.Query{
		{Host: "a.test", Port: 443, Network: "tcp"},
		{Host: "www.example.org", Port: 443, Network: "udp"},
		{IP: netip.MustParseAddr("1.1.1.1"), Port: 53, Network: "udp"},
	} {
		if m := placed.Resolve(q, src).Match; m != nil {
			fmt.Fprintln(&b, q, m.Rule, m.Outbound)
		}
	}
	plan, err := placed.Plan(src)
	if err != nil {
		return b.String() + err.Error(), valid
	}
	for _, target := range All {
		if out, _, _ := target.Render(plan); target == Dae {
			b.Write(out)
		}
	}
	return b.String(), valid
}

// shelves are the libraries, in memory.
type shelves struct {
	sources []profile.Item[source.Spec]
	sets    []profile.Item[ruleset.Spec]
}

func (s *shelves) library() profile.Library {
	return profile.Library{
		Sources: profile.Shelf[source.Spec]{Items: s.sources, Add: func(name string, spec source.Spec) (string, error) {
			spec.Name = name
			id := strconv.Itoa(len(s.sources))
			s.sources = append(s.sources, profile.Item[source.Spec]{ID: id, Name: name, Spec: spec})
			return id, spec.Validate()
		}},
		Sets: profile.Shelf[ruleset.Spec]{Items: s.sets, Add: func(name string, spec ruleset.Spec) (string, error) {
			spec.Name = name
			id := strconv.Itoa(len(s.sets))
			s.sets = append(s.sets, profile.Item[ruleset.Spec]{ID: id, Name: name, Spec: spec})
			return id, spec.Validate()
		}},
	}
}

func (s *shelves) nodes(c *profile.Config) map[string][]node.Node {
	out := map[string][]node.Node{}
	for _, p := range c.ProxyProviders {
		if id, ok := p.Library(); ok {
			i, _ := strconv.Atoi(id)
			own, _ := s.sources[i].Spec.Local()
			out[p.Name] = own.Nodes
		}
	}
	return out
}

func (s *shelves) supply() profile.Sources {
	src := sources(geoBase)
	src.RuleSet = func(p profile.RuleProvider) (*ruleset.Set, error) {
		if id, ok := p.Library(); ok {
			i, _ := strconv.Atoi(id)
			return s.sets[i].Spec.Local(), nil
		}
		// It counts for what the library makes of it.
		spec := ruleset.Spec{Kind: ruleset.Manual, Text: strings.Join(p.Payload, "\n")}
		spec.Clean()
		return spec.Local(), nil
	}
	return src
}

// muddler makes odd profiles of those in the case files.
type muddler struct {
	texts []string
	words []string
}

func newMuddler(t *testing.T) *muddler {
	t.Helper()
	m := &muddler{}
	for _, file := range []string{"sing-box.txt", "dae.txt", "mihomo.txt"} {
		for _, c := range readCaseFile(t, file) {
			m.texts = append(m.texts, completed(c.input))
		}
	}
	// All the words Mio knows are in its code.
	literal := regexp.MustCompile(`"([a-z$][a-z0-9_-]{1,30})["+!:.]`)
	for _, pattern := range []string{"*.go", "../profile/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, found := range literal.FindAllSubmatch(code, -1) {
				if word := string(found[1]); !slices.Contains(m.words, word) {
					m.words = append(m.words, word)
				}
			}
		}
	}
	slices.Sort(m.words)
	return m
}

func (m *muddler) muddled(r *rand.Rand) string {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(m.texts[r.IntN(len(m.texts))]), &doc); err != nil {
		panic(err)
	}
	root := doc.Content[0]
	for range 1 + r.IntN(4) {
		var all []*yaml.Node
		var walk func(n *yaml.Node)
		walk = func(n *yaml.Node) {
			all = append(all, n)
			for _, child := range n.Content {
				walk(child)
			}
		}
		walk(root)
		var parents []*yaml.Node
		for _, n := range all {
			if len(n.Content) > 0 {
				parents = append(parents, n)
			}
		}
		if len(parents) == 0 {
			break
		}
		in := parents[r.IntN(len(parents))]
		if r.IntN(3) == 0 {
			in = root
		}
		step := 1
		if in.Kind == yaml.MappingNode {
			step = 2
		}
		i := 0
		if len(in.Content) > 0 {
			i = r.IntN(len(in.Content)/step) * step
		}
		// Copies, for nothing to contain itself.
		other := tree.Clone(all[r.IntN(len(all))])
		value := func() *yaml.Node {
			if r.IntN(3) == 0 {
				return other
			}
			return m.odd(r, 3)
		}
		switch what := r.IntN(5); {
		case what == 0 && len(in.Content) > 0:
			in.Content = slices.Delete(in.Content, i, i+step)
		case what == 1 && len(in.Content) > 0:
			in.Content[i+step-1] = value()
		case what == 2 && len(in.Content) > 0:
			in.Content[i+step-1] = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{in.Content[i+step-1], value()}}
		case step == 2:
			in.Content = append(in.Content, m.key(r), value())
		default:
			in.Content = append(in.Content, value())
		}
	}
	out, err := yaml.Marshal(root)
	if err != nil {
		panic(err)
	}
	return string(out)
}

// key is one of the words, maybe with a sign.
func (m *muddler) key(r *rand.Rand) *yaml.Node {
	word := m.words[r.IntN(len(m.words))]
	switch r.IntN(12) {
	case 0:
		word = "+" + word
	case 1:
		word += "+"
	case 2:
		word += "!"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: word}
}

func (m *muddler) odd(r *rand.Rand, depth int) *yaml.Node {
	kind := r.IntN(6)
	if depth == 0 {
		kind = 0
	}
	switch kind {
	case 1, 2:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for range r.IntN(4) {
			n.Content = append(n.Content, m.key(r), m.odd(r, depth-1))
		}
		return n
	case 3:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for range r.IntN(4) {
			n.Content = append(n.Content, m.odd(r, depth-1))
		}
		return n
	}
	values := []string{"", "null", "true", "false", "0", "-1", "1.5", "99999999999999999999", "G", "A", "B", "DIRECT", "REJECT", "PASS", "GLOBAL",
		"a.test", "1.1.1.1", "1.1.1.1:53", "10.0.0.0/8", "::1", "https://a.test/x", "tls://a.test#G", "geosite:cn", "rule-set:x", "system", "dhcp://en0",
		"ts://A", "et://B#G", "ss://YWVzLTEyOC1nY206cA@a.test:443#C", "trojan://p@b.test:443",
		"DOMAIN,a.test,G", "MATCH,G", "RULE-SET,x,G", "AND,((DOMAIN,a),(NETWORK,udp)),B", "5m", "udp", "mixed", "2024-01-01", "🇭🇰", ",", ":", "#", "/"}
	n := &yaml.Node{Kind: yaml.ScalarNode, Value: values[r.IntN(len(values))]}
	if r.IntN(3) == 0 {
		n = m.key(r)
	}
	return n
}
