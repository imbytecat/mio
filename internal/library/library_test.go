package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/geotest"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

// elsewhere is where a test library downloads from. Every address leads to
// it, the defaults of the Geo databases too.
type elsewhere struct {
	*httptest.Server
	mu sync.Mutex
	// files has what there is by the last part of the path.
	files map[string]string
	hits  map[string]int
	// held has what does not come before its channel is closed.
	held map[string]chan struct{}
}

func (e *elsewhere) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(e.URL, "http://")
	return http.DefaultTransport.RoundTrip(r)
}

func (e *elsewhere) put(name, content string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if content == "" {
		delete(e.files, name)
	} else {
		e.files[name] = content
	}
}

// hold keeps a file from coming until free is called, if it ever is.
func (e *elsewhere) hold(name string) (free func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	held := make(chan struct{})
	e.held[name] = held
	return func() { close(held) }
}

// since returns what was downloaded since it was asked last.
func (e *elsewhere) since() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, name := range slices.Sorted(maps.Keys(e.hits)) {
		out = append(out, strings.Repeat(name+" ", e.hits[name]))
	}
	clear(e.hits)
	return strings.TrimSpace(strings.Join(out, ""))
}

const (
	week   = 7 * 24 * time.Hour
	trojan = "trojan://secret@hk.example:443#HK\ntrojan://secret@us.example:443#US\n"
	ads    = "+.ads.example\ntracker.example\n"
)

func newLibrary(t *testing.T) (*Library, *elsewhere) {
	t.Helper()
	logs.Setup(io.Discard, slog.LevelInfo, "text")
	e := &elsewhere{hits: map[string]int{}, held: map[string]chan struct{}{}, files: map[string]string{
		"sub":         trojan,
		"ads.txt":     ads,
		"geosite.dat": string(geotest.GeoSite(map[string][]string{"cn": {"domain:example.cn"}, "openai": {"domain:openai.com"}})),
		"geoip.dat":   string(geotest.GeoIP(map[string][]string{"cn": {"1.0.1.0/24"}})),
	}}
	e.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		e.mu.Lock()
		e.hits[name]++
		body, ok := e.files[name]
		held := e.held[name]
		e.mu.Unlock()
		if held != nil {
			select {
			case <-r.Context().Done():
				return
			case <-held:
			}
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=10")
		io.WriteString(w, body)
	}))
	t.Cleanup(e.Close)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return New(st, upstream.New(ctx, st, &http.Client{Transport: e, Timeout: 5 * time.Second})), e
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (l *Library) config(t *testing.T, text string) *profile.Config {
	t.Helper()
	return must[*profile.Config](t)(profile.Parse([]byte(text)))
}

// later has some time go by since everything was downloaded.
func (l *Library) later(t *testing.T, d time.Duration) {
	t.Helper()
	if _, err := l.store.DB().Exec(`UPDATE upstream SET fetched = max(fetched - ?1, 0), attempted = attempted - ?1`, int(d.Seconds())); err != nil {
		t.Fatal(err)
	}
}

// eventually waits for a download in the background.
func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func addSource(t *testing.T, l *Library, spec source.Spec) *Source {
	t.Helper()
	return must[*Source](t)(l.Sources.Add(spec, ""))
}

func addSet(t *testing.T, l *Library, spec ruleset.Spec) *RuleSet {
	t.Helper()
	return must[*RuleSet](t)(l.RuleSets.Add(spec, ""))
}

// settled waits for the first download of an entry.
func settled(t *testing.T, state func() State) State {
	t.Helper()
	eventually(t, func() bool { st := state(); return st.Status != Pending && !st.Refreshing })
	return state()
}

func TestStates(t *testing.T) {
	l, e := newLibrary(t)
	written := addSet(t, l, ruleset.Spec{Name: "自定义", Kind: ruleset.Manual, Text: "DOMAIN,a.com\nUSER-AGENT,x\n"})
	if st, set := l.Rules(written); st.Status != Local || st.Count != 1 || st.Skipped != 1 || len(set.Rules) != 1 {
		t.Errorf("a list written here: %+v %v", st, set)
	}
	list := addSet(t, l, ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"})
	settled(t, func() State { st, _ := l.Rules(list); return st })
	if st, set := l.Rules(list); st.Status != Current || st.Count != 2 || st.Fetched == 0 || st.Changed != st.Fetched || st.Format != "域名列表" || len(set.Rules) != 2 || e.since() != "ads.txt" {
		t.Errorf("after the first download: %+v", st)
	}
	// The last good copy stays when a download fails.
	e.put("ads.txt", "")
	l.RuleSets.Refresh(t.Context(), list)
	if st, set := l.Rules(list); st.Status != Stale || st.Error != "服务器返回 HTTP 404，链接可能已失效" || st.Count != 2 || set == nil {
		t.Errorf("after a failed download: %+v", st)
	}
	// Without one, it is not tried again right away.
	gone := addSet(t, l, ruleset.Spec{Name: "失效", Kind: ruleset.Remote, URL: "https://lists.example/gone.txt"})
	l.RuleSets.Refresh(t.Context(), gone)
	e.since()
	if st, set := l.Rules(gone); st.Status != Failed || st.Error != "服务器返回 HTTP 404，链接可能已失效" || set != nil || e.since() != "" {
		t.Errorf("without any copy: %+v", st)
	}
	// When it is, all that is known until then is that it failed.
	e.hold("gone.txt")
	l.later(t, 6*time.Minute)
	if st, _ := l.Rules(gone); st.Status != Failed || st.Error != "服务器返回 HTTP 404，链接可能已失效" || !st.Refreshing {
		t.Errorf("tried again: %+v", st)
	}

	sub := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub",
		Processing: node.Processing{Prefix: "✈ ", Filter: "HK"}})
	l.Sources.Refresh(t.Context(), sub)
	st, outcomes, _ := l.Nodes(sub)
	if st.Status != Current || st.Count != 1 || st.Total != 2 || st.Info == "" || st.Format == "" || len(outcomes) != 2 {
		t.Errorf("subscription: %+v", st)
	}
	if info := l.Info(sub); info != "upload=1; download=2; total=10" {
		t.Errorf("usage: %q", info)
	}
	c := l.config(t, "proxy-providers:\n  a: {type: http, url: "+source.Ref(sub.ID)+", filter: US}\n  b: {type: http, url: "+source.Ref(sub.ID)+"}\n")
	s := l.Supply(AtHand, c)
	if st := s.Providers["a"]; st.Total != 1 || st.Count != 0 || marked(s.Nodes["a"]) != "✈ HK off, ✈ US off" || len(s.Compare("a")) != 1 {
		t.Errorf("filtered twice: %+v %+v", st, s.Nodes["a"])
	}
	if st := s.Providers["b"]; st.Total != 1 || st.Count != 1 || marked(s.Nodes["b"]) != "✈ HK, ✈ US off" {
		t.Errorf("as in the library: %+v %+v", st, s.Nodes["b"])
	}
}

