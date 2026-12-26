package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/store"
)

func TestSessionClientFields(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	list := b.sessions(t)
	if len(list) != 1 {
		t.Fatalf("want one session, got %d", len(list))
	}
	active := list[0]
	if active.Client != (clientinfo.Info{Type: "desktop", OS: "Linux", Name: "Chrome", Version: "140"}) || active.Created == 0 || active.LastActive < active.Created || active.Expires <= active.Created {
		t.Errorf("unexpected session metadata: %+v", active)
	}
	if err := b.do(func(r *http.Request) error {
		if !strings.Contains(a.sessions.GetString(r.Context(), "userAgent"), "Chrome/140.") {
			t.Error("UA not retained in session")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRevokeOthers(t *testing.T) {
	a := newAuth(t)
	current := setUp(t, a)
	others := []*browser{newBrowser(a), newBrowser(a)}
	for _, other := range others {
		if err := other.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
			t.Fatal(err)
		}
	}
	revoke := func(want int) {
		t.Helper()
		if err := current.do(func(r *http.Request) error {
			n, err := a.RevokeOthers(r.Context())
			if n != want {
				t.Errorf("revoked %d sessions, want %d", n, want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	revoke(2)
	revoke(0)
	for _, other := range others {
		if other.authorized(t) {
			t.Fatal("other browser remained logged in")
		}
	}
	if !current.authorized(t) || len(current.sessions(t)) != 1 {
		t.Fatal("expected only the current session")
	}
}

func TestLogoutDuringPendingRequest(t *testing.T) {
	a := newAuth(t)
	current := setUp(t, a)
	for _, bulk := range []bool{false, true} {
		other := newBrowser(a)
		if err := other.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
			t.Fatal(err)
		}
		id := current.sessions(t)[1].ID
		// Complete the logout before an already authorized response finishes.
		err := other.do(func(r *http.Request) error {
			if ok, err := a.Authorized(r.Context()); !ok || err != nil {
				t.Fatal("other session should be active")
			}
			return current.do(func(req *http.Request) error {
				if bulk {
					_, err := a.RevokeOthers(req.Context())
					return err
				}
				return a.Revoke(req.Context(), id)
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		if other.authorized(t) || len(current.sessions(t)) != 1 {
			t.Error("idle refresh restored a signed-out session")
		}
	}
}

// A slow answer to the same browser leaves the cookie alone that it got meanwhile.
func TestPasswordChangeDuringPendingRequest(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	if err := b.do(func(*http.Request) error {
		return b.do(func(r *http.Request) error { return a.ChangePassword(r.Context(), firstPassword, secondPassword) })
	}); err != nil {
		t.Fatal(err)
	}
	if !b.authorized(t) {
		t.Error("the browser that changed the password was signed out")
	}
}

// Sessions last as long as the README says.
func TestSessionsEnd(t *testing.T) {
	const day = 24 * time.Hour
	a := newAuth(t)
	b := setUp(t, a)
	ends := func(want time.Duration) {
		t.Helper()
		var left float64
		if err := a.db.QueryRow(`SELECT expiry - julianday('now') FROM sessions`).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if got := time.Duration(left * float64(day)); got < want-time.Minute || got > want {
			t.Errorf("ends in %v, want %v", got, want)
		}
	}
	ends(7 * day)
	if got := time.Until(time.Unix(b.sessions(t)[0].Expires, 0)); got < 30*day-time.Minute || got > 30*day {
		t.Errorf("ends in %v at the latest", got)
	}
	// Whoever comes back all the time has to sign in again all the same.
	a.sessions.IdleTimeout = 60 * day
	if !b.authorized(t) {
		t.Fatal("signed out")
	}
	ends(30 * day)
}

// What a browser watches ends when it is signed out, be it by another password.
func TestStreamsEnd(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	for _, end := range []func(ctx context.Context) error{
		func(ctx context.Context) error {
			_, err := a.RevokeOthers(ctx)
			return err
		},
		func(ctx context.Context) error { return a.ChangePassword(ctx, firstPassword, secondPassword) },
	} {
		other := newBrowser(a)
		if err := other.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
			t.Fatal(err)
		}
		if err := other.do(func(r *http.Request) error {
			if err := a.StreamActive(r.Context()); err != nil {
				t.Errorf("at first: %v", err)
			}
			if err := b.do(func(r *http.Request) error { return end(r.Context()) }); err != nil {
				t.Fatal(err)
			}
			return a.StreamActive(r.Context())
		}); !errors.Is(err, ErrSession) {
			t.Errorf("afterwards: %v", err)
		}
	}
}

// A full disk keeps nobody from what there is to read, but from signing in.
func TestSessionsOnFullDisk(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	exec := func(statement string) {
		t.Helper()
		if _, err := a.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	answer := func() (*httptest.ResponseRecorder, string) {
		rec, req := httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil)
		for _, c := range b.cookies {
			req.AddCookie(c)
		}
		a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := a.Authorized(r.Context())
			fmt.Fprint(w, ok, err)
		})).ServeHTTP(rec, req)
		return rec, rec.Body.String()
	}
	exec(`CREATE TRIGGER full_update BEFORE UPDATE ON sessions BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`)
	exec(`CREATE TRIGGER full_insert BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`)
	if rec, body := answer(); rec.Code != http.StatusOK || body != "true <nil>" || len(rec.Result().Cookies()) > 0 {
		t.Errorf("signed in: %d %q", rec.Code, body)
	}
	if err := newBrowser(a).do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); !errors.Is(err, store.ErrStorage) {
		t.Errorf("signing in: %v", err)
	}
	// Without anything to read, that is what everyone hears.
	exec(`ALTER TABLE sessions RENAME TO elsewhere`)
	if rec, body := answer(); rec.Code != http.StatusInternalServerError || body != `{"code":"internal","message":"无法读写数据库，请检查数据目录"}`+"\n" {
		t.Errorf("nothing to read: %d %q", rec.Code, body)
	}
}

func TestSignInBoundsAgent(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	if err := b.doWithAgent("TestClient/4.2 "+strings.Repeat("示", 280), func(r *http.Request) error {
		return a.Login(r.Context(), firstPassword)
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.do(func(r *http.Request) error {
		raw := a.sessions.GetString(r.Context(), "userAgent")
		if len(raw) > clientinfo.SessionLimit || len(raw) < clientinfo.SessionLimit-3 {
			t.Error("unexpected stored UA size")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := b.sessions(t); len(got) != 1 || got[0].Created < time.Now().Add(-time.Minute).Unix() {
		t.Fatal("sign-in did not replace old session")
	}
}
