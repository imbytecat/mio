package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
)

func newFetcher(t *testing.T) *Fetcher {
	t.Helper()
	st, err := store.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(t.Context(), st, &http.Client{Timeout: 5 * time.Second})
}

func TestFetchKeepsTheLastGoodCopy(t *testing.T) {
	var fail, junk atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case fail.Load():
			http.Error(w, "down", http.StatusBadGateway)
		case junk.Load():
			w.Write([]byte("<html>try again later</html>"))
		default:
			w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=3")
			w.Write([]byte("proxies: []\n"))
		}
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: srv.URL + "/sub", Check: func(body []byte) error {
		if !strings.HasPrefix(string(body), "proxies:") {
			return errors.New("not a subscription")
		}
		return nil
	}}

	sn, err := f.Fetch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if string(sn.Body) != "proxies: []\n" || sn.Info != "upload=1; download=2; total=3" {
		t.Fatalf("snapshot = %+v", sn)
	}

	fail.Store(true)
	if _, err := f.Fetch(t.Context(), req); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("failed fetch: %v", err)
	}
	state := f.State(req)
	if state == nil || state.Error == "" || state.Fetched == 0 {
		t.Fatalf("state after a failure = %+v", state)
	}
	if last := f.Load(req); last == nil || string(last.Body) != "proxies: []\n" {
		t.Fatalf("the last good copy was lost: %+v", last)
	}

	// A page with an error is a failure, too.
	fail.Store(false)
	junk.Store(true)
	if _, err := f.Fetch(t.Context(), req); err == nil || err.Error() != "not a subscription" {
		t.Fatalf("junk: %v", err)
	}
	if last := f.Load(req); last == nil || string(last.Body) != "proxies: []\n" || last.Info == "" || last.Error != "not a subscription" {
		t.Fatalf("the last good copy was lost: %+v", last)
	}
	junk.Store(false)
	if sn, err := f.Fetch(t.Context(), req); err != nil || sn.Error != "" || f.State(req).Error != "" {
		t.Fatalf("still failing: %+v %v", sn, err)
	}
}

func TestRedirectsKeepTheAddressSecret(t *testing.T) {
	var referer atomic.Value
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referer.Store(r.Referer())
		w.Write([]byte("ok"))
	}))
	defer next.Close()
	first := httptest.NewServer(http.RedirectHandler(next.URL+"/list", http.StatusFound))
	defer first.Close()
	f := newFetcher(t)
	for _, own := range []string{"", "https://panel.example.com/"} {
		req := download.Request{Kind: download.Nodes, URL: first.URL + "/sub?token=secret"}
		if own != "" {
			req.Header = http.Header{"Referer": {own}}
		}
		if _, err := f.Fetch(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if got := referer.Load(); got != own {
			t.Errorf("the next server hears of %q, want %q", got, own)
		}
	}
}

func TestHangingHostsHoldUpNoOthers(t *testing.T) {
	asked, release := make(chan struct{}, 2*perHost), make(chan struct{})
	hangs := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		asked <- struct{}{}
		<-release
	}))
	defer hangs.Close()
	defer close(release)
	answers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	defer answers.Close()
	f := newFetcher(t)
	for i := range 2 * perHost {
		f.Prefetch(download.Request{Kind: download.Rules, URL: fmt.Sprintf("%s/%d", hangs.URL, i)}, time.Hour)
	}
	for range perHost {
		<-asked
	}
	if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Rules, URL: answers.URL + "/list"}); err != nil {
		t.Error(err)
	}
	if len(asked) > 0 {
		t.Errorf("%d more downloads from the host that hangs", len(asked))
	}
}

// A download that hangs for minutes failed when it was given up.
func TestFailuresCountFromTheirEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 10*time.Millisecond)))
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Geo, URL: srv.URL}
	start := time.Now().Unix()
	if _, err := f.Fetch(t.Context(), req); err == nil {
		t.Fatal("no failure")
	}
	if sn := f.State(req); sn == nil || sn.Attempted <= start {
		t.Errorf("failed at %+v, asked at %d", sn, start)
	}
}

