package script

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/download"
)

// service is what scripts fetch from.
func service(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /page", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "\ufeff<b>some page") })
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "user=me&password=a+b" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "s1"})
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token": "t1"}`)
	})
	mux.HandleFunc("GET /nodes/{page}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t1" || r.Header.Get("Cookie") != "session=s1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `["node %s"]`, r.PathValue("page"))
	})
	mux.HandleFunc("GET /never", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestScripts(t *testing.T) {
	srv := service(t)
	env := map[string]string{"site": srv.URL, "user": "me", "password": "a b"}
	for _, c := range []struct{ name, code, want string }{
		{"a list", `function main() { return [{ name: 'HK', port: 443 }, 'ss://…'] }`, `[{"name":"HK","port":443},"ss://…"]`},
		{"a function by another way", `const main = ({ user, password }) => [user, password]`, `["me","a b"]`},
		{"what it brings along", `Array.prototype.last ??= function () { return this.at(-1) }
			function main() { return [1, 2].last() }`, "2"},
		{"a text that is no Unicode", `function main() { return 'a\ud83db' }`, "a\ufffdb"},
		{"a page", `async function main({ site }) {
			const response = await fetch(site + '/page')
			return (await response.text()).replace('<b>', response.ok + ' ss://')
		}`, "true ss://some page"},
		{"an answer as it is", `function main({ site }) { return fetch(site + '/page') }`, "<b>some page"},
		{"an account", `async function main({ site, user, password }) {
			const login = await fetch(new URL('/login', site), { method: 'POST', body: new URLSearchParams({ user, password }) })
			const { token } = await login.json()
			const headers = { Authorization: 'Bearer ' + token, Cookie: login.headers.getSetCookie()[0].split(';')[0] }
			const pages = await Promise.all([1, 2].map(async (n) => (await fetch(site + '/nodes/' + n, { headers })).json()))
			return pages.flat()
		}`, `["node 1","node 2"]`},
		{"a while", `async function main() {
			setInterval(() => {}, 5)
			await new Promise((done) => setTimeout(done, 20))
			return ['later']
		}`, `["later"]`},
		{"one of two that hangs", `async function main({ site }) {
			fetch(site + '/never')
			return ['first']
		}`, `["first"]`},
	} {
		start := time.Now()
		if out, err := Run(t.Context(), c.code, env, srv.Client()); err != nil || string(out.Body) != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, out.Body, err, c.want)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%s took %v", c.name, took)
		}
	}
}

func TestErrorsOfScripts(t *testing.T) {
	srv := service(t)
	for _, c := range []struct {
		code string
		line int
		want string
	}{
		{"", 0, "脚本缺少 main 函数"},
		{"const main = 5", 0, "脚本缺少 main 函数"},
		{"function main() {}", 0, "脚本的 main 函数未返回内容"},
		{"function main() { return null }", 0, "脚本的 main 函数未返回内容"},
		{"async function main() { await new Promise(() => {}) }", 0, "脚本的 main 函数未返回内容"},
		{"function main() {\n  return a b\n}", 2, "脚本第 2 行：SyntaxError: Unexpected identifier 'b'"},
		{"export default () => []", 1, "脚本第 1 行：SyntaxError: Unexpected token 'export'"},
		{"\nnowhere()\nfunction main() {}", 2, "脚本第 2 行：ReferenceError: nowhere is not defined"},
		{"function main() {\n  const page = {}\n  return page.nodes.map(String)\n}", 3,
			"脚本第 3 行：TypeError: Cannot read properties of undefined (reading 'map')"},
		{"async function main() {\n  await null\n  throw new RangeError('too far')\n}", 3, "脚本第 3 行：RangeError: too far"},
		{"function find() {\n  throw new Error('没有服务器')\n}\nfunction main() { find() }", 2, "脚本第 2 行：没有服务器"},
		{"function main() {\n  throw '没有服务器'\n}", 0, "脚本：没有服务器"},
		{"function main() {\n  throw { code: 401 }\n}", 0, `脚本：{"code":401}`},
		{"function main() {\n  const a = []\n  a.push(a)\n  return a\n}", 0, "脚本：TypeError: Converting circular structure to JSON"},
		{"function main() {\n  throw new Error('好'.repeat(1e6))\n}", 2, "脚本第 2 行：" + strings.Repeat("好", maxText) + "…"},
		{"// " + strings.Repeat("x", maxCode), 0, "脚本不能超过 512 KB"},
		{"function main() { return 'x'.repeat(2 ** 24 + 1) }", 0, "脚本返回的内容超过 16 MB"},
		// The line is the one that asked for what did not come.
		{"async function main({ site }) {\n  const page = await get(site + '/login')\n  return page.json()\n}\nfunction get(url) {\n  return fetch(url)\n}", 3,
			"脚本第 3 行：SyntaxError: Unexpected token M in JSON at position 0"},
		{"async function main() {\n  await null\n  return fetch('/page')\n}", 3, "脚本第 3 行：TypeError: Failed to parse URL from /page"},
		{"async function main() {\n  return (await fetch('http://unknown.example/a?b=c')).text()\n}", 2, "脚本第 2 行：无法连接"},
		{"async function main({ site }) {\n  await fetch(site + '/never', { signal: AbortSignal.timeout(10) })\n}", 2,
			"脚本第 2 行：TimeoutError: The operation was aborted due to timeout"},
		{"async function main() {\n  try {\n    await fetch('http://unknown.example')\n  } catch (cause) {\n    throw new Error('登录失败', { cause })\n  }\n}", 5,
			"脚本第 5 行：登录失败（无法连接）"},
		{"const main = ({ site }) => fetch(site + '/nodes/1')", 0, "脚本：服务器返回 HTTP 401"},
	} {
		_, err := Run(t.Context(), c.code, map[string]string{"site": srv.URL}, &http.Client{Transport: near{srv.Client().Transport}})
		e := (*download.ScriptError)(nil)
		if !errors.As(err, &e) || e.Line != c.line || e.Text != c.want {
			t.Errorf("%.120q: %v, want line %d: %s", c.code, err, c.line, c.want)
		}
	}
}

