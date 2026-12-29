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
	manual := Spec{Key: " lan ", Name: " 局域网 ", Kind: Manual, URL: "https://x.test", Interval: 60,
		Text: "\r\n# 内网  \r\nIP-CIDR,10.0.0.0/8\t\r\n\r\n"}
	manual.Clean()
	if manual.Key != "lan" || manual.Name != "局域网" || manual.URL != "" || manual.Interval != 0 || manual.Text != "# 内网\nIP-CIDR,10.0.0.0/8" {
		t.Errorf("manual: %+v", manual)
	}
	remote := Spec{Key: "ads", Name: "广告, 跟踪", Kind: Remote, URL: " https://x.test/a.txt ", Text: "a.com"}
	remote.Clean()
	if remote.URL != "https://x.test/a.txt" || remote.Text != "" || remote.MaxAge() != DefaultInterval {
		t.Errorf("remote: %+v", remote)
	}
	pasted := Spec{Key: "media", Name: "流媒体", Kind: Manual, Text: "payload:\r\n  # 视频\r\n  - '+.a.com'\r\n  - DOMAIN,b.com\r\n"}
	pasted.Clean()
	if pasted.Text != "# 视频\n+.a.com\nDOMAIN,b.com" {
		t.Errorf("pasted: %+v", pasted)
	}
	for _, s := range []Spec{manual, remote, pasted} {
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", s.Name, err)
		}
	}
	for want, s := range map[string]Spec{
		"请填写名称":              {Kind: Manual, Text: "a.com"},
		"名称不能超过 64 个字符":      {Name: strings.Repeat("集", 65), Kind: Manual, Text: "a.com"},
		"http:// 或 https://": {Name: "x", Kind: Remote, URL: "ftp://x.test"},
		"负数":                 {Name: "x", Kind: Remote, URL: "https://x.test", Interval: -1},
		"至少添加一条规则":           {Name: "x", Kind: Manual},
		"没有可以使用的规则：":         {Name: "x", Kind: Manual, Text: "USER-AGENT,x"},
		"只能是远程或自定义":          {Name: "x", Kind: "file"},
	} {
		s.Key = "x"
		if err := s.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", s, err, want)
		}
	}
	for key, want := range map[string]string{"": "请填写 ID", "a,b": "ID 只能使用"} {
		manual.Key = key
		if err := manual.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ID %q: %v, want %q", key, err, want)
		}
	}
}

// What comes back in place of a list does not replace the one from before.
func TestDownloadsAreLists(t *testing.T) {
	check := Spec{Kind: Remote, URL: "https://x.test/a.txt"}.Check
	for _, good := range []string{"a.com\n", "payload:\n  - '+.a.com'\n", `{"version": 1, "rules": [{"domain": ["a.com"]}]}`, "404: Not Found\na.com\n"} {
		if err := check([]byte(good)); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for junk, want := range map[string]string{
		"<!doctype html><title>502</title>": "网页",
		"# nothing yet\n":                   "内容只有注释",
		`{"error": "not found"}`:            "payload",
		"404: Not Found":                    "没有可以使用的规则：",
		"USER-AGENT,x\n":                    "没有可以使用的规则：不支持按 User-Agent 匹配",
		"payload: []":                       "payload",
		`{"rules": [{"domain": []}]}`:       "规则是空的",
	} {
		if err := check([]byte(junk)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", junk, err, want)
		}
	}
}

func TestSame(t *testing.T) {
	a := Spec{Name: "a", Kind: Manual, Text: "# 一\na.com\n\nb.com"}
	b := Spec{Name: "b", Kind: Manual, Text: "a.com\n# 二\n b.com"}
	if !a.Same(b) {
		t.Error("comments and names made lists differ")
	}
	if a.Same(Spec{Kind: Manual, Text: "b.com\na.com"}) {
		t.Error("order did not")
	}
	r := Spec{Kind: Remote, URL: "https://x.test/a.txt"}
	if !r.Same(Spec{Name: "x", Kind: Remote, URL: r.URL}) || r.Same(Spec{Kind: Remote, URL: r.URL + "?2"}) {
		t.Error("remote lists")
	}
}

func TestChange(t *testing.T) {
	const text = "# 公司\nDOMAIN,a.test\n\n10.0.0.0/8 # 内网\n+.b.test"
	for name, tc := range map[string]struct {
		text          string
		without, with []string
		want          string
	}{
		"nothing":             {text: text, want: text},
		"the first of a list": {with: []string{"DOMAIN,a.test"}, want: "DOMAIN,a.test"},
		"at the end":          {text: text, with: []string{"DOMAIN,c.test"}, want: text + "\nDOMAIN,c.test"},
		"what it has already": {text: text, with: []string{"DOMAIN-SUFFIX,b.test", "a.test"}, want: text},
		"twice the same":      {text: "DOMAIN,a.test", with: []string{"+.c.test", "DOMAIN-SUFFIX,c.test"}, want: "DOMAIN,a.test\n+.c.test"},
		"written differently": {text: text, without: []string{"IP-CIDR,10.0.0.0/8", "DOMAIN-SUFFIX,b.test"}, want: "# 公司\nDOMAIN,a.test"},
		"in its place":        {text: "DOMAIN,a.test\nDOMAIN,b.test", without: []string{"DOMAIN,a.test"}, with: []string{"DOMAIN,a.test"}, want: "DOMAIN,b.test\nDOMAIN,a.test"},
		"a pasted file":       {text: "DOMAIN,a.test", with: []string{"payload:\n  - DOMAIN,c.test\n  - DOMAIN,d.test"}, want: "DOMAIN,a.test\nDOMAIN,c.test\nDOMAIN,d.test"},
	} {
		if got, err := Change(tc.text, tc.without, tc.with); err != nil || got != tc.want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
	for want, tc := range map[string][2][]string{
		"规则集中没有“DOMAIN,b.test”":                 {{"DOMAIN,b.test"}, nil},
		"无法加入“USER-AGENT,x”：不支持按 User-Agent 匹配": {nil, {"USER-AGENT,x"}},
	} {
		if _, err := Change(text, tc[0], tc[1]); err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}
