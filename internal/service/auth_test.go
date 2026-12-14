package service

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

func checkStatus(t *testing.T, p testPanel, setupRequired, authenticated bool) {
	t.Helper()
	body := p.admin("GET", "/api/session", nil, 200)
	var status map[string]bool
	if json.Unmarshal(body, &status) != nil || len(status) != 2 || status["setupRequired"] != setupRequired || status["authenticated"] != authenticated {
		t.Fatal("unexpected session status", string(body))
	}
}

func (p testPanel) login(password string) testPanel {
	p.t.Helper()
	w := p.send("POST", "/api/session", "", p.cookie, map[string]string{"password": password}, 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge <= 0 || cookies[0].Value == "" {
		p.t.Fatal("invalid login cookie")
	}
	p.cookie = cookies[0]
	return p
}

func TestOneTimeSetup(t *testing.T) {
	s := setup(t)
	p := testPanel{t: t, h: s.Handler(fstest.MapFS{})}
	checkStatus(t, p, true, false)
	p.admin("GET", "/api/document", nil, 401)
	p.request("POST", "/api/session", "", map[string]string{"accessToken": "obsolete"}, 400)
	p.request("POST", "/api/session", "", map[string]string{"password": fixturePassword}, 400)
	issue := func() string {
		t.Helper()
		code, err := s.SetupCode()
		if err != nil || code == "" {
			t.Fatal("missing one-time code", err)
		}
		return code
	}
	claim := func(code, password string, status int) {
		t.Helper()
		w := p.send("POST", "/api/setup", "", nil, map[string]string{"code": code, "password": password}, status)
		if len(w.Result().Cookies()) != 0 || bytes.Contains(w.Body.Bytes(), []byte(fixturePassword)) {
			t.Fatal("failed setup granted a session or disclosed credentials")
		}
	}
	old := issue()
	s.auth.setupUntil = time.Now().Add(-time.Second)
	claim(old, fixturePassword, 400)
	code := issue()
	claim(old, fixturePassword, 400)
	claim("", fixturePassword, 400)
	claim(code, "short", 400)
	claim(code, strings.Repeat("界", 129), 400)
	claim(code, strings.Repeat(" ", 12), 400)
	checkStatus(t, p, true, false)
	body, _ := json.Marshal(map[string]string{"code": code, "password": fixturePassword})
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*httptest.ResponseRecorder, 2)
	for i := range results {
		wg.Go(func() {
			r := httptest.NewRequest("POST", "/api/setup", bytes.NewReader(body))
			r.Header.Set("X-Forwarded-Proto", "https")
			r.Header.Set("Content-Type", "application/json")
			results[i] = httptest.NewRecorder()
			<-start
			p.h.ServeHTTP(results[i], r)
		})
	}
	close(start)
	wg.Wait()
	var success, conflicts int
	for _, w := range results {
		switch w.Code {
		case 200:
			success++
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
				t.Fatal("insecure setup cookie")
			}
			p.cookie = cookies[0]
		case 409:
			conflicts++
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("concurrent claims: %d successes and %d conflicts", success, conflicts)
	}
	checkStatus(t, p, false, true)
	claim(code, "fixture-changed-password", 409)
	if again, err := s.SetupCode(); err != nil || again != "" {
		t.Fatal("setup re-opened", err)
	}
	var hash, stored string
	if err := s.db.QueryRow("SELECT password_hash FROM admin").Scan(&hash); err != nil || !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, fixturePassword) {
		t.Fatal("password not stored as an Argon2id hash", err)
	}
	if err := s.db.QueryRow("SELECT token FROM sessions").Scan(&stored); err != nil || stored == p.cookie.Value {
		t.Fatal("session credential stored in the clear", err)
	}
	for _, path := range []string{"/api/document", "/api/state", "/api/sessions", "/api/session"} {
		b := p.admin("GET", path, nil, 200)
		for _, secret := range []string{hash, stored, p.cookie.Value, code, fixturePassword} {
			if bytes.Contains(b, []byte(secret)) {
				t.Fatalf("private login data in %s", path)
			}
		}
	}
}

func TestPasswordAttemptLimit(t *testing.T) {
	s := setup(t)
	p := newTestPanel(t, s)
	p.request("POST", "/api/session", "", map[string]string{"password": strings.Repeat("x", 5000)}, 400)
	for range s.auth.attempts.Burst() {
		s.auth.attempts.Allow()
	}
	p.request("POST", "/api/session", "", map[string]string{"password": fixturePassword}, 429)
	p.admin("POST", "/api/password", map[string]string{"currentPassword": fixturePassword, "newPassword": "fixture-change-password"}, 429)
	p.admin("GET", "/api/state", nil, 200)
}

