package jsonc

import "testing"

func TestBody(t *testing.T) {
	for text, want := range map[string]string{
		"\n# {a}\n// [b]\n/* c\n{ */ /**/ {\"d\": 1} # e": "{\"d\": 1} # e",
		"a.com # {b}": "a.com # {b}",
		"# {a}":       "",
		"/* a":        "/* a",
		"":            "",
	} {
		if got := string(Body([]byte(text))); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestStrict(t *testing.T) {
	for text, want := range map[string]string{
		`{"a": [1, 2]}`:                         `{"a": [1, 2]}`,
		"// mine\n# too\n/* a\n{ */ {\"a\": 1}": " \n \n  {\"a\": 1}",
		"{\"a\": 1, # one\n}":                   "{\"a\": 1}",
		"{\"a\": [1, 2,\n\t], }":                "{\"a\": [1, 2]}",
		`["// a", "b, ]", "\" # c", ]`:          `["// a", "b, ]", "\" # c"]`,
		// Texts that only look like it.
		"":                       "",
		"# a list\n// of\na.com": "",
		"payload: [a]":           "",
		"[SS] HK = ss, a.com":    "",
		"{a: 1}":                 "",
		`{"a": 1`:                "",
		"1":                      "",
	} {
		if got := string(Strict([]byte(text))); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