// marked lists the names of nodes, and which are left out.
func marked(nodes []node.Node) string {
	var out []string
	for _, n := range nodes {
		name := node.Str(n["name"])
		if node.Off(n) {
			name += " off"
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}

// Mio leaves the address of a source that is switched off alone. What it has of
// it is there again as soon as it is on.
func TestSwitchedOff(t *testing.T) {
	l, e := newLibrary(t)
	spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub", Disabled: true}
	src := addSource(t, l, spec)
	c := l.config(t, "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.ID)+"}\n")
	state := func() State { st, _, _ := l.Nodes(src); return st }
	all := func() {
		l.Refresh(t.Context())
		l.Restored()
		l.Sources.Refresh(t.Context(), src)
		l.fetcher.Wait()
	}
	save := func(spec source.Spec) {
		t.Helper()
		src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	}

	// From the start, so nobody knows what it has.
	all()
	s := l.Supply(t.Context(), c)
	if st := state(); st.Status != Off || st.Error != "" || s.Err() != nil || len(s.Check("error", "error")) != 0 || e.since() != "" {
		t.Errorf("never on: %+v %v %+v", st, s.Err(), s.Check("error", "error"))
	}
	if p := s.Place(); p.Nodes["a"] == nil || len(p.Nodes["a"]) != 0 || p.Off["a"] != nil {
		t.Errorf("never on: %+v %+v", p.Nodes, p.Off)
	}
	// Someone who edits it sees what it would have.
	if st := settled(t, func() State { st, _, _ := l.PreviewNodes(src.ID, spec); return st }); st.Status != Current || st.Count != 2 || e.since() != "sub" {
		t.Errorf("a look at it: %+v", st)
	}
	spec.Disabled = false
	save(spec)
	if st := state(); st.Status != Current || st.Count != 2 || e.since() != "" {
		t.Errorf("on after the look: %+v", st)
	}

	// Off again, it is as it was, without being asked for.
	spec.Disabled, spec.Filter = true, "nothing"
	save(spec)
	spec.Filter = ""
	save(spec)
	l.later(t, week)
	all()
	l.prune()
	if st, outcomes, _ := l.Nodes(src); st.Status != Off || st.Count != 2 || len(node.Kept(outcomes)) != 2 || e.since() != "" {
		t.Errorf("off: %+v", st)
	}
	s = l.Supply(t.Context(), c)
	if p := s.Place(); len(p.Nodes["a"]) != 0 || len(p.Off["a"]) != 2 || p.Off["a"][0].As != "HK" {
		t.Errorf("off: %+v %+v", p.Nodes, p.Off)
	}

	// Nobody waits an hour for what is a week old.
	e.put("sub", "trojan://secret@jp.example:443#JP\n")
	free := e.hold("sub")
	spec.Disabled = false
	spec.Filter = "nothing"
	if _, err := l.Sources.Update(t.Context(), src.ID, src.Rev, spec); !errors.As(err, new(Invalid)) {
		t.Errorf("on without any node: %v", err)
	}
	spec.Filter = ""
	save(spec)
	if st := state(); st.Status != Current || st.Count != 2 || !st.Refreshing {
		t.Errorf("on again: %+v", st)
	}
	free()
	if st := settled(t, state); st.Count != 1 || e.since() != "sub" {
		t.Errorf("on again, and after that: %+v", st)
	}

	// In a config it can be off as well, for that one alone.
	c = l.config(t, "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.ID)+", disabled: true}\n")
	if s := l.Supply(AtHand, c); s.Providers["a"].Status != Current || s.Err() != nil || len(s.Place().Off["a"]) != 1 {
		t.Errorf("off in a config: %+v", s.Providers["a"])
	}
	one, two := l.Fingerprint(c), ""
	spec.Name = "另一个"
	save(spec)
	// The names there belong to it still, so those of others can change with them.
	if two = l.Fingerprint(c); one == two {
		t.Error("nobody notices what becomes of a source that is off in the config")
	}
	c = l.config(t, "proxy-providers:\n  a: {type: http, url: mio://sources/nothing, disabled: true}\n")
	if s := l.Supply(AtHand, c); s.Err() != nil || len(s.Check("", "")) != 1 {
		t.Errorf("off, and gone: %v %+v", s.Err(), s.Check("", ""))
	}
}

// An entry keeps what it has until there is something from where it comes from
// now.
func TestChanges(t *testing.T) {
	l, e := newLibrary(t)
	spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"}
	src := addSource(t, l, spec)
	state := func() State { st, _, _ := l.Nodes(src); return st }
	names := func() string {
		_, outcomes, _ := l.Nodes(src)
		var out []string
		for _, n := range node.Kept(outcomes) {
			out = append(out, node.Str(n["name"]))
		}
		return strings.Join(out, " ")
	}
	settled(t, state)

	// To another address that does not work.
	spec.URL = "https://airport.example/gone"
	first := src
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	if st := settled(t, state); st.Status != Stale || st.Error == "" || names() != "HK US" {
		t.Errorf("moved to nothing: %+v, %s", st, names())
	}
	// What devices have for now is there to see, and has to go with the filters.
	look := func() State { st, _, _ := l.PreviewNodes(src.ID, spec); return st }
	if st := settled(t, look); st.Status != Stale || st.Error != "服务器返回 HTTP 404，链接可能已失效" || st.Count != 2 {
		t.Errorf("a look at it: %+v", st)
	}
	spec.Filter = "JP"
	_, err := l.Sources.Update(t.Context(), src.ID, src.Rev, spec)
	if bad, ok := errors.AsType[Invalid](err); !ok || bad.Error() != "2 个节点均被筛选条件排除，例如“HK”" {
		t.Errorf("filters that leave nothing of it: %v", err)
	}
	// An address that is not saved yet stands for itself.
	spec.URL = "https://airport.example/gone too"
	if st := settled(t, look); st.Status != Failed || st.Count != 0 {
		t.Errorf("a look at another address: %+v", st)
	}
	spec.Filter = ""
	// Back to the one from before.
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, first.Spec))
	if st := settled(t, state); st.Status != Current || st.Error != "" || names() != "HK US" {
		t.Errorf("moved back: %+v, %s", st, names())
	}
	// To one that does, and through other headers.
	e.put("new", "trojan://secret@jp.example:443#JP\n")
	spec.URL = "https://airport.example/new"
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	eventually(t, func() bool { return names() == "JP" })
	if st := settled(t, state); st.Status != Current {
		t.Errorf("moved: %+v", st)
	}

	// What it gets is no good when the filters leave nothing of it.
	spec.ExcludeFilter = "到期"
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	e.put("new", "trojan://secret@jp.example:443#套餐已到期\n")
	l.Sources.Refresh(t.Context(), src)
	if st := state(); st.Status != Stale || !strings.Contains(st.Error, "套餐已到期") || names() != "JP" {
		t.Errorf("after the subscription ran out: %+v, %s", st, names())
	}
	// Nor can they be saved when that is known.
	spec.Filter = "US"
	_, err = l.Sources.Update(t.Context(), src.ID, src.Rev, spec)
	if bad, ok := errors.AsType[Invalid](err); !ok || bad.Error() != "1 个节点均被筛选条件排除，例如“套餐已到期”" {
		t.Errorf("filters that leave nothing: %v", err)
	}
	if _, err := l.Sources.Add(source.Spec{Name: "x", Kind: source.Subscription}, ""); !errors.As(err, new(Invalid)) {
		t.Errorf("no address: %v", err)
	}

	// The same address may answer someone else with something else.
	spec.Name, spec.Filter, spec.Header = "同一个机场", "", map[string][]string{"User-Agent": {"other"}}
	twin := addSource(t, l, spec)
	settled(t, func() State { st, _, _ := l.Nodes(twin); return st })
	if st, _, _ := l.Nodes(twin); st.Status != Failed || names() != "JP" {
		t.Errorf("two entries share a copy: %+v, %s", st, names())
	}
}

