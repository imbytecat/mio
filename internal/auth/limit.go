package auth

import (
	"maps"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// A source may try a few passwords at once, then one every three seconds.
	sourceEvery = 3 * time.Second
	sourceBurst = 6
	// Strangers together get little enough that a small machine keeps up: one
	// check takes 64 MB and, there, up to half a second.
	totalEvery = 500 * time.Millisecond
	totalBurst = 30
)

// limiter slows down guessing the password, for each source on its own.
type limiter struct {
	mu      sync.Mutex
	sources map[netip.Prefix]*rate.Limiter
	total   *rate.Limiter
}

func newLimiter() *limiter {
	return &limiter{sources: map[netip.Prefix]*rate.Limiter{}, total: rate.NewLimiter(rate.Every(totalEvery), totalBurst)}
}

// allow takes one attempt from what ip has left. Whoever is no stranger, which
// known tells, goes on when strangers have used up what they get together.
func (l *limiter) allow(ip string, known func() bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// A source with all its attempts back is like a new one. As the total
	// bounds how many can have used some, this keeps the table small.
	maps.DeleteFunc(l.sources, func(_ netip.Prefix, s *rate.Limiter) bool { return s.TokensAt(now) >= sourceBurst })
	key := source(ip)
	s := l.sources[key]
	if s == nil {
		s = rate.NewLimiter(rate.Every(sourceEvery), sourceBurst)
	}
	if s.TokensAt(now) < 1 || !l.total.AllowN(now, 1) && !known() {
		return false
	}
	l.sources[key] = s
	return s.AllowN(now, 1)
}

// source is whom an attempt counts against: an IPv4 address, or for IPv6 the
// /48 network, which is as much as anyone gets for a single line or server.
func source(ip string) netip.Prefix {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return netip.Prefix{}
	}
	addr = addr.Unmap()
	p, _ := addr.Prefix(min(addr.BitLen(), 48))
	return p
}