// near only knows the way to this machine.
type near struct{ http.RoundTripper }

func (n near) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "127.0.0.1" {
		return nil, errors.New("无法连接")
	}
	return n.RoundTripper.RoundTrip(r)
}

func TestCheck(t *testing.T) {
	for _, code := range []string{"function main(env) { return env.nodes.nowhere }", "async function main() { for (;;) await null }", "const page = fetch('https://a.example')\nfunction main() {}"} {
		if err := Check(code); err != nil {
			t.Errorf("%q, which may run: %v", code, err)
		}
	}
	for _, code := range []string{"function find() {}", "function main() {", "nowhere()\nfunction main() {}"} {
		if Check(code) == nil {
			t.Errorf("%q can run", code)
		}
	}
}

// Whoever writes a script sees what it says, whether or not it gets to an end.
func TestOutput(t *testing.T) {
	srv := service(t)
	out, err := Run(t.Context(), `async function main(env) {
		console.log('content', 5, undefined, [1, { a: null }], new Map(), await fetch(env.site + '/page'))
		console.error(new TypeError('odd'))
		const loop = { name: 'loop' }
		loop.loop = loop
		console.log(loop)
		const { user } = env
		console.log(user, env.toString(), JSON.stringify(env), 'token' in env, env.token)
		return env.password.length
	}`, map[string]string{"user": "me", "site": srv.URL, "server": "none asks for"}, srv.Client())
	if err == nil {
		t.Error("a password that is not there has a length")
	}
	want := `content 5 undefined [1,{"a":null}] {} Response 200 ` + srv.URL + `/page
TypeError: odd
    at main (脚本:3:17)
[object Object]
me [object Object] {"server":"none asks for","site":"` + srv.URL + `","user":"me"} false undefined
`
	if out.Console != want {
		t.Errorf("console:\n%s\nwant\n%s", out.Console, want)
	}
	if want := []string{"site", "user", "server", "token", "password"}; !slices.Equal(out.Variables, want) {
		t.Errorf("asked for %q, want %q", out.Variables, want)
	}

	out, err = Run(t.Context(), `function main(env) {
		console.log('节'.repeat(1e5))
		console.log('more')
		for (let i = 0; i < 1000; i++) env['name' + i]
		return []
	}`, nil, nil)
	if err != nil || len(out.Console) > maxConsole+10 || !strings.HasSuffix(out.Console, "节…\n") || len(out.Variables) != maxVariables {
		t.Errorf("%d bytes on the console, %d variables, %v", len(out.Console), len(out.Variables), err)
	}
}

// soon has scripts run out of time sooner than they do.
func soon(t *testing.T, work, whole time.Duration) {
	wasWork, wasTime := maxWork, maxTime
	t.Cleanup(func() { maxWork, maxTime = wasWork, wasTime })
	maxWork, maxTime = work, whole
}

