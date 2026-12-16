// Package auth protects the panel with a single administrator password and
// revocable browser sessions stored next to the configuration.
package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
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
	"golang.org/x/time/rate"

	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/logs"
)

const (
	SetupLifetime   = 15 * time.Minute
	sessionLifetime = 30 * 24 * time.Hour
	idleTimeout     = 7 * 24 * time.Hour
)

const schema = `
CREATE TABLE IF NOT EXISTS admin(
  id INTEGER PRIMARY KEY CHECK (id = 1),
  password_hash TEXT NOT NULL,
  generation INTEGER NOT NULL
);
INSERT OR IGNORE INTO admin(id, password_hash, generation) VALUES(1, '', 0);
CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY, data BLOB NOT NULL, expiry REAL NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_expiry_idx ON sessions(expiry);
`

var (
	ErrSetupDone   = errors.New("管理员已设置，请直接登录")
	ErrSetupCode   = errors.New("设置码无效或已过期，请重启 Mio 获取新的设置链接")
	ErrPassword    = errors.New("密码不正确")
	ErrSession     = errors.New("登录已过期，请重新登录")
	ErrThrottled   = errors.New("尝试过于频繁，请稍后再试")
	ErrStorage     = errors.New("无法读写数据库，请检查数据目录")
	ErrNotFound    = errors.New("指定的会话不存在")
	ErrCurrentOnly = errors.New("请使用「退出登录」结束当前会话")
)

type Auth struct {
	db       *sql.DB
	sessions *scs.SessionManager
	stop     func()
	// Serialize memory-heavy password hashing without blocking other requests.
	mu          sync.Mutex
	attempts    *rate.Limiter
	setupDigest [sha256.Size]byte
	setupUntil  time.Time
}

func New(db *sql.DB) (*Auth, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	store := sqlite3store.New(db)
	return &Auth{
		db:       db,
		stop:     sync.OnceFunc(store.StopCleanup),
		attempts: rate.NewLimiter(rate.Every(3*time.Second), 6),
		sessions: &scs.SessionManager{
			Store: &sessionStore{SQLite3Store: store, db: db},
			Codec: scs.GobCodec{}, HashTokenInStore: true,
			Lifetime: sessionLifetime, IdleTimeout: idleTimeout,
			Cookie: scs.SessionCookie{Name: "mio", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Persist: true},
			ErrorFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
				slog.Error("无法读写登录会话", "error", err)
				http.Error(w, ErrStorage.Error(), http.StatusInternalServerError)
			},
		},
	}, nil
}

func (a *Auth) Close() { a.stop() }

func generation(db *sql.DB) (int64, error) {
	var v int64
	if err := db.QueryRow(`SELECT generation FROM admin WHERE id = 1`).Scan(&v); err != nil {
		return 0, ErrStorage
	}
	return v, nil
}

// Middleware loads the browser session. The cookie is marked Secure whenever
// the request arrived over HTTPS, directly or through a trusted proxy.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	plain := a.sessions.LoadAndSave(next)
	secure := *a.sessions
	secure.Cookie.Secure = true
	tls := secure.LoadAndSave(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), requestKey{}, new(requestSession)))
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			tls.ServeHTTP(w, r)
		} else {
			plain.ServeHTTP(w, r)
		}
	})
}

// SetupCode issues the one-time code that lets the first visitor choose the
// administrator password. It is empty once a password exists.
func (a *Auth) SetupCode() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := generation(a.db)
	if err != nil || v != 0 {
		return "", err
	}
	code := rand.Text()
	a.setupDigest = sha256.Sum256([]byte(code))
	a.setupUntil = time.Now().Add(SetupLifetime)
	return code, nil
}

func hashPassword(password string) (string, error) {
	n := utf8.RuneCountInString(password)
	if !utf8.ValidString(password) || n < 8 || n > 128 || strings.TrimSpace(password) == "" {
		return "", errors.New("密码需要 8 到 128 个字符，不能全是空白")
	}
	hash, err := argon2id.CreateHash(password, &argon2id.Params{Memory: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLength: 16, KeyLength: 32})
	if err != nil {
		return "", errors.New("无法安全保存密码")
	}
	return hash, nil
}

