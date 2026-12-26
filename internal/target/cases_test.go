package target

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The case files say what becomes of single settings. A case has a title
// behind "=== ", a part of a profile, and behind "--- " the parts of the file
// to look at with what a target writes there, or "notes" for what it says
// about the profile. -update fills these in.

func TestSingBoxCases(t *testing.T) { testCases(t, SingBox, "sing-box.txt", jsonPart) }
func TestDaeCases(t *testing.T)     { testCases(t, Dae, "dae.txt", daePart) }
func TestMihomoCases(t *testing.T)  { testCases(t, Mihomo, "mihomo.txt", jsonPart) }

// completed adds what a profile cannot do without to the settings of a case.
func completed(text string) string {
	for _, part := range []struct{ key, value string }{
		{"proxies", `
  - {name: A, type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: pw, udp: true}
  - {name: B, type: ss, server: b.example.com, port: 8388, cipher: aes-128-gcm, password: pw, udp: true}`},
		{"proxy-groups", " [{name: G, type: select, proxies: [A, B]}]"},
		{"rules", ` ["MATCH,G"]`},
	} {
		if !strings.Contains("\n"+text, "\n"+part.key+":") {
			text += part.key + ":" + part.value + "\n"
		}
	}
	return text
}

// testCase is a case of a case file.
type testCase struct {
	title, input string
	// parts are the parts to look at with what they have to be.
	parts [][2]string
}

func readCaseFile(t *testing.T, file string) []testCase {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var cases []testCase
	for i, part := range strings.Split("\n"+string(text), "\n=== ") {
		if i == 0 {
			continue // what the file is about
		}
		title, body, _ := strings.Cut(part, "\n")
		pieces := strings.Split("\n"+body, "\n--- ")
		c := testCase{title: title}
		if pieces[0] != "" {
			c.input = pieces[0][1:] + "\n"
		}
		for _, piece := range pieces[1:] {
			path, want, _ := strings.Cut(piece, "\n")
			c.parts = append(c.parts, [2]string{path, strings.TrimSpace(want)})
		}
		cases = append(cases, c)
	}
	return cases
}

func testCases(t *testing.T, target *Target, file string, part func(t *testing.T, out, path string) string) {
	cases := readCaseFile(t, file)
	for _, c := range cases {
		t.Run(c.title, func(t *testing.T) {
			out, notes := render(t, target, completed(c.input))
			for i, p := range c.parts {
				got := listed(notes)
				if p[0] != "notes" {
					got = part(t, out, p[0])
				}
				if got = strings.TrimSpace(got); got != p[1] && !*update {
					t.Errorf("%s:\n%s\nwant\n%s", p[0], got, p[1])
				}
				c.parts[i][1] = got
			}
		})
	}
	if !*update {
		return
	}
	text, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(text), "=== ")
	var b strings.Builder
	b.WriteString(head)
	for i, c := range cases {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "=== %s\n%s", c.title, c.input)
		for _, p := range c.parts {
			fmt.Fprintf(&b, "--- %s\n%s\n", p[0], p[1])
		}
	}
	golden(t, file, b.String())
}

// jsonPart is a part of a JSON or YAML file. A list of objects takes a line
// for each of them.
func jsonPart(t *testing.T, out, path string) string {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	n := doc.Content[0]
	for key := range strings.SplitSeq(path, ".") {
		if n != nil && n.Kind == yaml.SequenceNode {
			if i := named(n, nameKey(n), key); i >= 0 {
				n = n.Content[i]
				continue
			}
			n = nil
		}
		n = tree.Lookup(n, key)
	}
	if n == nil {
		return "nothing"
	}
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 || n.Content[0].Kind == yaml.ScalarNode {
		return compact(t, n)
	}
	lines := make([]string, len(n.Content))
	for i, item := range n.Content {
		lines[i] = compact(t, item)
	}
	return strings.Join(lines, "\n")
}

// compact is JSON on one line.
func compact(t testing.TB, n *yaml.Node) string {
	t.Helper()
	step, open, closing := 1, "[", "]"
	switch n.Kind {
	case yaml.MappingNode:
		step, open, closing = 2, "{", "}"
	case yaml.ScalarNode:
		out, err := encodeJSON(n)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	var parts []string
	for i := 0; i < len(n.Content); i += step {
		part := compact(t, n.Content[i+step-1])
		if step == 2 {
			part = compact(t, n.Content[i]) + ": " + part
		}
		parts = append(parts, part)
	}
	return open + strings.Join(parts, ", ") + closing
}

// daePart is what a block of a dae file has in it, such as "dns.upstream".
func daePart(t *testing.T, out, path string) string {
	t.Helper()
	for key := range strings.SplitSeq(path, ".") {
		_, rest, ok := strings.Cut("\n"+out, "\n"+key+" {\n")
		if !ok {
			return "nothing"
		}
		block, _, _ := strings.Cut("\n"+rest, "\n}")
		out = strings.ReplaceAll(strings.TrimPrefix(block, "\n"), "\n    ", "\n")
		out = strings.TrimPrefix(out, "    ") + "\n"
	}
	return out
}

// Every case is a file its kernel takes.
func TestCasesInSingBox(t *testing.T) { readCases(t, SingBox, "sing-box.txt") }
func TestCasesInDae(t *testing.T)     { readCases(t, Dae, "dae.txt") }
func TestCasesInMihomo(t *testing.T)  { readCases(t, Mihomo, "mihomo.txt") }

func readCases(t *testing.T, target *Target, file string) {
	r := newReader(t, target)
	for _, c := range readCaseFile(t, file) {
		if err := r.check(t, completed(c.input)); err != nil {
			t.Errorf("%s: %v", c.title, err)
		}
	}
}
