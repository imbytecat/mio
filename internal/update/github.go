package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strings"

	"github.com/Masterminds/semver/v3"
)

const (
	releases = "https://github.com/imbytecat/mio/releases"

	// What is read into memory at most.
	maxText    = 1 << 20
	maxArchive = 64 << 20
)

// github has the files of a release of Mio. The API of GitHub would tell more,
// but only 60 times an hour to everyone behind an address, such as the one of
// a proxy.
type github struct {
	// files is the address they are below.
	files string
}

// bundle is what a release has for this system: an archive with the program,
// and the SHA-256 of that.
type bundle struct {
	version      *semver.Version
	archive, sum string
}

// archives finds the one for this system in the checksums of a release.
var archives = regexp.MustCompile(`(?m)^([0-9a-f]{64})  (mio_(\S+)_` + runtime.GOOS + `_` + runtime.GOARCH + `\.(?:tar\.gz|zip))$`)

// latest finds the release to update to.
func (g github) latest(ctx context.Context) (bundle, error) {
	checksums, err := g.get(ctx, "checksums.txt", maxText)
	if err != nil {
		return bundle{}, err
	}
	found := archives.FindSubmatch(checksums)
	if found == nil {
		return bundle{}, fmt.Errorf("%w：没有 %s/%s 的安装包", ErrPackage, runtime.GOOS, runtime.GOARCH)
	}
	v, err := semver.StrictNewVersion(string(found[3]))
	if err != nil {
		return bundle{}, fmt.Errorf("%w：版本“%s”", ErrPackage, found[3])
	}
	return bundle{version: v, archive: string(found[2]), sum: string(found[1])}, nil
}

func (g github) get(ctx context.Context, name string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.files+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return io.ReadAll(http.MaxBytesReader(nil, resp.Body, limit))
	case http.StatusNotFound:
		// The next nightly may be taking the place of this one.
		return nil, fmt.Errorf("%w：没有 %s", ErrPackage, name)
	}
	return nil, fmt.Errorf("GitHub 返回 %s", resp.Status)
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
