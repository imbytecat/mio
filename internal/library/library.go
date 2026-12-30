// Package library is what all profiles share: the sources of nodes, the rule
// sets and the Geo databases. It has Mio's copies of what comes from
// elsewhere, reads each of them once, and keeps them current whether or not a
// profile uses them yet. Changes to an entry reach the devices of every
// profile that refers to it at once.
//
// An entry has one copy of its own. When it is changed to come from somewhere
// else, it keeps what it has until something comes from there.
package library

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
	"weak"

	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/script"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

type (
	Source  = store.Entry[source.Spec]
	RuleSet = store.Entry[ruleset.Spec]
)

type Library struct {
	Sources  Shelf[source.Spec]
	RuleSets Shelf[ruleset.Spec]
	*shared
}

// shared is what a library has in common with the plans for it.
type shared struct {
	store   *store.Store
	fetcher *upstream.Fetcher
	// read has what the content of the library says. Editing a profile looks
	// at it several times a second.
	read *cache.Cache

	// databases are the files of Geo databases that are in use, see GeoFile.
	inUse     sync.Mutex
	databases map[string]weak.Pointer[store.Snapshot]
	// moves are the addresses databases are to come from, by their name.
	moving sync.Mutex
	moves  map[string]*move
}

// maxRead is how much memory the library takes to remember what its content
// says. There is room for close to a million rules.
const maxRead = 128 << 20

func New(st *store.Store, f *upstream.Fetcher) *Library {
	return &Library{shelf(store.Sources[source.Spec](st), f, source.Ref), shelf(store.RuleSets[ruleset.Spec](st), f, ruleset.Ref),
		&shared{store: st, fetcher: f, read: cache.New(maxRead), databases: map[string]weak.Pointer[store.Snapshot]{}, moves: map[string]*move{}}}
}

// Plan is the library for someone who wants to see what would come of more
// entries: those it gets are nowhere else.
func (l *Library) Plan() *Library {
	return &Library{l.Sources.plan(), l.RuleSets.plan(), l.shared}
}

// Shelf has the entries of one kind.
type Shelf[T spec[T]] struct {
	store.Shelf[T]
	fetcher *upstream.Fetcher
	// ref is the address of an entry.
	ref func(id string) string
	// adding keeps two entries from getting the same key.
	adding *sync.Mutex
	// planned are the entries of a plan, by their ID, and keys those they have;
	// nil for the library.
	planned map[string]*store.Entry[T]
	keys    map[string]bool
}

func shelf[T spec[T]](kept store.Shelf[T], f *upstream.Fetcher, ref func(id string) string) Shelf[T] {
	return Shelf[T]{Shelf: kept, fetcher: f, ref: ref, adding: new(sync.Mutex)}
}

func (s Shelf[T]) plan() Shelf[T] {
	s.planned, s.keys = map[string]*store.Entry[T]{}, map[string]bool{}
	return s
}

// has reports whether an entry has a key, be it a planned one.
func (s Shelf[T]) has(key string) bool { return s.keys[key] || s.Has(key) }

// spec describes an entry.
type spec[T any] interface {
	// Keyed is the spec with a key, and that. When it has none, it gets one that
	// is not taken: the wanted one, or one that is made up.
	Keyed(taken func(key string) bool, wanted string) (T, string)
	// Validate says what keeps it from being one.
	Validate() error
	// Download is how its content comes; ok is false when that is written in
	// Mio.
	Download() (req download.Request, ok bool)
	// Check fails for a download that has nothing for it, with a download.Junk
	// when that is not up to the spec.
	Check(body []byte) error
	// MaxAge is how long a download stays current.
	MaxAge() time.Duration
}

// Invalid is the error for a spec there can be no entry of.
type Invalid struct{ Err error }

func (e Invalid) Error() string { return e.Err.Error() }
func (e Invalid) Unwrap() error { return e.Err }

// Add adds an entry. Without a key it gets one, the wanted one if it can be.
func (s Shelf[T]) Add(spec T, wanted string) (*store.Entry[T], error) {
	s.adding.Lock()
	defer s.adding.Unlock()
	spec, key := spec.Keyed(s.has, wanted)
	// Without an entry there is no download to wait for.
	return s.save(context.Background(), "", spec, func() (*store.Entry[T], error) {
		if s.planned == nil {
			return s.Shelf.Add(spec)
		}
		e := &store.Entry[T]{ID: rand.Text(), Spec: spec}
		s.planned[e.ID], s.keys[key] = e, true
		return e, nil
	})
}

