package target

import (
	"encoding/json"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// parsed is a text as a tree.
func parsed(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return doc.Content[0]
}

func TestOverlay(t *testing.T) {
	const (
		tags  = `{in: [{tag: a, port: 1}, {tag: b, port: 2}]}`
		names = `{groups: [{name: a, list: [1, 2]}, {name: b}]}`
	)
	for _, c := range []struct{ name, base, over, want string }{
		{"mappings merge", `{a: 1, b: {c: 1, d: 2}}`, `{b: {d: 3, e: 4}, f: {g: 5}}`, `{a: 1, b: {c: 1, d: 3, e: 4}, f: {g: 5}}`},
		{"nothing there", `{a: 1}`, `{}`, `{a: 1}`},
		{"null takes away", `{a: 1, b: {c: 1}, d: 2}`, `{a: null, b: ~, e: null}`, `{d: 2}`},
		{"null deeper down", `{a: {b: 1, c: 2}}`, `{a: {b: null}}`, `{a: {c: 2}}`},
		{"null where nothing is", `{}`, `{a: {b: null, c: 1}, d: null}`, `{a: {c: 1}}`},
		{"empty text is a value", `{a: 1}`, `{a: ""}`, `{a: ""}`},
		{"any value for another", `{a: 1, b: {c: 1}, d: [1]}`, `{a: {x: 1}, b: 2, d: 3}`, `{a: {x: 1}, b: 2, d: 3}`},
		{"plain lists are replaced", `{a: [1, 2], b: [{c: 1}]}`, `{a: [3], b: [{c: 2}]}`, `{a: [3], b: [{c: 2}]}`},
		{"a list for a mapping", `{a: {b: 1}}`, `{a: [1]}`, `{a: [1]}`},

		{"entries by tag", tags, `{in: [{tag: b, port: 3, x: 1}, {tag: c, port: 4}]}`, `{in: [{tag: a, port: 1}, {tag: b, port: 3, x: 1}, {tag: c, port: 4}]}`},
		{"entries by name", names, `{groups: [{name: a, list: null, x: 1}]}`, `{groups: [{name: a, x: 1}, {name: b}]}`},
		{"a tag goes before a name", `{a: [{tag: t, name: n}]}`, `{a: [{tag: t, name: m}]}`, `{a: [{tag: t, name: m}]}`},
		{"entries without a name", tags, `{in: [{port: 5}, {tag: a, port: 3}, {name: a}]}`, `{in: [{tag: a, port: 3}, {tag: b, port: 2}, {port: 5}, {name: a}]}`},
		{"a plain list over entries", tags, `{in: [a, {tag: b}]}`, `{in: [a, {tag: b}]}`},
		{"a mapping over entries", tags, `{in: {b: {port: 3}, a: null, gone: {port: 4}}}`, `{in: [{tag: b, port: 3}]}`},
		{"entries that lose their name", tags, `{in: {a: {tag: null}, b: {port: 3}}}`, `{in: [{port: 1}, {tag: b, port: 3}]}`},
		{"a mapping over no entries", `{in: []}`, `{in: {a: {port: 1}}}`, `{in: []}`},
		{"a mapping over a plain list", `{in: [1]}`, `{in: {a: 1, b: 2}}`, `{in: {a: 1, b: 2}}`},
		{"a mapping over an empty list", `{in: []}`, `{in: {a: 1}}`, `{in: []}`},
		{"a mapping in the place of a list", `{in: [1]}`, `{in!: {a: 1}}`, `{in: {a: 1}}`},
		{"another type of group", `{in: [{tag: a, type: urltest, url: x, interval: 1m}, {tag: b, type: selector, default: x}]}`,
			`{in: {a: {type: selector}, b: {type: urltest, interval: 5m}}}`,
			`{in: [{tag: a, type: selector}, {tag: b, type: urltest, interval: 5m}]}`},
		{"signs in entries", names, `{groups: {a: {+list: [0], x+: 1}}}`, `{groups: [{name: a, list: [0, 1, 2], x: [1]}, {name: b}]}`},

		{"in front and behind", `{a: [2], b: [1], c: {d: [2]}}`, `{+a: [0, 1], b+: [2, 3], c: {d+: [3], +d: [1]}}`, `{a: [0, 1, 2], b: [1, 2, 3], c: {d: [1, 2, 3]}}`},
		{"entries in front", tags, `{+in: [{tag: b, port: 0}, {tag: c}, {port: 3}]}`, `{in: [{tag: c}, {port: 3}, {tag: a, port: 1}, {tag: b, port: 0}]}`},
		{"entries behind", tags, `{in+: [{tag: c}, {tag: a, port: 0}]}`, `{in: [{tag: a, port: 0}, {tag: b, port: 2}, {tag: c}]}`},
		{"entries in the place of all", tags, `{in!: [{tag: a, x: 1}]}`, `{in: [{tag: a, x: 1}]}`},
		{"a mapping with a sign over entries", tags, `{+in: {b: {port: 3}}, in+: {a: null, gone: {port: 4}}}`, `{in: [{tag: b, port: 3}]}`},
		{"one value makes a list", `{a: 1, b: [1]}`, `{a+: 2, +b: 0}`, `{a: [1, 2], b: [0, 1]}`},
		{"in place of", `{a: {b: 1}, c: [{tag: x, y: 1}], d: 1}`, `{a!: {c: 2}, c!: [{tag: x}], d!: null}`, `{a: {c: 2}, c: [{tag: x}]}`},
		{"signs where nothing is", `{}`, `{+a: [1], b+: [2], c!: 3, d: {+e: [4], f: [{g+: [5]}]}}`, `{a: [1], b: [2], c: 3, d: {e: [4], f: [{g: [5]}]}}`},
		{"signs in what takes the place", `{a: {b: 1}}`, `{a!: {+c: [1], d: null}}`, `{a: {c: [1]}}`},
		{"signs only count on words", `{hosts: {"+.a.test": 1, "*!": 2}}`, `{hosts: {"+.a.test": 3, "+.b.test": 4, "*!": 5, "1+": 6, "+": 7, "": 8}}`,
			`{hosts: {"+.a.test": 3, "*!": 5, "+.b.test": 4, "1+": 6, "+": 7, "": 8}}`},
		{"signs between mappings", `{a: {b: 1}}`, `{+a: {c: 2}, a+: {b: 3}}`, `{a: {b: 3, c: 2}}`},
		{"signs count on any word", `{规则: [1]}`, `{规则+: [2]}`, `{规则: [1, 2]}`},
	} {
		base, over := parsed(t, c.base), parsed(t, c.over)
		shape{}.lay(base, over)
		if got, want := compact(t, base), compact(t, parsed(t, c.want)); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, want)
		}
	}
	// Without a section, or with one that is no mapping.
	base := parsed(t, tags)
	shape{}.lay(base, nil)
	shape{}.lay(base, parsed(t, `[1]`))
	if got, want := compact(t, base), compact(t, parsed(t, tags)); got != want {
		t.Errorf("no section: %s", got)
	}
}

