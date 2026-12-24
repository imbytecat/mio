package update

import (
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/creativeprojects/go-selfupdate"
	"github.com/google/go-github/v93/github"
)

const (
	owner = "imbytecat"
	repo  = "mio"
	// nightlyTag moves with every push to main (.github/workflows/ci.yaml).
	nightlyTag = "nightly"
)

// Query the two release endpoints directly. The nightly tag can fall off
// the first page of releases, and is not itself a semantic version.
type githubSource struct {
	api     *github.RepositoriesService
	nightly bool
}

func (s githubSource) ListReleases(ctx context.Context, _ selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	var r *github.RepositoryRelease
	var err error
	if s.nightly {
		r, _, err = s.api.GetReleaseByTag(ctx, owner, repo, nightlyTag)
	} else {
		r, _, err = s.api.GetLatestRelease(ctx, owner, repo)
	}
	if err != nil {
		return nil, err
	}
	if r.Draft || r.Prerelease != s.nightly {
		return nil, selfupdate.ErrInvalidRelease
	}
	if s.nightly {
		if r.TagName != nightlyTag {
			return nil, selfupdate.ErrInvalidRelease
		}
		// During publication both the old and new archives may be listed.
		// Wait for a consistent set instead of guessing which one is live.
		r.TagName = ""
		for _, a := range r.Assets {
			name, ok := strings.CutPrefix(a.GetName(), "mio_")
			if !ok {
				continue
			}
			v, _, ok := strings.Cut(name, "_")
			if !ok || (r.TagName != "" && v != r.TagName) {
				return nil, selfupdate.ErrInvalidRelease
			}
			r.TagName = v
		}
	}
	v, err := semver.StrictNewVersion(strings.TrimPrefix(r.TagName, "v"))
	if err != nil || isNightly(v) != s.nightly || (!s.nightly && v.Prerelease() != "") {
		return nil, selfupdate.ErrInvalidRelease
	}
	for _, a := range r.Assets {
		if a.GetName() == "checksums.txt" && (a.GetSize() <= 0 || a.GetSize() > 1<<20) {
			return nil, selfupdate.ErrIncorrectChecksumFile
		}
	}
	return []selfupdate.SourceRelease{selfupdate.NewGitHubRelease(r)}, nil
}

func (s githubSource) DownloadReleaseAsset(ctx context.Context, r *selfupdate.Release, id int64) (io.ReadCloser, error) {
	body, _, err := s.api.DownloadReleaseAsset(ctx, owner, repo, id, http.DefaultClient)
	if err != nil {
		return nil, err
	}
	// go-selfupdate reads the whole archive and checksum list into memory.
	limit := int64(1 << 20)
	if id == r.AssetID {
		limit = int64(r.AssetByteSize)
	}
	return http.MaxBytesReader(nil, body, limit), nil
}