// Nothing a script does may stop Mio, or take what others need.
func TestLimits(t *testing.T) {
	soon(t, time.Second/4, time.Second)
	srv := service(t)
	long, slow := errSlow.Text, "脚本运行超过 1 秒，已停止"
	for name, c := range map[string]struct{ code, want string }{
		"an endless loop":            {`function main() { for (;;) { try { for (;;); } finally { continue } } }`, long},
		"one before main":            {`for (;;); function main() {}`, long},
		"endless jobs":               {`async function main() { for (;;) await null }`, long},
		"a list without end":         {`function main() { const a = []; for (;;) a.push(new Array(1e5).fill(0)) }`, ""},
		"a text without end":         {`function main() { let s = 'x'; for (;;) s += s }`, ""},
		"a call without end":         {`function main() { return main() }`, ""},
		"a search that never ends":   {`function main() { return Array(2 ** 32 - 1).indexOf(1) }`, long},
		"JSON that never ends":       {`function main() { return { toJSON() { for (;;); } } }`, long},
		"an error that never ends":   {`function main() { throw { toJSON() { for (;;); } } }`, long},
		"JSON that is too deep":      {`function main() { let a = []; for (let i = 0; i < 2e4; i++) a = [a]; return a }`, ""},
		"code that is too deep":      {`function main() { return eval('['.repeat(1e5)) }`, ""},
		"proxies of proxies":         {`function main() { let a = {}; for (let i = 0; i < 1e5; i++) a = new Proxy(a, {}); return a.x }`, ""},
		"a file":                     {`function main() { return require('fs').readFileSync('/etc/passwd', 'utf8') }`, ""},
		"a file by its address":      {`function main() { return fetch('file:///etc/passwd') }`, ""},
		"a module":                   {`async function main() { return (await import('fs')).readFileSync('/etc/passwd', 'utf8') }`, ""},
		"a lock that nobody opens":   {`function main() { return Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0) }`, ""},
		"a regular expression to it": {`function main() { return /(x+x+)+y/.test('x'.repeat(1e5)) || nowhere }`, ""},
		"work in many parts":         {`function main() { return new Promise(() => setInterval(() => { for (const end = Date.now() + 50; Date.now() < end;); }, 10)) }`, long},
		"a wait without end":         {`function main() { return new Promise(() => setInterval(() => {}, 100)) }`, slow},
		"no answer":                  {`function main({ site }) { return fetch(site + '/never') }`, slow},
	} {
		start := time.Now()
		out, err := Run(t.Context(), c.code, map[string]string{"site": srv.URL}, srv.Client())
		if e := (*download.ScriptError)(nil); !errors.As(err, &e) || strings.Contains(e.Text, "日志") || c.want != "" && e.Text != c.want || out.Body != nil {
			t.Errorf("%s: %q, %v", name, out.Body, err)
		}
		if took := time.Since(start); took > 4*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
	if out, err := Run(t.Context(), "function main() { return 'next' }", nil, nil); string(out.Body) != "next" || err != nil {
		t.Errorf("the next one: %q, %v", out.Body, err)
	}
	if _, err := Run(t.Context(), "function main() { return fetch('https://a.example') }", nil, nil); err == nil {
		t.Error("one without a client gets an answer")
	}
}

// A script that waits for an answer holds up no other.
func TestTurns(t *testing.T) {
	srv := service(t)
	ctx, leave := context.WithCancel(t.Context())
	var waiting sync.WaitGroup
	for range 3 {
		waiting.Go(func() {
			if _, err := Run(ctx, "function main({ site }) { return fetch(site + '/never') }", map[string]string{"site": srv.URL}, srv.Client()); err != context.Canceled {
				t.Errorf("left: %v", err)
			}
		})
	}
	start := time.Now()
	for range 5 {
		if out, err := Run(t.Context(), "async function main({ site }) { return fetch(site + '/page') }", map[string]string{"site": srv.URL}, srv.Client()); err != nil || out.Body == nil {
			t.Error(err)
		}
	}
	if took := time.Since(start); took > maxTime/4 {
		t.Errorf("the others took %v", took)
	}
	leave()
	waiting.Wait()
}

// Nobody waits any more for a script that was stopped.
func TestAbandoned(t *testing.T) {
	srv := service(t)
	ctx, leave := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer leave()
	start := time.Now()
	for _, code := range []string{"function main({ site }) { console.log(1); return fetch(site + '/never') }", "function main() { for (;;); }", "for (;;);", "function main() { return [] }"} {
		if out, err := Run(ctx, code, map[string]string{"site": srv.URL}, srv.Client()); err != context.DeadlineExceeded || out.Body != nil || out.Console != "" {
			t.Errorf("%s: %+v, %v", code, out, err)
		}
	}
	if took := time.Since(start); took > maxWork/2 {
		t.Errorf("stopped after %v", took)
	}
}
