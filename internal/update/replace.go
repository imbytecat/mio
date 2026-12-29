package update

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// trial is the directory next to a program where another is tried before it
// takes the place of that.
const trial = ".mio-update"

// Renew has a program that is being tried put a copy of itself in its place.
// Mio 7.4.0 and before open the file for writing as soon as the program ended,
// to have it on the disk. That fails for as long as Linux has something left of
// the process, unless it is a file that never ran.
func Renew() {
	path, err := os.Executable()
	if err != nil || filepath.Base(filepath.Dir(path)) != trial || runtime.GOOS == "windows" {
		return
	}
	if copied := path + ".copy"; duplicate(path, copied) == nil {
		os.Rename(copied, path)
	}
}

// replace puts a program in the place of another, which stays next to it as
// .old. Whenever the computer goes down, one of the two is there in full.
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
	if err := flush(program); err != nil {
		return err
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

// flush has what was written to a file, or which files a directory has, reach
// the disk. On Windows, it takes a file that is open for writing.
func flush(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
