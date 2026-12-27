package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// fixture is a GitHub with the files of one release.
type fixture struct {
	// name is that of the archive for this system.
	name      string
	archive   []byte
	checksums string
	// status is what GitHub answers instead, if not 0.
	status int
	// cut has downloads of the archive end too early.
	cut bool
}

func archiveOf(version string) string {
	name := "mio_" + version + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		return name + ".zip"
	}
	return name + ".tar.gz"
}

func newFixture(version string) fixture {
	name := archiveOf(version)
	return fixture{name: name, checksums: fmt.Sprintf("%064d  mio_%s_plan9_mips.tar.gz\n%064d  %s\n", 1, version, 2, name)}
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
	files := "/latest/download/"
	if m.Build().Channel == "nightly" {
		files = "/download/nightly/"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		if name, ok := strings.CutPrefix(r.URL.Path, files); ok {
			// The files themselves are elsewhere.
			http.Redirect(w, r, "/files/"+name, http.StatusFound)
			return
		}
		switch {
		case f.status != 0:
			w.WriteHeader(f.status)
		case r.URL.Path == "/files/checksums.txt" && f.checksums != "":
			fmt.Fprint(w, f.checksums)
		case r.URL.Path == "/files/"+f.name && f.archive != nil:
			if f.cut {
				w.Header().Set("Content-Length", fmt.Sprint(len(f.archive)+1))
			}
			w.Write(f.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	m.source.files = strings.Replace(m.source.files, releases, srv.URL, 1)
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
			if err != nil || m.Build().Channel != tc.channel || got != (Release{tc.latest, tc.available}) {
				t.Fatalf("build %+v, release %+v: %v", m.Build(), got, err)
			}
		})
	}
}

func TestCheckSaysWhatIsWrong(t *testing.T) {
	sum := strings.Repeat("0", 64) + "  "
	for name, tc := range map[string]struct {
		fixture
		want error
	}{
		"no release":     {fixture{}, ErrPackage},
		"other systems":  {fixture{checksums: sum + "mio_6.0.0_plan9_mips.tar.gz\n"}, ErrPackage},
		"other program":  {fixture{checksums: sum + "o" + archiveOf("6.0.0") + "\n"}, ErrPackage},
		"no version":     {fixture{checksums: sum + archiveOf("next") + "\n"}, ErrPackage},
		"no checksum":    {fixture{checksums: archiveOf("6.0.0") + "\n"}, ErrPackage},
		"no end":         {fixture{checksums: strings.Repeat("\n", maxText+1)}, ErrCheck},
		"too many":       {fixture{status: http.StatusTooManyRequests}, ErrCheck},
		"out of service": {fixture{status: http.StatusServiceUnavailable}, ErrCheck},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := tc.manager(t, "5.0.0").Check(t.Context()); err != tc.want {
				t.Fatalf("check: %v, want %v", err, tc.want)
			}
		})
	}
}

// installed has an update installed and waits for what becomes of it.
func installed(t *testing.T, m *Manager, backup func() error) error {
	t.Helper()
	// Whoever asks for it may be gone by the time it is there.
	ctx, cancel := context.WithCancel(t.Context())
	err := m.Install(ctx, "6.0.0", backup)
	cancel()
	if err != nil {
		return err
	}
	for {
		select {
		case <-m.Ready():
			return nil
		case <-t.Context().Done():
			return t.Context().Err()
		case <-time.After(time.Millisecond):
		}
		if p := m.Progress(); p.Installing == "" {
			return p.Failed
		}
	}
}

