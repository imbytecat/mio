package upstream

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imbytecat/mio/internal/download"
)

// asks is a download by a script that does something between the braces of main.
func asks(does string, env ...string) download.Request {
	req := download.Request{Kind: download.Nodes, Script: "async function main(env) { " + does + " }", Env: map[string]string{}}
	for i := 0; i < len(env); i += 2 {
		req.Env[env[i]] = env[i+1]
	}
	return req
}

// A script signs in and gets its nodes. Whoever writes it sees what came of that.
func TestRuns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /login":
			body, _ := io.ReadAll(r.Body)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: string(body)})
			http.Redirect(w, r, "/welcome", http.StatusSeeOther)
		case "GET /welcome":
			io.WriteString(w, "welcome")
		case "GET /list":
			w.Header().Set("Subscription-Userinfo", "total=3")
			w.Header().Set("Profile-Title", "VPN")
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			fmt.Fprintf(z, "%s, %s, %s", r.Header.Get("User-Agent"), r.Header.Get("Accept-Encoding"), r.Header.Get("X-Token"))
			z.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := asks(`
		const site = env.site
		console.log(await (await fetch(site + '/login', { method: 'POST', body: 'secret' })).text())
		await fetch(site + '/nothing')
		const own = { 'X-Token': 'a', 'Accept-Encoding': 'br', 'User-Agent': 'mine' }
		console.log(await (await fetch(site + '/list', { headers: own })).text())
		return fetch(site + '/list')`, "site", srv.URL)
	if f.Ran(req) != nil {
		t.Error("it did something before it ran")
	}
	sn, err := f.Fetch(t.Context(), req)
	if err != nil || string(sn.Body) != userAgent+", gzip, " || sn.Info != "total=3" || f.Title(req) != "VPN" {
		t.Fatalf("%+v, %v", sn, err)
	}
	run := f.Ran(req)
	if run == nil || run.Err != nil || run.Console != "welcome\nmine, gzip, a\n" || !slices.Equal(run.Variables, []string{"site"}) {
		t.Fatalf("%+v", run)
	}
	var got []string
	for _, x := range run.Requests {
		got = append(got, fmt.Sprintf("%s %s: %d %s%q %v", x.Method, strings.TrimPrefix(x.URL, srv.URL), x.Status, x.Error, x.Body, x.Cut))
	}
	if want := []string{
		// A redirect is part of the request that led there.
		`POST /login: 200 "welcome" false`,
		`GET /nothing: 404 "404 page not found\n" false`,
		`GET /list: 200 "mine, gzip, a" false`,
		`GET /list: 200 "` + userAgent + `, gzip, " false`,
	}; !slices.Equal(got, want) {
		t.Errorf("requests:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The copy for an entry takes along what is known of it.
	own := req
	own.For = "vpn"
	f.Obtain(own, req, Forever)
	if f.Ran(own) != run || f.Load(own) == nil {
		t.Error("it is as if it had not run")
	}
	// There is an end to what is kept.
	for i := range maxRuns {
		f.Fetch(t.Context(), asks(fmt.Sprintf("return '%d'", i)))
	}
	if f.Ran(own) != nil || f.Ran(asks("return '0'")) == nil {
		t.Error("the latest runs are to be kept")
	}
}

// A script is rarely to blame for what it asks for in vain.
func TestWhoIsToBlame(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			io.WriteString(w, "{}")
		case "/late":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	f := newFetcher(t)
	none := errors.New("脚本未返回节点")
	for _, c := range []struct {
		does, want string
		script     bool
	}{
		{"return (await fetch(env.site + '/ok')).json()", "脚本未返回节点", true},
		{"return fetch(env.site + '/api?token=secret')", "服务器返回 HTTP 403（" + host + "）", false},
		{"return JSON.parse((await (await fetch(env.site + '/api')).text()) || '<li>')",
			"脚本第 1 行：SyntaxError: Unexpected token < in JSON at position 0（" + host + "：服务器返回 HTTP 403）", false},
		{"const r = await fetch(env.site + '/api'); throw new Error('登录失败：HTTP ' + r.status)", "脚本第 1 行：登录失败：HTTP 403", false},
		{"await fetch(env.site + '/api'); return (await fetch('http://" + closedPort + "/x?token=secret')).text()",
			"无法连接：连接被拒绝（" + closedPort + "）", false},
		{"try { await fetch('http://" + closedPort + "') } catch (cause) { throw new Error('登录失败', { cause }) }",
			"脚本第 1 行：登录失败（无法连接：连接被拒绝）", false},
		{"try { await fetch('http://" + closedPort + "') } catch {} return []", "脚本未返回节点（" + closedPort + "：无法连接：连接被拒绝）", false},
		{"fetch(env.site + '/late'); await fetch(env.site + '/ok'); return []", "脚本未返回节点（" + host + "：请求未完成）", false},
		{"nowhere()", "脚本第 1 行：ReferenceError: nowhere is not defined", true},
	} {
		req := asks(c.does, "site", srv.URL)
		req.Check = func([]byte) error { return &download.ScriptError{Text: none.Error()} }
		_, err := f.Fetch(t.Context(), req)
		if err == nil || err.Error() != c.want || errors.As(err, new(*download.Junk)) == c.script || !errors.As(err, new(*download.ScriptError)) {
			t.Errorf("%s:\n%v, want\n%s", c.does, err, c.want)
		}
		if run := f.Ran(req); run == nil || run.Err != err {
			t.Errorf("%s: %+v", c.does, run)
		}
	}
	// What the filters say of the nodes is not about the site.
	req := asks("await fetch(env.site + '/api'); return 'x'", "site", srv.URL)
	req.Check = func([]byte) error { return errors.New("2 个节点均被筛选条件排除") }
	if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != "2 个节点均被筛选条件排除" || f.Ran(req).Err != nil {
		t.Errorf("filters: %v, %+v", err, f.Ran(req))
	}
}

func TestLimitsOfRuns(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		io.WriteString(w, strings.Repeat("x", 1500<<10))
	}))
	defer srv.Close()
	f := newFetcher(t)

	req := asks("for (let i = 0; i < 5; i++) await fetch(env.site); return 'x'", "site", srv.URL)
	if _, err := f.Fetch(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, x := range f.Ran(req).Requests {
		kept = append(kept, fmt.Sprintf("%d %v", len(x.Body)>>10, x.Cut))
	}
	if want := []string{"1024 true", "1024 true", "1024 true", "1024 true", "0 true"}; !slices.Equal(kept, want) {
		t.Errorf("kept %v, want %v", kept, want)
	}

	asked.Store(0)
	req = asks("for (;;) await fetch(env.site); return 'x'", "site", srv.URL)
	want := "内容超过大小限制（" + strings.TrimPrefix(srv.URL, "http://") + "）"
	if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != want || asked.Load() != 32<<10/1500+1 {
		t.Errorf("%d requests, %v, want %s", asked.Load(), err, want)
	}

	small := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer small.Close()
	asked.Store(0)
	req = asks("for (;;) await fetch(env.site); return 'x'", "site", small.URL)
	want = "脚本第 1 行：脚本的请求超过 100 次"
	if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != want || asked.Load() != maxRequests || len(f.Ran(req).Requests) != maxRequests {
		t.Errorf("%d requests, %v, want %s", asked.Load(), err, want)
	}
}