// A service gives its nodes new names. The filters that go with these are for
// what it has now, not for the copy from before.
func TestRenamedNodes(t *testing.T) {
	for _, looks := range []bool{true, false} {
		l, e := newLibrary(t)
		e.put("sub", "trojan://secret@hk.example:443#香港 01\n")
		spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub", Processing: node.Processing{Filter: "香港"}}
		src := addSource(t, l, spec)
		settled(t, func() State { st, _, _ := l.Nodes(src); return st })
		e.put("sub", "trojan://secret@hk.example:443#HK 01\ntrojan://secret@hk.example:443#HK 02\n")
		l.Sources.Refresh(t.Context(), src)
		look := func() State { st, _, _ := l.PreviewNodes(src.ID, spec); return st }
		if looks {
			// Until that is downloaded, there is what the entry has.
			free := e.hold("sub")
			if st := look(); st.Count != 1 || !st.Refreshing || st.Status != Stale {
				t.Errorf("at first: %+v", st)
			}
			free()
			if st := settled(t, look); st.Total != 2 || st.Count != 0 || st.Status != Current || st.Error != "2 个节点均被筛选条件排除，例如“HK 01”" {
				t.Errorf("with the filter there is: %+v", st)
			}
		}
		// Another name changes nothing about the nodes devices have.
		spec.Name = "新名字"
		src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
		spec.Filter = "日本"
		_, err := l.Sources.Update(t.Context(), src.ID, src.Rev, spec)
		if bad, ok := errors.AsType[Invalid](err); !ok || bad.Error() != "2 个节点均被筛选条件排除，例如“HK 01”" {
			t.Errorf("filters for neither: %v", err)
		}
		spec.Filter = "HK"
		if st := settled(t, look); st.Count != 2 {
			t.Errorf("with the right filter: %+v", st)
		}
		src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
		if st := settled(t, func() State { st, _, _ := l.Nodes(src); return st }); st.Status != Current || st.Count != 2 {
			t.Errorf("saved: %+v", st)
		}
	}

	// Without an answer from there, the copy from before decides.
	l, e := newLibrary(t)
	e.put("sub", trojan)
	spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"}
	src := addSource(t, l, spec)
	settled(t, func() State { st, _, _ := l.Nodes(src); return st })
	e.put("sub", "")
	l.Sources.Refresh(t.Context(), src)
	spec.Filter = "日本"
	if _, err := l.Sources.Update(t.Context(), src.ID, src.Rev, spec); err == nil || !strings.HasPrefix(err.Error(), "2 个节点均被筛选条件排除") {
		t.Errorf("no answer: %v", err)
	}
	if st := settled(t, func() State { st, _, _ := l.PreviewNodes(src.ID, spec); return st }); st.Status != Stale || st.Total != 2 || st.Error != "服务器返回 HTTP 404，链接可能已失效" {
		t.Errorf("no answer: %+v", st)
	}
	spec.Filter = "US"
	must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
}

// What someone looks at before they save it is there at once when they do.
func TestPreviews(t *testing.T) {
	l, e := newLibrary(t)
	spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"}
	look := func(id string) State { st, _, _ := l.PreviewNodes(id, spec); return st }
	if st := settled(t, func() State { return look("") }); st.Status != Current || st.Count != 2 || e.since() != "sub" {
		t.Errorf("before saving: %+v", st)
	}
	src := addSource(t, l, spec)
	if st, _, _ := l.Nodes(src); st.Status != Current || st.Refreshing || e.since() != "" {
		t.Errorf("saved: %+v", st)
	}
	// Editing it shows the copy it has.
	spec.Filter = "HK"
	if st := look(src.ID); st.Count != 1 || st.Total != 2 || e.since() != "" {
		t.Errorf("other filters: %+v", st)
	}
	spec.URL = "https://airport.example/gone"
	if st := settled(t, func() State { return look(src.ID) }); st.Status != Failed || e.since() != "gone" {
		t.Errorf("another address: %+v", st)
	}
	if st, _, _ := l.Nodes(src); st.Status != Current || st.Count != 2 {
		t.Errorf("a preview changed the entry: %+v", st)
	}

	// A subscription runs out, or gets better, while the form is open.
	spec.URL = "https://airport.example/other"
	e.put("other", trojan)
	settled(t, func() State { return look("") })
	l.later(t, 2*seenFor)
	e.put("other", "trojan://secret@hk.example:443#HK 2\n")
	eventually(t, func() bool { return look("").Total == 1 })

	list := ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"}
	settled(t, func() State { st, _ := l.PreviewRules("", list); return st })
	e.since()
	set := addSet(t, l, list)
	if st, rules := l.Rules(set); st.Status != Current || rules == nil || e.since() != "" {
		t.Errorf("a list: %+v", st)
	}
}

