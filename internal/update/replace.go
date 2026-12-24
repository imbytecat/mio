package update

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// replace puts a program in the place of another, which stays next to it as
// .old. Whenever the computer goes down, one of the two is there in full.
func replace(program, path string) error {
	if err := flush(program, os.O_RDWR); err != nil {
		return err
	}
	old := path + ".old"
	os.Remove(old)
	if runtime.GOOS == "windows" {
		// A program that runs can move there, but nothing can replace it.
		if err := os.Rename(path, old); err != nil {
			return err
		}
		if err := os.Rename(program, path); err != nil {
			if os.Rename(old, path) != nil {
				return ErrRollback
			}
			return err
		}
		return nil
	}
	// Some file systems have no links, and some systems only let owners make
	// them.
	if os.Link(path, old) != nil {
		if err := duplicate(path, old); err != nil {
			return err
		}
	}
	if err := os.Rename(program, path); err != nil {
		return err
	}
	return flush(filepath.Dir(path), os.O_RDONLY)
}

func duplicate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(to)
	}
	return err
}

// flush has what was written to a file, or which files a directory has, reach
// the disk.
func flush(path string, flag int) error {
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
