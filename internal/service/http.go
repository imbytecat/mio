package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/securecookie"
)

const maxRequestBytes = 8 << 20
const sessionLifetime = 12 * time.Hour

type handler func(*http.Request) (any, error)

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"error": msg})
}
func decode(body io.Reader, value any) error {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("请求内容格式有误或过大")
	}
	return nil
}

func requestOrigin(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func withJSON[In, Out any](fn func(context.Context, In) (Out, error)) handler {
	return func(r *http.Request) (any, error) {
		var body In
		if err := decode(r.Body, &body); err != nil {
			return nil, err
		}
		return fn(r.Context(), body)
	}
}

func statusCode(err error) int {
	switch err {
	case missing:
		return http.StatusNotFound
	case conflict:
		return http.StatusConflict
	case storageError:
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}

func (s *Service) Handler(token string, web fs.FS) http.Handler {
	mux := http.NewServeMux()
	codec := securecookie.New([]byte(token), nil).SetSerializer(securecookie.JSONEncoder{}).MaxAge(int(sessionLifetime.Seconds()))
	matches := func(value string) bool {
		return token != "" && subtle.ConstantTimeCompare([]byte(value), []byte(token)) == 1
	}
	authorized := func(r *http.Request) bool {
		if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			return matches(bearer)
		}
		cookie, err := r.Cookie("mio")
		var admin bool
		return err == nil && codec.Decode(cookie.Name, cookie.Value, &admin) == nil && admin
	}
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ AccessToken string }
		if decode(r.Body, &body) != nil || !matches(body.AccessToken) {
			fail(w, 401, "管理员令牌不正确")
			return
		}
		value, err := codec.Encode("mio", true)
		if err != nil {
			fail(w, 500, "无法创建登录会话")
			return
		}
		secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
		http.SetCookie(w, &http.Cookie{Name: "mio", Value: value, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, Expires: time.Now().Add(sessionLifetime)})
		respond(w, 200, true)
	})
	mux.HandleFunc("DELETE /api/session", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "mio", Path: "/", HttpOnly: true, MaxAge: -1})
		respond(w, 200, true)
	})
	admin := func(path string, fn handler) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if !authorized(r) {
				fail(w, 401, "请重新登录")
				return
			}
			data, err := fn(r)
			if err != nil {
				fail(w, statusCode(err), err.Error())
				return
			}
			respond(w, 200, data)
		})
	}
	admin("GET /api/state", func(*http.Request) (any, error) { return s.view(true) })
	admin("GET /api/document", func(*http.Request) (any, error) { return s.configuration() })
	admin("POST /api/resolve", withJSON(s.resolve))
	admin("POST /api/refresh", withJSON(s.forceRefresh))
	admin("POST /api/preview", withJSON(s.preview))
	admin("POST /api/apply", withJSON(s.apply))
	admin("GET /api/links", func(*http.Request) (any, error) { return s.links() })
	admin("POST /api/links", withJSON(func(_ context.Context, b linkRequest) (Link, error) { return s.createLink(b) }))
	admin("GET /api/links/{id}", func(r *http.Request) (any, error) { return s.copyLink(r.PathValue("id")) })
	admin("DELETE /api/links/{id}", func(r *http.Request) (any, error) { return s.deleteLink(r.PathValue("id")) })
	admin("GET /api/bots", func(*http.Request) (any, error) { return s.bots() })
	admin("POST /api/bots", s.addBot)
	admin("DELETE /api/bots/{id}", s.deleteBot)
	mux.Handle("POST /mcp", s.mcpHandler())
	admin("GET /api/source/{name}", func(r *http.Request) (any, error) {
		for _, src := range s.read().doc.Sources {
			if src.Name == r.PathValue("name") {
				return src, nil
			}
		}
		return nil, missing
	})
	for _, kind := range []string{"subscriptions", "providers", "rules", "templates"} {
		mux.HandleFunc("GET /"+kind+"/{name}", func(w http.ResponseWriter, r *http.Request) { s.download(w, r, kind, authorized(r)) })
	}
	files := http.FileServerFS(web)
	mux.Handle("GET /{$}", files)
	mux.Handle("GET /assets/", files)
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
		mux.ServeHTTP(w, r)
	}))
}