// Changing the password and ending every session happen atomically.
func savePassword(db *sql.DB, version int64, hash string) error {
	tx, err := db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE admin SET password_hash = ?, generation = generation + 1 WHERE id = 1 AND generation = ?`, hash, version)
	if err != nil {
		return ErrStorage
	}
	if n, _ := res.RowsAffected(); n != 1 {
		if version == 0 {
			return ErrSetupDone
		}
		return ErrSession
	}
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return ErrStorage
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

// ResetPassword is the local recovery path used by `mio reset-password`.
func ResetPassword(db *sql.DB, password string) error {
	if _, err := db.Exec(schema); err != nil {
		return ErrStorage
	}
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
	SetupRequired bool `json:"setupRequired"`
	Authenticated bool `json:"authenticated"`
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
func device(r *http.Request) string {
	return clientinfo.Parse(r.UserAgent()).Label("未知浏览器")
}

func (a *Auth) client(ctx context.Context) clientinfo.Info {
	if raw, ok := a.sessions.Get(ctx, "userAgent").(string); ok {
		return clientinfo.Parse(raw)
	}
	return clientinfo.Legacy(a.sessions.GetString(ctx, "device"))
}

func (a *Auth) signIn(r *http.Request, version int64) error {
	ctx := r.Context()
	if err := a.sessions.RenewToken(ctx); err != nil {
		return ErrStorage
	}
	a.sessions.Put(ctx, "generation", version)
	a.sessions.Put(ctx, "id", rand.Text())
	a.sessions.Remove(ctx, "device")
	a.sessions.Put(ctx, "userAgent", clientinfo.Clean(r.UserAgent(), clientinfo.SessionLimit))
	now := time.Now().Unix()
	a.sessions.Put(ctx, "created", now)
	a.sessions.Put(ctx, "lastActive", now)
	return nil
}

func (a *Auth) Setup(r *http.Request, code, password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.setupUntil.IsZero() {
		if v, _ := generation(a.db); v != 0 {
			return ErrSetupDone
		}
		return ErrSetupCode
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(code)))
	if !time.Now().Before(a.setupUntil) || subtle.ConstantTimeCompare(digest[:], a.setupDigest[:]) != 1 {
		slog.Warn("设置管理员密码失败：设置码无效或已过期", "ip", logs.ClientIP(r))
		return ErrSetupCode
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if err := savePassword(a.db, 0, hash); err != nil {
		return err
	}
	a.setupUntil = time.Time{}
	a.setupDigest = [sha256.Size]byte{}
	if err := a.signIn(r, 1); err != nil {
		return err
	}
	slog.Info("已设置管理员密码", "ip", logs.ClientIP(r), "device", device(r))
	return nil
}

func (a *Auth) verify(password string) (int64, error) {
	var hash string
	var v int64
	if err := a.db.QueryRow(`SELECT password_hash, generation FROM admin WHERE id = 1`).Scan(&hash, &v); err != nil {
		return 0, ErrStorage
	}
	if v == 0 {
		return 0, errors.New("请先通过启动时显示的设置链接创建管理员密码")
	}
	ok, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return 0, ErrStorage
	}
	if !ok {
		return 0, ErrPassword
	}
	return v, nil
}

func (a *Auth) Login(r *http.Request, password string) error {
	if !a.attempts.Allow() {
		slog.Warn("登录尝试过于频繁，已拒绝", "ip", logs.ClientIP(r))
		return ErrThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := a.verify(password)
	if errors.Is(err, ErrPassword) {
		slog.Warn("登录失败：密码不正确", "ip", logs.ClientIP(r), "device", device(r))
	}
	if err != nil {
		return err
	}
	if err := a.signIn(r, v); err != nil {
		return err
	}
	slog.Info("登录成功", "ip", logs.ClientIP(r), "device", device(r))
	return nil
}

func (a *Auth) Logout(r *http.Request) error {
	var name string
	if a.sessions.GetString(r.Context(), "id") != "" {
		name = a.client(r.Context()).Label("未知浏览器")
	}
	if err := a.sessions.Destroy(r.Context()); err != nil {
		return ErrStorage
	}
	if name != "" {
		slog.Info("已退出登录", "ip", logs.ClientIP(r), "device", name)
	}
	return nil
}

func (a *Auth) ChangePassword(r *http.Request, current, next string) error {
	if !a.attempts.Allow() {
		slog.Warn("修改密码的尝试过于频繁，已拒绝", "ip", logs.ClientIP(r))
		return ErrThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v, err := a.verify(current)
	if errors.Is(err, ErrPassword) {
		slog.Warn("修改密码失败：当前密码不正确", "ip", logs.ClientIP(r), "device", device(r))
		return errors.New("当前密码不正确")
	}
	if err != nil {
		return err
	}
	if current == next {
		return errors.New("新密码须与当前密码不同")
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := savePassword(a.db, v, hash); err != nil {
		return err
	}
	slog.Info("已修改管理员密码，其他浏览器已退出登录", "ip", logs.ClientIP(r), "device", device(r))
	// The other sessions are gone; keep this browser signed in.
	return a.signIn(r, v+1)
}

// Authorized reports whether the request carries a session issued for the
// current password generation.
func (a *Auth) Authorized(ctx context.Context) (bool, error) {
	v := a.sessions.GetInt64(ctx, "generation")
	if v == 0 {
		return false, nil
	}
	current, err := generation(a.db)
	if err != nil || v != current {
		return false, err
	}
	// SCS already updates the idle deadline on each authenticated request.
	a.sessions.Put(ctx, "lastActive", time.Now().Unix())
	return true, nil
}

type Session struct {
	Client     clientinfo.Info `json:"client"`
	LastActive int64           `json:"lastActive,omitempty"`
	ID         string          `json:"id"`
	Device     string          `json:"device"`
	Current    bool            `json:"current"`
	Created    int64           `json:"created"`
	Expires    int64           `json:"expires"`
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
			Client: client, Device: client.Label("未知浏览器"),
			Created:    m.GetInt64(c, "created"),
			LastActive: m.GetInt64(c, "lastActive"),
			Expires:    m.Deadline(c).Unix(),
		})
		return nil
	})
	if err != nil {
		return nil, ErrStorage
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
	_, err := a.revoke(ctx, id)
	return err
}

func (a *Auth) RevokeOthers(ctx context.Context) (int, error) {
	return a.revoke(ctx, "")
}

// An empty selection revokes every other session in a single transaction.
// The current session is excluded server-side regardless of the UI list.
func (a *Auth) revoke(ctx context.Context, selected string) (int, error) {
	m := a.sessions
	current := m.GetString(ctx, "id")
	generation := m.GetInt64(ctx, "generation")
	if current == "" || generation == 0 {
		return 0, ErrSession
	}
	if selected == current {
		return 0, ErrCurrentOnly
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
		return 0, ErrStorage
	}
	if len(keys) == 0 {
		if selected != "" {
			return 0, ErrNotFound
		}
		return 0, nil
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, ErrStorage
	}
	defer tx.Rollback()
	var count int
	for _, key := range keys {
		res, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token = ?", key)
		if err != nil {
			return 0, ErrStorage
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, ErrStorage
		}
		count += int(n)
	}
	if err := tx.Commit(); err != nil {
		return 0, ErrStorage
	}
	by := a.client(ctx).Label("未知浏览器")
	if selected == "" {
		slog.Info("已注销其他登录会话", "count", count, "by", by)
	} else {
		if count == 0 {
			return 0, ErrNotFound
		}
		slog.Info("已注销登录会话", "device", name, "by", by)
	}
	return count, nil
}
