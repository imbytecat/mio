package server

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/logs"
)

func (s *Server) logRoutes(api *http.ServeMux) {
	// The panel asks for what came after the newest record it has.
	api.HandleFunc("GET /api/logs", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		return map[string]any{"level": logs.LevelName(logs.Level()), "entries": logs.Recent(after)}, nil
	}))
}

// accessLog records each request at debug level: editing in the panel calls
// the API several times a second. The log hides the token of device links.
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The log page polls, and the panel's files never change; recording
		// either would only bury the rest.
		if r.URL.Path == "/api/logs" || r.URL.Path == "/api/system" || strings.HasPrefix(r.URL.Path, "/assets/") ||
			!slog.Default().Enabled(r.Context(), slog.LevelDebug) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Debug("HTTP 请求", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"bytes", rec.bytes, "duration", logs.Since(start), "ip", logs.ClientIP(r))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (w *statusRecorder) WriteHeader(status int) {
	if !w.wrote {
		w.status, w.wrote = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	w.wrote = true
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Log only the product and OS, never the raw request header.
func clientLabel(r *http.Request) string {
	return clientinfo.Parse(r.UserAgent()).Label("未知客户端")
}