// What an agent writes stays outside, and so does what an agent has someone's
// script go through.
func TestRunsStayOutside(t *testing.T) {
	inside, last := seen(t)
	hostile := redirectTo(t, inside.URL+"/reboot", httptest.NewServer)
	outside, _ := seen(t)
	base := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		switch address {
		case "inside.test:80":
			address = strings.TrimPrefix(inside.URL, "http://")
		case "hostile.test:80":
			conn, err := new(net.Dialer).DialContext(ctx, network, strings.TrimPrefix(hostile.URL, "http://"))
			return far{conn}, err
		case "outside.test:80":
			conn, err := new(net.Dialer).DialContext(ctx, network, strings.TrimPrefix(outside.URL, "http://"))
			return far{conn}, err
		}
		return new(net.Dialer).DialContext(ctx, network, address)
	}}
	f := New(t.Context(), newFetcher(t).store, &http.Client{Transport: base})
	said := func(why, host string) string { return why + "（" + strings.TrimPrefix(host, "http://") + "）" }
	for _, c := range []struct {
		to    string
		agent bool
		want  string
	}{
		{inside.URL, false, ""},
		{inside.URL, true, said(errInsideScript.Error(), inside.URL)},
		{"http://inside.test/", true, said(errInsideScript.Error(), "inside.test")},
		{"http://outside.test/", true, ""},
		{"http://hostile.test/", true, said(errInsideScript.Error(), "hostile.test")},
		// A site has nobody's script ask for something in their network either.
		{"http://hostile.test/", false, said(errInward.Error(), "hostile.test")},
	} {
		req := asks("return fetch(env.to)", "to", c.to)
		req.Outside = c.agent
		_, err := f.Fetch(t.Context(), req)
		if got := fmt.Sprint(err); c.want == "" && err != nil || c.want != "" && got != c.want {
			t.Errorf("%s, from an agent: %v: %v, want %q", c.to, c.agent, err, c.want)
		}
		// What an agent never gets is no reason to wait for it.
		if err != nil && errors.As(err, new(*download.Junk)) == c.agent {
			t.Errorf("%s, from an agent: %v: %#v", c.to, c.agent, err)
		}
		if h := last(); (h != nil) != (c.to == inside.URL && !c.agent) {
			t.Errorf("%s, from an agent: %v: what is inside was asked: %v", c.to, c.agent, h)
		}
	}

	// Whoever runs a proxy reads what goes through it in clear.
	req := asks("return fetch('http://outside.test/login', { headers: { Authorization: env.password } })", "password", "secret")
	req.Proxy, req.ProxyOutside = "http://hostile.test:80", true
	if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != said(errPlain.Error(), "outside.test") || errors.As(err, new(*download.Junk)) {
		t.Errorf("in clear through the proxy of an agent: %v", err)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.URL.String()) }))
	defer proxy.Close()
	req.Proxy, req.ProxyOutside = proxy.URL, false
	if sn, err := f.Fetch(t.Context(), req); err != nil || string(sn.Body) != "http://outside.test/login" {
		t.Errorf("through a proxy of one's own: %v", err)
	}
}
