package update

import (
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// Restart goes on as the program that was installed, once the server and the
// database are closed. On Unix the PID stays, so that service managers keep
// supervising the same process.
func (m *Manager) Restart() error {
	if err := restart(m.path); err != nil {
		slog.Error("无法启动更新后的程序，正在恢复原版本", "error", err)
		if err := os.Rename(m.path+".old", m.path); err != nil {
			return ErrRollback
		}
		return restart(m.path)
	}
	return nil
}

func restart(path string) error {
	if runtime.GOOS != "windows" {
		return syscall.Exec(path, os.Args, os.Environ())
	}
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
