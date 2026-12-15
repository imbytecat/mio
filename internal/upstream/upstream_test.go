package upstream

import (
	"context"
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
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=3")
		w.Write([]byte("proxies: []\n"))
	}))
	defer srv.Close()
	f := newFetcher(t)
	req := Request{Kind: KindProxy, URL: srv.URL + "/sub"}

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
