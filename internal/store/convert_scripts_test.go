package store

import (
	"database/sql"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/script"
	"github.com/imbytecat/mio/internal/source"
)

// asked answers with a page, and notes who asked for it.
type asked struct {
	page string
	list []*http.Request
}

func (a *asked) RoundTrip(r *http.Request) (*http.Response, error) {
	a.list = append(a.list, r)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a.page)), Request: r}, nil
}

// Scripts used to get what Mio had downloaded for them. They find the same nodes
// now that they fetch it, from the same address and with the same headers. Those
// they found before are there without another download.
func TestConvertScripts(t *testing.T) {
	const (
		page    = "<li>hk.example<li>us.example"
		address = "https://vpn.example/list?key=s3cret"
		nodes   = `["me hk.example","me us.example"]`
		find    = `content.match(/\w+\.example/g).map((server) => env.username + ' ' + server)`
	)
	header := map[string][]string{"authorization": {"Bearer s3cret"}, "User-Agent": {"it's me"}, "X-1": {"a", "b"}, "Cookie": {"a=1", "b=2"}, "Accept-Encoding": {"br"}, "1st!": {"c"}}
	username := map[string]variable{"username": {Value: "me"}}
	all := func(more string) map[string]variable {
		out := maps.Clone(username)
		out[more] = variable{"own", true}
		return out
	}
	db := func(t *testing.T, of ...any) *Store {
		t.Helper()
		dir := sample(t, 9, "database")
		raw, err := sql.Open("sqlite", dataSource(filepath.Join(dir, dbFile), nil))
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		spec, _ := json.Marshal(map[string]any{"key": "old", "name": "旧脚本", "kind": "subscription", "url": address, "header": header, "script": of[0], "variables": of[1], "interval": 600, "filter": "hk"})
		if _, err := raw.Exec(`INSERT INTO sources(id, spec, created, updated, position) VALUES('scripted', ?, 1, 1, 99)`, string(spec)); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`INSERT INTO upstream(key, way, fetched, changed, attempted, hash, body) VALUES('proxy scripted', 'x', 7, 5, 7, 'y', ?)`, []byte(page)); err != nil {
			t.Fatal(err)
		}
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	for _, c := range []struct {
		what, code string
		variables  map[string]variable
		// plain says that it reads as if someone had written it.
		plain bool
	}{
		{"a function", "function main(content, env) {\n  return " + find + "\n}\n", username, true},
		{"one with all that a function can have", "// finds the servers\nasync function  main(content, { username, ...env }) {\n  env.username ??= username\n  return " + find + "\n}", username, true},
		{"a constant", "const main = (content, env) => " + find, username, true},
		{"one that is called parse", "function parse(content, env) { return " + find + " }\nfunction main(content, env) { return parse(content, env) }", username, false},
		{"one that parses", "function main(content, env) {\n  JSON.parse('[]')\n  return " + find + "\n}\n", username, true},
		{"no declaration", "main = function (content, env) { return " + find + " }", username, false},
		{"one that is given later", "let main\nmain = (content, env) => " + find, username, false},
		{"one that calls itself", "function main(content, env, again = true) {\n  if (again) return main(content, env, false)\n  return " + find + "\n}", username, false},
		{"a variable with the name", "function main(content, env) {\n  if (env.url !== 'own') throw env.url\n  return " + find + "\n}", all("url"), true},
		{"a variable nobody filled in", "function main(content, env) {\n  if (env.url !== undefined) throw env.url\n  return " + find + "\n}", username, true},
		{"such a parameter", "function main(content, { url, authorization, ...env }) {\n  if (url || authorization !== 'own') throw url\n  return " + find + "\n}", all("authorization"), true},
		{"a comment at its end", "function main(content, env) { return " + find + " } // that is all", username, true},
	} {
		s := db(t, c.code, c.variables)
		entry := must(Sources[source.Spec](s).Get("scripted"))
		spec := entry.Spec
		if spec.Kind != source.Script || spec.URL != "" || spec.Header != nil || spec.Interval != 600 || spec.Filter != "hk" || spec.Name != "旧脚本" || spec.Key != "old" {
			t.Errorf("%s: %+v", c.what, spec)
		}
		if strings.Contains(spec.Script, "s3cret") || strings.HasPrefix(spec.Script, "async function main(env) {\n") != c.plain {
			t.Errorf("%s: %s", c.what, spec.Script)
		}
		for name, was := range c.variables {
			if got := spec.Variables[name]; got != (source.Variable{Value: was.Value, Secret: was.Secret}) {
				t.Errorf("%s: %s is %+v", c.what, name, got)
			}
		}
		for name, v := range spec.Variables {
			if _, had := c.variables[name]; !had && !v.Secret {
				t.Errorf("%s: anyone can read %s", c.what, name)
			}
		}
		from := &asked{page: page}
		out, err := script.Run(t.Context(), spec.Script, spec.Env(), &http.Client{Transport: from})
		if err != nil || string(out.Body) != nodes || len(from.list) != 1 {
			t.Errorf("%s: %s, %v, with\n%s", c.what, out.Body, err, spec.Script)
			continue
		}
		r := from.list[0]
		if r.URL.String() != address || r.Method != http.MethodGet {
			t.Errorf("%s: asked for %s %s", c.what, r.Method, r.URL)
		}
		for name, want := range map[string]string{"Authorization": "Bearer s3cret", "User-Agent": "it's me", "X-1": "a, b", "Cookie": "a=1; b=2", "1st!": "c"} {
			if got := strings.Join(slices.Concat(r.Header.Values(name), r.Header[name]), "|"); !strings.Contains("|"+got+"|", "|"+want+"|") {
				t.Errorf("%s: %s is %q, want %q", c.what, name, got, want)
			}
		}
		if got := r.Header.Get("Accept-Encoding"); got == "br" {
			t.Errorf("%s: asks for %s", c.what, got)
		}
		if sn, err := s.Snapshot("proxy scripted"); err != nil || string(sn.Body) != nodes || sn.Fetched != 7 || sn.Changed != 5 {
			t.Errorf("%s: the copy is %+v, %v", c.what, sn, err)
		}
	}

	// One that finds nothing any more has to look again.
	s := db(t, "function main() { throw new Error('没有服务器') }", username)
	if _, err := s.SnapshotInfo("proxy scripted"); err == nil {
		t.Error("there are nodes that it did not find")
	}
	if spec := must(Sources[source.Spec](s).Get("scripted")).Spec; spec.Kind != source.Script || !strings.Contains(spec.Script, "没有服务器") {
		t.Errorf("%+v", spec)
	}
}
