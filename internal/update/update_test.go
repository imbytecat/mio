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
	"path/filepath"
	"runtime"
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
	if strings.Contains(version, "SNAPSHOT-") {
		r.TagName, r.Prerelease = "prerelease", true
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
	if m.Build().Channel == "prerelease" {
		endpoint = base + "tags/prerelease"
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
		{"5.0.0-SNAPSHOT-fffffff", "5.0.0-SNAPSHOT-0000001", "prerelease", true},
		{"5.0.0-SNAPSHOT-fffffff", "5.0.0-SNAPSHOT-fffffff", "prerelease", false},
		{"5.1.0-SNAPSHOT-a123456", "5.0.0-SNAPSHOT-b123456", "prerelease", false},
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
	f := newFixture("5.0.0-SNAPSHOT-a123456")
	f.release.Assets = append(f.release.Assets, newFixture("5.0.0-SNAPSHOT-b123456").release.Assets[0])
	if _, err := f.manager(t, "5.0.0-SNAPSHOT-c123456").Check(t.Context()); !errors.Is(err, ErrPackage) {
		t.Fatalf("mixed rolling builds: %v", err)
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

func withProgram(t *testing.T, version string) fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test program is a shell script")
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	program := "#!/bin/sh\n[ \"$1\" = -version ] || exit 1\necho 'Mio " + version + "'\n"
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

func TestInstallAndSignal(t *testing.T) {
	m := withProgram(t, "6.0.0").manager(t, "5.0.0")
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := withProgram(t, "6.0.0")
			switch tc.name {
			case "interrupted":
				f.archive = nil
			case "oversized":
				f.release.Assets[0].Size = new(2)
			case "bad checksum":
				f.archive[0] ^= 1
			case "wrong executable version":
				f = withProgram(t, "5.0.0")
			}
			m := f.manager(t, "5.0.0")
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
