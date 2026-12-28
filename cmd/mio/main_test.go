package main

import (
	"flag"
	"os"
	"path/filepath"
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
