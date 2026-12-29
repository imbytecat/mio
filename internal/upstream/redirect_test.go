package upstream

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imbytecat/mio/internal/download"
)

// seen is a server that remembers the last request it got.
func seen(t *testing.T) (srv *httptest.Server, last func() http.Header) {
	t.Helper()
	var got atomic.Pointer[http.Header]
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(&r.Header)
		w.Write([]byte("proxies: []\n"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() http.Header {
		if h := got.Swap(nil); h != nil {
			return *h
		}
		return nil
	}
}

func redirectTo(t *testing.T, address string, serve func(http.Handler) *httptest.Server) *httptest.Server {
	t.Helper()
	srv := serve(http.RedirectHandler(address, http.StatusFound))
	t.Cleanup(srv.Close)
	return srv
}

func TestRedirectsKeepTheAddressSecret(t *testing.T) {
	next, last := seen(t)
	first := redirectTo(t, next.URL+"/list", httptest.NewServer)
	f := newFetcher(t)
	for _, own := range []string{"", "https://panel.example.com/"} {
		req := download.Request{Kind: download.Nodes, URL: first.URL + "/sub?token=secret"}
		if own != "" {
			req.Header = http.Header{"Referer": {own}}
		}
		if _, err := f.Fetch(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if got := last().Get("Referer"); got != own {
			t.Errorf("the next server hears of %q, want %q", got, own)
		}
	}
}

func TestRedirectsKeepHeadersSecret(t *testing.T) {
	next, last := seen(t)
	mine := http.Header{"Authorization": {"Bearer secret"}, "X-Token": {"secret"}, "Referer": {"https://a.test/"}, "User-Agent": {"mine"}}
	secure := redirectTo(t, next.URL, httptest.NewTLSServer)
	f := New(t.Context(), newFetcher(t).store, secure.Client())
	for name, c := range map[string]struct {
		url  string
		kept bool
	}{
		"same host":  {redirectTo(t, next.URL, httptest.NewServer).URL, true},
		"other host": {redirectTo(t, strings.Replace(next.URL, "127.0.0.1", "localhost", 1), httptest.NewServer).URL, false},
		"in clear":   {secure.URL, false},
	} {
		if _, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: c.url, Header: mine}); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := last()
		if got.Get("User-Agent") != "mine" {
			t.Errorf("%s: another User-Agent: %v", name, got)
		}
		for _, key := range []string{"Authorization", "X-Token", "Referer"} {
			if (got.Get(key) != "") != c.kept {
				t.Errorf("%s: %s is %q", name, key, got.Get(key))
			}
		}
	}
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"https://a.test/x", "https://A.test:8443/y", false},
		{"http://a.test", "https://cdn.a.test", false},
		{"https://cdn.a.test", "https://a.test", true},
		{"https://a.test", "https://ba.test", true},
		{"https://a.test", "http://a.test", true},
	} {
		from, _ := url.Parse(c.from)
		to, _ := url.Parse(c.to)
		if got := elsewhere(from, to); got != c.want {
			t.Errorf("%s to %s: %v", c.from, c.to, got)
		}
	}
}

// far is a connection to a server that looks as if it was on the internet.
type far struct{ net.Conn }

func (far) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 80} }

