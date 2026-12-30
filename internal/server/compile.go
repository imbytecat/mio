package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"sync"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/stencil"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/templates"
)

// The file of a config is written once, until the library has something else for
// it. Whoever wants to know goes by that file: the devices, publishing and the
// preview.

// geoBase stands in files for the address a device downloads Geo databases
// from, which has its token. It has everything in it that can make an address
// need quotes, so wherever it is in a file, any address can take its place.
var geoBase = "https://[" + rand.Text() + "]:0/geo"

// fileFor is the file for the device that gets it at an address.
func fileFor(file *stencil.Text, address string) *stencil.Filled {
	return file.Fill(address + "/geo")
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

// format is what a file is written in.
type format struct {
	name            string
	mime, extension string
	write           func(*library.Supply) ([]byte, error)
}

// asConfig is what clients with Mihomo read, and asLinks what nearly all others
// do: the links of the nodes, in Base64.
var (
	asConfig = &format{"mihomo", "text/yaml", ".yaml", func(supply *library.Supply) ([]byte, error) {
		src := supply.Sources
		src.GeoBase = geoBase
		return supply.Place().Write(src)
	}}
	asLinks = &format{"links", "text/plain", "", func(supply *library.Supply) ([]byte, error) {
		nodes := supply.Place().ForDevices()
		if len(nodes) == 0 {
			return nil, errors.New("没有可用的节点")
		}
		var links []byte
		for _, n := range nodes {
			if link, ok := node.Link(n); ok {
				links = append(append(links, link...), '\n')
			}
		}
		if len(links) == 0 {
			return nil, errNoLinks
		}
		return base64.StdEncoding.AppendEncode(nil, links), nil
	}}
)

var errNoLinks = errors.New("节点仅支持使用 Mihomo 内核的客户端")

// written is the file of a config, with gaps where it says geoBase. It goes by
// what there is right now, as others who ask for the same may not have the time
// to wait.
func (s *Server) written(lib *library.Library, c *profile.Config, as *format) (*stencil.Text, error) {
	version := func() string { return lib.Fingerprint(c) }
	return cache.Get(s.files, as.name+" "+c.Sum, version, func() (*stencil.Text, int, error) {
		s.writing <- struct{}{}
		defer func() { <-s.writing }()
		supply := lib.Supply(library.AtHand, c)
		if err := supply.Err(); err != nil {
			return nil, 0, err
		}
		text, err := as.write(supply)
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
func (s *Server) deliver(ctx context.Context, c *profile.Config, as *format) (*stencil.Text, error) {
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	s.library.Ensure(ctx, c)
	return s.written(s.library, c, as)
}

// around is the config others get nodes in.
var around = sync.OnceValue(func() *profile.Config {
	t, _ := templates.Find("minimal")
	c, err := profile.Parse([]byte(t.Body))
	if err != nil {
		panic(err) // it is ours
	}
	return c
})

// shared is the config of a share. It has nothing else of the owner in it than
// the nodes, and none of those that are not for others.
func shared(sources []store.SharedSource) *profile.Config {
	return around().With(mapSlice(sources, func(from store.SharedSource) profile.ProxyProvider {
		return profile.ProxyProvider{Key: from.ID, Name: from.ID, Type: "http", URL: source.Ref(from.ID), Without: from.Without, Optional: true,
			Processing: node.Processing{ExcludeType: node.Personal}}
	}))
}

// Compile shows the file devices would get for a text.
func (s *Server) Compile(ctx context.Context, req *v1.CompileRequest) (*v1.CompileResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	file, err := s.deliver(ctx, c, asConfig)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	filled := fileFor(file, link(ctx, devicePath("<令牌>")))
	text, err := io.ReadAll(filled.Plain())
	return &v1.CompileResponse{Text: string(text), Bytes: int64(filled.Length), Gzip: int64(filled.Compressed)}, err
}
