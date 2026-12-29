package ident

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// cases are those the panel goes by as well.
func cases(t *testing.T) (c struct {
	IDs, Others         []string
	Texts, Sites, Files map[string]string
}) {
	t.Helper()
	text, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheck(t *testing.T) {
	c := cases(t)
	for _, s := range c.IDs {
		if err := Check(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range c.Others {
		if Check(s) == nil {
			t.Errorf("%q can be an ID", s)
		}
	}
}

func TestNew(t *testing.T) {
	c := cases(t)
	of := func(taken []string, wanted string, texts ...string) string {
		t.Helper()
		id := New(func(s string) bool { return slices.Contains(taken, s) }, wanted, texts...)
		if err := Check(id); err != nil || slices.Contains(taken, id) {
			t.Errorf("%q of %q: %v", id, texts, err)
		}
		return id
	}
	check := func(text, says, want string) {
		t.Helper()
		if got := of(nil, "", says, "other"); got != cmp.Or(want, "other") {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	for text, want := range c.Texts {
		check(text, text, want)
	}
	for address, want := range c.Sites {
		check(address, Site(address), want)
	}
	for address, want := range c.Files {
		check(address, File(address), want)
	}

	long := strings.Repeat("a", 64)
	for _, c := range []struct{ got, want string }{
		{of(nil, "chinaQuic", "其他"), "chinaQuic"},
		{of(nil, "GitHub 加速", "其他"), "github"},
		{of(nil, "机场", "机场", "example", "sub"), "example"},
		{of([]string{"hk"}, "hk"), "hk-2"},
		{of([]string{"hk", "hk-2", "sub"}, "", "HK", "sub"), "hk-3"},
		{of([]string{long}, long), long[:62] + "-2"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
