package update

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// replace puts a program that is on the disk in the place of another, which
// stays next to it as .old. Whenever the computer goes down, one of the two is
// there in full.
func replace(program, path string) error {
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
	return flush(filepath.Dir(path))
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

// flush has which files a directory has reach the disk.
func flush(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