func TestEnsureDownloadsOnlyWithoutACopy(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte("payload: []\n"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Rules, URL: srv.URL + "/rules.yaml"}
	for range 3 {
		f.Ensure(t.Context(), req)
	}
	if n := hits.Load(); n != 1 || f.Load(req) == nil {
		t.Fatalf("%d downloads, want 1", n)
	}

	// A failure is not retried right away.
	fail.Store(true)
	other := download.Request{Kind: download.Rules, URL: srv.URL + "/other.yaml"}
	f.Ensure(t.Context(), other)
	f.Ensure(t.Context(), other)
	if n := hits.Load(); n != 2 || f.Load(other) != nil {
		t.Fatalf("%d downloads, want 2", n)
	}
	// One that someone tries again by hand is worth waiting for.
	fail.Store(false)
	f.refetch(other)
	f.Ensure(t.Context(), other)
	if n := hits.Load(); n != 3 || f.Load(other) == nil {
		t.Fatalf("%d downloads, want 3", n)
	}
}

func TestConcurrentFetchesShareOneDownload(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: srv.URL + "/sub"}

	var wg, started sync.WaitGroup
	started.Add(5)
	for range 5 {
		wg.Go(func() {
			started.Done()
			if _, err := f.Fetch(t.Context(), req); err != nil {
				t.Error(err)
			}
		})
	}
	// Let every caller join the flight before the server answers.
	started.Wait()
	deadline := time.Now().Add(time.Minute)
	for !f.Running(req) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := hits.Load(); n != 1 {
		t.Fatalf("%d downloads, want 1", n)
	}
	if f.Running(req) {
		t.Fatal("still marked as running")
	}
}

func TestFetchGoesOnWithoutTheCallerWhoStartedIt(t *testing.T) {
	asked, release := make(chan struct{}, 2), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-release
		w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: srv.URL + "/sub"}

	ctx, leave := context.WithCancel(t.Context())
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := f.Fetch(ctx, req); first <- err }()
	<-asked
	go func() { _, err := f.Fetch(t.Context(), req); second <- err }()
	// Let the second caller join the flight before the first one leaves.
	time.Sleep(50 * time.Millisecond)
	leave()
	if err := <-first; err == nil {
		t.Error("a caller who left was not let go")
	}
	close(release)
	if err := <-second; err != nil {
		t.Error(err)
	}
}

// Services know the client by the version the tests run.
func TestUserAgentIsUpToDate(t *testing.T) {
	tools, err := os.ReadFile("../../mise.toml")
	if err != nil {
		t.Fatal(err)
	}
	if version, _ := strings.CutPrefix(userAgent, "clash.meta/v"); !strings.Contains(string(tools), `"github:MetaCubeX/mihomo" = "`+version+`"`) {
		t.Errorf("mise.toml has another version of Mihomo than %s", userAgent)
	}
}

func TestFetchSendsMihomoUserAgentAndCustomHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != userAgent || r.Header.Get("X-Token") != "abc" || r.Host != "cdn.example" {
			http.Error(w, "bad headers", http.StatusForbidden)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	header := map[string][]string{"X-Token": {"abc"}, "host": {"cdn.example"}}
	if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: srv.URL, Header: header}); err != nil {
		t.Fatal(err)
	}
}

func TestFetchRejectsEmptyAndOversizedBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			w.Write(make([]byte, limit(download.Nodes)+1))
		}
	}))
	defer srv.Close()
	f := newFetcher(t)
	if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: srv.URL + "/empty"}); err == nil {
		t.Error("an empty body was accepted")
	}
	if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: srv.URL + "/big"}); err != errTooLarge {
		t.Errorf("oversized body: %v", err)
	}
}

// What cannot be read, whatever it does, is no more than a failed download.
func TestFetchOutlivesItsCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("list")) }))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: srv.URL, Check: func(body []byte) error { panic("no " + string(body)) }}
	if _, err := f.Fetch(t.Context(), req); !errors.Is(err, logs.ErrCrash) {
		t.Errorf("a check that crashes: %v", err)
	}
	req.Check = nil
	if sn, err := f.Fetch(t.Context(), req); err != nil || string(sn.Body) != "list" {
		t.Errorf("afterwards: %v", err)
	}
}

