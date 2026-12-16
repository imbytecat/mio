package auth

import (
	"context"
	"database/sql"
	"time"

	"github.com/alexedwards/scs/sqlite3store"
)

// A request can finish after its session was signed out. SCS commits on
// every request with an idle timeout. Only a new login may insert a row;
// a refresh must never recreate a deleted or expired session.
type sessionStore struct {
	*sqlite3store.SQLite3Store
	db *sql.DB
}

type requestKey struct{}
type requestSession struct {
	loaded string
	ip     string
	agent  string
}

func requestInfo(ctx context.Context) *requestSession {
	info, _ := ctx.Value(requestKey{}).(*requestSession)
	return info
}

func (s *sessionStore) FindCtx(ctx context.Context, key string) ([]byte, bool, error) {
	data, found, err := s.Find(key)
	if request := requestInfo(ctx); request != nil && found && err == nil {
		request.loaded = key
	}
	return data, found, err
}

func (s *sessionStore) CommitCtx(ctx context.Context, key string, data []byte, expiry time.Time) error {
	request := requestInfo(ctx)
	if request == nil || request.loaded != key {
		return s.Commit(key, data, expiry)
	}
	// Match sqlite3store's expiry representation. A missing row is already
	// logged out; there is nothing left to refresh.
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET data=?, expiry=julianday(?)
 WHERE token=? AND expiry>julianday('now')`, data, expiry.UTC().Format("2006-01-02T15:04:05.999"), key)
	return err
}
