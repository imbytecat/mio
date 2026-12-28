package auth

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/alexedwards/scs/sqlite3store"
)

// errEnded is what a request meets whose session was signed out before it
// could finish.
var errEnded = errors.New("the session has ended")

// SCS commits on every request with an idle timeout. Only a new login may
// insert a row; a refresh must never recreate a deleted or expired session.
type sessionStore struct {
	*sqlite3store.SQLite3Store
	db *sql.DB
}

type requestKey struct{}
type requestSession struct {
	// loaded is the key of the session it came with.
	loaded string
	ip     string
	agent  string
	// mark is what the browser has from the last time, see Auth.mark.
	mark string
	// answer has the headers of the answer, secure says that it goes out by
	// HTTPS.
	answer http.Header
	secure bool
	// answered says that the session was read and someone sees to an answer.
	answered bool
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
	// Match sqlite3store's expiry representation.
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET data=?, expiry=julianday(?)
 WHERE token=? AND expiry>julianday('now')`, data, expiry.UTC().Format("2006-01-02T15:04:05.999"), key)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, errEnded)
	}
	return nil
}
