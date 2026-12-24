package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-github/v93/github"
)

// Serve the GitHub endpoints locally. Detection, checksum validation,
// extraction and replacement use the same libraries as a production install.
type fixture struct {
	release  github.RepositoryRelease
	archive  []byte
	checksum string
}

func newFixture(version string) fixture {
	name := "mio_" + version + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".zip"
	} else {
		name += ".tar.gz"
	}
	r := github.RepositoryRelease{
		TagName: "v" + version,
		Assets: []*github.ReleaseAsset{
			{ID: new(int64(1)), Name: new(name), Size: new(1024)},
			{ID: new(int64(2)), Name: new("checksums.txt"), Size: new(120)},
		},
	}
	if strings.Contains(version, "-nightly.") {
		r.TagName, r.Prerelease = "nightly", true
	}
	return fixture{release: r}
}

func (f fixture) manager(t *testing.T, current string) *Manager {
	t.Helper()
	name := "mio"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := newManager(current, path, false)
	const base = "/api/v3/repos/imbytecat/mio/releases/"
	endpoint := base + "latest"
	if m.Build().Channel == "nightly" {
		endpoint = base + "tags/nightly"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		switch r.URL.Path {
		case endpoint:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(f.release)
		case base + "assets/1":
			if len(f.archive) == 0 {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Write(f.archive)
		case base + "assets/2":
			fmt.Fprint(w, f.checksum)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	client, err := github.NewClient(github.WithEnterpriseURLs(srv.URL, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	m.source.api = client.Repositories
	return m
}

func TestCheckChannels(t *testing.T) {
	for _, tc := range []struct {
		current, latest, channel string
		available                bool
	}{
		{"5.0.0", "5.0.1", "stable", true},
		{"5.0.0", "5.0.0", "stable", false},
		{"5.1.0", "5.0.0", "stable", false},
		{"dev", "5.0.0", "development", false},
		{"5.0.1-nightly.20261224090000", "5.0.1-nightly.20261224120000", "nightly", true},
		{"5.0.1-nightly.20261224090000", "5.0.1-nightly.20261224090000", "nightly", false},
		{"5.0.1-nightly.20261224090000", "5.0.1-nightly.20261223120000", "nightly", false},
		{"5.0.1-nightly.20261224090000", "6.0.1-nightly.20261225090000", "nightly", true},
		{"6.0.0-rc.1", "6.0.0", "prerelease", true},
		{"6.0.0-rc.1", "5.0.0", "prerelease", false},
	} {
		t.Run(tc.current+" to "+tc.latest, func(t *testing.T) {
			m := newFixture(tc.latest).manager(t, tc.current)
			got, err := m.Check(t.Context())
			if err != nil || m.Build().Channel != tc.channel || got.Version != tc.latest || got.AssetID != 1 || got.Available != tc.available {
				t.Fatalf("build %+v, release %+v: %v", m.Build(), got, err)
			}
		})
	}
}

func TestCheckRejectsIncompleteReleases(t *testing.T) {
	for name, modify := range map[string]func(*github.RepositoryRelease){
		"draft":             func(r *github.RepositoryRelease) { r.Draft = true },
		"wrong channel":     func(r *github.RepositoryRelease) { r.Prerelease = true },
		"invalid tag":       func(r *github.RepositoryRelease) { r.TagName = "mio-6.0.0" },
		"wrong version":     func(r *github.RepositoryRelease) { r.TagName = "v6.0.1" },
		"missing checksums": func(r *github.RepositoryRelease) { r.Assets = r.Assets[:1] },
		"oversized":         func(r *github.RepositoryRelease) { r.Assets[0].Size = new(65 << 20) },
		"wrong platform":    func(r *github.RepositoryRelease) { r.Assets[0].Name = new("mio_6.0.0_other_other.zip") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture("6.0.0")
			modify(&f.release)
			if _, err := f.manager(t, "5.0.0").Check(t.Context()); !errors.Is(err, ErrPackage) {
				t.Fatalf("check: %v", err)
			}
		})
	}
	f := newFixture("5.0.1-nightly.20261225090000")
	f.release.Assets = append(f.release.Assets, newFixture("5.0.1-nightly.20261226090000").release.Assets[0])
	if _, err := f.manager(t, "5.0.1-nightly.20261224090000").Check(t.Context()); !errors.Is(err, ErrPackage) {
		t.Fatalf("mixed nightly builds: %v", err)
	}
}

func TestInstallRefusesUnsupportedBuildsAndStaleChoices(t *testing.T) {
	for _, m := range []*Manager{
		newManager("dev", "mio", false),
		newManager("5.0.0", "mio", true),
		newManager("5.0.0", "custom-name", false),
	} {
		if m.Build().CanInstall || !errors.Is(m.Install(t.Context(), "6.0.0", 1, nil), ErrDisabled) {
			t.Fatalf("install enabled for %+v", m.Build())
		}
	}
	m := newFixture("6.0.0").manager(t, "5.0.0")
	if err := m.Install(t.Context(), "5.0.1", 1, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("stale version: %v", err)
	}
	if err := m.Install(t.Context(), "6.0.0", 2, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("stale asset: %v", err)
	}
	m = newFixture("5.0.0").manager(t, "5.1.0")
	if err := m.Install(t.Context(), "5.0.0", 1, nil); !errors.Is(err, ErrChanged) {
		t.Errorf("downgrade: %v", err)
	}
}

// withProgram releases a program that notes the arguments of -check in the
// directory of the one it replaces, and exits with the given status.
func withProgram(t *testing.T, version string, check int) fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test program is a shell script")
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	program := fmt.Sprintf(`#!/bin/sh
case "$1" in
-version) echo 'Mio %s' ;;
-check) printf '%%s\n' "$@" > "$(dirname "$0")/../checked"; echo refused >&2; exit %d ;;
*) exit 1 ;;
esac
`, version, check)
	if err := tw.WriteHeader(&tar.Header{Name: "mio", Size: int64(len(program)), Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(program)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	f := newFixture("6.0.0")
	f.archive = buf.Bytes()
	f.release.Assets[0].Size = new(len(f.archive))
	f.checksum = fmt.Sprintf("%x  %s\n", sha256.Sum256(f.archive), f.release.Assets[0].GetName())
	return f
}

// names are the files next to the program.
func names(t *testing.T, m *Manager) []string {
	t.Helper()
	files, err := os.ReadDir(filepath.Dir(m.path))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, f.Name())
	}
	return out
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	program, path := filepath.Join(dir, "next"), filepath.Join(dir, "mio")
	for i, want := range []string{"one", "two", "three"} {
		if err := os.WriteFile(program, []byte(want), 0o755); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := os.Rename(program, path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		before, _ := os.ReadFile(path)
		if err := replace(program, path); err != nil {
			t.Fatal(err)
		}
		now, _ := os.ReadFile(path)
		old, _ := os.ReadFile(path + ".old")
		if string(now) != want || !bytes.Equal(old, before) {
			t.Errorf("%q in place of %q", now, old)
		}
	}
	// Without a program to put there, everything stays.
	if err := replace(program, path); err == nil {
		t.Error("replaced by nothing")
	}
	if now, _ := os.ReadFile(path); string(now) != "three" {
		t.Errorf("then %q", now)
	}
	if err := duplicate(path, program); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(program); err != nil || info.Mode().Perm()&0o100 == 0 && runtime.GOOS != "windows" {
		t.Errorf("a copy that does not run: %v %v", info, err)
	}
}

func TestInstallAndSignal(t *testing.T) {
	m := withProgram(t, "6.0.0", 0).manager(t, "5.0.0")
	m.args = []string{"-data", "my data"}
	backups := 0
	err := m.Install(t.Context(), "6.0.0", 1, func() error {
		backups++
		if err := m.Install(t.Context(), "6.0.0", 1, nil); !errors.Is(err, ErrBusy) {
			t.Errorf("concurrent install: %v", err)
		}
		return nil
	})
	if err != nil || backups != 1 {
		t.Fatalf("install: %v (%d backups)", err, backups)
	}
	select {
	case <-m.Ready():
	default:
		t.Fatal("restart was not requested")
	}
	if old, err := os.ReadFile(m.path + ".old"); err != nil || string(old) != "original" {
		t.Fatalf("old program: %q, %v", old, err)
	}
	if out, err := exec.Command(m.path, "-version").Output(); err != nil || string(out) != "Mio 6.0.0\n" {
		t.Errorf("installed: %q, %v", out, err)
	}
	if args, err := os.ReadFile(filepath.Join(filepath.Dir(m.path), "checked")); err != nil || string(args) != "-check\n-data\nmy data\n" {
		t.Errorf("checked with %q, %v", args, err)
	}
	if got := names(t, m); !slices.Equal(got, []string{"checked", "mio", "mio.old"}) {
		t.Errorf("left: %v", got)
	}
	if err := m.Install(t.Context(), "6.0.0", 1, nil); !errors.Is(err, ErrBusy) {
		t.Errorf("second install before restart: %v", err)
	}
}

func TestFailedInstallPreservesProgram(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    error
		backups int
	}{
		{"interrupted", ErrInstall, 0},
		{"oversized", ErrInstall, 0},
		{"bad checksum", ErrVerify, 0},
		{"backup failed", ErrBackup, 1},
		{"wrong executable version", ErrVerify, 1},
		{"database refused", ErrData, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := withProgram(t, "6.0.0", 0)
			switch tc.name {
			case "interrupted":
				f.archive = nil
			case "oversized":
				f.release.Assets[0].Size = new(2)
			case "bad checksum":
				f.archive[0] ^= 1
			case "wrong executable version":
				f = withProgram(t, "5.0.0", 0)
			case "database refused":
				f = withProgram(t, "6.0.0", 1)
			}
			m := f.manager(t, "5.0.0")
			// What an update before that was interrupted left.
			if err := prepare(filepath.Join(filepath.Dir(m.path), ".mio-update", "mio")); err != nil {
				t.Fatal(err)
			}
			count := 0
			err := m.Install(t.Context(), "6.0.0", 1, func() error {
				count++
				if tc.want == ErrBackup {
					return errors.New("disk full")
				}
				return nil
			})
			if !errors.Is(err, tc.want) || count != tc.backups {
				t.Fatalf("install: %v (%d backups), want %v (%d backups)", err, count, tc.want, tc.backups)
			}
			if got, err := os.ReadFile(m.path); err != nil || string(got) != "original" {
				t.Fatalf("original program was lost: %q, %v", got, err)
			}
			if left := names(t, m); !slices.Equal(slices.DeleteFunc(left, func(s string) bool { return s == "checked" }), []string{"mio"}) {
				t.Errorf("left: %v", left)
			}
			select {
			case <-m.Ready():
				t.Fatal("restart requested after failure")
			default:
			}
			if m.installing.Load() {
				t.Fatal("cannot retry update")
			}
		})
	}
}
