package upstream

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strings"

	"github.com/imbytecat/mio/internal/download"
)

// Where a redirect leads is up to the server that was asked, not to whoever
// typed its address. The next one gets to know no more than it needs, and a
// server on the internet cannot have Mio ask something in its own network.

var errInward = errors.New("服务器重定向到了内网地址")

// redirected follows a redirect.
func redirected(r *http.Request, via []*http.Request) error {
	if len(via) == 10 {
		return errors.New("重定向次数过多")
	}
	first := via[0]
	// net/http tells the next server the address that sent there, and the token
	// in that is nobody else's business.
	if first.Header.Get("Referer") == "" {
		r.Header.Del("Referer")
	}
	if elsewhere(first.URL, r.URL) {
		// A header may be as good as a password.
		for name := range first.Header {
			if name != "User-Agent" {
				r.Header.Del(name)
			}
		}
	}
	return nil
}

// elsewhere reports whether an address is somebody else's, or one where others
// can listen in.
func elsewhere(from, to *url.URL) bool {
	was, is := strings.ToLower(from.Hostname()), strings.ToLower(to.Hostname())
	return is != was && !strings.HasSuffix(is, "."+was) || from.Scheme == "https" && to.Scheme != "https"
}

// hop is where the last request of a download went.
type hop struct{ private bool }

type hopKey struct{}

// transport carries the requests of downloads, each with a hop in its context.
type transport struct {
	*http.Transport
	// outside connects to nothing in a private network.
	outside *http.Transport
}

func newTransport(base *http.Transport) *transport {
	outside := base.Clone()
	// A connection someone else left could lead there.
	outside.DisableKeepAlives = true
	dial := outside.DialContext
	if dial == nil {
		dial = new(net.Dialer).DialContext
	}
	outside.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err == nil && isPrivate(conn.RemoteAddr()) {
			conn.Close()
			return nil, errInward
		}
		return conn, err
	}
	return &transport{base, outside}
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	last := r.Context().Value(hopKey{}).(*hop)
	sentHere := r.Response != nil && !last.private
	if t.Proxy != nil {
		if proxy, _ := t.Proxy(r); proxy != nil {
			// Where a name leads from there, only the proxy knows.
			if last.private = isPrivateHost(r.URL.Hostname()); sentHere && last.private {
				return nil, errInward
			}
			return t.Transport.RoundTrip(r)
		}
	}
	r = r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
		GotConn: func(got httptrace.GotConnInfo) { last.private = isPrivate(got.Conn.RemoteAddr()) },
	}))
	if sentHere {
		return t.outside.RoundTrip(r)
	}
	return t.Transport.RoundTrip(r)
}

func isPrivate(a net.Addr) bool {
	tcp, ok := a.(*net.TCPAddr)
	return ok && download.Private(tcp.AddrPort().Addr())
}

func isPrivateHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return download.Private(ip)
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost")
}
