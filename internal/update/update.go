// Package update installs official Mio releases on standalone deployments.
package update

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/creativeprojects/go-selfupdate"
	apply "github.com/creativeprojects/go-selfupdate/update"
	"github.com/google/go-github/v93/github"
)

var (
	ErrDisabled = errors.New("当前部署方式不支持在线安装")
	ErrBusy     = errors.New("正在安装更新")
	ErrChanged  = errors.New("可用版本已变更，请重新检查更新")
	ErrCheck    = errors.New("无法获取更新，请检查与 GitHub 的连接")
	ErrPackage  = errors.New("未找到适用于当前系统的完整更新包，请稍后重试")
	ErrBackup   = errors.New("无法备份配置，已取消安装。请检查数据目录和磁盘空间")
	ErrVerify   = errors.New("更新包校验失败，已取消安装")
	ErrInstall  = errors.New("安装失败，请检查网络、磁盘空间和程序目录的写入权限")
	ErrRollback = errors.New("无法恢复原程序，请在重启前手动恢复程序文件")
)

type Build struct {
	Version    string `json:"version"`
	Channel    string `json:"channel"`
	Deployment string `json:"deployment"`
	CanInstall bool   `json:"canInstall"`
}

type Release struct {
	Version   string `json:"version"`
	AssetID   int64  `json:"assetId"`
	Available bool   `json:"available"`
}

type Manager struct {
	build      Build
	current    *semver.Version
	path       string
	source     githubSource
	installing atomic.Bool
	ready      chan struct{}
}

func isSnapshot(v *semver.Version) bool {
	return strings.Contains(v.Prerelease(), "SNAPSHOT-")
}

func New(version string) *Manager {
	path, err := os.Executable()
	if err == nil {
		path, _ = filepath.EvalSymlinks(path)
	}
	container := os.Getenv("MIO_CONTAINER") == "1"
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			container = true
		}
	}
	return newManager(version, path, container)
}

func newManager(version, path string, container bool) *Manager {
	b := Build{Version: version, Channel: "stable", Deployment: "binary"}
	v, err := semver.StrictNewVersion(strings.TrimPrefix(version, "v"))
	if err != nil {
		b.Channel = "development"
	} else if isSnapshot(v) {
		b.Channel = "prerelease"
	}
	if container {
		b.Deployment = "docker"
	}
	name := "mio"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	b.CanInstall = v != nil && !container && filepath.Base(path) == name
	// Use a public client even if the service inherited a GITHUB_TOKEN.
	client, _ := github.NewClient()
	return &Manager{
		build: b, current: v, path: path, ready: make(chan struct{}),
		source: githubSource{api: client.Repositories, rolling: b.Channel == "prerelease"},
	}
}

func (m *Manager) Build() Build           { return m.build }
func (m *Manager) Ready() <-chan struct{} { return m.ready }

func (m *Manager) available(r *selfupdate.Release) bool {
	if m.current == nil {
		return false
	}
	if m.build.Channel == "prerelease" {
		// Snapshot hashes identify commits, but do not sort chronologically.
		base, _, _ := strings.Cut(r.Version(), "-")
		current, _, _ := strings.Cut(m.current.String(), "-")
		return r.Version() != m.current.String() && !semver.MustParse(base).LessThan(semver.MustParse(current))
	}
	return r.GreaterThan(m.current.String())
}

// Back up only after the download passes SHA-256 verification. Interrupted
// downloads must not replace a previous backup.
type validator struct {
	selfupdate.ChecksumValidator
	backup func() error
}

func (v *validator) Validate(filename string, data, checksums []byte) error {
	if err := v.ChecksumValidator.Validate(filename, data, checksums); err != nil {
		return err
	}
	if v.backup == nil {
		return ErrBackup
	}
	if err := v.backup(); err != nil {
		slog.Error("更新前备份失败", "error", err)
		return ErrBackup
	}
	return nil
}

func (m *Manager) latest(ctx context.Context, backup func() error) (*selfupdate.Updater, *selfupdate.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	up, err := selfupdate.NewUpdater(selfupdate.Config{
		Source:      m.source,
		Prerelease:  m.source.rolling,
		Validator:   &validator{selfupdate.ChecksumValidator{UniqueFilename: "checksums.txt"}, backup},
		OldSavePath: m.path + ".old",
	})
	if err != nil {
		return nil, nil, ErrCheck
	}
	r, found, err := up.DetectLatest(ctx, selfupdate.NewRepositorySlug(owner, repo))
	if err != nil {
		slog.Warn("检查更新失败", "error", err)
		if errors.Is(err, selfupdate.ErrValidationAssetNotFound) || errors.Is(err, selfupdate.ErrInvalidRelease) ||
			errors.Is(err, selfupdate.ErrIncorrectChecksumFile) {
			return nil, nil, ErrPackage
		}
		return nil, nil, ErrCheck
	}
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	if !found || r.AssetID <= 0 || r.ValidationAssetID <= 0 || r.AssetByteSize <= 0 || r.AssetByteSize > 64<<20 ||
		r.AssetName != "mio_"+r.Version()+"_"+runtime.GOOS+"_"+runtime.GOARCH+ext {
		return nil, nil, ErrPackage
	}
	return up, r, nil
}

func (m *Manager) Check(ctx context.Context) (Release, error) {
	_, r, err := m.latest(ctx, nil)
	if err != nil {
		return Release{}, err
	}
	return Release{Version: r.Version(), AssetID: r.AssetID, Available: m.available(r)}, nil
}

// Install rechecks the exact asset the administrator confirmed. Only a
// successful replacement and version check signal the server to shut down.
func (m *Manager) Install(ctx context.Context, version string, assetID int64, backup func() error) (err error) {
	if !m.build.CanInstall {
		return ErrDisabled
	}
	if !m.installing.CompareAndSwap(false, true) {
		return ErrBusy
	}
	defer func() {
		if err != nil {
			m.installing.Store(false)
		}
	}()
	up, r, err := m.latest(ctx, backup)
	if err != nil {
		return err
	}
	if !m.available(r) || r.Version() != version || r.AssetID != assetID {
		return ErrChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := up.UpdateTo(ctx, r, m.path); err != nil {
		slog.Error("安装更新失败", "version", version, "error", err)
		switch {
		case apply.RollbackError(err) != nil:
			return ErrRollback
		case errors.Is(err, ErrBackup):
			return ErrBackup
		case errors.Is(err, selfupdate.ErrChecksumValidationFailed), errors.Is(err, selfupdate.ErrHashNotFound),
			errors.Is(err, selfupdate.ErrIncorrectChecksumFile):
			return ErrVerify
		default:
			return ErrInstall
		}
	}
	// Once replaced, finish verification even if the browser disconnected.
	probe, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	output, err := exec.CommandContext(probe, m.path, "-version").Output()
	if err != nil || strings.TrimSpace(string(output)) != "Mio "+version {
		slog.Error("更新后的程序未通过版本检查", "version", version, "error", err)
		if err := os.Rename(m.path+".old", m.path); err != nil {
			return ErrRollback
		}
		return ErrVerify
	}
	slog.Info("已安装更新，正在重启 Mio", "version", version)
	close(m.ready)
	return nil
}
