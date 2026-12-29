// Package auth protects the panel with a single administrator password and
// revocable browser sessions stored next to the configuration.
package auth

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
	"github.com/alexedwards/scs/sqlite3store"
	"github.com/alexedwards/scs/v2"

	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
)

const (
	sessionLifetime = 30 * 24 * time.Hour
	idleTimeout     = 7 * 24 * time.Hour
)

var (
	ErrSetupDone       = errors.New("管理员密码已设置，请直接登录")
	ErrSetupCode       = errors.New("初始化码不正确。初始化码在每次启动时重新生成，请查看最新的日志")
	ErrPassword        = errors.New("密码不正确")
	ErrSession         = errors.New("登录已过期，请重新登录")
	ErrThrottled       = errors.New("尝试过于频繁，请稍后重试")
	ErrNotFound        = errors.New("所选浏览器已退出登录")
	ErrCurrentOnly     = errors.New("退出当前浏览器请使用“退出登录”")
	ErrInvalidPassword = errors.New("密码需要 8 到 128 个字符，不能全是空白")
	ErrCurrentPassword = errors.New("当前密码不正确")
	ErrSamePassword    = errors.New("新密码不能与当前密码相同")
	ErrSetupRequired   = errors.New("尚未设置管理员密码")
)

type Auth struct {
	db       *sql.DB
	sessions *scs.SessionManager
	stop     func()
	// Serialize memory-heavy password hashing without blocking other requests.
	mu       sync.Mutex
	attempts *limiter
	// strangers logs what goes wrong before anyone is signed in.
	strangers *logs.Sparing
	// setup is the digest of the code there is to set the password with.
	setup *[sha256.Size]byte
}

func New(db *sql.DB) *Auth {
	rows := sqlite3store.New(db)
	return &Auth{
		db:        db,
		stop:      sync.OnceFunc(rows.StopCleanup),
		attempts:  newLimiter(),
		strangers: logs.NewSparing(),
		sessions: &scs.SessionManager{
			Store: &sessionStore{SQLite3Store: rows, db: db},
			Codec: scs.GobCodec{}, HashTokenInStore: true,
			Lifetime: sessionLifetime, IdleTimeout: idleTimeout,
			Cookie: scs.SessionCookie{Name: "mio", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Persist: true},
			ErrorFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				// The browser may have a new session by now, as after changing the
				// password. And nobody waits for the answer of a request that was given
				// up.
				if errors.Is(err, errEnded) || r.Context().Err() != nil {
					return
				}
				slog.Error("无法读写登录状态", "error", err)
				// There is an answer already, which goes out without a cookie: only the
				// time of the visit is not written down.
				if requestInfo(r.Context()).answered {
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				json.NewEncoder(w).Encode(map[string]string{"code": "internal", "message": store.ErrStorage.Error()})
			},
		},
	}
}

func (a *Auth) Close() { a.stop() }

func generation(db *sql.DB) (int64, error) {
	var v int64
	if err := db.QueryRow(`SELECT generation FROM admin WHERE id = 1`).Scan(&v); err != nil {
		return 0, store.Failed(err)
	}
	return v, nil
}

// Middleware loads the browser session. The cookie is marked Secure whenever
// the request arrived over HTTPS, directly or through a trusted proxy.
func (a *Auth) Middleware(answer http.Handler) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestInfo(r.Context()).answered = true
		answer.ServeHTTP(w, r)
	})
	plain := a.sessions.LoadAndSave(next)
	secure := *a.sessions
	secure.Cookie.Secure = true
	tls := secure.LoadAndSave(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := &requestSession{ip: logs.ClientIP(r), agent: clientinfo.Clean(r.UserAgent(), clientinfo.SessionLimit), answer: w.Header(),
			secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"}
		if mark, err := r.Cookie(markCookie); err == nil {
			info.mark = mark.Value
		}
		r = r.WithContext(context.WithValue(r.Context(), requestKey{}, info))
		if info.secure {
			tls.ServeHTTP(w, r)
		} else {
			plain.ServeHTTP(w, r)
		}
	})
}