func TestErrorsDoNotLeakTheURL(t *testing.T) {
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: "http://" + closedPort + "/sub?token=secret-token-value"}
	_, err := f.Fetch(context.Background(), req)
	if err == nil {
		t.Fatal("fetch from a closed port succeeded")
	}
	if strings.Contains(err.Error(), "secret-token-value") {
		t.Fatalf("error leaks the token: %v", err)
	}
	if st := f.State(req); st == nil || strings.Contains(st.Error, "secret-token-value") {
		t.Fatalf("stored error leaks the token: %+v", st)
	}
}

// Whoever comes to ask elsewhere keeps the copy there is until something comes
// from there.
func TestAnotherWay(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()
	f := newFetcher(t)
	from := func(path string) download.Request {
		return download.Request{Kind: download.Nodes, For: "me", URL: srv.URL + path}
	}
	has := func(want string) {
		t.Helper()
		if sn := f.Load(from("/a")); sn == nil || string(sn.Body) != want {
			t.Errorf("the copy is %+v, want %s", sn, want)
		}
	}
	f.Fetch(t.Context(), from("/a"))
	if f.Outdated(from("/a"), time.Hour) || !f.Outdated(from("/b"), time.Hour) {
		t.Error("what comes from elsewhere is current, or what is current is not")
	}
	fail.Store(true)
	f.Fetch(t.Context(), from("/b"))
	if has("/a"); !f.Outdated(from("/b"), time.Hour) {
		t.Error("a failure made the old copy current")
	}
	fail.Store(false)
	f.Fetch(t.Context(), from("/b"))
	if has("/b"); f.Outdated(from("/b"), time.Hour) {
		t.Error("the new copy is outdated")
	}
}

// Whoever says what they want has it, with as few downloads as can be. What
// someone looked at becomes their copy, if it is good for them.
func TestObtain(t *testing.T) {
	var fail atomic.Bool
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()
	f := newFetcher(t)
	seen := download.Request{Kind: download.Nodes, URL: srv.URL + "/sub"}
	mine := seen
	mine.For = "me"
	obtain := func(what string, req download.Request, age time.Duration, downloads int32) *store.Snapshot {
		t.Helper()
		before := hits.Load()
		f.Obtain(req, seen, age)
		for deadline := time.Now().Add(time.Minute); f.Running(req) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		if n := hits.Load() - before; n != downloads {
			t.Errorf("%s: %d downloads, want %d", what, n, downloads)
		}
		return f.Load(req)
	}
	if sn := obtain("nothing there", mine, time.Hour, 1); sn == nil || string(sn.Body) != "/sub" {
		t.Errorf("nothing there: %+v", sn)
	}
	f.Fetch(t.Context(), seen)
	if sn := obtain("the copy is current", mine, time.Hour, 0); sn == nil || string(sn.Body) != "/sub" {
		t.Errorf("the copy is current: %+v", sn)
	}
	yours, picky := mine, mine
	yours.For, picky.For = "you", "nobody"
	picky.Check = func([]byte) error { return errors.New("no") }
	if sn := obtain("what was seen is no good", picky, time.Hour, 1); sn != nil {
		t.Errorf("no good, but %+v", sn)
	}
	if obtain("what was seen is too old", yours, 0, 1); f.State(seen) == nil {
		t.Error("taken although it is too old")
	}
	theirs := mine
	theirs.For = "them"
	if sn := obtain("what was seen", theirs, time.Hour, 0); sn == nil || string(sn.Body) != "/sub" || f.State(seen) != nil {
		t.Errorf("not taken: %+v, %+v", sn, f.State(seen))
	}

	// Someone tries another address, which does not work, and goes back.
	fail.Store(true)
	other := mine
	other.URL += "2"
	if sn := obtain("another address", other, time.Hour, 1); sn == nil || string(sn.Body) != "/sub" || sn.Error == "" {
		t.Errorf("another address: %+v", sn)
	}
	fail.Store(false)
	if sn := obtain("the address from before", mine, time.Hour, 1); sn == nil || sn.Error != "" {
		t.Errorf("the address from before: %+v", sn)
	}
	// What was there to see before that failed is better than nothing.
	f.Fetch(t.Context(), seen)
	fail.Store(true)
	f.Fetch(t.Context(), seen)
	late := mine
	late.For = "late"
	if sn := obtain("what was seen before it failed", late, time.Hour, 1); sn == nil || string(sn.Body) != "/sub" || sn.Error == "" {
		t.Errorf("what was seen before it failed: %+v", sn)
	}
}