// Some services have a page with their servers instead of a subscription. A script
// fetches it and finds the nodes there. It runs when whoever writes it says so.
func TestScripts(t *testing.T) {
	l, e := newLibrary(t)
	const find = `async function main({ password }) {
		const page = await (await fetch('https://vpn.example/servers')).text()
		console.log(page)
		return [...page.matchAll(/<%s>(\w+)/g)].map(([, name]) => ({ name, type: 'socks5', server: name + '.example', port: 1080, username: 'me', password }))
	}`
	e.put("servers", "<li>hk<li>us")
	spec := source.Spec{Name: "VPN", Kind: source.Script, Script: fmt.Sprintf(find, "li")}
	id := ""
	look := func() (State, []node.Outcome) {
		st, outcomes, _ := l.PreviewNodes(id, spec)
		return st, outcomes
	}
	run := func() (State, []node.Outcome) {
		t.Helper()
		l.Run(id, spec)
		settled(t, func() State { st, _ := look(); return st })
		return look()
	}
	if st, _ := look(); st.Status != Untried || st.Error != "" || st.Run != nil || st.Underway() || e.since() != "" {
		t.Errorf("nobody ran it yet: %+v", st)
	}
	st, outcomes := run()
	if st.Status != Current || st.Count != 2 || len(outcomes) != 2 || st.Run == nil || st.Run.Err != nil || st.Run.Console != "<li>hk<li>us\n" ||
		!slices.Equal(st.Run.Variables, []string{"password"}) || e.since() != "servers" {
		t.Errorf("it ran: %+v, %+v", st, st.Run)
	}
	sees := func(want string) {
		t.Helper()
		if got, cut := l.Downloaded(id, spec, 0); string(got) != want || cut {
			t.Errorf("the script got %q, want %q", got, want)
		}
	}
	sees("<li>hk<li>us")
	if got, _ := l.Downloaded(id, spec, 1); got != nil {
		t.Errorf("there was no other request, but %q", got)
	}

	// What is wrong with a script comes before it is saved, whether or not it ran.
	bad := spec
	bad.Script = "async function main() {\n  return JSON.parse('<li>')\n}"
	fails := func(err error) bool {
		wrong := (*download.ScriptError)(nil)
		return errors.As(err, new(Invalid)) && errors.As(err, &wrong) && wrong.Line == 2
	}
	if _, err := l.Sources.Add(bad, ""); !fails(err) {
		t.Errorf("a script that fails was saved: %v", err)
	}
	if st, _, _ := l.PreviewNodes("", bad); st.Status != Failed || st.Run == nil || st.Run.Err == nil || st.Error != st.Run.Err.Error() {
		t.Errorf("a script that fails: %+v", st)
	}
	bad.Script = "function main( {}"
	if _, err := l.Sources.Add(bad, ""); !errors.As(err, new(*download.ScriptError)) {
		t.Errorf("a script that cannot run was saved: %v", err)
	}
	bad.Disabled = true
	if _, err := l.Sources.Add(bad, ""); !errors.As(err, new(*download.ScriptError)) {
		t.Errorf("a script that cannot run was saved for later: %v", err)
	}

	// Another password makes it another run, which saving it sees to.
	spec.Variables = map[string]source.Variable{"password": {Value: "secret", Secret: true}}
	if st, _ := look(); st.Status != Untried {
		t.Errorf("with a password: %+v", st)
	}
	src := addSource(t, l, spec)
	nodes := func() (State, string) {
		st, outcomes, _ := l.Nodes(src)
		var out []string
		for _, n := range node.Kept(outcomes) {
			out = append(out, node.Str(n["name"])+" "+node.Str(n["password"]))
		}
		return st, strings.Join(out, ", ")
	}
	if st, has := nodes(); st.Status != Current || has != "hk secret, us secret" || e.since() != "servers" {
		t.Errorf("saved: %+v, %s", st, has)
	}
	config := l.config(t, "proxy-providers: {vpn: {type: http, url: '"+source.Ref(src.ID)+"'}}\n")
	was := l.Fingerprint(config)
	id, spec.Variables = src.ID, map[string]source.Variable{"password": {Value: "other", Secret: true}}
	if st, _ := run(); st.Status != Current || e.since() != "servers" {
		t.Errorf("a look at another password: %+v", st)
	}
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	if st, has := nodes(); st.Status != Current || has != "hk other, us other" || e.since() != "" || l.Fingerprint(config) == was {
		t.Errorf("another password: %+v, %s", st, has)
	}

	// The page is made anew. The nodes from before stay until the script knows its
	// way around there.
	e.put("servers", "<p>hk<p>jp<p>us")
	const none = "脚本未返回节点"
	if st, outcomes := run(); st.Status != Stale || st.Error != none || len(outcomes) != 2 || st.Run == nil || st.Run.Err == nil || st.Run.Console != "<p>hk<p>jp<p>us\n" || e.since() != "servers" {
		t.Errorf("a run after the page changed: %+v", st)
	}
	if st, has := nodes(); st.Status != Stale || st.Error != none || has != "hk other, us other" {
		t.Errorf("after the page changed: %+v, %s", st, has)
	}
	sees("<p>hk<p>jp<p>us")
	spec.Script = fmt.Sprintf(find, "div")
	if _, err := l.Sources.Update(t.Context(), src.ID, src.Rev, spec); !errors.As(err, new(*download.ScriptError)) || e.since() != "servers" {
		t.Errorf("a script that finds nothing either was saved: %v", err)
	}
	spec.Script = fmt.Sprintf(find, "p")
	if st, outcomes := run(); st.Status != Current || len(outcomes) != 3 || st.Run.Err != nil || e.since() != "servers" {
		t.Errorf("a script for it: %+v", st)
	}
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	if st, has := nodes(); st.Status != Current || has != "hk other, jp other, us other" || e.since() != "" {
		t.Errorf("saved for the new page: %+v, %s", st, has)
	}

	// Once it is saved, looking at it is no reason to run it, and it runs again when
	// it is time.
	if st, _ := look(); st.Status != Current || st.Refreshing || e.since() != "" {
		t.Errorf("a look at a saved one: %+v", st)
	}
	l.later(t, week)
	l.Refresh(t.Context())
	l.fetcher.Wait()
	if st, _ := nodes(); st.Status != Current || st.Error != "" || e.since() != "servers" {
		t.Errorf("a week later: %+v", st)
	}
}

// Whoever has the wrong script knows it at once, but nobody has to wait for a site
// that is down.
func TestScriptWhileDown(t *testing.T) {
	l, e := newLibrary(t)
	spec := source.Spec{Name: "VPN", Kind: source.Script, Script: `async function main() {
		const page = await (await fetch('https://vpn.example/servers')).text()
		return [...page.matchAll(/<li>(\w+)/g)].map(([, name]) => ({ name, type: 'socks5', server: name + '.example', port: 1080 }))
	}`}
	src := addSource(t, l, spec)
	state := func() State { st, _, _ := l.Nodes(src); return st }
	if st := settled(t, state); st.Status != Failed || st.Error != "脚本未返回节点（vpn.example：服务器返回 HTTP 404）" {
		t.Errorf("added while the site is down: %+v", st)
	}
	e.put("servers", "<li>hk")
	l.Sources.Refresh(t.Context(), src)
	if st := state(); st.Status != Current || st.Count != 1 || st.Error != "" {
		t.Errorf("the site is there again: %+v", st)
	}
	// It has nodes until another script finds some.
	e.put("servers", "")
	spec.Script += "\n"
	src = must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	if st := settled(t, state); st.Status != Stale || st.Count != 1 || st.Error == "" {
		t.Errorf("another script while the site is down: %+v", st)
	}
}

