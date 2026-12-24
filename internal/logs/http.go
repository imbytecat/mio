package logs

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// ClientIP is the address a request came from. Behind a reverse proxy on the
// same host or network, that is the nearest address in X-Forwarded-For (or
// X-Real-IP) outside private networks. Only clients inside them can make it
// up, as they look like a proxy.
//
// Proxies that set one of the two headers may pass on the other as the client
// sent it. So when both are there and disagree, neither counts.
func ClientIP(r *http.Request) string {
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
	real := r.Header.Values("X-Real-Ip")
	if len(hops) == 0 {
		hops, real = real, nil
	}
	// Walk back from the proxy next to Mio. When every hop is private, the
	// client is on the local network and the first hop is its address.
	client, agree := peer, len(real) == 0
	for _, hop := range slices.Backward(hops) {
		addr, ok := parseHop(hop)
		if !ok {
			break
		}
		client = addr
		agree = agree || slices.ContainsFunc(real, func(s string) bool { a, _ := parseHop(s); return a == addr })
		if !internal(addr) {
			break
		}
	}
	if !agree {
		return peer.String()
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
