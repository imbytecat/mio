package clientinfo

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		ua   string
		want Info
	}{
		{"", Info{Type: "unknown"}},
		{"random unstructured text", Info{Type: "unknown"}},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36", Info{Name: "Chrome", Version: "140", OS: "Windows", Type: "desktop"}},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:144.0) Gecko/20100101 Firefox/144.0", Info{Name: "Firefox", Version: "144.0", OS: "Linux", Type: "desktop"}},
		{"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 Chrome/140.0.0.0 Mobile Safari/537.36", Info{Name: "Chrome", Version: "140", OS: "Android", Type: "mobile"}},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1", Info{Name: "Safari", Version: "18.0", OS: "iOS", Type: "mobile"}},
		{"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1", Info{Name: "Safari", Version: "17.0", OS: "iOS", Type: "tablet"}},
		{"clash-verge/v2.0", Info{Name: "clash-verge", Version: "2.0", Type: "unknown"}},
		{"Mihomo/1.19.35", Info{Name: "Mihomo", Version: "1.19.35", Type: "unknown"}},
		{"Surge/3590 CFNetwork/3826.500.131 Darwin/24.5.0", Info{Name: "Surge", Version: "3590", Type: "unknown"}},
	} {
		if got := Parse(tc.ua); got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.ua, got, tc.want)
		}
	}
}

func TestClean(t *testing.T) {
	for _, limit := range []int{0, 1, 2, 3, VisitLimit, SessionLimit} {
		got := Clean(strings.Repeat("测", SessionLimit), limit)
		if !utf8.ValidString(got) || len(got) > limit || len(got) != limit-limit%3 {
			t.Errorf("limit %d: got length %d", limit, len(got))
		}
	}
	if got := Clean(" A\tB\nC\u202eD\r ", VisitLimit); got != "A B C D" {
		t.Errorf("control characters: %q", got)
	}
	if got := Clean("a\xffb", VisitLimit); !utf8.ValidString(got) {
		t.Errorf("invalid UTF-8 in %q", got)
	}
}

func TestUnknownAndLegacy(t *testing.T) {
	if got := Parse("private-string-without-a-product").Label("未知浏览器"); got != "未知浏览器" {
		t.Error(got)
	}
	if got := Legacy("Chrome · Windows"); got != (Info{Name: "Chrome", OS: "Windows", Type: "desktop"}) {
		t.Error(got)
	}
	if got := Legacy("Safari · iOS").Label("未知浏览器"); got != "Safari · iOS" {
		t.Error(got)
	}
	if got := Legacy("opaque text").Label("未知浏览器"); got != "未知浏览器" {
		t.Error(got)
	}
}
