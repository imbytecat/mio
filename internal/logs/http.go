package logs

import (
	"cmp"
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

type clientKey struct{}

// From notes in a request whom it is from, for ClientIP. header is where a proxy
// or CDN says so. That has to be one that all requests come through: others
// could put anything there.
func From(r *http.Request, header string) *http.Request {
	ip := ""
	if first, _, _ := strings.Cut(r.Header.Get(header), ","); first != "" {
		if addr, ok := parseHop(first); ok {
			ip = addr.String()
		}
	}
	return r.WithContext(context.WithValue(r.Context(), clientKey{}, cmp.Or(ip, nearest(r))))
}

// ClientIP is the address a request came from.
func ClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientKey{}).(string); ok {
		return ip
	}
	return nearest(r)
}

// nearest is the address of whoever is on the other end of the connection.
// Behind a reverse proxy on the same host or network, that is the nearest one in
// X-Forwarded-For outside private networks. Only clients inside them can make it
// up, as they look like a proxy.
//
// No other header counts: a proxy may pass it on as the client sent it.
func nearest(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if !internal(peer) {
		return peer.String()
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(v, ",")...)
	}
	// Walk back from the proxy next to Mio. When every hop is private, the
	// client is on the local network and the first hop is its address.
	client := peer
	for _, hop := range slices.Backward(hops) {
		addr, ok := parseHop(hop)
		if !ok {
			break
		}
		client = addr
		if !internal(addr) {
			break
		}
	}
	return client.String()
}

func internal(a netip.Addr) bool {
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()
}

// parseHop reads an address, with or without a port.
func parseHop(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap(), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), true
	}
	return netip.Addr{}, false
}
