package auth

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/clientinfo"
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
	body, err := json.Marshal(list)
	if err != nil || strings.Contains(string(body), "Mozilla/") || strings.Contains(string(body), "userAgent") {
		t.Fatal("unexpected session response")
	}
	// Existing sessions with only the old device label still display normally.
	if err := b.do(func(r *http.Request) error {
		m := a.sessions
		ctx := r.Context()
		if !strings.Contains(m.GetString(ctx, "userAgent"), "Chrome/140.") {
			t.Error("UA not retained in session")
		}
		m.Remove(ctx, "userAgent")
		m.Remove(ctx, "lastActive")
		m.Put(ctx, "device", "Safari · iOS")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	legacy := b.sessions(t)[0]
	if legacy.Device != "Safari · iOS" || legacy.Client.Name != "Safari" || legacy.Client.OS != "iOS" || legacy.Client.Version != "" || legacy.LastActive != 0 {
		t.Fatalf("wrong fallback: %+v", legacy)
	}
	if !b.authorized(t) {
		t.Fatal("legacy session no longer authorized")
	}
	if b.sessions(t)[0].LastActive == 0 {
		t.Fatal("missing activity time")
	}
}

func TestRevokeOthers(t *testing.T) {
	a := newAuth(t)
	current := setUp(t, a)
	others := []*browser{newBrowser(a), newBrowser(a)}
	for _, other := range others {
		if err := other.do(func(r *http.Request) error { return a.Login(r, firstPassword) }); err != nil {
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
		if err := other.do(func(r *http.Request) error { return a.Login(r, firstPassword) }); err != nil {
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

func TestSignInBoundsAgent(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	if err := b.do(func(r *http.Request) error {
		r.Header.Set("User-Agent", "TestClient/4.2 "+strings.Repeat("示", 280))
		return a.Login(r, firstPassword)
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