// Without room on the disk, nothing that is downloaded can be kept. That is no
// reason to download it again whenever someone looks.
func TestDownloadsThatCannotBeKept(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		io.WriteString(w, "body")
	}))
	defer srv.Close()
	f := newFetcher(t)
	full := func(yes int) {
		t.Helper()
		if _, err := f.store.DB().Exec(fmt.Sprintf(`PRAGMA query_only = %d`, yes)); err != nil {
			t.Fatal(err)
		}
	}
	fresh, had := download.Request{Kind: download.Rules, URL: srv.URL + "/new"}, download.Request{Kind: download.Rules, URL: srv.URL + "/old"}
	f.Fetch(t.Context(), had)
	full(1)
	hits.Store(0)
	for _, req := range []download.Request{fresh, had} {
		if _, err := f.Fetch(t.Context(), req); !errors.Is(err, store.ErrStorage) {
			t.Errorf("%s: %v", req.URL, err)
		}
		if sn := f.State(req); sn == nil || sn.Error != store.ErrStorage.Error() || sn.Attempted == 0 || (sn.Fetched > 0) != (req.URL == had.URL) {
			t.Errorf("%s: %+v", req.URL, sn)
		}
		if f.Prefetch(req, 0) {
			t.Errorf("%s: downloaded again", req.URL)
		}
		f.Ensure(t.Context(), req)
	}
	if n := hits.Load(); n != 2 {
		t.Errorf("%d downloads, want 2", n)
	}
	full(0)
	for _, req := range []download.Request{fresh, had} {
		if _, err := f.Fetch(t.Context(), req); err != nil || f.State(req).Error != "" {
			t.Errorf("with room again: %v %+v", err, f.State(req))
		}
	}
}

func TestPrefetchSkipsInvalidAndKnownURLs(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	if f.Prefetch(download.Request{Kind: download.Nodes, URL: "ftp://example.com/x"}, time.Hour) {
		t.Error("prefetch started for a non-http URL")
	}
	req := download.Request{Kind: download.Nodes, URL: srv.URL + "/sub"}
	if !f.Prefetch(req, time.Hour) {
		t.Fatal("prefetch did not start")
	}
	deadline := time.Now().Add(time.Minute)
	for (f.Running(req) || f.Load(req) == nil) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.Load(req) == nil {
		t.Fatal("prefetch did not store a copy")
	}
	if f.Prefetch(req, time.Hour) {
		t.Error("prefetch ran again although a copy exists")
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("%d downloads, want 1", n)
	}
	if !f.Prefetch(req, 0) {
		t.Error("prefetch did not replace a copy that is too old")
	}
}

// A clock that was set back leaves copies and failures from the future. They
// are as old as can be, or nothing would be downloaded until then.
func TestTimesToCome(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "body") }))
	defer srv.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Rules, URL: srv.URL + "/list"}
	if !f.Outdated(req, time.Hour) {
		t.Error("no copy at all is current")
	}
	for at, outdated := range map[time.Duration]bool{-time.Minute: false, -2 * time.Hour: true, 24 * time.Hour: true} {
		when := time.Now().Add(at).Unix()
		if err := f.store.PutSnapshot(&store.Snapshot{Key: req.Key(), Way: req.Way(), Fetched: when, Attempted: when, Body: []byte("x")}); err != nil {
			t.Fatal(err)
		}
		if got := f.Outdated(req, time.Hour); got != outdated {
			t.Errorf("a copy of %v: outdated = %v", at, got)
		}
	}
	for name, get := range map[string]func(download.Request){
		"ensure":   func(r download.Request) { f.Ensure(t.Context(), r) },
		"prefetch": func(r download.Request) { f.Prefetch(r, time.Hour); f.Fetch(t.Context(), r) },
	} {
		r := download.Request{Kind: download.Rules, URL: srv.URL + "/" + name}
		f.store.FailSnapshot(r.Key(), time.Now().Add(24*time.Hour).Unix(), "超时")
		get(r)
		if f.Load(r) == nil {
			t.Errorf("%s waits for a failure to come", name)
		}
	}
}

