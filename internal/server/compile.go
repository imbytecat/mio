package server

import (
	"context"
	"crypto/rand"
	"io"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/stencil"
	"github.com/imbytecat/mio/internal/store"
)

// The file of a config is written once, until the library has something else for
// it. Whoever wants to know goes by that file: the devices, publishing and the
// preview.

// geoBase stands in files for the address a device downloads Geo databases
// from, which has its token. It has everything in it that can make an address
// need quotes, so wherever it is in a file, any address can take its place.
var geoBase = "https://[" + rand.Text() + "]:0/geo"

// fileFor is the file for the device with a token, which reaches Mio at an
// origin.
func fileFor(file *stencil.Text, origin, token string) *stencil.Filled {
	return file.Fill(origin + "/sub/" + token + "/geo")
}

// published reads the version of a profile that devices get. They ask for the
// same one again and again.
func (s *Server) published(p *store.ProfileInfo) (*profile.Config, error) {
	return cache.Get(s.files, "config "+p.Published.Hash, cache.Fixed, func() (*profile.Config, int, error) {
		v, err := s.store.Version(p.ID, p.Published.Number)
		if err != nil {
			return nil, 0, err
		}
		c, err := profile.Parse([]byte(v.Body))
		return c, parsedSize * len(v.Body), err
	})
}

// parsedSize is about how many times the memory of its text a config takes.
const parsedSize = 12

// written is the file of a config, with gaps where it says geoBase. It goes by
// what there is right now, as others who ask for the same may not have the time
// to wait.
func (s *Server) written(c *profile.Config) (*stencil.Text, error) {
	version := func() string { return s.library.Fingerprint(c) }
	return cache.Get(s.files, "file "+c.Sum, version, func() (*stencil.Text, int, error) {
		s.writing <- struct{}{}
		defer func() { <-s.writing }()
		supply := s.library.Supply(library.AtHand, c)
		if err := supply.Err(); err != nil {
			return nil, 0, err
		}
		src := supply.Sources
		src.GeoBase = geoBase
		text, err := c.Place(supply.Nodes).Write(src)
		if err != nil {
			return nil, 0, err
		}
		file := stencil.New(text, geoBase)
		return file, file.Size(), nil
	})
}

// patience is how long someone waits for what Mio has never downloaded.
const patience = 30 * time.Second

// patiently returns a context to wait with. Others may wait for the same after
// the one who asked first has left.
func (s *Server) patiently(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), s.patience)
}

// deliver returns the file of a config, after waiting for what Mio has never
// downloaded.
func (s *Server) deliver(ctx context.Context, c *profile.Config) (*stencil.Text, error) {
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	s.library.Ensure(ctx, c)
	return s.written(c)
}

// Compile shows the file devices would get for a text.
func (s *Server) Compile(ctx context.Context, req *v1.CompileRequest) (*v1.CompileResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	file, err := s.deliver(ctx, c)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	origin, _ := ctx.Value(originKey{}).(string)
	filled := fileFor(file, origin, "<令牌>")
	text, err := io.ReadAll(filled.Plain())
	return &v1.CompileResponse{Text: string(text), Bytes: int64(filled.Length), Gzip: int64(filled.Compressed)}, err
}
