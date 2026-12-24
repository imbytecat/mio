// Package server exposes the panel API, the device links and the web panel.
package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
	"github.com/imbytecat/mio/internal/upstream"
)

type Server struct {
	store    *store.Store
	sources  store.Library[source.Spec]
	ruleSets store.Library[ruleset.Spec]
	auth     *auth.Auth
	fetcher  *upstream.Fetcher
	web      fs.FS
	cache    *parseCache
	// files has the *compiledFile for every fileKey.
	files   sync.Map
	flights singleflight.Group
	updates *update.Manager
	done    <-chan struct{}
	started time.Time
	// strangers logs what requests without a valid token do.
	strangers *logs.Sparing
}

func New(ctx context.Context, st *store.Store, a *auth.Auth, f *upstream.Fetcher, web fs.FS, updates *update.Manager) *Server {
	return &Server{store: st, sources: store.Sources[source.Spec](st), ruleSets: store.RuleSets[ruleset.Spec](st),
		auth: a, fetcher: f, web: web, cache: newParseCache(maxParsed),
		updates: updates, started: time.Now(), done: ctx.Done(), strangers: logs.NewSparing()}
}

const (
	maxRequestBytes = 16 << 20
	maxAuthBytes    = 4 << 10
	// Written to disk as it arrives. A copy of a whole database, with the
	// downloads, can be restored too.
	maxBackupBytes = 1 << 30
)

// Scripts only from our origin. Component libraries position popovers with
// inline style attributes, so inline styles stay allowed.
const panelPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'"

type originKey struct{}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	s.mountRPC(api)
	api.HandleFunc("GET /backup", s.backup)
	api.HandleFunc("POST /backup", s.backup)

	mux := http.NewServeMux()
	mux.Handle("/api/", s.auth.Middleware(http.StripPrefix("/api", api)))
	mux.Handle("/mcp", s.mcpHandler())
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
			r = r.WithContext(context.WithValue(r.Context(), originKey{}, origin(r)))
		}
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
