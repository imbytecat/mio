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
	"github.com/google/go-github/v93/github"
)

var (
	ErrDisabled = errors.New("当前部署方式不支持在线安装")
	ErrBusy     = errors.New("正在安装更新")
	ErrChanged  = errors.New("可用版本已变更，请重新检查更新")
	ErrCheck    = errors.New("无法获取更新，请检查与 GitHub 的连接")
	ErrPackage  = errors.New("未找到适用于当前系统的完整更新包，请稍后重试")
	ErrBackup   = errors.New("无法备份数据库，已取消安装。请检查数据目录和磁盘空间")
	ErrVerify   = errors.New("更新包校验失败，已取消安装")
	ErrData     = errors.New("新版本无法使用现有的数据库或启动参数，未做更改，详情见日志")
	ErrInstall  = errors.New("安装失败，请检查网络、磁盘空间和程序目录的写入权限")
	ErrRollback = errors.New("无法恢复原程序，请在重启前手动恢复程序文件")
)

type Build struct {
	Version string
	// Channel is stable, nightly, prerelease (such as 6.0.0-rc.1) or
	// development.
	Channel    string
	Deployment string
	CanInstall bool
}

type Release struct {
	Version   string
	AssetID   int64
	Available bool
}

type Manager struct {
	build   Build
	current *semver.Version
	path    string
	// args are what Mio was started with, and restarts with.
	args       []string
	source     githubSource
	installing atomic.Bool
	ready      chan struct{}
}

// isNightly tells the versions .goreleaser.yaml gives the builds of main:
// the next patch version, and the time of the commit to order them.
func isNightly(v *semver.Version) bool {
	return strings.HasPrefix(v.Prerelease(), "nightly.")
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
	switch {
	case err != nil:
		b.Channel = "development"
	case isNightly(v):
		b.Channel = "nightly"
	case v.Prerelease() != "":
		// Tested ahead of a stable release, which is what it updates to.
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
		build: b, current: v, path: path, args: os.Args[1:], ready: make(chan struct{}),
		source: githubSource{api: client.Repositories, nightly: b.Channel == "nightly"},
	}
}

func (m *Manager) Build() Build           { return m.build }
func (m *Manager) Ready() <-chan struct{} { return m.ready }

func (m *Manager) available(r *selfupdate.Release) bool {
	return m.current != nil && r.GreaterThan(m.current.String())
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
		Source:     m.source,
		Prerelease: m.source.nightly,
		Validator:  &validator{selfupdate.ChecksumValidator{UniqueFilename: "checksums.txt"}, backup},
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

// Install rechecks the exact asset the administrator confirmed. The new
// program shows that it works before it takes the place of this one, and only
// then is the server told to shut down.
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
	dir := filepath.Join(filepath.Dir(m.path), ".mio-update")
	program := filepath.Join(dir, filepath.Base(m.path))
	defer os.RemoveAll(dir)
	if err := prepare(program); err != nil {
		slog.Error("安装更新失败", "version", version, "error", err)
		return ErrInstall
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := up.UpdateTo(ctx, r, program); err != nil {
		slog.Error("安装更新失败", "version", version, "error", err)
		switch {
		case errors.Is(err, ErrBackup):
			return ErrBackup
		case errors.Is(err, selfupdate.ErrChecksumValidationFailed), errors.Is(err, selfupdate.ErrHashNotFound),
			errors.Is(err, selfupdate.ErrIncorrectChecksumFile):
			return ErrVerify
		default:
			return ErrInstall
		}
	}
	if err := m.verify(program, version); err != nil {
		return err
	}
	if err := replace(program, m.path); err != nil {
		slog.Error("无法替换程序文件", "version", version, "error", err)
		if errors.Is(err, ErrRollback) {
			return ErrRollback
		}
		return ErrInstall
	}
	slog.Info("已安装更新，正在重启 Mio", "version", version)
	close(m.ready)
	return nil
}

// prepare makes room for a program next to the one it is going to replace.
// The library only writes over files that are there.
func prepare(program string) error {
	dir := filepath.Dir(program)
	// An update may have been interrupted.
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(program, nil, 0o700)
}

// verify asks a program for its version, then whether it can start with the
// arguments and the database of this one.
func (m *Manager) verify(program, version string) error {
	run := func(args ...string) (string, error) {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		out, err := exec.CommandContext(ctx, program, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run("-version"); err != nil || out != "Mio "+version {
		slog.Error("新程序未通过版本检查", "version", version, "output", out, "error", err)
		return ErrVerify
	}
	if out, err := run(append([]string{"-check"}, m.args...)...); err != nil {
		slog.Error("新程序无法使用现有的数据库或启动参数", "version", version, "output", out, "error", err)
		return ErrData
	}
	return nil
}
