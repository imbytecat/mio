package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/logs"
)

var logLevels = map[string]v1.LogLevel{
	"debug": v1.LogLevel_LOG_LEVEL_DEBUG,
	"info":  v1.LogLevel_LOG_LEVEL_INFO,
	"warn":  v1.LogLevel_LOG_LEVEL_WARN,
	"error": v1.LogLevel_LOG_LEVEL_ERROR,
}

func logMessage(entry logs.Entry) *v1.LogEntry {
	return &v1.LogEntry{
		Seq: entry.Seq, Time: entry.Time, Level: logLevels[entry.Level], Msg: entry.Msg,
		Attrs: mapSlice(entry.Attrs, func(f logs.Field) *v1.LogField {
			return &v1.LogField{Key: f.Key, Value: f.Value}
		}),
	}
}

func (s *Server) ListLogs(_ context.Context, req *v1.ListLogsRequest) (*v1.ListLogsResponse, error) {
	return &v1.ListLogsResponse{
		Level:   logLevels[logs.LevelName(logs.Level())],
		Entries: mapSlice(logs.Recent(req.After), logMessage),
	}, nil
}

func (s *Server) WatchLogs(ctx context.Context, req *v1.WatchLogsRequest, stream rpc.SystemServiceWatchLogsServerStream) error {
	info, _ := connect.CallInfoForServerContext(ctx)
	info.ResponseHeader().Set("X-Accel-Buffering", "no")
	// An empty batch keeps idle proxies alive and bounds the time an idle
	// stream stays open after its session is revoked.
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	after := req.After
	for {
		entries, changed := logs.Watch(after)
		if err := s.auth.StreamActive(ctx); err != nil {
			return err
		}
		if err := stream.Send(&v1.WatchLogsResponse{
			Level:   logLevels[logs.LevelName(logs.Level())],
			Entries: mapSlice(entries, logMessage),
		}); err != nil {
			return err
		}
		if len(entries) > 0 {
			after = entries[len(entries)-1].Seq
		}
		select {
		case <-s.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-heartbeat.C:
		case <-changed:
		}
	}
}

func silentRequest(path string) bool {
	switch path {
	case "/api" + rpc.SystemServiceListLogsProcedure, "/api" + rpc.SystemServiceWatchLogsProcedure,
		"/api" + rpc.SystemServiceGetSystemInfoProcedure:
		return true
	}
	return strings.HasPrefix(path, "/assets/")
}

// accessLog records each request at debug level: editing in the panel calls
// the API several times a second. The log hides the token of device links.
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip the panel's own log stream, status updates and static assets.
		if silentRequest(r.URL.Path) ||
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
