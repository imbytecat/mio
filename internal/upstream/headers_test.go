package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/download"
)

func TestTitles(t *testing.T) {
	for _, c := range []struct{ title, file, want string }{
		{"示例服务", "attachment; filename=clash.yaml", "示例服务"},
		{"base64:56S65L6L5pyN5Yqh", "", "示例服务"},
		{"base64:YWI=", "", "ab"},
		{"base64:???", "attachment; filename=example.yaml", "example"},
		{"", "attachment;filename*=UTF-8''%E7%A4%BA%E4%BE%8B%E6%9C%8D%E5%8A%A1", "示例服务"},
		{"", `attachment; filename="示例 服务.yml"`, "示例 服务"},
		{"", "attachment", ""},
		{"", "", ""},
		{"a\tb", "", "a b"},
		{strings.Repeat("长", 99), "", strings.Repeat("长", maxTitle/len("长"))},
	} {
		h := http.Header{}
		if c.title != "" {
			h.Set("Profile-Title", c.title)
		}
		if c.file != "" {
			h.Set("Content-Disposition", c.file)
		}
		if got := titleOf(h); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.title, c.file, got, c.want)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Profile-Title", r.URL.Path[1:])
		w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	one := download.Request{Kind: download.Nodes, URL: srv.URL + "/one"}
	if got := f.Title(one); got != "" {
		t.Errorf("before the download: %q", got)
	}
	if _, err := f.Fetch(t.Context(), one); err != nil {
		t.Fatal(err)
	}
	if got := f.Title(one); got != "one" {
		t.Errorf("after the download: %q", got)
	}
}

func TestUsage(t *testing.T) {
	for said, want := range map[string]string{
		"":  "",
		"x": "",
		"upload=1; download=2; total=3; expire=4": "upload=1; download=2; total=3; expire=4",
		"Total=1.5e+10;expire=;upload=-1":         "total=15000000000",
		"total=3; expire=NaN; url=http://a.test":  "total=3",
	} {
		if got := usageOf(http.Header{"Subscription-Userinfo": {said}}); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
}
