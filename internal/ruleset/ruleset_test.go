package ruleset

import (
	"strings"
	"testing"
)

func TestIDOf(t *testing.T) {
	for url, want := range map[string]string{
		Ref("abc"):               "abc",
		"mio://rulesets/":        "",
		"mio://rulesets/a/b":     "",
		"mio://rulesets/a?x=1":   "",
		"mio://sources/abc":      "",
		"https://rules.test/abc": "",
	} {
		if id, ok := IDOf(url); id != want && ok || ok != (want != "") {
			t.Errorf("%s: %q %v", url, id, ok)
		}
	}
}

func TestCleanAndValidate(t *testing.T) {
	manual := Spec{Name: " 局域网 ", Kind: Manual, Behavior: "classical", URL: "https://x.test", Interval: 60,
		Text: "\r\n# 内网  \r\nIP-CIDR,10.0.0.0/8\t\r\n\r\n"}
	manual.Clean()
	if manual.Name != "局域网" || manual.URL != "" || manual.Interval != 0 || manual.Text != "# 内网\nIP-CIDR,10.0.0.0/8" {
		t.Errorf("manual: %+v", manual)
	}
	remote := Spec{Name: "广告", Kind: Remote, Behavior: "domain", URL: " https://x.test/a.txt ", Text: "a.com"}
	remote.Clean()
	if remote.URL != "https://x.test/a.txt" || remote.Text != "" || remote.MaxAge() != DefaultInterval {
		t.Errorf("remote: %+v", remote)
	}
	for _, s := range []Spec{manual, remote} {
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
	for want, s := range map[string]Spec{
		"请填写名称":         {Kind: Manual, Behavior: "domain", Text: "a.com"},
		"名称不能超过 64 个字符": {Name: strings.Repeat("集", 65), Kind: Manual, Behavior: "domain", Text: "a.com"},
		"英文逗号":          {Name: "a,b", Kind: Manual, Behavior: "domain", Text: "a.com"},
		"内容类型":          {Name: "x", Kind: Manual, Behavior: "rules", Text: "a.com"},
		"HTTP 或 HTTPS":  {Name: "x", Kind: Remote, Behavior: "domain", URL: "ftp://x.test"},
		"负数":            {Name: "x", Kind: Remote, Behavior: "domain", URL: "https://x.test", Interval: -1},
		"至少写一条规则":       {Name: "x", Kind: Manual, Behavior: "domain"},
		"只能下载或手写":       {Name: "x", Kind: "file", Behavior: "domain"},
	} {
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", s, err, want)
		}
	}
}

// What comes back in place of a list does not replace the one from before.
func TestDownloadsAreLists(t *testing.T) {
	check := Spec{Kind: Remote, URL: "https://x.test/a.txt"}.Request().Check
	for _, good := range []string{"a.com\n", "payload:\n  - '+.a.com'\n", `{"version": 1, "rules": [{"domain": ["a.com"]}]}`, "USER-AGENT,x\n", "404: Not Found\na.com\n"} {
		if err := check([]byte(good)); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for junk, want := range map[string]string{
		"<!doctype html><title>502</title>": "网页",
		"# nothing yet\n":                   "仅包含注释",
		`{"error": "not found"}`:            "payload",
		"404: Not Found":                    "没有可以识别的规则：",
		"payload: []":                       "payload",
		"payload: ['0.0.0.0\t#x']":          "仅包含注释",
		`{"rules": [{"domain": []}]}`:       "规则是空的",
	} {
		if err := check([]byte(junk)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", junk, err, want)
		}
	}
}

func TestSame(t *testing.T) {
	a := Spec{Name: "a", Kind: Manual, Behavior: "domain", Text: "# 一\na.com\n\nb.com"}
	b := Spec{Name: "b", Kind: Manual, Behavior: "domain", Text: "a.com\n# 二\n b.com"}
	if !a.Same(b) {
		t.Error("comments and names made lists differ")
	}
	if a.Same(Spec{Kind: Manual, Behavior: "classical", Text: a.Text}) {
		t.Error("behaviors did not")
	}
	if a.Same(Spec{Kind: Manual, Behavior: "domain", Text: "b.com\na.com"}) {
		t.Error("order did not")
	}
	r := Spec{Kind: Remote, Behavior: "domain", URL: "https://x.test/a.txt"}
	if !r.Same(Spec{Name: "x", Kind: Remote, Behavior: "domain", URL: r.URL}) || r.Same(Spec{Kind: Remote, Behavior: "domain", URL: r.URL + "?2"}) {
		t.Error("remote lists")
	}
}