// SetupCode issues the code that lets whoever reads the log choose the
// administrator password. It is empty once there is one.
func (a *Auth) SetupCode() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := generation(a.db)
	if err != nil || v != 0 {
		return "", err
	}
	// Short enough to be typed, and still 60 bits.
	text := rand.Text()
	code := text[:4] + "-" + text[4:8] + "-" + text[8:12]
	digest := setupDigest(code)
	a.setup = &digest
	return code, nil
}

// setupDigest is the same for a code however it was typed: only its letters
// and digits count.
func setupDigest(code string) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '2' && r <= '7' {
			return r
		}
		return -1
	}, strings.ToUpper(code))))
}

func hashPassword(password string) (string, error) {
	n := utf8.RuneCountInString(password)
	if !utf8.ValidString(password) || n < 8 || n > 128 || strings.TrimSpace(password) == "" {
		return "", ErrInvalidPassword
	}
	return argon2id.CreateHash(password, &argon2id.Params{Memory: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLength: 16, KeyLength: 32})
}

// Password changes revoke all browser sessions and MCP keys atomically.
func savePassword(db *sql.DB, version int64, hash string) error {
	tx, err := db.Begin()
	if err != nil {
		return store.Failed(err)
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE admin SET password_hash = ?, generation = generation + 1 WHERE id = 1 AND generation = ?`, hash, version)
	if err != nil {
		return store.Failed(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		if version == 0 {
			return ErrSetupDone
		}
		return ErrSession
	}
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return store.Failed(err)
	}
	if _, err := tx.Exec(`DELETE FROM mcp_keys`); err != nil {
		return store.Failed(err)
	}
	return store.Failed(tx.Commit())
}

// ResetPassword is the local recovery path used by `mio reset-password`.
func ResetPassword(db *sql.DB, password string) error {
	v, err := generation(db)
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return savePassword(db, v, hash)
}

type Status struct {
	SetupRequired bool
	Authenticated bool
}

func (a *Auth) Status(ctx context.Context) (Status, error) {
	v, err := generation(a.db)
	if err != nil {
		return Status{}, err
	}
	return Status{SetupRequired: v == 0, Authenticated: v > 0 && v == a.sessions.GetInt64(ctx, "generation")}, nil
}

// Device metadata is informational only. Keep the bounded input for the
// lifetime of the session so parser improvements apply to existing sessions.
func browserOf(ctx context.Context) string {
	return clientinfo.Parse(requestInfo(ctx).agent).Label("未知浏览器")
}

func (a *Auth) client(ctx context.Context) clientinfo.Info {
	return clientinfo.Parse(a.sessions.GetString(ctx, "userAgent"))
}

func (a *Auth) signIn(ctx context.Context, version int64) error {
	if err := a.sessions.RenewToken(ctx); err != nil {
		return store.Failed(err)
	}
	a.sessions.Put(ctx, "generation", version)
	a.sessions.Put(ctx, "id", rand.Text())
	a.sessions.Put(ctx, "userAgent", requestInfo(ctx).agent)
	a.sessions.Put(ctx, "created", time.Now().Unix())
	a.seen(ctx)
	if _, _, err := a.sessions.Commit(ctx); err != nil {
		return store.Failed(err)
	}
	mark, err := a.mark()
	if err != nil {
		return err
	}
	info := requestInfo(ctx)
	info.answer.Add("Set-Cookie", (&http.Cookie{Name: markCookie, Value: mark, Path: "/", MaxAge: markLifetime, HttpOnly: true,
		Secure: info.secure, SameSite: http.SameSiteStrictMode}).String())
	return nil
}

// A browser that was signed in keeps a mark. Nobody can sign in by it, but it
// tells the owner from strangers who use up all attempts there are for these.
const (
	markCookie   = "mio-browser"
	markLifetime = 400 * 24 * 60 * 60 // browsers allow no more
)

// mark is the one of browsers that were signed in with the current password.
func (a *Auth) mark() (string, error) {
	var hash string
	if err := a.db.QueryRow(`SELECT password_hash FROM admin WHERE id = 1`).Scan(&hash); err != nil {
		return "", store.Failed(err)
	}
	mac := hmac.New(sha256.New, []byte(hash))
	mac.Write([]byte(markCookie))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// marked reports whether a request is from such a browser.
func (a *Auth) marked(ctx context.Context) bool {
	mark, err := a.mark()
	return err == nil && subtle.ConstantTimeCompare([]byte(requestInfo(ctx).mark), []byte(mark)) == 1
}

// seen records when and from where a session was last used.
func (a *Auth) seen(ctx context.Context) {
	a.sessions.Put(ctx, "lastActive", time.Now().Unix())
	a.sessions.Put(ctx, "network", source(requestInfo(ctx).ip).String())
}

// knows reports whether someone is signed in from the network of an address.
func (a *Auth) knows(ctx context.Context, ip string) bool {
	version, err := generation(a.db)
	if err != nil {
		return false
	}
	network, found := source(ip).String(), false
	err = a.sessions.Iterate(ctx, func(c context.Context) error {
		found = found || a.sessions.GetInt64(c, "generation") == version && a.sessions.GetString(c, "network") == network
		return nil
	})
	return err == nil && found
}

func (a *Auth) Setup(ctx context.Context, code, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.setup == nil {
		return ErrSetupDone
	}
	if digest := setupDigest(code); subtle.ConstantTimeCompare(digest[:], a.setup[:]) != 1 {
		a.strangers.Warn("设置管理员密码失败：初始化码不正确", "ip", requestInfo(ctx).ip)
		return ErrSetupCode
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if err := savePassword(a.db, 0, hash); err != nil {
		return err
	}
	a.setup = nil
	if err := a.signIn(ctx, 1); err != nil {
		return err
	}
	slog.Info("已设置管理员密码", "ip", requestInfo(ctx).ip, "browser", browserOf(ctx))
	return nil
}

func (a *Auth) verify(password string) (int64, error) {
	var hash string
	var v int64
	if err := a.db.QueryRow(`SELECT password_hash, generation FROM admin WHERE id = 1`).Scan(&hash, &v); err != nil {
		return 0, store.Failed(err)
	}
	if v == 0 {
		return 0, ErrSetupRequired
	}
	ok, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return 0, store.Failed(err)
	}
	if !ok {
		return 0, ErrPassword
	}
	return v, nil
}

func (a *Auth) Login(ctx context.Context, password string) error {
	ip := requestInfo(ctx).ip
	if !a.attempts.allow(ip, func() bool { return a.marked(ctx) || a.knows(ctx, ip) }) {
		a.strangers.Warn("登录尝试过于频繁，已拒绝", "ip", ip)
		return ErrThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := a.verify(password)
	if errors.Is(err, ErrPassword) {
		a.strangers.Warn("登录失败：密码不正确", "ip", ip, "browser", browserOf(ctx))
	}
	if err != nil {
		return err
	}
	if err := a.signIn(ctx, v); err != nil {
		return err
	}
	slog.Info("登录成功", "ip", ip, "browser", browserOf(ctx))
	return nil
}

func (a *Auth) Logout(ctx context.Context) error {
	var name string
	if a.sessions.GetString(ctx, "id") != "" {
		name = a.client(ctx).Label("未知浏览器")
	}
	if err := a.sessions.Destroy(ctx); err != nil {
		return store.Failed(err)
	}
	if name != "" {
		slog.Info("已退出登录", "ip", requestInfo(ctx).ip, "browser", name)
	}
	return nil
}

func (a *Auth) ChangePassword(ctx context.Context, current, next string) error {
	if !a.attempts.allow(requestInfo(ctx).ip, func() bool { return true }) {
		slog.Warn("修改密码的尝试过于频繁，已拒绝", "ip", requestInfo(ctx).ip)
		return ErrThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := a.verify(current)
	if errors.Is(err, ErrPassword) {
		slog.Warn("修改密码失败：当前密码不正确", "ip", requestInfo(ctx).ip, "browser", browserOf(ctx))
		return ErrCurrentPassword
	}
	if err != nil {
		return err
	}
	if current == next {
		return ErrSamePassword
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := savePassword(a.db, v, hash); err != nil {
		return err
	}
	slog.Info("已修改管理员密码，其他浏览器已退出登录", "ip", requestInfo(ctx).ip, "browser", browserOf(ctx))
	// The other sessions are gone; keep this browser signed in.
	return a.signIn(ctx, v+1)
}

// Authorized reports whether the request carries a session issued for the
// current password generation.
func (a *Auth) Authorized(ctx context.Context) (bool, error) {
	if requestInfo(ctx) == nil {
		return false, nil
	}
	v := a.sessions.GetInt64(ctx, "generation")
	if v == 0 {
		return false, nil
	}
	current, err := generation(a.db)
	if err != nil || v != current {
		return false, err
	}
	// SCS already updates the idle deadline on each authenticated request.
	a.seen(ctx)
	return true, nil
}

// StreamActive checks storage again before sending another batch. A loaded
// session can outlive its cookie, a password change or explicit revocation.
func (a *Auth) StreamActive(ctx context.Context) error {
	info := requestInfo(ctx)
	if info == nil || info.loaded == "" {
		return ErrSession
	}
	var active bool
	if err := a.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM sessions WHERE token=? AND expiry>julianday('now')
	)`, info.loaded).Scan(&active); err != nil {
		return store.Failed(err)
	}
	if !active {
		return ErrSession
	}
	return nil
}