func TestRedirectsStayOutside(t *testing.T) {
	inside, last := seen(t)
	hostile := redirectTo(t, inside.URL+"/reboot", httptest.NewServer)
	named := redirectTo(t, "http://inside.test/reboot", httptest.NewServer)
	outside := redirectTo(t, "http://news.test/", httptest.NewServer)
	twice := redirectTo(t, "http://hostile.test/", httptest.NewServer)
	names := map[string]string{"hostile.test:80": hostile.URL, "named.test:80": named.URL, "twice.test:80": twice.URL, "outside.test:80": outside.URL, "news.test:80": inside.URL}
	base := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "inside.test:80" {
			// Its name does not tell.
			return new(net.Dialer).DialContext(ctx, network, strings.TrimPrefix(inside.URL, "http://"))
		}
		to, isFar := names[address]
		if !isFar {
			return new(net.Dialer).DialContext(ctx, network, address)
		}
		conn, err := new(net.Dialer).DialContext(ctx, network, strings.TrimPrefix(to, "http://"))
		return far{conn}, err
	}}
	f := New(t.Context(), newFetcher(t).store, &http.Client{Transport: base})
	fetch := func(address, proxy string) error {
		_, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: address, Proxy: proxy})
		return err
	}
	outsideOnly := func(address, proxy string) error {
		_, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: address, Proxy: proxy, Outside: true})
		return err
	}
	// Someone may have an address inside, and the connection to it is there
	// still.
	if err := fetch(inside.URL, ""); err != nil || last() == nil {
		t.Fatal(err)
	}
	for _, address := range []string{"http://hostile.test/", "http://named.test/", "http://twice.test/"} {
		if err := fetch(address, ""); err == nil || err.Error() != "无法连接：服务器重定向到了内网地址" || last() != nil {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, address := range []string{"http://outside.test/", hostile.URL, named.URL} {
		if err := fetch(address, ""); err != nil || last() == nil {
			t.Errorf("%s: %v", address, err)
		}
	}
	// What an agent adds stays outside from the first request on.
	for _, address := range []string{inside.URL, "http://inside.test/", hostile.URL, "http://hostile.test/"} {
		if err := outsideOnly(address, ""); err == nil || err.Error() != download.ErrInside.Error() || last() != nil {
			t.Errorf("%s for an agent: %v", address, err)
		}
	}
	if err := outsideOnly("http://outside.test/", ""); err != nil || last() == nil {
		t.Errorf("an address outside for an agent: %v", err)
	}

	// A proxy on the same machine gets everywhere, too.
	var asked atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch r.Host {
		case "sub.test":
			http.Redirect(w, r, "http://"+r.URL.Path[1:]+"/", http.StatusFound)
		default:
			w.Write([]byte("proxies: []\n"))
		}
	}))
	defer proxy.Close()
	f.client.Transport.(*transport).lookup = func(_ context.Context, _, name string) ([]netip.Addr, error) {
		switch name {
		case "sneaky.test":
			return []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("192.168.1.1")}, nil
		case "sub.test", "other.test":
			return []netip.Addr{netip.MustParseAddr("203.0.113.7")}, nil
		}
		return nil, errors.New("no such host")
	}
	for to, want := range map[string]int32{"192.168.1.1": 1, "localhost": 1, "nas": 1, "[::1]:81": 1, "127.1": 1, "１２７.０.０.１": 1,
		"other.test": 2, "blocked.test": 2, "sneaky.test": 2, "sub.test/other.test": 3} {
		asked.Store(0)
		if err := fetch("http://sub.test/"+to, proxy.URL); asked.Load() != want || (err == nil) != (want > 1) {
			t.Errorf("%s through a proxy: %d requests, %v", to, asked.Load(), err)
		}
	}
	if err := fetch("http://192.168.1.1/list", proxy.URL); err != nil {
		t.Errorf("an address someone typed: %v", err)
	}
	for address, want := range map[string]int32{"http://192.168.1.1/list": 0, "http://sneaky.test/": 0, "http://sub.test/sneaky.test": 1,
		"http://other.test/": 1, "http://blocked.test/": 1, "http://sub.test/other.test": 2} {
		asked.Store(0)
		ok := want > 0 && !strings.HasSuffix(address, "/sneaky.test")
		if err := outsideOnly(address, proxy.URL); (err == nil) != ok || err != nil && err.Error() != download.ErrInside.Error() || asked.Load() != want {
			t.Errorf("%s from an agent, through a proxy: %d requests, %v", address, asked.Load(), err)
		}
	}
	// Neither is the proxy that an agent names inside, whatever it is called.
	names["far.test:80"] = proxy.URL
	for through, want := range map[string]int32{"http://far.test:80": 1, "http://inside.test:80": 0, proxy.URL: 0} {
		asked.Store(0)
		_, err := f.Fetch(t.Context(), download.Request{Kind: download.Nodes, URL: "http://other.test/", Proxy: through, ProxyOutside: true})
		if (err == nil) != (want > 0) || err != nil && err.Error() != download.ErrInside.Error() || asked.Load() != want || last() != nil {
			t.Errorf("through %s, which an agent named: %d requests, %v", through, asked.Load(), err)
		}
	}
}

// Only the proxy knows where a request ends up, so it must get to hear the very
// name that was looked at here.
func TestProxiesAreAskedForWhatWasChecked(t *testing.T) {
	asked := make(chan string, 10)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Host
		if to, ok := strings.CutPrefix(r.URL.Path, "/to/"); ok {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.Write([]byte("proxies: []\n"))
	}))
	defer proxy.Close()
	f := newFetcher(t)
	f.client.Transport.(*transport).lookup = func(_ context.Context, _, name string) ([]netip.Addr, error) {
		switch name {
		case "news.test", "xn--fsqu00a.test":
			return []netip.Addr{netip.MustParseAddr("203.0.113.7")}, nil
		case "xn--9ca.test":
			return []netip.Addr{netip.MustParseAddr("192.168.1.1")}, nil
		}
		return nil, errors.New("no such host")
	}
	for _, c := range []struct {
		address, host string
		agent         bool
		want          []string
		ok            bool
	}{
		// The host in the header is where net/http has a proxy go.
		{"http://news.test/", "127.0.0.1:8787", true, []string{"news.test"}, true},
		{"http://news.test/to//list", "127.0.0.1:8787", true, []string{"news.test", "news.test"}, true},
		{"http://203.0.113.7:8080/", "news.test", false, []string{"news.test"}, true},
		// Names have a spelling for people and one for DNS.
		{"http://例子。test:81/", "", true, []string{"xn--fsqu00a.test:81"}, true},
		{"http://例子。test:81/", "", false, []string{"xn--fsqu00a.test:81"}, true},
		{"http://é.test/", "", true, nil, false},
		{"http://news.test/to/http://É.test/", "", true, []string{"news.test"}, false},
		{"http://a\ufffd.test/", "", true, nil, false},
		{"http://news.test/to/http://a\ufffd.test/", "", true, []string{"news.test"}, false},
		{"http://news.test/to/http://unknown.test../", "", true, []string{"news.test"}, false},
		{"http://news.test/to/http://unknown.test./", "", true, []string{"news.test", "unknown.test."}, true},
	} {
		req := download.Request{Kind: download.Nodes, URL: c.address, Proxy: proxy.URL, Outside: c.agent}
		if c.host != "" {
			req.Header = http.Header{"Host": {c.host}}
		}
		_, err := f.Fetch(t.Context(), req)
		var got []string
		for len(asked) > 0 {
			got = append(got, <-asked)
		}
		if !slices.Equal(got, c.want) || (err == nil) != c.ok {
			t.Errorf("%s with %q, by an agent: %v: the proxy was asked for %q, want %q, %v", c.address, c.host, c.agent, got, c.want, err)
		}
	}
}
