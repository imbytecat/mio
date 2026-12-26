package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The file of cases says what becomes of single settings on devices. A case
// has a title behind "=== ", a part of a profile, and behind "--- " the parts
// of the file to look at with what devices get there, or "problems" for what
// Mio says about the profile. -update fills these in.

func TestCases(t *testing.T) {
	head, cases := readCases(t)
	for _, c := range cases {
		t.Run(c.title, func(t *testing.T) {
			all, src := settled(t, completed(c.input))
			out, err := all.Write(src)
			if err != nil {
				t.Fatal(err)
			}
			for i, p := range c.parts {
				got := ""
				if p[0] == "problems" {
					for _, d := range all.Check(src) {
						got += fmt.Sprintf("%s %v %s\n", d.Level, d.Path, d.Message)
					}
				} else {
					got = partOf(t, parsed(t, string(out)), p[0])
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
	golden(t, "cases.txt", b.String())
}

type testCase struct {
	title, input string
	// parts are the parts to look at with what they have to be.
	parts [][2]string
}

// readCases reads the cases, and what the file says ahead of them.
func readCases(t *testing.T) (head string, cases []testCase) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", "cases.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for i, part := range strings.Split("\n"+string(text), "\n=== ") {
		if i == 0 {
			head = strings.TrimPrefix(part, "\n") + "\n"
			continue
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
	return head, cases
}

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

// partOf is a part of a file on one line, a list of mappings on one for each
// of them.
func partOf(t *testing.T, root *yaml.Node, path string) string {
	t.Helper()
	n := root
	for key := range strings.SplitSeq(path, ".") {
		if n = tree.Lookup(n, key); n == nil {
			return "nothing"
		}
	}
	lines := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode && n.Content[0].Kind != yaml.ScalarNode {
		lines = n.Content
	}
	out := ""
	for _, line := range lines {
		text, err := yaml.Marshal(onOneLine(line))
		if err != nil {
			t.Fatal(err)
		}
		out += string(text)
	}
	return out
}

func onOneLine(n *yaml.Node) *yaml.Node {
	out := *n
	out.Style, out.Content = n.Style|yaml.FlowStyle, nil
	for _, child := range n.Content {
		out.Content = append(out.Content, onOneLine(child))
	}
	return &out
}
