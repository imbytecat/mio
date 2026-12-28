package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// nonroot is who owns the data directory of a container if nobody else does,
// called that in the image.
const nonroot = 65532

// stepDown gives up the rights of root in a container, which Mio is started
// with only for the data directory: one of the host may belong to anyone, and
// to root when Docker had to create it. Mio goes on as its owner, so that
// people get along with the files on the host.
func stepDown(dir string) error {
	if os.Getenv("MIO_CONTAINER") != "1" || os.Getuid() != 0 {
		return nil
	}
	uid, gid, err := ownerOf(dir)
	if err != nil {
		return err
	}
	if uid == 0 {
		if !rootOfHost() {
			return nil
		}
		uid, gid = nonroot, nonroot
		os.MkdirAll(dir, 0o755)
		if os.Chown(dir, uid, gid) != nil {
			// Such as a network share, where everything is root's.
			return nil
		}
	}
	// Nothing else that someone keeps there.
	files, _ := filepath.Glob(filepath.Join(dir, "mio*.sqlite*"))
	for _, file := range files {
		os.Lchown(file, uid, gid)
	}
	if err := errors.Join(syscall.Setgroups(nil), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return fmt.Errorf("无法以数据目录的所有者运行，请在 compose.yaml 中设置 user: \"%d:%d\"：%w", uid, gid, err)
	}
	return nil
}

// ownerOf is who a directory belongs to, or the one it is to be made in.
func ownerOf(dir string) (uid, gid int, err error) {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ownerOf(filepath.Dir(dir))
	} else if err != nil {
		return 0, 0, err
	}
	owner := info.Sys().(*syscall.Stat_t)
	return int(owner.Uid), int(owner.Gid), nil
}

// rootOfHost tells whether root in the container is root outside too. With
// rootless Docker or Podman it is the user who started it, and may stay.
func rootOfHost() bool {
	ids, err := os.ReadFile("/proc/self/uid_map")
	return err != nil || strings.Join(strings.Fields(string(ids)), " ") == "0 0 4294967295"
}