// Some of what is generated only works in front of everything else, or behind
// it.
func TestOverlayAhead(t *testing.T) {
	base := parsed(t, `{rules: [1, 2, 3, 4]}`)
	rules := tree.Lookup(base, "rules").Content
	rules[0].Line, rules[1].Line, rules[3].Line = ahead, ahead, behind
	shape{}.lay(base, parsed(t, `{+rules: [a], rules+: [y]}`))
	shape{}.lay(base, parsed(t, `{+rules: [b], rules+: [z]}`))
	if got, want := compact(t, base), compact(t, parsed(t, `{rules: [1, 2, b, a, 3, y, z, 4]}`)); got != want {
		t.Errorf("%s, want %s", got, want)
	}
	shape{}.lay(base, parsed(t, `{rules!: [c]}`))
	if got, want := compact(t, base), compact(t, parsed(t, `{rules: [c]}`)); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The section is used again for the next file, so laying it over one must
// leave it as it is.
func TestOverlayLeavesSection(t *testing.T) {
	const text = `{list+: [1], new: {a: {b: 1}, +c: [2]}, in: [{tag: x, deep: {d: 1}}], gone: null}`
	section := parsed(t, text)
	for range 2 {
		base := parsed(t, `{list: [0], in: [{tag: y}]}`)
		shape{}.lay(base, section)
		shape{}.lay(base, parsed(t, `{new: {a: {b: 9}, c+: [9]}, in: {x: {deep: {d: 9}}}, list+: [9]}`))
		if got, want := compact(t, base), compact(t, parsed(t, `{list: [0, 1, 9], in: [{tag: y}, {tag: x, deep: {d: 9}}], new: {a: {b: 9}, c: [2, 9]}}`)); got != want {
			t.Errorf("%s\nwant\n%s", got, want)
		}
	}
	if got, want := compact(t, section), compact(t, parsed(t, text)); got != want {
		t.Errorf("the section is now\n%s\nnot\n%s", got, want)
	}
}

func TestEncodeJSON(t *testing.T) {
	out, err := encodeJSON(parsed(t, `
text: "quote \" slash \\ line\nreturn\r tab\t bell\a del\x7F ls\u2028 ps\u2029 zero\0"
emoji: 🇭🇰 香港
html: <a href='x'>&</a>
"key \"\u2028": 1
numbers: [1, -2, 0x10, 0o17, 0b11, 1_000, 1.5, 1e3, 1e-7, 12345678901234567890, 1.0]
words: [true, False, null, ~, yes, "true", "1", 2026-12-24, 012, 1.2.3]
nested: {empty: {}, none: [], deep: [{a: [1, 2]}, [b]]}
short: [a, b]
long: [aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa, bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb, cccccccccccccccccccccccccccccccccccccccc]
`))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
  "text": "quote \" slash \\ line\nreturn\r tab\t bell\u0007 del` + "\x7f" + ` ls  ps  zero\u0000",
  "emoji": "🇭🇰 香港",
  "html": "<a href='x'>&</a>",
  "key \" ": 1,
  "numbers": [1, -2, 16, 15, 3, 1000, 1.5, 1000, 0.0000001, 12345678901234567890, 1],
  "words": [true, false, null, null, "yes", "true", "1", "2026-12-24", 10, "1.2.3"],
  "nested": {
    "empty": {},
    "none": [],
    "deep": [
      {
        "a": [1, 2]
      },
      ["b"]
    ]
  },
  "short": ["a", "b"],
  "long": [
    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    "cccccccccccccccccccccccccccccccccccccccc"
  ]
}
`
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	// Go reads back what YAML says.
	var got struct{ Text, Emoji string }
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "quote \" slash \\ line\nreturn\r tab\t bell\a del\x7f ls\u2028 ps\u2029 zero\x00" || got.Emoji != "🇭🇰 香港" {
		t.Errorf("read back %+v", got)
	}

	for text, want := range map[string]string{
		"a: 1\nb: [.inf]": "第 2 行的「.inf」不是有限的数",
		"a: .nan":         "第 1 行的「.nan」不是有限的数",
		"[a]: 1":          "第 1 行：键只能是文本",
		"a: !!int x":      "第 1 行的「x」无法读取",
	} {
		if _, err := encodeJSON(parsed(t, text)); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", strings.TrimSpace(text), err, want)
		}
	}
}