func TestInstallRefusesUnsupportedBuildsAndStaleChoices(t *testing.T) {
	for _, m := range []*Manager{
		newManager("dev", "mio", false),
		newManager("5.0.0", "mio", true),
		newManager("5.0.0", "custom-name", false),
	} {
		if m.Build().CanInstall || !errors.Is(m.Install(t.Context(), "6.0.0", nil), ErrDisabled) {
			t.Fatalf("install enabled for %+v", m.Build())
		}
	}
	m := newFixture("6.0.0").manager(t, "5.0.0")
	if err := m.Install(t.Context(), "5.0.1", nil); !errors.Is(err, ErrChanged) {
		t.Errorf("stale version: %v", err)
	}
	m = newFixture("5.0.0").manager(t, "5.1.0")
	if err := m.Install(t.Context(), "5.0.0", nil); !errors.Is(err, ErrChanged) {
		t.Errorf("downgrade: %v", err)
	}
	if p := m.Progress(); p != (Progress{}) {
		t.Errorf("left: %+v", p)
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
	for _, file := range [][2]string{{"LICENSE", "for people"}, {"mio", program}} {
		if err := tw.WriteHeader(&tar.Header{Name: file[0], Size: int64(len(file[1])), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(file[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	f := newFixture("6.0.0")
	f.archive = buf.Bytes()
	f.checksums = fmt.Sprintf("%064d  other.zip\n%x  %s\n", 0, sha256.Sum256(f.archive), f.name)
	return f
}

func TestUnpack(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range [][2]string{{"LICENSE", "for people"}, {"mio.exe", "program"}} {
		w, err := zw.Create(file[0])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(w, file[1])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := unpack(buf.Bytes(), "mio_6.0.0_windows_amd64.zip", "mio.exe")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(r); err != nil || string(got) != "program" {
		t.Errorf("zip: %q, %v", got, err)
	}
	for _, archive := range [][]byte{buf.Bytes(), withProgram(t, "6.0.0", 0).archive, nil} {
		for _, name := range []string{"a.zip", "a.tar.gz"} {
			if _, err := unpack(archive, name, "other"); err == nil {
				t.Errorf("%s of %d bytes has another program", name, len(archive))
			}
		}
	}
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
	err := installed(t, m, func() error {
		backups++
		if p := m.Progress(); p != (Progress{Installing: "6.0.0"}) {
			t.Errorf("progress: %+v", p)
		}
		if err := m.Install(t.Context(), "6.0.0", nil); !errors.Is(err, ErrBusy) {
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
	if err := m.Install(t.Context(), "6.0.0", nil); !errors.Is(err, ErrBusy) {
		t.Errorf("second install before restart: %v", err)
	}
}

func TestFailedInstallPreservesProgram(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    error
		backups int
	}{
		{"gone", ErrPackage, 0},
		{"interrupted", ErrInstall, 0},
		{"oversized", ErrInstall, 0},
		{"no program", ErrInstall, 0},
		{"bad checksum", ErrVerify, 0},
		{"wrong executable version", ErrVerify, 0},
		{"database refused", ErrData, 0},
		{"backup failed", ErrBackup, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := withProgram(t, "6.0.0", 0)
			switch tc.name {
			case "gone":
				f.archive = nil
			case "interrupted":
				f.cut = true
			case "oversized":
				f.archive = make([]byte, maxArchive+1)
			case "no program":
				f.archive = []byte("not an archive")
				f.checksums = fmt.Sprintf("%x  %s\n", sha256.Sum256(f.archive), f.name)
			case "bad checksum":
				f.archive[0] ^= 1
			case "wrong executable version":
				f = withProgram(t, "5.0.0", 0)
			case "database refused":
				f = withProgram(t, "6.0.0", 1)
			}
			m := f.manager(t, "5.0.0")
			// What an update before that was interrupted left.
			left := filepath.Join(filepath.Dir(m.path), ".mio-update")
			if err := errors.Join(os.Mkdir(left, 0o700), os.WriteFile(filepath.Join(left, "mio"), nil, 0o700)); err != nil {
				t.Fatal(err)
			}
			count := 0
			err := installed(t, m, func() error {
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
			if p := m.Progress(); p != (Progress{Failed: tc.want}) {
				t.Errorf("progress: %+v", p)
			}
			if !m.begin("6.0.0") || m.Progress().Failed != nil {
				t.Error("cannot retry the update")
			}
		})
	}
}
