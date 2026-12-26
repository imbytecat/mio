package library

import (
	"context"
	"errors"
	"log/slog"
	"weak"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

// Database is a Geo database.
type Database struct {
	Name string
	// URL is where it comes from. That is Default, unless someone chose
	// another address.
	URL, Default string
	Fetched      int64
	Size         int
	// Error is why the last download failed.
	Error string
	// Refreshing: a download is on its way, from there or from Next.
	Refreshing bool
	// Next is the address it moves to as soon as there is a copy from there, ""
	// for none, and NextError why that download failed.
	Next, NextError string
}

func geoRequest(name string, from geo.Addresses) download.Request {
	return download.Request{Kind: download.Geo, For: name, URL: from.URL(name),
		Check: func(body []byte) error { return geo.Check(name, body) }}
}

// databaseRequest is the download of a Geo database from where it comes from
// now.
func (l *Library) databaseRequest(name string) (download.Request, error) {
	from, err := l.store.GeoAddresses()
	return geoRequest(name, from), err
}

// Databases describes all the Geo databases. Mio downloads each when it is
// first needed.
func (l *Library) Databases() ([]Database, error) {
	from, err := l.store.GeoAddresses()
	if err != nil {
		return nil, err
	}
	l.moving.Lock()
	defer l.moving.Unlock()
	out := make([]Database, len(geo.Names))
	for i, name := range geo.Names {
		req := geoRequest(name, from)
		db := Database{Name: name, URL: req.URL, Default: geo.Addresses(nil).URL(name), Refreshing: l.fetcher.Running(req)}
		if sn := l.fetcher.State(req); sn != nil {
			db.Fetched, db.Size, db.Error = sn.Fetched, sn.Size, sn.Error
		}
		if m := l.moves[name]; m != nil {
			if db.Next = m.to.URL(name); m.err != nil {
				db.NextError = m.err.Error()
			} else {
				db.Refreshing = true
			}
		}
		out[i] = db
	}
	return out, nil
}

// move is an address a database is to come from. The one of a move that
// failed stays for whoever wants to know what became of it.
type move struct {
	to  geo.Addresses
	err error
}

// MoveDatabase has a database come from another address, "" being the
// default. The devices of every profile depend on it, so it stays where it is
// until there is a copy from the new address. A slow mirror takes longer than
// some reverse proxies wait: it moves even when ctx ends before that. The
// address it has already takes back a move that is not through.
func (l *Library) MoveDatabase(ctx context.Context, name, url string) error {
	if url == geo.Addresses(nil).URL(name) {
		url = ""
	}
	m := &move{to: geo.Addresses{name: url}}
	l.moving.Lock()
	from, err := l.store.GeoAddresses()
	stays := err == nil && from[name] == url
	if stays {
		delete(l.moves, name)
	} else if err == nil {
		l.moves[name] = m
	}
	l.moving.Unlock()
	if stays || err != nil {
		return err
	}
	done := make(chan error, 1)
	l.fetcher.Go(func(ctx context.Context) { done <- l.move(ctx, name, m) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		// Whoever asked for it gets to know.
		l.moving.Lock()
		defer l.moving.Unlock()
		if l.moves[name] == m {
			delete(l.moves, name)
		}
		return err
	}
}

var errMoved = errors.New("已改用另一个地址")

// move does so, unless someone wants another address before there is a copy.
func (l *Library) move(ctx context.Context, name string, m *move) error {
	req := geoRequest(name, m.to)
	seen := req
	seen.For = ""
	_, err := l.fetcher.Fetch(ctx, seen)
	l.moving.Lock()
	defer l.moving.Unlock()
	if l.moves[name] != m {
		return errMoved
	}
	if err == nil {
		err = l.store.SetGeoAddress(name, m.to[name])
	}
	if err != nil {
		m.err = err
		return err
	}
	delete(l.moves, name)
	slog.Info("已修改 GEO 数据库的地址", "name", name, "origin", logs.Origin(req.URL))
	l.fetcher.Obtain(req, seen, upstream.Forever)
	return nil
}

// RefreshDatabase downloads a Geo database now.
func (l *Library) RefreshDatabase(ctx context.Context, name string) error {
	req, err := l.databaseRequest(name)
	if err == nil {
		_, err = l.fetcher.Fetch(ctx, req)
	}
	return err
}

// EnsureDatabase downloads a Geo database Mio has never had, for as long as ctx
// lasts.
func (l *Library) EnsureDatabase(ctx context.Context, name string) {
	if req, err := l.databaseRequest(name); err == nil {
		l.fetcher.Ensure(ctx, req)
	}
}

// GeoCopy describes Mio's copy of a database, which it downloads if there is
// none yet.
func (l *Library) GeoCopy(ctx context.Context, name string) (*store.Snapshot, error) {
	req, err := l.databaseRequest(name)
	if err != nil {
		return nil, err
	}
	l.fetcher.Ensure(ctx, req)
	sn := l.fetcher.State(req)
	switch {
	case sn != nil && sn.Fetched > 0:
		return sn, nil
	case sn != nil && sn.Error != "":
		return nil, errors.New("下载失败：" + sn.Error)
	}
	return nil, errors.New("尚未下载完成")
}

// GeoHash tells the copies of a database apart; "" without one.
func (l *Library) GeoHash(name string) string {
	req, err := l.databaseRequest(name)
	if err != nil {
		return ""
	}
	return l.hashOf(req)
}

// GeoFile is Mio's copy of a database with what is in it, which can be tens of
// megabytes. Whoever asks for one that is in use shares it.
func (l *Library) GeoFile(name string) (*store.Snapshot, error) {
	req, err := l.databaseRequest(name)
	if err != nil {
		return nil, err
	}
	l.inUse.Lock()
	defer l.inUse.Unlock()
	if sn := l.databases[name].Value(); sn != nil && sn.Hash == l.hashOf(req) {
		return sn, nil
	}
	sn := l.fetcher.Load(req)
	if sn == nil {
		return nil, errNoBody
	}
	l.databases[name] = weak.Make(sn)
	return sn, nil
}

// NoDatabase is the error for a Geo database Mio has no copy of.
type NoDatabase struct {
	Name string
	State
}

func (e NoDatabase) Error() string { return "GEO 数据库" + e.why() }

// openDatabase reads Mio's copy of a Geo database. Without one, it starts to
// download it.
func openDatabase[T any](l *Library, name string, read func([]byte) (T, error)) (T, error) {
	var none T
	req, err := l.databaseRequest(name)
	if err != nil {
		return none, err
	}
	if st, there := l.look(req); !there {
		return none, NoDatabase{name, st}
	}
	v, err := readCopy(l, req, func(body []byte) (T, int, error) {
		v, err := read(body)
		return v, len(body), err
	})
	if err != nil {
		return none, NoDatabase{name, State{}.failed(err)}
	}
	return v, nil
}

// GeoRules are the rules of a category, see profile.Sources.
func (l *Library) GeoRules(kind, code string) ([]rule.Rule, error) {
	return l.geoSources(AtHand).GeoRules(kind, code)
}

// SiteCodes are the names of the GeoSite categories.
func (l *Library) SiteCodes() ([]string, error) {
	db, err := openDatabase(l, "geosite", geo.LoadSite)
	if err != nil {
		return nil, err
	}
	return db.Codes(), nil
}
