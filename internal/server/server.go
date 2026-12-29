// Package server has the panel with its API, the tools for agents, and what
// devices get their configs from.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
)

// Options are what whoever runs Mio says about the way to it.
type Options struct {
	// Address is where people reach Mio, see ParseAddress; "" when nobody said.
	Address string
	// IPHeader is where a proxy or CDN says whom a request is from, see
	// clientinfo.From.
	IPHeader string
}

type Server struct {
	Options
	store   *store.Store
	library *library.Library
	auth    *auth.Auth
	web     fs.FS
	// panel is the digest of the page that names all scripts of the panel, so
	// it tells one panel from another.
	panel string
	// adopting lets one config at a time move to the library, so that equal
	// entries of several become one.
	adopting sync.Mutex
	// files has what was written for devices, until it would come out
	// different.
	files *cache.Cache
	// writing has a place for each file that is being written.
	writing  chan struct{}
	patience time.Duration
	updates  *update.Manager
	done     <-chan struct{}
	started  time.Time
	// strangers logs what requests without a valid token do.
	strangers *logs.Sparing
}

// maxFiles is how much of what was written for devices the server keeps.
const maxFiles = 64 << 20

// maxWriting is how many files are written at a time. One with long lists in
// it takes some hundred megabytes for a moment.
const maxWriting = 2

func New(ctx context.Context, st *store.Store, lib *library.Library, a *auth.Auth, web fs.FS, updates *update.Manager, opts Options) *Server {
	page, _ := fs.ReadFile(web, "index.html")
	digest := sha256.Sum256(page)
	return &Server{Options: opts, store: st, library: lib, auth: a, web: web, panel: hex.EncodeToString(digest[:8]),
		files: cache.New(maxFiles), writing: make(chan struct{}, maxWriting), patience: patience,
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

type addressKey struct{}

// link is the address of something in Mio, for whoever sent the request.
func link(ctx context.Context, path string) string {
	address, _ := ctx.Value(addressKey{}).(string)
	return address + path
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	s.mountRPC(api)
	api.HandleFunc("GET /backup", s.backup)
	api.HandleFunc("POST /backup", s.backup)

	mux := http.NewServeMux()
	mux.Handle("/api/", s.auth.Middleware(http.StripPrefix("/api", api)))
	mux.Handle("/mcp", s.agents())
	mux.HandleFunc("GET /sub/{token}", s.deviceConfig)
	mux.HandleFunc("GET /sub/{token}/geo/{name}", s.deviceGeo)
	mux.HandleFunc("GET /assets/", s.assets)
	mux.HandleFunc("/", s.page)

	protect := http.NewCrossOriginProtection()
	if s.Address != "" {
		// A proxy may ask for Mio by another name than the browser did.
		if err := protect.AddTrustedOrigin(s.Address); err != nil {
			panic(err)
		}
	}
	answer := accessLog(protect.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			// A panel that stays open while Mio is updated learns from it that
			// there is another one, even if it can read nothing else anymore.
			h.Set("Mio-Panel", s.panel)
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), addressKey{}, s.reachedAt(r))))
	})))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = clientinfo.From(r, s.IPHeader)
		r.Body = newBody(w, r)
		answer.ServeHTTP(w, r)
	})
}

func (s *Server) assets(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if info, err := fs.Stat(s.web, name); err != nil || info.IsDir() {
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
		http.Error(w, "面板尚未构建，请先运行 mise run build:web", http.StatusServiceUnavailable)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", panelPolicy)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

// reachedAt is the scheme and host links begin with: where people reach Mio, or
// else what the browser or device used. A proxy may have asked for Mio by
// another name.
func (s *Server) reachedAt(r *http.Request) string {
	if s.Address != "" {
		return s.Address
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Host"), ",")
	for _, host := range []string{strings.TrimSpace(first), r.Host} {
		if hostPort.MatchString(host) {
			return scheme + "://" + host
		}
	}
	return scheme + "://localhost"
}

// ParseAddress reads where people reach Mio, the way links begin with it. It is
// empty when nobody said.
func ParseAddress(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	u, err := url.Parse(strings.ToLower(strings.TrimSuffix(s, "/")))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || !hostPort.MatchString(u.Host) || u.String() != u.Scheme+"://"+u.Host {
		return "", fmt.Errorf("访问地址“%s”格式有误，正确示例：https://mio.example.com", s)
	}
	return u.String(), nil
}

// hostPort is what a host looks like. Requests can say anything, and it goes
// into files.
var hostPort = regexp.MustCompile(`^([\w.-]+|\[[0-9A-Fa-f:.]+\])(:\d+)?$`)
