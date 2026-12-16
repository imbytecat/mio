package server

import (
	"errors"
	"net/http"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
)

type systemInfo struct {
	update.Build
	Revision   string `json:"revision,omitempty"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	CPUs       int    `json:"cpus"`
	GoVersion  string `json:"goVersion"`
	SQLite     string `json:"sqlite"`
	Started    int64  `json:"started"`
	Uptime     int64  `json:"uptime"`
	HeapBytes  uint64 `json:"heapBytes"`
	Goroutines int    `json:"goroutines"`
	DBBytes    int64  `json:"dbBytes"`
}

var buildRevision = sync.OnceValue(func() string {
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range build.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return ""
})

func (s *Server) systemRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/system", s.admin(s.systemInfo))
	api.HandleFunc("GET /api/system/update", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		release, err := s.updates.Check(r.Context())
		if err != nil {
			return nil, apiError{http.StatusBadGateway, err.Error()}
		}
		return release, nil
	}))
	api.HandleFunc("POST /api/system/update", s.admin(withBody(func(r *http.Request, b struct {
		Version string `json:"version"`
		AssetID int64  `json:"assetId"`
	}) (any, error) {
		if b.Version == "" || b.AssetID <= 0 {
			return nil, badRequest("请先检查更新")
		}
		err := s.updates.Install(r.Context(), b.Version, b.AssetID, s.store.BackupBeforeUpdate)
		switch {
		case err == nil:
			return nil, nil
		case errors.Is(err, update.ErrBusy), errors.Is(err, update.ErrChanged):
			return nil, apiError{http.StatusConflict, err.Error()}
		case errors.Is(err, update.ErrDisabled):
			return nil, apiError{http.StatusForbidden, err.Error()}
		default:
			return nil, apiError{http.StatusInternalServerError, err.Error()}
		}
	})))
}

func (s *Server) systemInfo(_ http.ResponseWriter, r *http.Request) (any, error) {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	info := systemInfo{
		Build: s.updates.Build(), Revision: buildRevision(), OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(), GoVersion: strings.TrimPrefix(runtime.Version(), "go"),
		Started: s.started.Unix(), Uptime: int64(time.Since(s.started) / time.Second),
		HeapBytes: sample[0].Value.Uint64(), Goroutines: runtime.NumGoroutine(),
	}
	// Count logical pages, including committed changes still in the WAL.
	if err := s.store.DB().QueryRowContext(r.Context(),
		"SELECT sqlite_version(), page_count * page_size FROM pragma_page_count, pragma_page_size",
	).Scan(&info.SQLite, &info.DBBytes); err != nil {
		return nil, store.ErrStorage
	}
	return info, nil
}
