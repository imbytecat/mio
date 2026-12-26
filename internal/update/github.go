package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/Masterminds/semver/v3"
)

const (
	releases = "https://api.github.com/repos/imbytecat/mio/releases"
	// nightlyTag moves with every push to main (.github/workflows/ci.yaml).
	nightlyTag = "nightly"

	// What is read into memory at most.
	maxText    = 1 << 20
	maxArchive = 64 << 20
)

// github reads the releases of Mio, as anyone can.
type github struct {
	url     string
	nightly bool
}

// asset is a file of a release.
type asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// bundle is what a release has for this system: an archive with the program,
// and the checksums of all archives.
type bundle struct {
	version            *semver.Version
	archive, checksums asset
}

// latest finds the release to update to. It has an address of its own: the
// nightly can be far down in the list of all.
func (g github) latest(ctx context.Context) (bundle, error) {
	path := "/latest"
	if g.nightly {
		path = "/tags/" + nightlyTag
	}
	text, err := g.get(ctx, path, "application/vnd.github+json", maxText)
	if err != nil {
		return bundle{}, err
	}
	var r struct {
		Tag        string  `json:"tag_name"`
		Draft      bool    `json:"draft"`
		Prerelease bool    `json:"prerelease"`
		Assets     []asset `json:"assets"`
	}
	if err := json.Unmarshal(text, &r); err != nil {
		return bundle{}, err
	}
	version := strings.TrimPrefix(r.Tag, "v")
	if g.nightly {
		// While one is published, the archives of two may be there.
		version = ""
		for _, a := range r.Assets {
			if name, ok := strings.CutPrefix(a.Name, "mio_"); ok {
				v, _, _ := strings.Cut(name, "_")
				if version != "" && v != version {
					return bundle{}, fmt.Errorf("%w：同时有 %s 和 %s", ErrPackage, version, v)
				}
				version = v
			}
		}
	}
	v, err := semver.StrictNewVersion(version)
	if err != nil || r.Draft || r.Prerelease != g.nightly || isNightly(v) != g.nightly || !g.nightly && v.Prerelease() != "" {
		return bundle{}, fmt.Errorf("%w：版本 %q", ErrPackage, version)
	}
	name := "mio_" + version + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".zip"
	} else {
		name += ".tar.gz"
	}
	b := bundle{version: v}
	for _, a := range r.Assets {
		switch a.Name {
		case name:
			b.archive = a
		case "checksums.txt":
			b.checksums = a
		}
	}
	if !b.archive.within(maxArchive) || !b.checksums.within(maxText) {
		return bundle{}, fmt.Errorf("%w：%s", ErrPackage, name)
	}
	return b, nil
}

func (a asset) within(limit int64) bool { return a.ID > 0 && a.Size > 0 && a.Size <= limit }

func (g github) download(ctx context.Context, a asset) ([]byte, error) {
	return g.get(ctx, "/assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream", a.Size)
}

func (g github) get(ctx context.Context, path, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.url+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 %s", resp.Status)
	}
	return io.ReadAll(http.MaxBytesReader(nil, resp.Body, limit))
}

// listed reports whether a list of checksums, with "<sha256>  <name>" on each
// line, has that of a file.
func listed(checksums, file []byte, name string) bool {
	return slices.Contains(strings.Split(string(checksums), "\n"), fmt.Sprintf("%x  %s", sha256.Sum256(file), name))
}

// unpack finds the program among the files of an archive.
func unpack(archive []byte, name, program string) (io.Reader, error) {
	if strings.HasSuffix(name, ".zip") {
		files, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		return files.Open(program)
	}
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	files := tar.NewReader(unzipped)
	for {
		file, err := files.Next()
		if err != nil {
			return nil, err
		}
		if file.Name == program {
			return files, nil
		}
	}
}