// What is no good is so the next time as well, and nobody reads it again.
func TestReadOnce(t *testing.T) {
	l, _ := newLibrary(t)
	req := download.Request{Kind: download.Nodes, URL: "https://vpn.example/sub"}
	must[*store.Snapshot](t)(l.fetcher.Fetch(t.Context(), req))
	runs := 0
	for range 2 {
		v, err := readCopy(l, req, func([]byte) (string, int, error) { runs++; return fmt.Sprint(runs), 1, errors.New("no good") })
		if v != "1" || err == nil || err.Error() != "no good" {
			t.Errorf("%s, %v", v, err)
		}
	}
}

// What an address has now may be no good, and other than that some other time. It
// can be added for later, but nothing takes the place of what there is.
func TestJunk(t *testing.T) {
	l, e := newLibrary(t)
	e.put("sub", "<title>502 Bad Gateway</title>")
	e.put("ads.txt", "<title>502 Bad Gateway</title>")
	spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"}
	list := ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"}
	if st := settled(t, func() State { st, _, _ := l.PreviewNodes("", spec); return st }); st.Status != Failed || !strings.Contains(st.Error, "网页") {
		t.Errorf("a subscription: %+v", st)
	}
	if st := settled(t, func() State { st, _ := l.PreviewRules("", list); return st }); st.Status != Failed || !strings.Contains(st.Error, "网页") {
		t.Errorf("a list: %+v", st)
	}
	// Whether it is a subscription at all shows in its format.
	for path, c := range map[string]struct{ body, format, why string }{
		"page":  {"<title>Servers</title>", "", "网页"},
		"api":   {`[{"host": "hk.example"}]`, "", "缺少 type"},
		"empty": {"proxies: []", "Mihomo", "没有节点"},
		"odd":   {"proxies: [{name: a, type: ss, server: a.example}]", "Mihomo", "没有可用的节点"},
	} {
		e.put(path, c.body)
		spec := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/" + path}
		st := settled(t, func() State { st, _, _ := l.PreviewNodes("", spec); return st })
		if st.Status != Failed || st.Fetched == 0 || st.Format != c.format || !strings.Contains(st.Error, c.why) {
			t.Errorf("%s: %+v", path, st)
		}
	}
	src, set := addSource(t, l, spec), addSet(t, l, list)
	nodes := func() State { st, _, _ := l.Nodes(src); return st }
	rules := func() State { st, _ := l.Rules(set); return st }
	if a, b := settled(t, nodes), settled(t, rules); a.Status != Failed || b.Status != Failed || !strings.Contains(a.Error, "网页") || !strings.Contains(b.Error, "网页") {
		t.Errorf("added: %+v, %+v", a, b)
	}
	e.put("sub", trojan)
	e.put("ads.txt", ads)
	l.Sources.Refresh(t.Context(), src)
	l.RuleSets.Refresh(t.Context(), set)
	if a, b := nodes(), rules(); a.Count != 2 || b.Count != 2 || a.Status != Current || b.Status != Current {
		t.Errorf("later: %+v, %+v", a, b)
	}
	e.put("sub", "{}")
	e.put("ads.txt", "{}")
	l.Sources.Refresh(t.Context(), src)
	l.RuleSets.Refresh(t.Context(), set)
	if a, b := nodes(), rules(); a.Count != 2 || b.Count != 2 || a.Status != Stale || b.Status != Stale {
		t.Errorf("no good again: %+v, %+v", a, b)
	}
	// Whoever opens them sees what there is for now, and why.
	a := settled(t, func() State { st, _, _ := l.PreviewNodes(src.ID, spec); return st })
	b := settled(t, func() State { st, _ := l.PreviewRules(set.ID, list); return st })
	if a.Status != Stale || b.Status != Stale || a.Count != 2 || b.Count != 2 || a.Error == "" || b.Error == "" {
		t.Errorf("a look at them: %+v, %+v", a, b)
	}
}

// A plan shows what would come of entries, and leaves the library alone. What
// it downloaded for them is there when they are added.
func TestPlan(t *testing.T) {
	l, e := newLibrary(t)
	have := addSet(t, l, ruleset.Spec{Name: "谷歌", Kind: ruleset.Manual, Text: "+.google.example"})
	airport := source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"}
	list := ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"}
	plan := l.Plan()
	src, set := addSource(t, plan, airport), addSet(t, plan, list)
	text := func(src *Source, set *RuleSet) string {
		return "proxy-providers:\n  a: {type: http, url: " + source.Ref(src.ID) + "}\nrule-providers:\n  ads: {type: http, url: " + ruleset.Ref(set.ID) +
			"}\n  google: {type: http, url: " + ruleset.Ref(have.ID) + "}\n"
	}
	c := l.config(t, text(src, set))
	if s := plan.Supply(t.Context(), c); s.Err() != nil || len(s.Nodes["a"]) != 2 || s.RuleSets["ads"].Count != 2 || s.RuleSets["google"].Count != 1 {
		t.Errorf("planned: %v %+v %+v", s.Err(), s.Nodes, s.RuleSets)
	}
	if _, err := plan.Sources.Add(source.Spec{Name: "坏的", Kind: source.Subscription, URL: "ftp://airport.example"}, ""); err == nil {
		t.Error("planned what there can be no entry of")
	}
	if s := l.Supply(AtHand, c); s.Providers["a"].Status != Missing || s.RuleSets["ads"].Status != Missing || s.RuleSets["google"].Status != Local {
		t.Errorf("the library has what was planned: %+v %+v", s.Providers, s.RuleSets)
	}
	if sources, sets := must[[]*Source](t)(l.Sources.List()), must[[]*RuleSet](t)(l.RuleSets.List()); len(sources) != 0 || len(sets) != 1 {
		t.Errorf("left %d sources and %d rule sets", len(sources), len(sets))
	}
	if got := e.since(); got != "ads.txt sub" {
		t.Errorf("downloaded %q", got)
	}
	s := l.Supply(AtHand, l.config(t, text(addSource(t, l, airport), addSet(t, l, list))))
	if got := e.since(); s.Err() != nil || got != "" {
		t.Errorf("added: %v, downloaded %q again", s.Err(), got)
	}
}