// Update changes an entry, unless someone else did since rev. Without a key it
// keeps the one it has. With another one, the drafts that call it by the one
// before call it by that. It may have to download what the new spec is for
// before.
func (s Shelf[T]) Update(ctx context.Context, id string, rev int64, spec T) (*store.Entry[T], error) {
	old, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	_, was := old.Spec.Keyed(free, "")
	spec, key := spec.Keyed(free, was)
	var follow store.Follow
	if now, ok := any(spec).(source.Spec); ok {
		follow.Names = now.Renames(any(old.Spec).(source.Spec))
	}
	if key != was {
		follow.Draft = func(draft []byte) []byte {
			// One that cannot be read goes on with the key it has.
			out, _ := profile.Rekey(draft, s.ref(id), was, key)
			return out
		}
	}
	return s.save(ctx, id, spec, func() (*store.Entry[T], error) { return s.Shelf.Update(id, rev, spec, follow) })
}

// free is for the key an entry has: nothing else has it.
func free(string) bool { return false }

// Try gives the spec that Update would save, or Add without an ID. It fails where
// that would, and saves nothing.
func (s Shelf[T]) Try(ctx context.Context, id string, rev int64, spec T) (T, error) {
	was, taken := "", s.has
	if id != "" {
		old, err := s.Get(id)
		if err != nil {
			return spec, err
		}
		_, was = old.Spec.Keyed(free, "")
		taken = free
	}
	spec, _ = spec.Keyed(taken, was)
	if err := s.check(ctx, id, spec); err != nil {
		return spec, err
	}
	return spec, s.Shelf.Try(id, rev, spec)
}

func (s Shelf[T]) check(ctx context.Context, id string, spec T) error {
	if err := spec.Validate(); err != nil {
		return Invalid{err}
	}
	if err := s.fits(ctx, id, spec); err != nil {
		return Invalid{err}
	}
	return nil
}

func (s Shelf[T]) save(ctx context.Context, id string, spec T, write func() (*store.Entry[T], error)) (*store.Entry[T], error) {
	if err := s.check(ctx, id, spec); err != nil {
		return nil, err
	}
	e, err := write()
	if err != nil {
		return nil, err
	}
	if req, remote := s.own(e); remote && s.planned == nil {
		// What there was to see while someone wrote the spec will do.
		seen, _ := e.Spec.Download()
		s.fetcher.Obtain(req, seen, e.Spec.MaxAge())
	}
	return e, nil
}

// Delete removes an entry no profile uses.
func (s Shelf[T]) Delete(id string) error { return s.Shelf.Delete(id, profile.Uses) }

// fits fails for a spec that is known to give nothing: the devices of every
// profile with the entry would get no more updates.
func (s Shelf[T]) fits(ctx context.Context, id string, spec T) error {
	from := s.shows(id, spec)
	req, _ := spec.Download()
	if req.Script != "" {
		if err := script.Check(req.Script); err != nil {
			return err
		}
	}
	if req.Off || len(from) == 0 {
		return nil
	}
	now := s.fetcher.Load(from[0])
	if now == nil && from[0].Draft() {
		// Whoever writes a script gets to know what is wrong with it.
		var err error
		if now, err = s.fetcher.Fetch(ctx, from[0]); err != nil && !errors.As(err, new(*download.Junk)) {
			return err
		}
	}
	if len(from) > 1 {
		// An entry whose copy will do goes on as before, whatever there is now.
		var err error
		if old := s.fetcher.Load(from[1]); old != nil {
			if err = spec.Check(old.Body); err == nil {
				return nil
			}
		}
		if now == nil {
			if now, _ = s.fetcher.Fetch(ctx, from[0]); now == nil {
				return err
			}
		}
	}
	if now == nil {
		return nil
	}
	err := spec.Check(now.Body)
	if len(from) == 1 && from[0].For == "" && errors.As(err, new(*download.Junk)) {
		// It has nothing to lose. There may be more some other time.
		return nil
	}
	return err
}

// own is the download of an entry, which is only worth something when there is
// something for the entry in it. A planned one has what anyone gets who looks at
// the address, which will do for the entry when it is added.
func (s Shelf[T]) own(e *store.Entry[T]) (download.Request, bool) {
	req, remote := e.Spec.Download()
	if req.Check = e.Spec.Check; s.planned[e.ID] == nil {
		req.For = e.ID
	}
	return req, remote
}

