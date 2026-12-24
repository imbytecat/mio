package auth

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/imbytecat/mio/internal/store"
)

func newAuth(t *testing.T) *Auth {
	t.Helper()
	st, err := store.Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// browser keeps one cookie jar and runs fn inside a loaded session, the way
// the server's handlers do.
type browser struct {
	a       *Auth
	cookies map[string]*http.Cookie
	// ip is where requests come from, httptest's address when empty.
	ip string
}

func newBrowser(a *Auth) *browser { return &browser{a: a, cookies: map[string]*http.Cookie{}} }

func (b *browser) do(fn func(r *http.Request) error) error {
	return b.doWithAgent("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36", fn)
}

func (b *browser) doWithAgent(agent string, fn func(r *http.Request) error) error {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("User-Agent", agent)
	if b.ip != "" {
		req.RemoteAddr = net.JoinHostPort(b.ip, "1234")
	}
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	var err error
	rec := httptest.NewRecorder()
	b.a.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { err = fn(r) })).ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return err
}

func (b *browser) authorized(t *testing.T) bool {
	t.Helper()
	var ok bool
	if err := b.do(func(r *http.Request) (err error) { ok, err = b.a.Authorized(r.Context()); return }); err != nil {
		t.Fatal(err)
	}
	return ok
}

func (b *browser) sessions(t *testing.T) []Session {
	t.Helper()
	var list []Session
	if err := b.do(func(r *http.Request) (err error) { list, err = b.a.Sessions(r.Context()); return }); err != nil {
		t.Fatal(err)
	}
	return list
}

const (
	firstPassword  = "correct horse battery"
	secondPassword = "staple and another one"
)

func setUp(t *testing.T, a *Auth) *browser {
	t.Helper()
	code, err := a.SetupCode()
	if err != nil || code == "" {
		t.Fatalf("setup code = %q, %v", code, err)
	}
	b := newBrowser(a)
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), code, firstPassword) }); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSetupNeedsTheCodeAndHappensOnce(t *testing.T) {
	a := newAuth(t)
	code, err := a.SetupCode()
	if err != nil || code == "" {
		t.Fatalf("setup code = %q, %v", code, err)
	}
	b := newBrowser(a)
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), "wrong", firstPassword) }); !errors.Is(err, ErrSetupCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), code, "short") }); err == nil {
		t.Fatal("a 5-character password was accepted")
	}
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), code, "        ") }); err == nil {
		t.Fatal("a blank password was accepted")
	}
	if b.authorized(t) {
		t.Fatal("authorized before setup")
	}
	// Surrounding whitespace from a copied link is tolerated.
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), " "+code+"\n", firstPassword) }); err != nil {
		t.Fatal(err)
	}
	if !b.authorized(t) {
		t.Fatal("setup did not sign the browser in")
	}
	if again, err := a.SetupCode(); err != nil || again != "" {
		t.Fatalf("a second setup code was issued: %q, %v", again, err)
	}
	other := newBrowser(a)
	if err := other.do(func(r *http.Request) error { return a.Setup(r.Context(), code, secondPassword) }); !errors.Is(err, ErrSetupDone) {
		t.Fatalf("setup ran twice: %v", err)
	}
}

func TestSetupCodeExpires(t *testing.T) {
	a := newAuth(t)
	code, err := a.SetupCode()
	if err != nil {
		t.Fatal(err)
	}
	a.setupUntil = time.Now().Add(-time.Second)
	b := newBrowser(a)
	if err := b.do(func(r *http.Request) error { return a.Setup(r.Context(), code, firstPassword) }); !errors.Is(err, ErrSetupCode) {
		t.Fatalf("expired code: %v", err)
	}
}

