package main

import (
	"database/sql"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/imbytecat/mio/internal/store"
)

func TestOption(t *testing.T) {
	read := func(args ...string) string {
		t.Helper()
		flags := flag.NewFlagSet("mio", flag.ContinueOnError)
		level := option(flags, "log-level", "info", "")
		if err := flags.Parse(args); err != nil {
			t.Fatal(err)
		}
		return *level
	}
	if got := read(); got != "info" {
		t.Errorf("%q without any", got)
	}
	t.Setenv("MIO_LOG_LEVEL", "")
	if got := read(); got != "info" {
		t.Errorf("%q with an empty variable", got)
	}
	t.Setenv("MIO_LOG_LEVEL", "debug")
	if got := read(); got != "debug" {
		t.Errorf("%q with a variable", got)
	}
	if got := read("-log-level=warn"); got != "warn" {
		t.Errorf("%q with both", got)
	}
}

func TestBackup(t *testing.T) {
	dir, to := t.TempDir(), filepath.Join(t.TempDir(), "mio.sqlite")
	if err := backup([]string{"-data", dir, to}); err == nil {
		t.Error("there is nothing to back up")
	}
	running, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	if _, err := running.CreateProfile("家里", "mode: rule\n", ""); err != nil {
		t.Fatal(err)
	}
	if err := backup([]string{"-data", dir, to}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(to); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("others can read it: %v, %v", info, err)
	}
	f, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if counts, err := running.Restore(t.Context(), f); err != nil || counts.Profiles != 1 {
		t.Errorf("%+v, %v", counts, err)
	}
}

// A Mio of any version tries the next one before it installs that: it asks for
// the version, and whether the program can go on with the database. Then it may
// write to the file, which has to be one that never ran.
func TestTriedByUpdater(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a program that runs cannot be replaced")
	}
	samples, err := filepath.Glob("../../internal/store/testdata/format-*/database.sql")
	if err != nil || len(samples) == 0 {
		t.Fatal("no database to try it with", err)
	}
	oldest, err := os.ReadFile(slices.Min(samples))
	if err != nil {
		t.Fatal(err)
	}
	data, dir := t.TempDir(), t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(data, "mio.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(oldest)); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "mio")
	build := exec.Command("go", "build", "-ldflags=-X main.version=9.9.9", "-o", program, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	try := func() (before, after os.FileInfo) {
		t.Helper()
		before, err := os.Stat(program)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(program, "-version").CombinedOutput(); err != nil || string(out) != "Mio 9.9.9\n" {
			t.Errorf("-version: %q, %v", out, err)
		}
		if out, err := exec.Command(program, "-check", "-data", data).CombinedOutput(); err != nil {
			t.Errorf("-check: %q, %v", out, err)
		}
		after, err = os.Stat(program)
		if err != nil {
			t.Fatal(err)
		}
		return before, after
	}
	if before, after := try(); !os.SameFile(before, after) {
		t.Error("an installed program is not to change")
	}
	installed, trial := program, filepath.Join(dir, ".mio-update")
	program = filepath.Join(trial, "mio")
	if err := os.Mkdir(trial, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(installed, program); err != nil {
		t.Fatal(err)
	}
	before, after := try()
	if os.SameFile(before, after) || after.Size() != before.Size() || after.Mode() != before.Mode() {
		t.Errorf("%v %d, then %v %d", before.Mode(), before.Size(), after.Mode(), after.Size())
	}
	if files, err := os.ReadDir(trial); err != nil || len(files) != 1 {
		t.Errorf("left: %v, %v", files, err)
	}
	if out, err := exec.Command(program, "-version").Output(); err != nil || string(out) != "Mio 9.9.9\n" {
		t.Errorf("the copy: %q, %v", out, err)
	}
}