// shows are the downloads to see from what a spec gives that is not saved yet,
// the better one first; none when that is written in Mio. An entry has a copy
// of what comes from the same place, unless the last download brought nothing,
// or nothing for the entry as it is: that takes one for the spec itself. Until
// there is one, devices have the copy, wherever it is from. A script that is
// saved runs for its entry only.
func (s Shelf[T]) shows(id string, spec T) []download.Request {
	req, remote := spec.Download()
	if !remote {
		return nil
	}
	// Someone wants to see it, switched off or not.
	req.Off = false
	if id != "" {
		own := req
		own.For = id
		switch sn := s.fetcher.State(own); {
		case req.Draft() && s.asks(id, req):
			return []download.Request{own}
		case sn == nil || sn.Fetched == 0:
		case sn.Way == req.Way() && sn.Error == "":
			return []download.Request{own}
		case sn.Way == req.Way() || s.asks(id, req):
			return []download.Request{req, own}
		}
	}
	return []download.Request{req}
}

// asks reports whether an entry, as it is saved, asks for a download.
func (s Shelf[T]) asks(id string, req download.Request) bool {
	e, err := s.Get(id)
	if err != nil {
		return false
	}
	saved, remote := e.Spec.Download()
	return remote && saved.Way() == req.Way()
}

// Refresh downloads an entry now, unless it is switched off. How that went is
// in its state.
func (s Shelf[T]) Refresh(ctx context.Context, e *store.Entry[T]) {
	if req, remote := s.own(e); remote && !req.Off {
		s.fetcher.Fetch(ctx, req)
	}
}

// What a config says of providers is completed by why there is nothing.
var (
	errSlot          = errors.New("未选择来源") // see source.Slot
	errInlineSource  = errors.New("直接定义在配置中，请先移至节点库")
	errInlineSet     = errors.New("直接定义在配置中，请先移至规则库")
	errUnknownSource = errors.New("不在节点库中，可能已被删除")
	errUnknownSet    = errors.New("不在规则库中，可能已被删除")
)

// SourceOf finds the source a proxy-provider stands for.
func (l *Library) SourceOf(p profile.ProxyProvider) (*Source, error) {
	if p.Slot() {
		return nil, errSlot
	}
	id, ok := p.Library()
	if !ok {
		return nil, errInlineSource
	}
	src, err := saved(l, l.Sources, p.URL, id)
	if errors.Is(err, store.ErrNotFound) {
		err = errUnknownSource
	}
	return src, err
}

// ruleSetOf finds the rule set a rule-provider stands for.
func (l *Library) ruleSetOf(p profile.RuleProvider) (*RuleSet, error) {
	id, ok := p.Library()
	if !ok {
		return nil, errInlineSet
	}
	set, err := saved(l, l.RuleSets, p.URL, id)
	if errors.Is(err, store.ErrNotFound) {
		err = errUnknownSet
	}
	return set, err
}

// saved returns the entry a provider refers to. It is read once for as long as
// it stays the same: a list written by hand can be long, and every device asks
// for it.
func saved[T spec[T]](l *Library, shelf Shelf[T], ref, id string) (*store.Entry[T], error) {
	if e := shelf.planned[id]; e != nil {
		return e, nil
	}
	rev := func() string {
		rev, _ := shelf.Rev(id)
		return fmt.Sprint(rev)
	}
	return cache.Get(l.read, ref, rev, func() (*store.Entry[T], int, error) {
		e, err := shelf.Get(id)
		if err != nil {
			return nil, 0, err
		}
		return e, e.Size, nil
	})
}

// Import downloads a config to make a profile of, which the library does not
// keep. outside keeps that out of private networks.
func (l *Library) Import(ctx context.Context, url string, outside bool) ([]byte, error) {
	return l.fetcher.Get(ctx, url, outside)
}

// Users names what uses each entry, by its ID: the profiles, in the draft or in
// the version devices get, and the shares.
func (l *Library) Users() (map[string]store.InUse, error) {
	list, err := l.store.Profiles()
	if err != nil {
		return nil, err
	}
	shares, err := l.store.Devices("")
	if err != nil {
		return nil, err
	}
	out := map[string]store.InUse{}
	for _, p := range list {
		published := 0
		if p.Published != nil {
			published = p.Published.Number
		}
		version := func() string { return fmt.Sprint(p.DraftRev, published) }
		uses, err := cache.Get(l.read, "uses "+p.ID, version, func() ([]string, int, error) {
			full, err := l.store.Profile(p.ID)
			if err != nil {
				return nil, 0, err
			}
			uses := append(profile.Uses([]byte(full.Draft)), profile.Uses([]byte(full.PublishedBody))...)
			slices.Sort(uses)
			return slices.Compact(uses), 0, nil
		})
		if err != nil {
			return nil, err
		}
		for _, id := range uses {
			by := out[id]
			by.Profiles = append(by.Profiles, p.Name)
			out[id] = by
		}
	}
	for _, d := range shares {
		for _, shared := range d.Sources {
			by := out[shared.ID]
			by.Shares = append(by.Shares, d.Name)
			out[shared.ID] = by
		}
	}
	return out, nil
}
