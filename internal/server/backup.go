package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/imbytecat/mio/internal/store"
)

// Backup files are streamed directly, without buffering them in an RPC.
func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"message": message})
	}
	ok, err := s.auth.Authorized(r.Context())
	if err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		fail(http.StatusUnauthorized, "请先登录")
		return
	}
	if r.Method != http.MethodPost {
		if err := s.exportBackup(w); err != nil {
			slog.Error("无法生成备份", "error", err)
			fail(http.StatusInternalServerError, "无法生成备份，请检查数据目录")
		}
		return
	}
	counts, err := s.store.Restore(r.Context(), http.MaxBytesReader(w, r.Body, maxBackupBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			fail(http.StatusRequestEntityTooLarge, "备份文件过大")
		case errors.Is(err, store.ErrStorage):
			fail(http.StatusInternalServerError, err.Error())
		case errors.Is(err, store.ErrBackup), errors.Is(err, store.ErrBackupData), errors.Is(err, store.ErrNewer), errors.Is(err, store.ErrOlder):
			fail(http.StatusBadRequest, err.Error())
		default:
			fail(http.StatusBadRequest, "上传中断，请重试")
		}
		return
	}
	slog.Info("已从备份恢复", "profiles", counts.Profiles, "sources", counts.Sources, "rulesets", counts.RuleSets, "devices", counts.Devices, "shares", counts.Shares)
	s.library.Restored()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(counts)
}

// exportBackup streams the user data as a SQLite file. Errors before the
// first byte are JSON like everywhere else.
func (s *Server) exportBackup(w http.ResponseWriter) error {
	path, err := s.store.Export()
	if err != nil {
		return err
	}
	defer os.Remove(path)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/vnd.sqlite3")
	h.Set("Content-Disposition", `attachment; filename="mio-backup-`+time.Now().Format("20060102-1504")+`.sqlite"`)
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	h.Set("Cache-Control", "no-store")
	if _, err := f.WriteTo(w); err != nil {
		slog.Warn("备份传输中断", "error", err)
		return nil
	}
	slog.Info("已下载备份", "bytes", info.Size())
	return nil
}
