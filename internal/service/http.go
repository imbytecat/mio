package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
)

const maxRequestBytes = 8 << 20

const panelPolicy = "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'"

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
	case conflict, errSetupComplete:
		return http.StatusConflict
	case errSession, errPassword:
		return http.StatusUnauthorized
	case errThrottled:
		return http.StatusTooManyRequests
	case storageError:
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}

func serveJSON(fn handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fn(r)
		if err != nil {
			fail(w, statusCode(err), err.Error())
			return
		}
		respond(w, 200, data)
	}
}

func (s *Service) Handler(web fs.FS) http.Handler {
	mux := http.NewServeMux()
	panel := http.NewServeMux()
	mux.Handle("/api/", s.auth.withSessions(panel))
	panel.HandleFunc("GET /api/session", serveJSON(s.auth.status))
	panel.HandleFunc("POST /api/setup", serveJSON(s.auth.setup))
	panel.HandleFunc("POST /api/session", serveJSON(s.auth.login))
	panel.HandleFunc("DELETE /api/session", serveJSON(s.auth.logout))
	admin := func(path string, fn handler) {
		panel.HandleFunc(path, serveJSON(func(r *http.Request) (any, error) {
			ok, err := s.auth.authorized(r.Context())
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errSession
			}
			ctx := context.WithValue(r.Context(), browserSessionKey{}, s.auth.sessions.GetString(r.Context(), "id"))
			return fn(r.WithContext(ctx))
		}))
	}
	admin("POST /api/password", s.auth.changePassword)
	admin("GET /api/sessions", s.auth.listSessions)
	admin("DELETE /api/sessions/{id}", s.auth.revokeSession)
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
	admin("POST /api/preview/config", withJSON(s.draftConfig))
	admin("GET /api/nodes/{kind}/{name}", s.inspectNodes)
	admin("GET /api/subscription/{name}/config", s.inspectConfig)
	admin("GET /api/source/{name}/url", s.sourceURL)
	admin("GET /api/rules/{name}", s.ruleDetails)
	admin("GET /api/source/{name}", func(r *http.Request) (any, error) {
		for _, src := range s.read().doc.Sources {
			if src.Name == r.PathValue("name") {
				return src, nil
			}
		}
		return nil, missing
	})
	for _, kind := range []string{"subscriptions", "providers", "rules", "templates"} {
		fromPanel := s.auth.withSessions(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			admin, err := s.auth.authorized(r.Context())
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			s.download(w, r, kind, admin)
		}))
		mux.HandleFunc("GET /"+kind+"/{name}", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Has("token") {
				s.download(w, r, kind, false)
				return
			}
			fromPanel.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		page, err := fs.ReadFile(web, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// Ant Design and CodeMirror attach this per-response nonce to their styles.
		nonce := rand.Text()
		w.Header().Set("Content-Security-Policy", panelPolicy+"; style-src-elem 'self' 'nonce-"+nonce+"'; style-src-attr 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(bytes.Replace(page, []byte("MIO_STYLE_NONCE"), []byte(nonce), 1))
	})
	mux.Handle("GET /assets/", http.FileServerFS(web))
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", panelPolicy)
		limit := int64(maxRequestBytes)
		switch r.URL.Path {
		case "/api/setup", "/api/session", "/api/password":
			limit = 4 << 10
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	}))
}
