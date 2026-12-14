package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"

	"github.com/mileusna/useragent"
)

// Only the panel uses browser sessions. Static assets, MCP calls and tokenized
// device downloads have no dependency on a browser cookie.
func (a *panelAuth) withSessions(next http.Handler) http.Handler {
	plain := a.sessions.LoadAndSave(next)
	secure := *a.sessions
	secure.Cookie.Secure = true
	tls := secure.LoadAndSave(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			tls.ServeHTTP(w, r)
		} else {
			plain.ServeHTTP(w, r)
		}
	})
}

func (a *panelAuth) signIn(r *http.Request, version int64) (any, error) {
	ctx := r.Context()
	if err := a.sessions.RenewToken(ctx); err != nil {
		return nil, storageError
	}
	ua := useragent.Parse(r.UserAgent())
	device := cmp.Or(ua.Name, "浏览器")
	if ua.OS != "" {
		device += " · " + ua.OS
	}
	a.sessions.Put(ctx, "generation", version)
	a.sessions.Put(ctx, "id", rand.Text())
	a.sessions.Put(ctx, "device", device)
	return true, nil
}

func (a *panelAuth) logout(r *http.Request) (any, error) {
	if err := a.sessions.Destroy(r.Context()); err != nil {
		return nil, storageError
	}
	return true, nil
}

type sessionView struct {
	ID      string `json:"id"`
	Device  string `json:"device"`
	Current bool   `json:"current"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
}

func (a *panelAuth) listSessions(r *http.Request) (any, error) {
	m := a.sessions
	current := m.GetString(r.Context(), "id")
	version := m.GetInt64(r.Context(), "generation")
	items := []sessionView{}
	err := m.Iterate(r.Context(), func(ctx context.Context) error {
		if m.GetInt64(ctx, "generation") != version {
			return nil
		}
		id := m.GetString(ctx, "id")
		deadline := m.Deadline(ctx)
		items = append(items, sessionView{ID: id, Device: m.GetString(ctx, "device"), Current: id == current, Created: deadline.Add(-m.Lifetime).Unix(), Expires: deadline.Unix()})
		return nil
	})
	if err != nil {
		return nil, storageError
	}
	slices.SortFunc(items, func(a, b sessionView) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.Created, a.Created), cmp.Compare(a.ID, b.ID))
	})
	return items, nil
}

func (a *panelAuth) revokeSession(r *http.Request) (any, error) {
	m := a.sessions
	id := r.PathValue("id")
	if id == m.GetString(r.Context(), "id") {
		return nil, errors.New("请使用退出登录结束当前会话")
	}
	var key string
	if err := m.Iterate(r.Context(), func(ctx context.Context) error {
		if m.GetString(ctx, "id") == id {
			// Iterate provides the store's already hashed key. Destroy would hash it twice.
			key = m.Token(ctx)
		}
		return nil
	}); err != nil {
		return nil, storageError
	}
	if key == "" {
		return nil, missing
	}
	if err := m.Store.Delete(key); err != nil {
		return nil, storageError
	}
	return true, nil
}