func TestReferences(t *testing.T) {
	l, _ := newLibrary(t)
	failing := addSet(t, l, ruleset.Spec{Name: "失效", Kind: ruleset.Remote, URL: "https://lists.example/gone.txt"})
	settled(t, func() State { st, _ := l.Rules(failing); return st })
	c := l.config(t, `proxy-providers:
  gone: {type: http, url: mio://sources/nothing}
  slot: {type: http, url: `+source.Slot+`}
  inline: {type: http, url: "https://airport.example/sub"}
rule-providers:
  lost: {type: http, url: mio://rulesets/nothing}
  own: {type: http, url: "https://lists.example/ads.txt"}
  fails: {type: http, url: `+ruleset.Ref(failing.ID)+`}
`)
	s := l.Supply(AtHand, c)
	var found []string
	for _, d := range s.Check("", "") {
		if d.Level != "error" || d.Line == 0 || d.Code == "" {
			t.Errorf("%+v", d)
		}
		found = append(found, d.Message)
	}
	// The others are for the config to check.
	if want := []string{"来源“gone”不在节点库中，可能已被删除", "规则集“lost”不在规则库中，可能已被删除", "规则集“失效”下载失败：服务器返回 HTTP 404，链接可能已失效"}; !slices.Equal(found, want) {
		t.Errorf("found %q, want %q", found, want)
	}
	for name, want := range map[string]string{"gone": "不在节点库中，可能已被删除", "slot": "未选择来源", "inline": "直接定义在配置中，请先移至节点库"} {
		if st := s.Providers[name]; st.Status != Missing || st.Error != want || s.Nodes[name] != nil {
			t.Errorf("%s: %+v", name, st)
		}
	}
	for name, want := range map[string]string{"lost": "不在规则库中，可能已被删除", "own": "直接定义在配置中，请先移至规则库"} {
		if st := s.RuleSets[name]; st.Status != Missing || st.Error != want {
			t.Errorf("%s: %+v", name, st)
		}
		if set, err := s.RuleSet(*c.RuleProvider(name)); set != nil || err == nil || err.Error() != want {
			t.Errorf("%s: %v %v", name, set, err)
		}
	}
	if err := s.Err(); err == nil || !strings.Contains(err.Error(), "不在节点库中") {
		t.Errorf("for devices: %v", err)
	}
}

// Whoever only looks does not wait, and is not told of what is on its way as
// if something were wrong. Whoever needs it waits.
func TestSupply(t *testing.T) {
	l, e := newLibrary(t)
	src := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"})
	settled(t, func() State { st, _, _ := l.Nodes(src); return st })
	// As after a backup was restored.
	if _, err := l.store.DB().Exec(`DELETE FROM upstream`); err != nil {
		t.Fatal(err)
	}
	free := e.hold("sub")
	c := l.config(t, "proxy-providers:\n  a: {type: http, url: "+source.Ref(src.ID)+"}\n")
	s := l.Supply(AtHand, c)
	if s.Providers["a"].Status != Pending || len(s.Check("", "error")) != 0 {
		t.Errorf("right away: %+v %+v", s.Providers["a"], s.Check("", "error"))
	}
	if d := s.Check("error", "warning"); len(d) != 1 || d[0].Level != "error" || d[0].Code != profile.Unavailable || !strings.Contains(d[0].Message, "正在下载") {
		t.Errorf("for publishing: %+v", d)
	}
	free()
	s = l.Supply(t.Context(), c)
	if s.Err() != nil || len(s.Check("error", "error")) != 0 || len(s.Nodes["a"]) != 2 {
		t.Errorf("after waiting: %v %+v", s.Err(), s.Nodes)
	}
}

// Mio has the Geo databases that devices need, and says when it cannot get one.
func TestSupplyOfDatabases(t *testing.T) {
	l, e := newLibrary(t)
	c := l.config(t, "rules: ['GEOSITE,cn,DIRECT', 'IP-ASN,13335,DIRECT', 'MATCH,DIRECT']\n")
	freeSite, freeASN := e.hold("geosite.dat"), e.hold("GeoLite2-ASN.mmdb")
	s := l.Supply(AtHand, c)
	if d := s.Check("", "error"); len(d) != 0 {
		t.Errorf("on their way: %+v", d)
	}
	freeASN()
	eventually(t, func() bool { return len(l.Supply(AtHand, c).Check("", "error")) == 1 })
	freeSite()
	s = l.Supply(t.Context(), c)
	if site, err := s.GeoSite(); err != nil || site == nil {
		t.Errorf("the one there is: %v", err)
	}
	want := "GEO 数据库 asn 下载失败：服务器返回 HTTP 404，链接可能已失效。缺少该数据库的设备无法加载配置"
	if d := s.Check("error", "warning"); len(d) != 1 || d[0].Level != "warning" || d[0].Code != profile.Unavailable || d[0].Line != 1 || d[0].Message != want {
		t.Errorf("one there is none of: %+v", d)
	}
	// Mio looks up countries in one, and devices in another.
	e.since()
	s = l.Supply(t.Context(), l.config(t, "rules: ['GEOIP,cn,DIRECT']\n"))
	if got := e.since(); got != "geoip.metadb" {
		t.Errorf("for devices: %s", got)
	}
	if ip, err := s.GeoIP(); err != nil || ip == nil || e.since() != "geoip.dat" {
		t.Errorf("for Mio: %v", err)
	}
}

func TestUsers(t *testing.T) {
	l, _ := newLibrary(t)
	src := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"})
	uses := "proxy-providers:\n  a: {type: http, url: " + source.Ref(src.ID) + "}\n"
	var shares []string
	users := func(want ...string) {
		t.Helper()
		all, err := l.Users()
		if by := all[src.ID]; err != nil || !slices.Equal(by.Profiles, want) || !slices.Equal(by.Shares, shares) {
			t.Errorf("used by %v, want %v and %v (%v)", all, want, shares, err)
		}
	}
	a := must[*store.Profile](t)(l.store.CreateProfile("手机", uses, ""))
	must[*store.Profile](t)(l.store.CreateProfile("电脑", "# "+source.Ref(src.ID)+"\nrules: []\n", ""))
	users("手机")
	// The draft of a published profile goes on without it.
	must[*store.VersionInfo](t)(l.store.Publish(a.ID, 1, ""))
	must[int64](t)(l.store.SaveDraft(a.ID, "rules: []\n", 1))
	users("手机")
	// Others get its nodes, for now or not.
	must[*store.Device](t)(l.store.CreateDevice(store.DeviceSpec{Name: "家人", Sources: []store.SharedSource{{ID: src.ID}}, Disabled: true}))
	shares = []string{"家人"}
	users("手机")
	must[*store.VersionInfo](t)(l.store.Publish(a.ID, 2, ""))
	users()
	// What cannot be read may use whatever it mentions.
	must[int64](t)(l.store.SaveDraft(a.ID, uses+"foo: bar: baz\n", 2))
	users("手机")
}

// Nobody gets a node they were not to have because it goes by another name now.
func TestNodesLeftOutOfShares(t *testing.T) {
	l, _ := newLibrary(t)
	const list = "- {name: %s, type: ss, server: a.example, port: 1, cipher: aes-128-gcm, password: p}\n- {name: %s, type: ss, server: b.example, port: 1, cipher: aes-128-gcm, password: p}\n"
	spec := source.Spec{Name: "自建", Kind: source.Nodes, Nodes: fmt.Sprintf(list, "家", "公司")}
	src := addSource(t, l, spec)
	share := must[*store.Device](t)(l.store.CreateDevice(store.DeviceSpec{Name: "朋友", Sources: []store.SharedSource{{ID: src.ID, Without: []string{"公司"}}}}))
	spec.Nodes = fmt.Sprintf(list, "家", "办公室")
	must[*Source](t)(l.Sources.Update(t.Context(), src.ID, src.Rev, spec))
	if d := must[*store.Device](t)(l.store.Device(share.ID)); !slices.Equal(d.Sources[0].Without, []string{"办公室"}) {
		t.Errorf("left out: %+v", d.Sources)
	}
}

