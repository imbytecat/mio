package server

import (
	"context"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/store"
)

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

var channels = map[string]v1.ReleaseChannel{
	"stable":      v1.ReleaseChannel_RELEASE_CHANNEL_STABLE,
	"nightly":     v1.ReleaseChannel_RELEASE_CHANNEL_NIGHTLY,
	"prerelease":  v1.ReleaseChannel_RELEASE_CHANNEL_PRERELEASE,
	"development": v1.ReleaseChannel_RELEASE_CHANNEL_DEVELOPMENT,
}

func (s *Server) GetSystemInfo(ctx context.Context, _ *v1.GetSystemInfoRequest) (*v1.GetSystemInfoResponse, error) {
	// What Mio holds of the machine's memory: all it took, less what it gave back.
	memory := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(memory)
	build := s.updates.Build()
	info := &v1.GetSystemInfoResponse{
		Version: build.Version, Channel: channels[build.Channel], CanInstall: build.CanInstall,
		Revision: buildRevision(), Os: runtime.GOOS, Arch: runtime.GOARCH,
		UptimeSeconds: int64(time.Since(s.started) / time.Second),
		MemoryBytes:   memory[0].Value.Uint64() - memory[1].Value.Uint64(),
		Deployment:    v1.Deployment_DEPLOYMENT_BINARY,
	}
	if build.Deployment == "docker" {
		info.Deployment = v1.Deployment_DEPLOYMENT_DOCKER
	}
	progress := s.updates.Progress()
	info.Installing = progress.Installing
	if progress.Failed != nil {
		info.InstallError = progress.Failed.Error()
	}
	// Count logical pages, including committed changes still in the WAL.
	if err := s.store.DB().QueryRowContext(ctx,
		"SELECT page_count * page_size FROM pragma_page_count, pragma_page_size",
	).Scan(&info.DbBytes); err != nil {
		return nil, store.ErrStorage
	}
	return info, nil
}

func (s *Server) CheckUpdate(ctx context.Context, _ *v1.CheckUpdateRequest) (*v1.CheckUpdateResponse, error) {
	r, err := s.updates.Check(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.CheckUpdateResponse{Version: r.Version, Available: r.Available}, nil
}

func (s *Server) InstallUpdate(ctx context.Context, req *v1.InstallUpdateRequest) (*v1.InstallUpdateResponse, error) {
	if req.Version == "" {
		return nil, badRequest("请先检查更新")
	}
	return &v1.InstallUpdateResponse{}, s.updates.Install(ctx, req.Version, s.store.BackupBeforeUpdate)
}
