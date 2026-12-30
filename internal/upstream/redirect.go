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

// bounds keep the requests of a download out of private networks: outside does
// so for where they go, and proxyOutside for the proxy.
type bounds struct{ outside, proxyOutside bool }

type boundsKey struct{}

// within has the requests with a context keep to the bounds of a download.
func within(ctx context.Context, req download.Request) context.Context {
	return context.WithValue(ctx, boundsKey{}, bounds{req.Outside, req.ProxyOutside})
}

// boundsOf are those of a request, which has none unless it is said.
func boundsOf(ctx context.Context) bounds {
	b, _ := ctx.Value(boundsKey{}).(bounds)
	return b
}

// inward says why a request does not go there.
func (b bounds) inward() error {
	if b.outside || b.proxyOutside {
		return download.ErrInside
	}
	return errInward
}

// hop is where a request went.
type hop struct{ private bool }

type hopKey struct{}

// redirectedFrom is where the request went that was answered with a redirect to
// this one, nil without one.
func redirectedFrom(r *http.Request) *hop {
	if r.Response == nil {
		return nil
	}
	if from := r.Response.Request; from != nil {
		if h, ok := from.Context().Value(hopKey{}).(*hop); ok {
			return h
		}
	}
	return new(hop)
}

// transport carries the requests of downloads.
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
			return nil, boundsOf(ctx).inward()
		}
		return conn, err
	}
	return &transport{base, outside, net.DefaultResolver.LookupNetIP}
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	may, last, here := boundsOf(r.Context()), redirectedFrom(r), new(hop)
	stays := may.outside || last != nil && !last.private
	r = r.WithContext(context.WithValue(r.Context(), hopKey{}, here))
	if t.Proxy != nil {
		if proxy, _ := t.Proxy(r); proxy != nil {
			if may.outside && r.URL.Scheme == "http" {
				// net/http has a proxy go where the Host header says.
				r.Host = ""
			}
			if here.private = download.PrivateHost(r.URL.Hostname()); stays && (here.private || may.outside && t.leadsInside(r)) {
				return nil, may.inward()
			}
			if may.proxyOutside {
				return t.outside.RoundTrip(r)
			}
			return t.Transport.RoundTrip(r)
		}
	}
	r = r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
		GotConn: func(got httptrace.GotConnInfo) { here.private = isPrivate(got.Conn.RemoteAddr()) },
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