// Someone sets a proxy because the download hangs without one.
func TestAnotherWayWhileOneHangs(t *testing.T) {
	asked := make(chan struct{}, 1)
	hangs := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done()
	}))
	defer hangs.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "body") }))
	defer proxy.Close()
	f := newFetcher(t)
	direct := download.Request{Kind: download.Nodes, For: "me", URL: hangs.URL + "/sub"}
	first := make(chan error, 1)
	go func() { _, err := f.Fetch(t.Context(), direct); first <- err }()
	<-asked
	through := direct
	through.Proxy = proxy.URL
	seen := through
	seen.For = ""
	f.Obtain(through, seen, time.Hour)
	if !f.Running(direct) {
		t.Error("nothing is running")
	}
	if err := <-first; err != nil {
		t.Errorf("whoever waited for the first way got %v", err)
	}
	if sn := f.Load(direct); sn == nil || string(sn.Body) != "body" || sn.Error != "" {
		t.Errorf("snapshot = %+v", sn)
	}
	if f.Running(direct) || len(asked) > 0 {
		t.Error("the way that hangs was not left")
	}
}

// Whoever looked at an entry before it changed asks for what it was.
func TestAskingForWhatItWas(t *testing.T) {
	free := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-free
		io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()
	f := newFetcher(t)
	was := download.Request{Kind: download.Nodes, For: "me", URL: srv.URL + "/was"}
	now := was
	now.URL = srv.URL + "/now"
	seen := now
	seen.For = ""
	f.Obtain(now, seen, time.Hour)
	fl := f.start(was, false)
	close(free)
	<-fl.done
	if sn := f.Load(now); fl.err != nil || sn == nil || string(sn.Body) != "/now" || sn.Way != now.Way() {
		t.Errorf("%v, snapshot = %+v", fl.err, sn)
	}
}

// They go back at once, before the first way is left.
func TestThereAndBack(t *testing.T) {
	var hits atomic.Int32
	asked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(asked)
			<-r.Context().Done()
			return
		}
		io.WriteString(w, "body")
	}))
	defer srv.Close()
	f := newFetcher(t)
	direct := download.Request{Kind: download.Nodes, For: "me", URL: srv.URL + "/sub"}
	first := make(chan error, 1)
	go func() { _, err := f.Fetch(t.Context(), direct); first <- err }()
	<-asked
	other, seen := direct, direct
	other.URL += "2"
	seen.For = ""
	f.Obtain(other, seen, time.Hour)
	f.Obtain(direct, seen, time.Hour)
	if err := <-first; err != nil {
		t.Errorf("whoever waited got %v", err)
	}
	if sn, err := f.Fetch(t.Context(), direct); err != nil || string(sn.Body) != "body" || sn.Way != direct.Way() {
		t.Errorf("%v, snapshot = %+v", err, sn)
	}
}

// An entry changes while a download for it is checked, which has nothing for
// what it was before.
func TestObtainDuringTheCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "body") }))
	defer srv.Close()
	f := newFetcher(t)
	now := download.Request{Kind: download.Nodes, For: "me", URL: srv.URL + "/sub"}
	before, seen := now, now
	seen.For = ""
	before.Check = func([]byte) error {
		f.Obtain(now, seen, time.Hour)
		return errors.New("no")
	}
	if _, err := f.Fetch(t.Context(), before); err != nil {
		t.Errorf("whoever waited got %v", err)
	}
	if sn := f.State(now); sn == nil || sn.Fetched == 0 || sn.Error != "" {
		t.Errorf("snapshot = %+v", sn)
	}
}

func TestFetchThroughAProxy(t *testing.T) {
	var asked atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A forward proxy gets the whole address of what to download.
		asked.Store(r.URL.String())
		w.Write([]byte("proxies: []\n"))
	}))
	defer proxy.Close()
	f := newFetcher(t)
	req := download.Request{Kind: download.Nodes, URL: "http://sub.invalid/x?token=t", Proxy: proxy.URL}
	sn, err := f.Fetch(t.Context(), req)
	if err != nil || string(sn.Body) != "proxies: []\n" || asked.Load() != "http://sub.invalid/x?token=t" {
		t.Fatalf("fetch through the proxy: %v %v", err, asked.Load())
	}
}
