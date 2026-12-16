// Package server exposes the panel API, the device links and the web panel.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
	"github.com/imbytecat/mio/internal/upstream"
)

type Server struct {
	store   *store.Store
	auth    *auth.Auth
	fetcher *upstream.Fetcher
	web     fs.FS
	cache   *parseCache
	files   compiledFiles
	flights singleflight.Group
	updates *update.Manager
	started time.Time
}

func New(st *store.Store, a *auth.Auth, f *upstream.Fetcher, web fs.FS, updates *update.Manager) *Server {
	return &Server{store: st, auth: a, fetcher: f, web: web, cache: newParseCache(256),
		updates: updates, started: time.Now(),
		files: compiledFiles{links: map[fileKey]*compiledFile{}}}
}

const (
	maxRequestBytes = 16 << 20
	maxAuthBytes    = 4 << 10
	maxBackupBytes  = 64 << 20
)

// Scripts only from our origin. Component libraries position popovers with
// inline style attributes, so inline styles stay allowed.
const panelPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'"

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func badRequest(msg string) error { return apiError{http.StatusBadRequest, msg} }

var errUnauthorized = apiError{http.StatusUnauthorized, "请先登录"}

func statusOf(err error) int {
	var ae apiError
	switch {
	case errors.As(err, &ae):
		return ae.status
	case errors.Is(err, store.ErrNotFound), errors.Is(err, auth.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrNameTaken), errors.Is(err, auth.ErrSetupDone):
		return http.StatusConflict
	case errors.Is(err, auth.ErrSession), errors.Is(err, auth.ErrPassword), errors.Is(err, auth.ErrSetupCode):
		return http.StatusUnauthorized
	case errors.Is(err, auth.ErrThrottled):
		return http.StatusTooManyRequests
	case errors.Is(err, store.ErrStorage), errors.Is(err, auth.ErrStorage):
		return http.StatusInternalServerError
	}
	return http.StatusBadRequest
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return apiError{http.StatusRequestEntityTooLarge, "请求内容过大"}
		}
		return badRequest("请求内容格式有误")
	}
	if dec.Decode(new(any)) != io.EOF {
		return badRequest("请求内容格式有误")
	}
	return nil
}

// errHandled tells serve that the handler wrote the whole response itself.
var errHandled = errors.New("response written")

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

func (s *Server) serve(fn handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(w, r)
		if errors.Is(err, errHandled) {
			return
		}
		if err != nil {
			status := statusOf(err)
			if status >= 500 {
				slog.Error("请求处理失败", "method", r.Method, "path", r.URL.Path, "status", status, "error", err)
			}
			body := map[string]any{"error": err.Error()}
			var detailed interface{ Details() map[string]any }
			if errors.As(err, &detailed) {
				for k, v := range detailed.Details() {
					body[k] = v
				}
			}
			writeJSON(w, status, body)
			return
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// admin wraps handlers that need a signed-in administrator.
func (s *Server) admin(fn handler) http.HandlerFunc {
	return s.serve(func(w http.ResponseWriter, r *http.Request) (any, error) {
		ok, err := s.auth.Authorized(r.Context())
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errUnauthorized
		}
		return fn(w, r)
	})
}

func withBody[T any](fn func(r *http.Request, body T) (any, error)) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body T
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		return fn(r, body)
	}
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/session", s.serve(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.auth.Status(r.Context())
	}))
	api.HandleFunc("POST /api/setup", s.serve(withBody(func(r *http.Request, b struct{ Code, Password string }) (any, error) {
		return nil, s.auth.Setup(r, b.Code, b.Password)
	})))
	api.HandleFunc("POST /api/session", s.serve(withBody(func(r *http.Request, b struct{ Password string }) (any, error) {
		return nil, s.auth.Login(r, b.Password)
	})))
	api.HandleFunc("DELETE /api/session", s.serve(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.auth.Logout(r)
	}))
	api.HandleFunc("POST /api/password", s.admin(withBody(func(r *http.Request, b struct{ Current, Next string }) (any, error) {
		return nil, s.auth.ChangePassword(r, b.Current, b.Next)
	})))
	api.HandleFunc("GET /api/sessions", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.auth.Sessions(r.Context())
	}))
	api.HandleFunc("DELETE /api/sessions/others", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		n, err := s.auth.RevokeOthers(r.Context())
		return map[string]int{"revoked": n}, err
	}))
	api.HandleFunc("DELETE /api/sessions/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.auth.Revoke(r.Context(), r.PathValue("id"))
	}))
	s.logRoutes(api)
	s.systemRoutes(api)
	s.profileRoutes(api)
	s.toolRoutes(api)
	s.sourceRoutes(api)
	s.ruleSetRoutes(api)
	s.adoptRoutes(api)
	s.backupRoutes(api)
	s.geoRoutes(api)
	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "接口不存在"})
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", s.auth.Middleware(api))
	mux.HandleFunc("GET /sub/{token}", s.deviceConfig)
	mux.HandleFunc("GET /sub/{token}/geo/{name}", s.deviceGeo)
	mux.HandleFunc("GET /assets/", s.assets)
	mux.HandleFunc("/", s.page)

	protect := http.NewCrossOriginProtection()
	return accessLog(protect.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		limit := int64(maxRequestBytes)
		switch r.URL.Path {
		case "/api/setup", "/api/session", "/api/password", "/api/system/update":
			limit = maxAuthBytes
		case "/api/backup":
			limit = maxBackupBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})))
}

func (s *Server) assets(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if _, err := fs.Stat(s.web, name); err != nil {
		http.NotFound(w, r)
		return
	}
	// Vite fingerprints asset names, so they never change.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFileFS(w, r, s.web, name)
}

// page serves the single-page panel for every other path.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" && !strings.Contains(name, "/") && strings.Contains(name, ".") {
		if _, err := fs.Stat(s.web, name); err == nil {
			w.Header().Set("Cache-Control", "public, max-age=3600")
			http.ServeFileFS(w, r, s.web, name)
			return
		}
		http.NotFound(w, r)
		return
	}
	page, err := fs.ReadFile(s.web, "index.html")
	if err != nil {
		slog.Error("面板尚未构建", "error", err)
		http.Error(w, "面板尚未构建：请先运行 mise run build:web", http.StatusServiceUnavailable)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", panelPolicy)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

// origin is the scheme and host the browser or device used to reach Mio.
func origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