func TestChangingThePasswordSignsOutOtherBrowsers(t *testing.T) {
	a := newAuth(t)
	first := setUp(t, a)
	second := newBrowser(a)
	if err := second.do(func(r *http.Request) error { return a.Login(r.Context(), "not the password") }); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := second.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
		t.Fatal(err)
	}
	if !second.authorized(t) {
		t.Fatal("login did not sign in")
	}
	if n := len(first.sessions(t)); n != 2 {
		t.Fatalf("%d sessions, want 2", n)
	}

	if err := first.do(func(r *http.Request) error { return a.ChangePassword(r.Context(), firstPassword, firstPassword) }); err == nil {
		t.Fatal("the same password was accepted as a new one")
	}
	if err := first.do(func(r *http.Request) error { return a.ChangePassword(r.Context(), firstPassword, secondPassword) }); err != nil {
		t.Fatal(err)
	}
	if !first.authorized(t) {
		t.Fatal("the browser that changed the password was signed out")
	}
	if second.authorized(t) {
		t.Fatal("the other browser is still signed in")
	}
	third := newBrowser(a)
	if err := third.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); !errors.Is(err, ErrPassword) {
		t.Fatalf("old password: %v", err)
	}
	if err := third.do(func(r *http.Request) error { return a.Login(r.Context(), secondPassword) }); err != nil {
		t.Fatal(err)
	}
}

func TestResetPasswordSignsEveryoneOut(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	if err := ResetPassword(a.db, "short"); err == nil {
		t.Fatal("a short password was accepted")
	}
	if !b.authorized(t) {
		t.Fatal("a rejected reset signed the browser out")
	}
	if err := ResetPassword(a.db, secondPassword); err != nil {
		t.Fatal(err)
	}
	if b.authorized(t) {
		t.Fatal("still signed in after a reset")
	}
	if err := b.do(func(r *http.Request) error { return a.Login(r.Context(), secondPassword) }); err != nil {
		t.Fatal(err)
	}
}

func TestRevokeOtherSessions(t *testing.T) {
	a := newAuth(t)
	first := setUp(t, a)
	second := newBrowser(a)
	if err := second.do(func(r *http.Request) error { return a.Login(r.Context(), firstPassword) }); err != nil {
		t.Fatal(err)
	}
	list := first.sessions(t)
	if len(list) != 2 || !list[0].Current || list[1].Current {
		t.Fatalf("sessions = %+v, want the current one first", list)
	}
	if list[0].Client.Label("未知浏览器") != "Chrome · Linux" {
		t.Errorf("device = %q", list[0].Client.Label("未知浏览器"))
	}
	if err := first.do(func(r *http.Request) error { return a.Revoke(r.Context(), list[0].ID) }); !errors.Is(err, ErrCurrentOnly) {
		t.Fatalf("revoking the current session: %v", err)
	}
	if err := first.do(func(r *http.Request) error { return a.Revoke(r.Context(), "missing") }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoking an unknown session: %v", err)
	}
	if err := first.do(func(r *http.Request) error { return a.Revoke(r.Context(), list[1].ID) }); err != nil {
		t.Fatal(err)
	}
	if second.authorized(t) {
		t.Fatal("the revoked browser is still signed in")
	}
	if !first.authorized(t) {
		t.Fatal("revoking another session signed this one out")
	}
}

func TestLogout(t *testing.T) {
	a := newAuth(t)
	b := setUp(t, a)
	if err := b.do(func(r *http.Request) error { return a.Logout(r.Context()) }); err != nil {
		t.Fatal(err)
	}
	if b.authorized(t) {
		t.Fatal("still signed in after logging out")
	}
}

func TestLoginAttemptsAreThrottled(t *testing.T) {
	a := newAuth(t)
	setUp(t, a)
	b := newBrowser(a)
	var err error
	for range 10 {
		err = b.do(func(r *http.Request) error { return a.Login(r.Context(), "not the password") })
		if errors.Is(err, ErrThrottled) {
			break
		}
	}
	if !errors.Is(err, ErrThrottled) {
		t.Fatalf("10 wrong passwords in a row were not throttled: %v", err)
	}
}

func TestSessionCookieFlags(t *testing.T) {
	a := newAuth(t)
	code, err := a.SetupCode()
	if err != nil {
		t.Fatal(err)
	}
	for _, https := range []bool{false, true} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if https {
			req.Header.Set("X-Forwarded-Proto", "https")
		}
		rec := httptest.NewRecorder()
		a.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if !https {
				if err := a.Setup(r.Context(), code, firstPassword); err != nil {
					t.Error(err)
				}
				return
			}
			if err := a.Login(r.Context(), firstPassword); err != nil {
				t.Error(err)
			}
		})).ServeHTTP(rec, req)
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("https=%v: %d cookies", https, len(cookies))
		}
		c := cookies[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure != https {
			t.Errorf("https=%v: cookie %+v", https, c)
		}
	}
}