func TestPanelSessions(t *testing.T) {
	s := setup(t)
	first := newTestPanel(t, s)
	guest := testPanel{t: t, h: first.h}
	checkStatus(t, guest, false, false)
	guest.admin("GET", "/api/sessions", nil, 401)
	guest.admin("POST", "/api/password", nil, 401)
	guest.request("POST", "/api/session", "", map[string]string{"password": "fixture-invalid"}, 401)
	second := guest.login(fixturePassword)
	if second.cookie.Value == first.cookie.Value || second.cookie.Secure {
		t.Fatal("unexpected session on localhost")
	}
	var sessions []sessionView
	if err := json.Unmarshal(first.admin("GET", "/api/sessions", nil, 200), &sessions); err != nil || len(sessions) != 2 || !sessions[0].Current || sessions[1].Current || sessions[0].ID == sessions[1].ID {
		t.Fatal("session list did not separate browsers", err)
	}
	first.admin("DELETE", "/api/sessions/"+sessions[0].ID, nil, 400)
	first.admin("DELETE", "/api/sessions/"+sessions[1].ID, nil, 200)
	second.admin("GET", "/api/state", nil, 401)
	first.admin("GET", "/api/state", nil, 200)
	first.admin("DELETE", "/api/sessions/"+sessions[1].ID, nil, 404)
	renewed := first.login(fixturePassword)
	if renewed.cookie.Value == first.cookie.Value {
		t.Fatal("reused a session on login")
	}
	first.admin("GET", "/api/state", nil, 401)
	checkStatus(t, renewed, false, true)
	response := renewed.send("DELETE", "/api/session", "", renewed.cookie, nil, 200)
	if cookies := response.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("logout did not expire the cookie")
	}
	renewed.admin("GET", "/api/state", nil, 401)
	expired := guest.login(fixturePassword)
	if _, err := s.db.Exec("UPDATE sessions SET expiry=julianday('now','-1 minute')"); err != nil {
		t.Fatal(err)
	}
	expired.admin("GET", "/api/state", nil, 401)
}

func TestPasswordChangeAndReset(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, engine.Seed, http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := newTestPanel(t, s)
	guest := testPanel{t: t, h: first.h}
	second := guest.login(fixturePassword)
	bot := createBot(t, first, "read")
	var link Link
	if err := json.Unmarshal(first.admin("POST", "/api/links", linkRequest{Kind: "templates", Base: 1, Name: "routing", Label: "friend"}, 200), &link); err != nil {
		t.Fatal(err)
	}
	var draft Preview
	if err := json.Unmarshal(first.admin("POST", "/api/preview", Change{Base: 1, Restore: 1}, 200), &draft); err != nil {
		t.Fatal(err)
	}
	second.admin("POST", "/api/apply", applyRequest{Key: draft.Key}, 409)
	const changed = "fixture-new-password"
	change := func(old, next string, status int) {
		t.Helper()
		first.admin("POST", "/api/password", map[string]string{"currentPassword": old, "newPassword": next}, status)
	}
	change("fixture-bad-password", changed, 400)
	change(fixturePassword, "short", 400)
	checkStatus(t, second, false, true)
	change(fixturePassword, changed, 200)
	first.admin("GET", "/api/state", nil, 401)
	second.admin("GET", "/api/state", nil, 401)
	guest.request("POST", "/api/session", "", map[string]string{"password": fixturePassword}, 401)
	third := guest.login(changed)
	third.admin("POST", "/api/apply", applyRequest{Key: draft.Key}, 409)
	// Simulate a session verified before a concurrent CLI reset but committed afterwards.
	oldVersion, err := generation(s.db)
	if err != nil {
		t.Fatal(err)
	}
	const reset = "fixture-reset-password"
	if err := ResetPassword(dir, reset); err != nil {
		t.Fatal(err)
	}
	third.admin("GET", "/api/state", nil, 401)
	ctx, err := s.auth.sessions.Load(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	s.auth.sessions.Put(ctx, "generation", oldVersion)
	token, _, err := s.auth.sessions.Commit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	guest.send("GET", "/api/document", "", &http.Cookie{Name: "mio", Value: token}, nil, 401)
	guest.request("GET", "/templates/routing?token="+link.Token, "", nil, 200)
	if info, err := s.verifyBot(t.Context(), bot, httptest.NewRequest("POST", "/mcp", nil)); err != nil || info.Scopes[0] != "read" {
		t.Fatal("reset lost MCP access", err)
	}
	if s.read().id != 1 {
		t.Fatal("password changes must not write a document version")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir, nil, http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	guest.h = reopened.Handler(fstest.MapFS{})
	guest.request("POST", "/api/session", "", map[string]string{"password": changed}, 401)
	guest.login(reset).admin("GET", "/api/state", nil, 200)
	if code, err := reopened.SetupCode(); err != nil || code != "" {
		t.Fatal("restart opened setup", err)
	}
}

func TestExistingInstanceAndWrongResetDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := ResetPassword(dir, fixturePassword); err == nil {
		t.Fatal("reset created a database")
	}
	path := filepath.Join(dir, "mio.db")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("reset touched the wrong directory", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO history(id,saved,note,document) VALUES(42,1,'fixture',?)", engine.Seed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO links(id,token,kind,name,label) VALUES('fixture','fixture-only','templates','routing','test')"); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("fixture-only-bot"))
	if _, err := db.Exec("INSERT INTO bots(id,digest,label,scope) VALUES('fixture',?,'fixture','read')", digest[:]); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, nil, http.DefaultClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := newTestPanel(t, s)
	p.request("GET", "/templates/routing?token=fixture-only", "", nil, 200)
	if s.read().id != 42 || !bytes.Contains(p.admin("GET", "/api/bots", nil, 200), []byte("fixture")) {
		t.Fatal("lost existing installation")
	}
}
