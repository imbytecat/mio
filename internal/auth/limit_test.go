package auth

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestGuessingDoesNotLockTheOwnerOut(t *testing.T) {
	// Time stands still while this runs: on a busy machine checking a few
	// passwords takes longer than an attempt needs to come back.
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		// The database goes by the real clock.
		time.Sleep(time.Until(now))
		a := newAuth(t)
		owner := setUp(t, a)
		guess := func(ip string) error {
			b := newBrowser(a)
			b.ip = ip
			return b.do(func(r *http.Request) error { return a.Login(r.Context(), "not the password") })
		}
		for range sourceBurst {
			if err := guess("203.0.113.9"); !errors.Is(err, ErrPassword) {
				t.Fatal(err)
			}
		}
		if err := guess("203.0.113.9"); !errors.Is(err, ErrThrottled) {
			t.Fatalf("guessing goes on: %v", err)
		}
		if err := newBrowser(a).do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
			t.Errorf("the owner cannot sign in: %v", err)
		}
		// Even when strangers have used up everything there is for strangers.
		for i := 0; a.attempts.allow(fmt.Sprintf("198.51.100.%d", i), stranger); i++ {
		}
		if err := guess("192.0.2.77"); !errors.Is(err, ErrThrottled) {
			t.Errorf("password checks are not limited in total: %v", err)
		}
		if err := newBrowser(a).do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
			t.Errorf("the owner cannot sign in where another browser is signed in: %v", err)
		}
		// Nor anywhere else, with a browser that was signed in there before.
		away := newBrowser(a)
		away.ip = "192.0.2.78"
		login := func() error {
			return away.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) })
		}
		if err := login(); !errors.Is(err, ErrThrottled) {
			t.Errorf("a new browser: %v", err)
		}
		away.cookies[markCookie] = &http.Cookie{Name: markCookie, Value: "made up"}
		if err := login(); !errors.Is(err, ErrThrottled) {
			t.Errorf("a mark that is made up: %v", err)
		}
		away.cookies[markCookie] = owner.cookies[markCookie]
		if err := login(); err != nil {
			t.Errorf("the owner cannot sign in from elsewhere: %v", err)
		}
		if err := owner.do(func(r *http.Request) error { return a.ChangePassword(r.Context(), firstPassword, secondPassword) }); err != nil {
			t.Errorf("the owner cannot change the password: %v", err)
		}
	})
}

func stranger() bool { return false }
func friend() bool   { return true }

func TestLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		try := func(ip string, want int) {
			t.Helper()
			got := 0
			for range 2 * sourceBurst {
				if l.allow(ip, stranger) {
					got++
				}
			}
			if got != want {
				t.Errorf("%s: %d attempts, want %d", ip, got, want)
			}
		}
		try("198.51.100.1", sourceBurst)
		try("198.51.100.2", sourceBurst)
		// Every address of an IPv6 network may be the same machine's.
		try("2001:db8::1", sourceBurst)
		try("2001:db8::ffff:2", 0)
		try("2001:db8:0:1::1", 0)
		try("2001:db8:1::1", sourceBurst)
		time.Sleep(sourceEvery)
		try("198.51.100.1", 1)
		try("2001:db8::3", 1)
		if len(l.sources) != 4 {
			t.Errorf("%d sources", len(l.sources))
		}
		time.Sleep(sourceBurst * sourceEvery)
		try("198.51.100.3", sourceBurst)
		if len(l.sources) != 1 {
			t.Errorf("%d sources, want only the one in use", len(l.sources))
		}
	})
}

func TestLimiterTotal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		flood := func() (allowed int) {
			for i := range 5000 {
				if l.allow(fmt.Sprintf("10.0.%d.%d", i/250, i%250), stranger) {
					allowed++
				}
			}
			return allowed
		}
		if got := flood(); got != totalBurst {
			t.Errorf("%d attempts at once, want %d", got, totalBurst)
		}
		// Refused attempts leave nothing behind.
		if len(l.sources) != totalBurst {
			t.Errorf("%d sources", len(l.sources))
		}
		for range sourceBurst {
			if !l.allow("198.51.100.1", friend) {
				t.Error("known, but held up by strangers")
			}
		}
		if l.allow("198.51.100.1", friend) {
			t.Error("known, but not limited")
		}
		time.Sleep(4 * totalEvery)
		if got := flood(); got != 4 {
			t.Errorf("%d attempts after a while, want 4", got)
		}
	})
}
