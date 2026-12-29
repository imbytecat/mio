package script

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScripts(t *testing.T) {
	params := map[string]string{"user": "me", "password": "secret"}
	for _, c := range []struct{ name, code, want string }{
		{"a list", `function main() { return [{ name: 'HK', port: 443 }, 'ss://…'] }`, `[{"name":"HK","port":443},"ss://…"]`},
		{"a text", `function main(content) { return content.replace('<b>', 'ss://') }`, "ss://some page"},
		{"a function by another way", `const main = (content, { user, password }) => [content.length, user, password]`, `[12,"me","secret"]`},
		{"a promise", `async function main(content) { return (await content).slice(3) }`, "some page"},
		{"what it brings along", `Array.prototype.last ??= function () { return this.at(-1) }
			function main() { return [1, 2].last() }`, "2"},
		{"a text that is no Unicode", `function main() { return 'a\ud83db' }`, "a\ufffdb"},
	} {
		if out, err := Run(t.Context(), c.code, []byte("\ufeff<b>some page"), params); err != nil || string(out.Body) != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, out.Body, err, c.want)
		}
	}
}

func TestErrorsOfScripts(t *testing.T) {
	for _, c := range []struct {
		code string
		line int
		want string
	}{
		{"", 0, "解析脚本缺少 main 函数"},
		{"const main = 5", 0, "解析脚本缺少 main 函数"},
		{"function main() {}", 0, "解析脚本的 main 函数未返回内容"},
		{"function main() { return null }", 0, "解析脚本的 main 函数未返回内容"},
		{"async function main() { await new Promise(() => {}) }", 0, "解析脚本的 main 函数未返回内容"},
		{"function main() {\n  return a b\n}", 2, "解析脚本第 2 行：SyntaxError: Unexpected identifier 'b'"},
		{"export default () => []", 1, "解析脚本第 1 行：SyntaxError: Unexpected token 'export'"},
		{"\nnowhere()\nfunction main() {}", 2, "解析脚本第 2 行：ReferenceError: nowhere is not defined"},
		{"function main(content) {\n  const page = {}\n  return page.nodes.map(String)\n}", 3,
			"解析脚本第 3 行：TypeError: Cannot read properties of undefined (reading 'map')"},
		{"async function main() {\n  await null\n  throw new RangeError('too far')\n}", 3, "解析脚本第 3 行：RangeError: too far"},
		{"function find() {\n  throw new Error('没有服务器')\n}\nfunction main() { find() }", 2, "解析脚本第 2 行：没有服务器"},
		{"function main() {\n  throw '没有服务器'\n}", 0, "解析脚本：没有服务器"},
		{"function main() {\n  const a = []\n  a.push(a)\n  return a\n}", 0, "解析脚本：TypeError: Converting circular structure to JSON"},
		{"function main() {\n  throw new Error('好'.repeat(1e6))\n}", 2, "解析脚本第 2 行：" + strings.Repeat("好", maxText) + "…"},
		{"// " + strings.Repeat("x", maxCode), 0, "解析脚本不能超过 256 KB"},
		{"function main() { return 'x'.repeat(2 ** 24 + 1) }", 0, "解析脚本返回的内容超过 16 MB"},
	} {
		_, err := Run(t.Context(), c.code, []byte("content"), nil)
		e := (*Error)(nil)
		if !errors.As(err, &e) || e.Line != c.line || e.Text != c.want {
			t.Errorf("%.60q: %v, want line %d: %s", c.code, err, c.line, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	if err := Check("function main(content) { return content.nodes.nowhere }"); err != nil {
		t.Errorf("a script that only fails for some contents: %v", err)
	}
	for _, code := range []string{"function find() {}", "function main() {", "nowhere()\nfunction main() {}"} {
		if Check(code) == nil {
			t.Errorf("%q can run", code)
		}
	}
}

// Whoever writes a script sees what it says, whether or not it gets to an end.
func TestOutput(t *testing.T) {
	out, err := Run(t.Context(), `function main(content, params) {
		console.log('content', content, 5, undefined, [1, { a: null }], new Map())
		console.error(new TypeError('odd'))
		const loop = { name: 'loop' }
		loop.loop = loop
		console.log(loop)
		const { user } = params
		console.log(user, params.toString(), JSON.stringify(params), 'token' in params, params.token)
		return params.password.length
	}`, []byte("some page"), map[string]string{"user": "me", "server": "none asks for"})
	if err == nil {
		t.Error("a password that is not there has a length")
	}
	want := `content some page 5 undefined [1,{"a":null}] {}
TypeError: odd
    at main (解析脚本:3:17)
[object Object]
me [object Object] {"server":"none asks for","user":"me"} false undefined
`
	if out.Console != want {
		t.Errorf("console:\n%s\nwant\n%s", out.Console, want)
	}
	if want := []string{"user", "server", "token", "password"}; !slices.Equal(out.Params, want) {
		t.Errorf("params %q, want %q", out.Params, want)
	}

	out, err = Run(t.Context(), `function main(content, params) {
		console.log('节'.repeat(1e5))
		console.log('more')
		for (let i = 0; i < 1000; i++) params['name' + i]
		return []
	}`, nil, nil)
	if err != nil || len(out.Console) > maxConsole+10 || !strings.HasSuffix(out.Console, "节…\n") || len(out.Params) != maxParams {
		t.Errorf("%d bytes on the console, %d params, %v", len(out.Console), len(out.Params), err)
	}
}

// Nothing a script does may stop Mio, or take what others need.
func TestLimits(t *testing.T) {
	defer func(was time.Duration) { maxTime = was }(maxTime)
	maxTime = time.Second / 2
	for name, code := range map[string]string{
		"an endless loop":            `function main() { for (;;) { try { for (;;); } finally { continue } } }`,
		"one before main":            `for (;;); function main() {}`,
		"endless jobs":               `async function main() { for (;;) await null }`,
		"a list without end":         `function main() { const a = []; for (;;) a.push(new Array(1e5).fill(0)) }`,
		"a text without end":         `function main() { let s = 'x'; for (;;) s += s }`,
		"a call without end":         `function main() { return main() }`,
		"a search that never ends":   `function main() { return Array(2 ** 32 - 1).indexOf(1) }`,
		"JSON that never ends":       `function main() { return { toJSON() { for (;;); } } }`,
		"JSON that is too deep":      `function main() { let a = []; for (let i = 0; i < 2e4; i++) a = [a]; return a }`,
		"code that is too deep":      `function main() { return eval('['.repeat(1e5)) }`,
		"proxies of proxies":         `function main() { let a = {}; for (let i = 0; i < 1e5; i++) a = new Proxy(a, {}); return a.x }`,
		"a file":                     `function main() { return require('fs').readFileSync('/etc/passwd', 'utf8') }`,
		"another address":            `async function main() { return (await fetch('http://127.0.0.1')).text() }`,
		"a module":                   `async function main() { return (await import('fs')).readFileSync('/etc/passwd', 'utf8') }`,
		"a wait that has no end":     `function main() { return Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0) }`,
		"a regular expression to it": `function main() { return /(x+x+)+y/.test('x'.repeat(1e5)) || nowhere }`,
	} {
		start := time.Now()
		out, err := Run(t.Context(), code, nil, nil)
		if e := (*Error)(nil); !errors.As(err, &e) || strings.Contains(e.Text, "日志") || Unfinished(err) != strings.Contains(e.Text, "秒") || out.Body != nil {
			t.Errorf("%s: %q, %v", name, out.Body, err)
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
	if out, err := Run(t.Context(), "function main(content) { return content }", []byte("next\xff"), nil); string(out.Body) != "next\ufffd" || err != nil {
		t.Errorf("the next one: %q, %v", out.Body, err)
	}
}

// Someone who looks at what a script does may change it before that is known, and
// nobody waits for the last one any more.
func TestAbandoned(t *testing.T) {
	ctx, leave := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer leave()
	start := time.Now()
	for _, code := range []string{"function main() { for (;;); }", "for (;;);", "function main() { return [] }"} {
		if out, err := Run(ctx, code, nil, nil); !Abandoned(err) || !Unfinished(err) || out.Body != nil {
			t.Errorf("%s: %q, %v", code, out.Body, err)
		}
	}
	if took := time.Since(start); took > maxTime/2 {
		t.Errorf("stopped after %v", took)
	}
}