type Session struct {
	Client     clientinfo.Info
	LastActive int64
	ID         string
	Current    bool
	Created    int64
}

func (a *Auth) Sessions(ctx context.Context) ([]Session, error) {
	m := a.sessions
	current := m.GetString(ctx, "id")
	version := m.GetInt64(ctx, "generation")
	list := []Session{}
	err := m.Iterate(ctx, func(c context.Context) error {
		if m.GetInt64(c, "generation") != version {
			return nil
		}
		id := m.GetString(c, "id")
		if id == "" {
			return nil
		}
		client := a.client(c)
		list = append(list, Session{
			ID: id, Current: id == current,
			Client:     client,
			Created:    m.GetInt64(c, "created"),
			LastActive: m.GetInt64(c, "lastActive"),
		})
		return nil
	})
	if err != nil {
		return nil, store.Failed(err)
	}
	slices.SortFunc(list, func(x, y Session) int {
		if x.Current != y.Current {
			if x.Current {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(y.LastActive, x.LastActive), cmp.Compare(y.Created, x.Created), cmp.Compare(x.ID, y.ID))
	})
	return list, nil
}

func (a *Auth) Revoke(ctx context.Context, id string) error {
	if id == "" {
		return ErrNotFound
	}
	return a.revoke(ctx, id)
}

func (a *Auth) RevokeOthers(ctx context.Context) error {
	return a.revoke(ctx, "")
}

// An empty selection revokes every other session in a single transaction.
// The current session is excluded server-side regardless of the UI list.
func (a *Auth) revoke(ctx context.Context, selected string) error {
	m := a.sessions
	current := m.GetString(ctx, "id")
	generation := m.GetInt64(ctx, "generation")
	if current == "" || generation == 0 {
		return ErrSession
	}
	if selected == current {
		return ErrCurrentOnly
	}
	var keys []string
	var name string
	err := m.Iterate(ctx, func(c context.Context) error {
		id := m.GetString(c, "id")
		if id == "" || id == current || m.GetInt64(c, "generation") != generation || (selected != "" && selected != id) {
			return nil
		}
		// Iterate returns keys in their stored, hashed form.
		keys = append(keys, m.Token(c))
		if selected != "" {
			name = a.client(c).Label("未知浏览器")
		}
		return nil
	})
	if err != nil {
		return store.Failed(err)
	}
	if len(keys) == 0 {
		if selected != "" {
			return ErrNotFound
		}
		return nil
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return store.Failed(err)
	}
	defer tx.Rollback()
	var count int
	for _, key := range keys {
		res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token = ?", key)
		if err != nil {
			return store.Failed(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return store.Failed(err)
		}
		count += int(n)
	}
	if err := tx.Commit(); err != nil {
		return store.Failed(err)
	}
	by := a.client(ctx).Label("未知浏览器")
	if selected == "" {
		slog.Info("其他浏览器已退出登录", "count", count, "by", by)
	} else {
		if count == 0 {
			return ErrNotFound
		}
		slog.Info("浏览器已退出登录", "browser", name, "by", by)
	}
	return nil
}
