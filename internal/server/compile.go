package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/stencil"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
)

// What devices get for a config is written once for each client, until the
// library has something else for it. Whoever wants to know goes by that file:
// the devices, publishing, the preview, and what the panel says is wrong.

// file is a config as a client reads it.
type file struct {
	// text has gaps where it says geoBase.
	text  *stencil.Text
	notes []target.Note
}

// geoBase stands in files for the address a device downloads Geo databases
// from, which has its token. It has everything in it that can make an address
// need quotes, so wherever it is in a file, any address can take its place.
var geoBase = "https://[" + rand.Text() + "]:0/geo"

// at is the text for the device with a token, which reaches Mio at an origin.
func (f *file) at(origin, token string) *stencil.Filled {
	return f.text.Fill(origin + "/sub/" + token + "/geo")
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

// unplanned is the error for a config there can be no file of, whatever the
// client.
type unplanned struct{ error }

// file writes a config for a target, or returns what was written before. A Geo
// database that turns out to be missing it waits for, for as long as ctx lasts.
func (s *Server) file(ctx context.Context, t *target.Target, c *profile.Config) (*file, error) {
	f, err := s.written(t, c)
	for range geo.Names {
		missing, ok := errors.AsType[library.NoDatabase](err)
		if !ok || !missing.Underway() || ctx.Err() != nil {
			break
		}
		s.library.EnsureDatabase(ctx, missing.Name)
		f, err = s.written(t, c)
	}
	return f, err
}

// written goes by what there is right now, as others who ask for the same may
// not have the time to wait.
func (s *Server) written(t *target.Target, c *profile.Config) (*file, error) {
	version := func() string { return s.library.Fingerprint(c) }
	return cache.Get(s.files, t.ID+" "+c.Sum, version, func() (*file, int, error) {
		s.writing <- struct{}{}
		defer func() { <-s.writing }()
		supply := s.library.Supply(library.AtHand, c)
		if err := supply.Err(); err != nil {
			return nil, 0, unplanned{err}
		}
		src := supply.Sources
		src.GeoBase = geoBase
		plan, err := c.Place(supply.Nodes).Plan(src)
		if err != nil {
			return nil, 0, unplanned{err}
		}
		text, notes, err := t.Render(plan)
		if err != nil {
			return nil, 0, err
		}
		f := &file{stencil.New(text, geoBase), notes}
		return f, f.text.Size(), nil
	})
}

// patience is how long someone waits for what Mio has never downloaded.
const patience = 30 * time.Second

// patiently returns a context to wait with. Others may wait for the same after
// the one who asked first has left.
func (s *Server) patiently(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), s.patience)
}

// deliver returns the file of a config for a target, after waiting for what
// Mio has never downloaded.
func (s *Server) deliver(ctx context.Context, t *target.Target, c *profile.Config) (*file, error) {
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	s.library.Ensure(ctx, c)
	return s.file(ctx, t, c)
}

var noteKinds = map[string]v1.NoteKind{
	target.Lost:    v1.NoteKind_NOTE_KIND_LOST,
	target.Changed: v1.NoteKind_NOTE_KIND_CHANGED,
}

func noteMessage(n target.Note) *v1.Note {
	return &v1.Note{Kind: noteKinds[n.Kind], Path: pathMessage(n.Path), Message: n.Message}
}

// Compile shows the file devices would get for a text.
func (s *Server) Compile(ctx context.Context, req *v1.CompileRequest) (*v1.CompileResponse, error) {
	t, err := targetFor(req.Target)
	if err != nil {
		return nil, err
	}
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	f, err := s.deliver(ctx, t, c)
	if missing, ok := errors.AsType[library.NoDatabase](err); ok && missing.Underway() {
		return nil, err
	}
	if err != nil {
		return nil, badRequest(err.Error())
	}
	origin, _ := ctx.Value(originKey{}).(string)
	filled := f.at(origin, "<令牌>")
	text, err := io.ReadAll(filled.Plain())
	return &v1.CompileResponse{Text: string(text), Bytes: int64(filled.Length), Gzip: int64(filled.Compressed), Notes: mapSlice(f.notes, noteMessage)}, err
}

// targetFor finds the target a request is about.
func targetFor(id string) (*target.Target, error) {
	t, ok := target.Lookup(id)
	if !ok {
		return nil, badRequest("不支持客户端「" + id + "」")
	}
	return t, nil
}

var settingKinds = map[string]v1.SettingKind{
	target.Switch: v1.SettingKind_SETTING_KIND_SWITCH,
	target.Choice: v1.SettingKind_SETTING_KIND_CHOICE,
	target.Text:   v1.SettingKind_SETTING_KIND_TEXT,
	target.Number: v1.SettingKind_SETTING_KIND_NUMBER,
	target.List:   v1.SettingKind_SETTING_KIND_LIST,
}

func settingMessage(set target.Setting) *v1.Setting {
	return &v1.Setting{
		Path: set.Path, Label: set.Label, Hint: set.Hint, Kind: settingKinds[set.Kind], Default: set.Default,
		Options: mapSlice(set.Options, func(o target.Option) *v1.SettingOption {
			return &v1.SettingOption{Value: o.Value, Label: o.Label}
		}),
		Also: set.Also, AnyCase: set.AnyCase, Groups: set.Groups,
	}
}

func (s *Server) ListTargets(context.Context, *v1.ListTargetsRequest) (*v1.ListTargetsResponse, error) {
	return &v1.ListTargetsResponse{Targets: mapSlice(target.All, func(t *target.Target) *v1.Target {
		return &v1.Target{
			Id: t.ID, Name: t.Name, Clients: t.Clients, Requires: t.Requires,
			Link: t.Link, Code: t.Code, Command: t.Command, Extension: t.Ext,
			Settings: mapSlice(t.Settings, func(g target.SettingGroup) *v1.SettingGroup {
				return &v1.SettingGroup{Title: g.Title, Settings: mapSlice(g.Settings, settingMessage)}
			}),
			GroupSettings: mapSlice(t.GroupSettings, settingMessage),
		}
	})}, nil
}
