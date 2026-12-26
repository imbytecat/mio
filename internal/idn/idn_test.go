package idn

import "testing"

func TestASCII(t *testing.T) {
	for in, want := range map[string]string{
		"example.com": "example.com", "A_b.Example": "A_b.Example", "": "",
		"例子.中国": "xn--fsqu00a.xn--fiqs8s", "_a.例子.中国": "_a.xn--fsqu00a.xn--fiqs8s", "straße.de": "xn--strae-oqa.de", "☕.ws": "xn--53h.ws",
		// Patterns.
		"*.例子.中国": "*.xn--fsqu00a.xn--fiqs8s", "+.例子.中国": "+.xn--fsqu00a.xn--fiqs8s", ".例子.中国": ".xn--fsqu00a.xn--fiqs8s", "a?.例子": "a?.xn--fsqu00a",
		// As input methods, other apps and web pages have them.
		"example。com": "example.com", "ｅxample．com": "example.com", "例子。中国。": "xn--fsqu00a.xn--fiqs8s.", "１。１。１。１": "1.1.1.1",
		"u\u0308.com": "xn--tda.com", "exa\u200bmple.com": "example.com", "❤\ufe0f.ws": "xn--qei.ws",
		// No names.
		"a，b.com": "a，b.com", "a　b。com": "a　b。com", "https：//例子.com": "https：//例子.com", "例 子.com": "例 子.com", "例\u0080.com": "例\u0080.com",
	} {
		if got := ASCII(in); got != want {
			t.Errorf("ASCII(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNarrow(t *testing.T) {
	for in, want := range map[string]string{
		"DOMAIN，Example。com，ＨＫ": "DOMAIN,Example.com,HK", "１０．０．０．０／８": "10.0.0.0/8", "a.com　b.com": "a.com b.com", "例子、～": "例子、~", "a b": "a b",
	} {
		if got := Narrow(in); got != want {
			t.Errorf("Narrow(%q) = %q, want %q", in, got, want)
		}
	}
}
