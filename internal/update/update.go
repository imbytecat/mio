// Package update installs official Mio releases on standalone deployments.
package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"
)

var (
	ErrDisabled = errors.New("这种部署方式不能自动安装，请手动更新")
	ErrBusy     = errors.New("正在安装更新")
	ErrChanged  = errors.New("又有了新版本，请重新检查更新")
	ErrCheck    = errors.New("无法获取更新，请检查与 GitHub 的连接")
	ErrPackage  = errors.New("没有适用于当前系统的更新包，请稍后再试")
	ErrBackup   = errors.New("无法备份数据库，已取消安装。请检查数据目录和磁盘空间")
	ErrVerify   = errors.New("更新包校验失败，已取消安装")
	ErrData     = errors.New("新版本无法使用现有的数据或启动选项，已取消安装，详情见日志")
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
	Available bool
}

// Progress is how the installation of an update goes.
type Progress struct {
	// Installing is the version on its way, "" for none.
	Installing string
	// Failed is why the last one came to nothing.
	Failed error
}

type Manager struct {
	build   Build
	current *semver.Version
	path    string
	// args are what Mio was started with, and restarts with.
	args   []string
	source github
	ready  chan struct{}

	mu       sync.Mutex
	progress Progress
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
	files := releases + "/latest/download/"
	if b.Channel == "nightly" {
		// This tag moves with every push to main (.github/workflows/ci.yaml).
		files = releases + "/download/nightly/"
	}
	return &Manager{
		build: b, current: v, path: path, args: os.Args[1:], ready: make(chan struct{}),
		source: github{files},
	}
}

func (m *Manager) Build() Build           { return m.build }
func (m *Manager) Ready() <-chan struct{} { return m.ready }

func (m *Manager) Progress() Progress {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.progress
}

// begin reports whether nothing else is being installed.
func (m *Manager) begin(version string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.progress.Installing != "" {
		return false
	}
	m.progress = Progress{Installing: version}
	return true
}

func (m *Manager) end(failed error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.progress = Progress{Failed: failed}
}

func (m *Manager) available(b bundle) bool {
	return m.current != nil && b.version.GreaterThan(m.current)
}

func (m *Manager) latest(ctx context.Context) (bundle, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := m.source.latest(ctx)
	switch {
	case err == nil:
		return b, nil
	case ctx.Err() == context.Canceled:
		return b, context.Canceled
	}
	slog.Warn("检查更新失败", "error", err)
	if errors.Is(err, ErrPackage) {
		return b, ErrPackage
	}
	return b, ErrCheck
}

func (m *Manager) Check(ctx context.Context) (Release, error) {
	b, err := m.latest(ctx)
	if err != nil {
		return Release{}, err
	}
	return Release{Version: b.version.String(), Available: m.available(b)}, nil
}

// Install starts to install the version the administrator confirmed, if it
// still is the latest. That goes on whether or not anyone waits for it:
// proxies in front of Mio have less patience than some downloads take.
// Progress tells what becomes of it, and Ready when the server has to restart.
func (m *Manager) Install(ctx context.Context, version string, backup func() error) error {
	if !m.build.CanInstall {
		return ErrDisabled
	}
	if !m.begin(version) {
		return ErrBusy
	}
	b, err := m.latest(ctx)
	if err == nil && (!m.available(b) || b.version.String() != version) {
		err = ErrChanged
	}
	if err != nil {
		m.end(nil)
		return err
	}
	go func() {
		if err := m.install(b, backup); err != nil {
			m.end(err)
			return
		}
		slog.Info("已安装更新，正在重启 Mio", "version", version)
		close(m.ready)
	}()
	return nil
}

// install puts a release in the place of this program. The new one shows that
// it works first. The backup is made last, so that an update that comes to
// nothing leaves the one from before.
func (m *Manager) install(b bundle, backup func() error) error {
	version := b.version.String()
	dir := filepath.Join(filepath.Dir(m.path), ".mio-update")
	program := filepath.Join(dir, filepath.Base(m.path))
	defer os.RemoveAll(dir)
	if err := m.fetch(b, program); err != nil {
		slog.Error("安装更新失败", "version", version, "error", err)
		for _, reason := range []error{ErrPackage, ErrVerify} {
			if errors.Is(err, reason) {
				return reason
			}
		}
		return ErrInstall
	}
	if err := m.verify(program, version); err != nil {
		return err
	}
	if err := backup(); err != nil {
		slog.Error("更新前备份失败", "error", err)
		return ErrBackup
	}
	if err := replace(program, m.path); err != nil {
		slog.Error("无法替换程序文件", "version", version, "error", err)
		if errors.Is(err, ErrRollback) {
			return ErrRollback
		}
		return ErrInstall
	}
	return nil
}

// fetch downloads the program of a release, to a directory of its own next to
// the one it is going to replace.
func (m *Manager) fetch(b bundle, program string) error {
	dir := filepath.Dir(program)
	// An update may have been interrupted.
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	archive, err := m.source.get(ctx, b.archive, maxArchive)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != b.sum {
		return ErrVerify
	}
	content, err := unpack(archive, b.archive, filepath.Base(program))
	if err != nil {
		return err
	}
	out, err := os.OpenFile(program, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, content)
	return errors.Join(err, out.Close())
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
		slog.Error("新程序无法使用现有的数据或启动选项", "version", version, "output", out, "error", err)
		return ErrData
	}
	return nil
}
