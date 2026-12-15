package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"
)

func (s *Server) backupRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/backup", s.admin(s.exportBackup))
	api.HandleFunc("POST /api/backup", s.admin(s.restoreBackup))
}

// exportBackup streams the user data as a SQLite file. Errors before the
// first byte are JSON like everywhere else.
func (s *Server) exportBackup(w http.ResponseWriter, _ *http.Request) (any, error) {
	path, err := s.store.Export()
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	h := w.Header()
	h.Set("Content-Type", "application/vnd.sqlite3")
	h.Set("Content-Disposition", `attachment; filename="mio-backup-`+time.Now().Format("20060102-1504")+`.sqlite"`)
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	h.Set("Cache-Control", "no-store")
	if _, err := f.WriteTo(w); err != nil {
		slog.Warn("备份没有发完", "error", err)
		return nil, errHandled
	}
	slog.Info("已导出备份", "size", info.Size())
	return nil, errHandled
}

// restoreBackup replaces the configs, library and links with a backup's.
func (s *Server) restoreBackup(_ http.ResponseWriter, r *http.Request) (any, error) {
	counts, err := s.store.Restore(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			return nil, apiError{http.StatusRequestEntityTooLarge, "备份文件过大"}
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return nil, badRequest("上传中断，请重试")
		}
		return nil, err
	}
	// Files compiled from the old configs and links are stale.
	s.files.mu.Lock()
	clear(s.files.links)
	s.files.mu.Unlock()
	slog.Info("已从备份恢复", "profiles", counts.Profiles, "sources", counts.Sources, "rulesets", counts.RuleSets, "links", counts.Links)
	// The restored configs download what they need soon, not at the next tick.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		s.refreshPublished(ctx)
	}()
	return counts, nil
}