// What is in the library stays current whether or not a profile uses it.
func TestRefresh(t *testing.T) {
	l, e := newLibrary(t)
	src := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"})
	set := addSet(t, l, ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"})
	addSet(t, l, ruleset.Spec{Name: "自定义", Kind: ruleset.Manual, Text: "a.com"})
	settled(t, func() State { st, _, _ := l.Nodes(src); return st })
	settled(t, func() State { st, _ := l.Rules(set); return st })
	// Nobody asked for a Geo database yet.
	if got := e.since(); got != "ads.txt sub" {
		t.Errorf("first: %s", got)
	}
	l.Refresh(t.Context())
	if got := e.since(); got != "" {
		t.Errorf("nothing is outdated, but downloaded %s", got)
	}
	if _, err := l.GeoCopy(t.Context(), "geosite"); err != nil {
		t.Fatal(err)
	}
	e.since()
	l.later(t, week)
	l.Refresh(t.Context())
	if got := e.since(); got != "ads.txt geosite.dat sub" {
		t.Errorf("a week later: %s", got)
	}

	// A copy is as old as its interval less the time the download took when
	// Mio looks again. Left until the next look, it would always be late.
	l.later(t, source.DefaultInterval-refreshEvery)
	l.Refresh(t.Context())
	if got := e.since(); got != "" {
		t.Errorf("one look too early: %s", got)
	}
	l.later(t, refreshEvery-3*time.Second)
	l.Refresh(t.Context())
	if got := e.since(); got != "sub" {
		t.Errorf("an hour later: %s", got)
	}
}

// A backup brings entries that ask for something else than Mio has for them, or
// than is on its way.
func TestRestored(t *testing.T) {
	l, e := newLibrary(t)
	sub := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"})
	settled(t, func() State { st, _, _ := l.Nodes(sub); return st })
	e.hold("slow.txt")
	list := addSet(t, l, ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/slow.txt"})
	e.since()

	e.put("other", "trojan://secret@jp.example:443#JP\n")
	sub.Spec.URL, list.Spec.URL = "https://airport.example/other", "https://lists.example/ads.txt"
	// The store does not tell the library.
	sub = must[*Source](t)(l.Sources.Shelf.Update(sub.ID, sub.Rev, sub.Spec, store.Follow{}))
	list = must[*RuleSet](t)(l.RuleSets.Shelf.Update(list.ID, list.Rev, list.Spec, store.Follow{}))
	l.Restored()
	if st := settled(t, func() State { st, _, _ := l.Nodes(sub); return st }); st.Status != Current || st.Count != 1 {
		t.Errorf("another address: %+v", st)
	}
	if st := settled(t, func() State { st, _ := l.Rules(list); return st }); st.Status != Current || st.Count != 2 {
		t.Errorf("another one than on its way: %+v", st)
	}
	if got := strings.TrimPrefix(e.since(), "ads.txt other"); got != "" && got != " slow.txt" {
		t.Errorf("downloaded%s as well", got)
	}
	// Nothing is left to do then.
	l.Restored()
	l.fetcher.Wait()
	if got := e.since(); got != "" {
		t.Errorf("downloaded %s again", got)
	}
}

func TestPrune(t *testing.T) {
	l, _ := newLibrary(t)
	list := func(name string) ruleset.Spec {
		return ruleset.Spec{Name: name, Kind: ruleset.Remote, URL: "https://" + name + ".example/ads.txt"}
	}
	kept, deleted := addSet(t, l, list("kept")), addSet(t, l, list("deleted"))
	sub := addSource(t, l, source.Spec{Name: "机场", Kind: source.Subscription, URL: "https://airport.example/sub"})
	l.RuleSets.Refresh(t.Context(), kept)
	l.RuleSets.Refresh(t.Context(), deleted)
	l.Sources.Refresh(t.Context(), sub)
	l.GeoCopy(t.Context(), "geosite")
	if err := l.RuleSets.Delete(deleted.ID); err != nil {
		t.Fatal(err)
	}
	l.later(t, week)
	// Someone is looking at one but has not saved it yet.
	settled(t, func() State { st, _ := l.PreviewRules("", list("tried")); return st })

	l.prune()
	keeps := map[string]download.Request{"geosite": must[download.Request](t)(l.databaseRequest("geosite"))}
	keeps["rule set"], _ = l.RuleSets.own(kept)
	keeps["source"], _ = l.Sources.own(sub)
	keeps["tried"], _ = list("tried").Download()
	for name, req := range keeps {
		if l.fetcher.State(req) == nil {
			t.Errorf("%s: forgotten", name)
		}
	}
	if req, _ := l.RuleSets.own(deleted); l.fetcher.State(req) != nil {
		t.Error("a deleted list was kept")
	}
}

func TestDatabases(t *testing.T) {
	l, e := newLibrary(t)
	database := func() Database {
		list := must[[]Database](t)(l.Databases())
		return list[slices.IndexFunc(list, func(d Database) bool { return d.Name == "geosite" })]
	}
	def := geo.Default("geosite")
	if d := database(); d.URL != def || d.Default != def || d.Fetched != 0 {
		t.Errorf("at first: %+v", d)
	}
	// Whoever looks into it has it downloaded.
	free := e.hold("geosite.dat")
	_, err := l.SiteCodes()
	if missing, ok := errors.AsType[NoDatabase](err); !ok || missing.Status != Pending {
		t.Errorf("before the download: %v", err)
	}
	free()
	eventually(t, func() bool { _, err := l.SiteCodes(); return err == nil })
	if codes, _ := l.SiteCodes(); !slices.Equal(codes, []string{"cn", "openai"}) {
		t.Errorf("categories: %v", codes)
	}

	// It stays where it is until the new address has one.
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/nothing.dat", false); err == nil || database().URL != def {
		t.Errorf("moved to an address without a database: %v, %+v", err, database())
	}
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/geoip.dat", false); err == nil || database().URL != def {
		t.Errorf("moved to another database: %v, %+v", err, database())
	}
	// Not even when that has a good copy of the other one.
	if err := l.MoveDatabase(t.Context(), "geoip", "https://mirror.example/geoip.dat", false); err != nil {
		t.Fatal(err)
	}
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/geoip.dat", false); err == nil || database().URL != def {
		t.Errorf("moved to where the other one is: %v, %+v", err, database())
	}
	e.put("small.dat", string(geotest.GeoSite(map[string][]string{"private": {"domain:lan"}})))
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/small.dat", false); err != nil {
		t.Fatal(err)
	}
	if codes := must[[]string](t)(l.SiteCodes()); database().URL != "https://mirror.example/small.dat" || !slices.Equal(codes, []string{"private"}) {
		t.Errorf("moved: %+v, %v", database(), codes)
	}
	if err := l.MoveDatabase(t.Context(), "geosite", def, false); err != nil || database().URL != def {
		t.Errorf("back: %v, %+v", err, database())
	}
	if from := must[map[string]store.GeoAddress](t)(l.store.GeoAddresses()); from["geosite"].URL != "" {
		t.Errorf("the default was stored: %v", from)
	}
}

