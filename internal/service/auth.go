package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
	"github.com/alexedwards/scs/sqlite3store"
	"github.com/alexedwards/scs/v2"
	"golang.org/x/time/rate"
)

const (
	SetupLifetime   = 15 * time.Minute
	sessionLifetime = 12 * time.Hour
)

// Authentication is independent of configuration history and template exports.
const authSchema = `
CREATE TABLE IF NOT EXISTS admin (
  id INTEGER PRIMARY KEY CHECK (id=1),
  password_hash TEXT NOT NULL,
  generation INTEGER NOT NULL
);
INSERT OR IGNORE INTO admin(id,password_hash,generation) VALUES(1,'',0);
CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY, data BLOB NOT NULL, expiry REAL NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_expiry_idx ON sessions(expiry);
`

var (
	errSetupComplete = errors.New("管理员已设置，请直接登录")
	errSetupCode     = errors.New("设置码无效或已过期，请使用最新启动链接。过期后可重启 Mio 获取新链接")
	errPassword      = errors.New("管理员密码不正确")
	errSession       = errors.New("登录已过期，请重新登录")
	errThrottled     = errors.New("尝试过于频繁，请稍后再试")
)

type panelAuth struct {
	db          *sql.DB
	sessions    *scs.SessionManager
	stopCleanup func()
	// Serialize the memory-heavy password operations, without blocking downloads.
	mu          sync.Mutex
	attempts    *rate.Limiter
	setupDigest [sha256.Size]byte
	setupUntil  time.Time
}

func newPanelAuth(db *sql.DB) (*panelAuth, error) {
	if _, err := db.Exec(authSchema); err != nil {
		return nil, err
	}
	store := sqlite3store.New(db)
	return &panelAuth{
		db:          db,
		stopCleanup: sync.OnceFunc(store.StopCleanup),
		attempts:    rate.NewLimiter(rate.Every(3*time.Second), 6),
		sessions: &scs.SessionManager{
			Store: store, Codec: scs.GobCodec{}, HashTokenInStore: true, Lifetime: sessionLifetime,
			Cookie:    scs.SessionCookie{Name: "mio", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Persist: true},
			ErrorFunc: func(w http.ResponseWriter, _ *http.Request, _ error) { fail(w, 500, storageError.Error()) },
		},
	}, nil
}

func generation(db *sql.DB) (int64, error) {
	var value int64
	if err := db.QueryRow("SELECT generation FROM admin WHERE id=1").Scan(&value); err != nil {
		return 0, storageError
	}
	return value, nil
}

// SetupCode issues the initial one-time code to the local launcher only.
// A restart or a new issuance invalidates any unused code.
func (s *Service) SetupCode() (string, error) {
	a := s.auth
	a.mu.Lock()
	defer a.mu.Unlock()
	version, err := generation(a.db)
	if err != nil || version != 0 {
		return "", err
	}
	code := rand.Text()
	a.setupDigest = sha256.Sum256([]byte(code))
	a.setupUntil = time.Now().Add(SetupLifetime)
	return code, nil
}

func passwordHash(password string) (string, error) {
	n := utf8.RuneCountInString(password)
	if !utf8.ValidString(password) || n < 12 || n > 128 || strings.TrimSpace(password) == "" {
		return "", errors.New("密码需要 12 到 128 个字符，不能全是空白")
	}
	hash, err := argon2id.CreateHash(password, &argon2id.Params{Memory: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLength: 16, KeyLength: 32})
	if err != nil {
		return "", errors.New("无法安全保存密码")
	}
	return hash, nil
}

// Changing the password and invalidating all existing sessions are atomic.
// The generation also invalidates a login still in flight during a CLI reset.
func savePassword(db *sql.DB, version int64, hash string) error {
	tx, err := db.Begin()
	if err != nil {
		return storageError
	}
	defer tx.Rollback()
	result, err := tx.Exec("UPDATE admin SET password_hash=?,generation=generation+1 WHERE id=1 AND generation=?", hash, version)
	if err != nil {
		return storageError
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if version == 0 {
			return errSetupComplete
		}
		return errSession
	}
	if _, err := tx.Exec("DELETE FROM sessions"); err != nil {
		return storageError
	}
	if err := tx.Commit(); err != nil {
		return storageError
	}
	return nil
}

// ResetPassword is a local operation on an existing installation. It never
// opens a network listener or creates a database at a mistyped path.
func ResetPassword(dir, password string) error {
	db, err := openDB(dir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	version, err := generation(db)
	if err != nil {
		return errors.New("未找到已初始化的 Mio 数据库，请检查 -data 或先启动 Mio")
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	return savePassword(db, version, hash)
}

func (a *panelAuth) setup(r *http.Request) (any, error) {
	var body struct{ Code, Password string }
	if err := decode(r.Body, &body); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.setupUntil.IsZero() {
		return nil, errSetupComplete
	}
	digest := sha256.Sum256([]byte(body.Code))
	if !time.Now().Before(a.setupUntil) || subtle.ConstantTimeCompare(digest[:], a.setupDigest[:]) != 1 {
		return nil, errSetupCode
	}
	hash, err := passwordHash(body.Password)
	if err != nil {
		return nil, err
	}
	if err := savePassword(a.db, 0, hash); err != nil {
		return nil, err
	}
	a.setupUntil = time.Time{}
	a.setupDigest = [sha256.Size]byte{}
	return a.signIn(r, 1)
}

func (a *panelAuth) verify(password string) (int64, error) {
	var hash string
	var version int64
	if err := a.db.QueryRow("SELECT password_hash,generation FROM admin WHERE id=1").Scan(&hash, &version); err != nil {
		return 0, storageError
	}
	if version == 0 {
		return 0, errors.New("请先通过启动时的设置链接创建管理员密码")
	}
	ok, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return 0, storageError
	}
	if !ok {
		return 0, errPassword
	}
	return version, nil
}

func (a *panelAuth) login(r *http.Request) (any, error) {
	var body struct{ Password string }
	if err := decode(r.Body, &body); err != nil {
		return nil, err
	}
	if !a.attempts.Allow() {
		return nil, errThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	version, err := a.verify(body.Password)
	if err != nil {
		return nil, err
	}
	return a.signIn(r, version)
}

func (a *panelAuth) changePassword(r *http.Request) (any, error) {
	var body struct{ CurrentPassword, NewPassword string }
	if err := decode(r.Body, &body); err != nil {
		return nil, err
	}
	if !a.attempts.Allow() {
		return nil, errThrottled
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	version, err := a.verify(body.CurrentPassword)
	if err == errPassword {
		return nil, errors.New("当前密码不正确")
	}
	if err != nil {
		return nil, err
	}
	if body.CurrentPassword == body.NewPassword {
		return nil, errors.New("新密码须与当前密码不同")
	}
	hash, err := passwordHash(body.NewPassword)
	if err != nil {
		return nil, err
	}
	if err := savePassword(a.db, version, hash); err != nil {
		return nil, err
	}
	return a.logout(r)
}

func (a *panelAuth) status(r *http.Request) (any, error) {
	version, err := generation(a.db)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"setupRequired": version == 0, "authenticated": version > 0 && version == a.sessions.GetInt64(r.Context(), "generation")}, nil
}

func (a *panelAuth) authorized(ctx context.Context) (bool, error) {
	v := a.sessions.GetInt64(ctx, "generation")
	if v == 0 {
		return false, nil
	}
	current, err := generation(a.db)
	return v == current, err
}
