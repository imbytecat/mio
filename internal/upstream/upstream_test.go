package upstream

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	req := Request{Kind: KindProxy, URL: srv.URL + "/sub", Check: func(body []byte) error {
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
		f.Prefetch(Request{Kind: KindRule, URL: fmt.Sprintf("%s/%d", hangs.URL, i)})
	}
	for range perHost {
		<-asked
	}
	if _, err := f.Fetch(t.Context(), Request{Kind: KindRule, URL: answers.URL + "/list"}); err != nil {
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
	req := Request{Kind: KindGeo, URL: srv.URL}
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
	req := Request{Kind: KindRule, URL: srv.URL + "/rules.yaml"}
	for range 3 {
		f.Ensure(t.Context(), req)
	}
	if n := hits.Load(); n != 1 || f.Load(req) == nil {
		t.Fatalf("%d downloads, want 1", n)
	}

	// A failure is not retried right away.
	fail.Store(true)
	other := Request{Kind: KindRule, URL: srv.URL + "/other.yaml"}
	f.Ensure(t.Context(), other)
	f.Ensure(t.Context(), other)
	if n := hits.Load(); n != 2 || f.Load(other) != nil {
		t.Fatalf("%d downloads, want 2", n)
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
	req := Request{Kind: KindProxy, URL: srv.URL + "/sub"}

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
	deadline := time.Now().Add(2 * time.Second)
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
	req := Request{Kind: KindProxy, URL: srv.URL + "/sub"}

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

func TestFetchSendsMihomoUserAgentAndCustomHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != UserAgent || r.Header.Get("X-Token") != "abc" {
			http.Error(w, "bad headers", http.StatusForbidden)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	if _, err := f.Fetch(t.Context(), Request{Kind: KindProxy, URL: srv.URL, Header: map[string][]string{"X-Token": {"abc"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestFetchRejectsEmptyAndOversizedBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			w.Write(make([]byte, limit(KindProxy)+1))
		}
	}))
	defer srv.Close()
	f := newFetcher(t)
	if _, err := f.Fetch(t.Context(), Request{Kind: KindProxy, URL: srv.URL + "/empty"}); err == nil {
		t.Error("an empty body was accepted")
	}
	if _, err := f.Fetch(t.Context(), Request{Kind: KindProxy, URL: srv.URL + "/big"}); err != errTooLarge {
		t.Errorf("oversized body: %v", err)
	}
}

func TestErrorsDoNotLeakTheURL(t *testing.T) {
	// A port that refuses connections.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	f := newFetcher(t)
	req := Request{Kind: KindProxy, URL: "http://" + addr + "/sub?token=secret-token-value"}
	_, err = f.Fetch(context.Background(), req)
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

func TestRequestKey(t *testing.T) {
	base := Request{Kind: KindProxy, URL: "https://example.com/sub"}
	withHeader := Request{Kind: KindProxy, URL: base.URL, Header: map[string][]string{"Authorization": {"a"}}}
	sameHeaderOtherCase := Request{Kind: KindProxy, URL: base.URL, Header: map[string][]string{"authorization": {"a"}}}
	otherKind := Request{Kind: KindRule, URL: base.URL}
	if base.Key() == withHeader.Key() {
		t.Error("headers are not part of the key")
	}
	if withHeader.Key() != sameHeaderOtherCase.Key() {
		t.Error("header names should be case-insensitive")
	}
	if base.Key() == otherKind.Key() {
		t.Error("the kind is not part of the key")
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
	if f.Prefetch(Request{Kind: KindProxy, URL: "ftp://example.com/x"}) {
		t.Error("prefetch started for a non-http URL")
	}
	req := Request{Kind: KindProxy, URL: srv.URL + "/sub"}
	if !f.Prefetch(req) {
		t.Fatal("prefetch did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for (f.Running(req) || f.Load(req) == nil) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if f.Load(req) == nil {
		t.Fatal("prefetch did not store a copy")
	}
	if f.Prefetch(req) {
		t.Error("prefetch ran again although a copy exists")
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("%d downloads, want 1", n)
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
	req := Request{Kind: KindProxy, URL: "http://sub.invalid/x?token=t", Proxy: proxy.URL}
	sn, err := f.Fetch(t.Context(), req)
	if err != nil || string(sn.Body) != "proxies: []\n" || asked.Load() != "http://sub.invalid/x?token=t" {
		t.Fatalf("fetch through the proxy: %v %v", err, asked.Load())
	}
	// The way a copy came is not part of what it is.
	if req.Key() != (Request{Kind: KindProxy, URL: req.URL}).Key() {
		t.Error("the proxy is part of the key")
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	l.Close()
	_, err = f.Fetch(t.Context(), Request{Kind: KindProxy, URL: "http://sub.invalid/y", Proxy: closed})
	if err == nil || !strings.HasPrefix(err.Error(), "通过代理无法连接") {
		t.Errorf("unreachable proxy: %v", err)
	}
}

func TestParseProxy(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:7890", "https://proxy.example", "socks5://u:p@10.0.0.1:1080", "socks5h://h:1"} {
		if _, err := ParseProxy(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"127.0.0.1:7890", "ftp://h:21", "http://", "socks5:/h"} {
		if _, err := ParseProxy(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