// A database is in memory once, however many devices download it.
func TestSharedDatabase(t *testing.T) {
	l, e := newLibrary(t)
	l.ensureDatabase(t.Context(), "geosite")
	load := func() *store.Snapshot { return must[*store.Snapshot](t)(l.GeoFile("geosite")) }
	one := load()
	if load() != one {
		t.Error("read again while it is in use")
	}
	e.put("geosite.dat", string(geotest.GeoSite(map[string][]string{"private": {"domain:lan"}})))
	if err := l.RefreshDatabase(t.Context(), "geosite"); err != nil {
		t.Fatal(err)
	}
	if next := load(); bytes.Equal(next.Body, one.Body) {
		t.Error("still the one before")
	}
	runtime.KeepAlive(one)
}

// Someone changes the address because the download hangs.
func TestMoveWhileItHangs(t *testing.T) {
	l, e := newLibrary(t)
	e.hold("geosite.dat")
	l.SiteCodes()
	e.put("mirror.dat", string(geotest.GeoSite(map[string][]string{"private": {"domain:lan"}})))
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/mirror.dat", false); err != nil {
		t.Fatal(err)
	}
	req := must[download.Request](t)(l.databaseRequest("geosite"))
	eventually(t, func() bool { return !l.fetcher.Running(req) })
	if codes := must[[]string](t)(l.SiteCodes()); !slices.Equal(codes, []string{"private"}) || l.fetcher.Outdated(req, week) {
		t.Errorf("after the move: %v, %+v", codes, l.fetcher.State(req))
	}
}

// A reverse proxy gives up before a slow mirror is done.
func TestMoveWithoutTheCaller(t *testing.T) {
	l, e := newLibrary(t)
	free := e.hold("slow.dat")
	small := string(geotest.GeoSite(map[string][]string{"private": {"domain:lan"}}))
	e.put("slow.dat", small)
	e.put("fast.dat", small)
	database := func() Database {
		list := must[[]Database](t)(l.Databases())
		return list[slices.IndexFunc(list, func(d Database) bool { return d.Name == "geosite" })]
	}
	impatient := func(url string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if err := l.MoveDatabase(ctx, "geosite", url, false); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: %v", url, err)
		}
	}
	// What someone asks for last counts, whichever comes first.
	impatient("https://mirror.example/slow.dat")
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/fast.dat", false); err != nil {
		t.Fatal(err)
	}
	if d := database(); d.URL != "https://mirror.example/fast.dat" || d.Refreshing {
		t.Errorf("moved to the fast one: %+v", d)
	}
	impatient("https://mirror.example/slow.dat")
	if d := database(); d.URL != "https://mirror.example/fast.dat" || !d.Refreshing || d.Next != "https://mirror.example/slow.dat" {
		t.Errorf("on the way: %+v", d)
	}
	free()
	eventually(t, func() bool { return database().URL == "https://mirror.example/slow.dat" && !database().Refreshing })
	if d := database(); d.Next != "" || d.NextError != "" {
		t.Errorf("there: %+v", d)
	}

	// What became of it is there for whoever comes later, unless it was said.
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/none.dat", false); err == nil || database().Next != "" {
		t.Errorf("nothing there: %v, %+v", err, database())
	}
	for _, taken := range []string{"https://mirror.example/slow.dat", "https://mirror.example/fast.dat"} {
		free := e.hold("none.dat")
		impatient("https://mirror.example/none.dat")
		free()
		eventually(t, func() bool { return !database().Refreshing })
		if d := database(); d.URL != "https://mirror.example/slow.dat" || d.Next != "https://mirror.example/none.dat" || d.NextError != "服务器返回 HTTP 404，链接可能已失效" {
			t.Errorf("nothing there: %+v", d)
		}
		// Staying and going elsewhere both settle it.
		if err := l.MoveDatabase(t.Context(), "geosite", taken, false); err != nil {
			t.Fatal(err)
		}
		if d := database(); d.URL != taken || d.Next != "" || d.NextError != "" || d.Refreshing {
			t.Errorf("settled: %+v", d)
		}
	}
	// So does staying while the other one is still on its way.
	free = e.hold("slow.dat")
	impatient("https://mirror.example/slow.dat")
	if err := l.MoveDatabase(t.Context(), "geosite", "https://mirror.example/fast.dat", false); err != nil {
		t.Fatal(err)
	}
	free()
	l.fetcher.Wait()
	if d := database(); d.URL != "https://mirror.example/fast.dat" || d.Next != "" || d.Refreshing {
		t.Errorf("stayed: %+v", d)
	}
}

// Devices get a new file when, and only when, something in it can differ.
func TestFingerprint(t *testing.T) {
	l, e := newLibrary(t)
	set := must[*RuleSet](t)(l.RuleSets.Add(ruleset.Spec{Name: "广告", Kind: ruleset.Remote, URL: "https://lists.example/ads.txt"}, ""))
	other := must[*RuleSet](t)(l.RuleSets.Add(ruleset.Spec{Name: "别的", Kind: ruleset.Manual, Text: "a.com"}, ""))
	c := l.config(t, "rule-providers:\n  ads: {type: http, url: "+ruleset.Ref(set.ID)+"}\nrules:\n  - RULE-SET,ads,REJECT\n")
	l.Ensure(t.Context(), c)
	last := l.Fingerprint(c)
	step := func(what string, changes bool, do func()) {
		t.Helper()
		do()
		now := l.Fingerprint(c)
		if (now != last) != changes {
			t.Errorf("%s: changed is %v", what, now != last)
		}
		last = now
	}
	step("nothing", false, func() {})
	step("the same content again", false, func() { l.RuleSets.Refresh(t.Context(), set) })
	step("an entry it does not use", false, func() {
		must[*RuleSet](t)(l.RuleSets.Update(t.Context(), other.ID, other.Rev, ruleset.Spec{Name: "别的", Kind: ruleset.Manual, Text: "b.com"}))
	})
	step("new content", true, func() { e.put("ads.txt", ads+"more.example\n"); l.RuleSets.Refresh(t.Context(), set) })
	step("a failed download", false, func() { e.put("ads.txt", ""); l.RuleSets.Refresh(t.Context(), set) })
	step("a list written here", true, func() {
		must[*RuleSet](t)(l.RuleSets.Update(t.Context(), set.ID, set.Rev, ruleset.Spec{Name: "广告", Kind: ruleset.Manual, Text: "c.com"}))
	})
	step("a Geo database", true, func() { l.GeoCopy(t.Context(), "geoip") })
}
