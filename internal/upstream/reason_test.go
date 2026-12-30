package upstream

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/download"
)

// closedPort is an address nobody listens on: a port that was free a moment
// ago may be another test's by now, but this one is for a service of the past.
const closedPort = "127.0.0.1:1"

// What a download fails with is said in words, without the address.
func TestReasons(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/again":
			http.Redirect(w, r, "/again", http.StatusFound)
		case "/gone":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
		default:
			status, _ := strconv.Atoi(r.URL.Path[1:])
			w.WriteHeader(status)
		}
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.NotFoundHandler())
	defer secure.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()

	f := newFetcher(t)
	const dead = "http://" + closedPort
	for _, c := range []struct{ url, proxy, want string }{
		{dead + "/x?token=secret", "", "无法连接：连接被拒绝，可尝试设置下载代理"},
		{plain.URL + "/again?token=secret", "", "无法连接：重定向次数过多"},
		{plain.URL + "/gone?token=secret", "", "无法连接：连接被中断，可尝试设置下载代理"},
		{plain.URL + "/401?token=secret", "", "服务器返回 HTTP 401，链接可能已失效"},
		{plain.URL + "/403?token=secret", "", "服务器返回 HTTP 403，请检查链接或设置下载代理"},
		{plain.URL + "/418?token=secret", "", "服务器返回 HTTP 418"},
		{plain.URL + "/503?token=secret", "", "服务器返回 HTTP 503，服务暂时不可用"},
		{strings.Replace(plain.URL, "http:", "https:", 1) + "/x?token=secret", "", "无法连接：服务器未使用 HTTPS，请检查地址是否应以 http:// 开头"},
		{secure.URL + "/x?token=secret", "", "无法连接：证书不受信任"},
		{"http://sub.invalid/x?token=secret", dead, "无法连接代理：连接被拒绝"},
		{"https://sub.invalid/x?token=secret", dead, "无法连接代理：连接被拒绝"},
		{"https://sub.invalid/x?token=secret", strings.Replace(dead, "http:", "socks5:", 1), "无法连接代理：连接被拒绝"},
		{"https://sub.invalid/x?token=secret", proxy.URL, "通过代理无法连接：代理需要用户名和密码"},
	} {
		_, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: c.url, Proxy: c.proxy})
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %s", c.url, err, c.want)
		}
	}

	// Only the sources of nodes can have a proxy, and they have one at most.
	for _, req := range []download.Request{{Kind: download.Rules, URL: plain.URL + "/403"}, {Kind: download.Nodes, URL: plain.URL + "/403", Proxy: plain.URL}} {
		if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != "服务器返回 HTTP 403，请检查链接" {
			t.Errorf("%s: %v", req.Kind, err)
		}
	}
	if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Rules, URL: dead}); err == nil || err.Error() != "无法连接：连接被拒绝" {
		t.Errorf("a rule set: %v", err)
	}

	// One the environment names is not to be mistaken for the server.
	named := func(proxy string) *http.Client {
		u, _ := url.Parse(proxy)
		return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	}
	for proxy, want := range map[string]string{
		dead:      "无法连接环境变量指定的代理：连接被拒绝",
		proxy.URL: "通过环境变量指定的代理无法连接：代理需要用户名和密码",
	} {
		f = New(t.Context(), f.store, named(proxy))
		if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: "https://sub.invalid/x?token=secret"}); err == nil || err.Error() != want {
			t.Errorf("%v, want %s", err, want)
		}
	}

	failed := func(err error) error {
		return &url.Error{Op: "Get", URL: "https://a.test/?token=secret", Err: err}
	}
	for want, err := range map[string]error{
		"域名不存在":                        failed(&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "a.test", IsNotFound: true}}),
		"域名解析失败":                       failed(&net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", Name: "a.test"}}),
		"TLS 握手失败":                     failed(fmt.Errorf("remote error: %w", tls.AlertError(40))),
		"something new":                failed(errors.New("net/http: something new")),
		strings.Repeat("长", 100) + "…": failed(errors.New(strings.Repeat("长", 101))),
	} {
		if got := reason(err); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}
