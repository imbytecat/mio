package upstream

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/idn"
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
	if !spell(r) {
		return errors.New("服务器重定向到的地址格式有误")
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

// spell writes the host of a request as DNS has it, if there is a way to.
// net/http has several, and a proxy has to be asked for the very name that was
// looked at here.
func spell(r *http.Request) bool {
	name := r.URL.Hostname()
	ascii := idn.ASCII(name)
	host := strings.Replace(r.URL.Host, name, ascii, 1)
	if r.Host == r.URL.Host {
		r.Host = host
	}
	r.URL.Host = host
	return idn.IsASCII(ascii)
}

// elsewhere reports whether an address is somebody else's, or one where others
// can listen in.
func elsewhere(from, to *url.URL) bool {
	was, is := strings.ToLower(from.Hostname()), strings.ToLower(to.Hostname())
	return is != was && !strings.HasSuffix(is, "."+was) || from.Scheme == "https" && to.Scheme != "https"
}

// hop is where the last request of a download went.
type hop struct {
	private bool
	// outside says that no request may go into a private network, and
	// proxyOutside that the proxy may not be in one.
	outside, proxyOutside bool
}

// inward says why a request does not go there.
func (h *hop) inward() error {
	if h.outside || h.proxyOutside {
		return download.ErrInside
	}
	return errInward
}

type hopKey struct{}

// transport carries the requests of downloads, each with a hop in its context.
type transport struct {
	*http.Transport
	// outside connects to nothing in a private network.
	outside *http.Transport
	// lookup finds the addresses of a name.
	lookup func(ctx context.Context, network, name string) ([]netip.Addr, error)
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
			return nil, ctx.Value(hopKey{}).(*hop).inward()
		}
		return conn, err
	}
	return &transport{base, outside, net.DefaultResolver.LookupNetIP}
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	last := r.Context().Value(hopKey{}).(*hop)
	stays := last.outside || r.Response != nil && !last.private
	if t.Proxy != nil {
		if proxy, _ := t.Proxy(r); proxy != nil {
			if last.outside && r.URL.Scheme == "http" {
				// net/http has a proxy go where the Host header says.
				r = r.WithContext(r.Context())
				r.Host = ""
			}
			if last.private = download.PrivateHost(r.URL.Hostname()); stays && (last.private || last.outside && t.leadsInside(r)) {
				return nil, last.inward()
			}
			if last.proxyOutside {
				return t.outside.RoundTrip(r)
			}
			return t.Transport.RoundTrip(r)
		}
	}
	r = r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
		GotConn: func(got httptrace.GotConnInfo) { last.private = isPrivate(got.Conn.RemoteAddr()) },
	}))
	if stays {
		return t.outside.RoundTrip(r)
	}
	return t.Transport.RoundTrip(r)
}

// leadsInside reports whether a request to a proxy names something in a private
// network. The proxy looks the name up itself, and may be the only one who can:
// not knowing is no reason to refuse. Neither may what is known here be true,
// which is why people have a proxy, so nobody but an agent is held up by it.
func (t *transport) leadsInside(r *http.Request) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	found, _ := t.lookup(ctx, "ip", r.URL.Hostname())
	return slices.ContainsFunc(found, download.Private)
}

func isPrivate(a net.Addr) bool {
	tcp, ok := a.(*net.TCPAddr)
	return ok && download.Private(tcp.AddrPort().Addr())
}
