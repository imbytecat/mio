package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/script"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/upstream"
)

// Status says what Mio has of the content of an entry.
type Status int

const (
	// Local content is written in Mio.
	Local Status = iota
	// Current content is what the last download got.
	Current
	// Stale content is from before the last download failed.
	Stale
	// Pending content is downloaded for the first time.
	Pending
	// Failed content was never there.
	Failed
	// Missing content has no entry.
	Missing
	// Off is the content of an entry that is switched off.
	Off
)

// State describes the content of an entry.
type State struct {
	Status Status
	// Error is why the last download failed, or why there is nothing.
	Error string
	// Fetched is when the copy was downloaded, Changed when one last had
	// something else in it.
	Fetched, Changed int64
	// Refreshing says that it is being downloaded again.
	Refreshing bool
	// Format names what the content was written for.
	Format string
	// Info is the traffic and expiry a subscription reports, as it does.
	Info string
	// Title is what a subscription calls itself, see upstream.Fetcher.Title.
	Title string
	// Count is how many nodes or rules there are, Total how many nodes there
	// were before some were left out, Skipped how many entries are none. News
	// that is left out was no node either.
	Count, Total, Skipped int
	// Script is how the script of a source did, nil without one.
	Script *Script
}

// Script is what whoever writes a script needs to know of it.
type Script struct {
	// Console has what it wrote there, and Variables are the names of those it
	// asked for.
	Console   string
	Variables []string
	// Error is what is wrong with it, nil when it does what it is for.
	Error *script.Error
}

func (st State) failed(err error) State {
	st.Status, st.Error = Failed, err.Error()
	return st
}

// Underway reports whether there will be something new soon.
func (st State) Underway() bool { return st.Status == Pending || st.Refreshing }

func missing(err error) State { return State{Status: Missing, Error: err.Error()} }

// why completes the name of an entry there is nothing of.
func (st State) why() string {
	switch st.Status {
	case Pending:
		return "正在下载，请稍后重试"
	case Failed:
		return "下载失败：" + st.Error
	}
	return st.Error
}

// seenFor is how long someone who looks at an address before they save it sees
// the same.
const seenFor = 5 * time.Minute

// look describes Mio's copy of a download, which starts when there is none,
// and reports whether there is one.
func (l *Library) look(req download.Request) (State, bool) {
	age := upstream.Forever
	if req.For == "" {
		age = seenFor
	}
	running := l.fetcher.Prefetch(req, age) || l.fetcher.Running(req)
	sn := l.fetcher.State(req)
	switch {
	case sn != nil:
	case running:
		return State{Status: Pending}, false
	default:
		return State{}.failed(errors.New("地址无效")), false
	}
	st := State{Status: Current, Fetched: sn.Fetched, Changed: sn.Changed, Error: sn.Error, Info: sn.Info, Title: l.fetcher.Title(req), Refreshing: running}
	switch {
	case sn.Fetched == 0:
		// It stays that way for all to see while it is tried again.
		st.Status = Failed
	case sn.Error != "":
		st.Status = Stale
	}
	return st, sn.Fetched > 0
}

// first reads the first of some downloads that has something, and describes it.
// Otherwise it says why there is nothing.
func first[T any](l *Library, from []download.Request, read func(req download.Request) (T, error)) (State, T, bool) {
	var none T
	st, there := l.look(from[0])
	if there {
		v, err := read(from[0])
		if err == nil {
			return st, v, true
		}
		st = st.failed(err)
	}
	if len(from) == 1 {
		return st, none, false
	}
	// This one has to do for as long as there is nothing better.
	old, v, there := first(l, from[1:], read)
	if !there {
		return st, none, false
	}
	old.Refreshing = old.Refreshing || st.Underway()
	old.Error = cmp.Or(st.Error, old.Error)
	return old, v, true
}

// Nodes are those of a source and what its processing does to each; nil when
// they are not known. The entries that are no nodes come apart. Of one that is
// switched off, they are those there would be.
func (l *Library) Nodes(src *Source) (st State, outcomes []node.Outcome, skipped []node.Skipped) {
	if req, remote := l.Sources.own(src); remote {
		st, outcomes, skipped = l.nodes(context.Background(), src.Spec, req)
	} else {
		st, outcomes, skipped = l.nodes(context.Background(), src.Spec)
	}
	if src.Spec.Disabled {
		// What went wrong with it does not matter for now.
		st.Status, st.Error = Off, ""
	}
	return st, outcomes, skipped
}

// PreviewNodes are those a spec gives that is not saved yet, for the source
// with an ID or, without, for a new one. A script stops when ctx ends, as
// another one may be waiting by then: what comes out is of no use.
func (l *Library) PreviewNodes(ctx context.Context, id string, spec source.Spec) (State, []node.Outcome, []node.Skipped) {
	return l.nodes(ctx, spec, l.Sources.shows(id, spec)...)
}

// nodes reads them from the first download that has any, or from the spec itself
// without one.
func (l *Library) nodes(ctx context.Context, spec source.Spec, from ...download.Request) (State, []node.Outcome, []node.Skipped) {
	var st State
	var list node.Result
	if len(from) > 0 {
		var ran *Script
		found, r, there := first(l, from, func(req download.Request) (source.Reading, error) {
			r, err := l.readNodes(ctx, req, spec)
			// What counts is how a script does with what there is now.
			if spec.Script != "" && ran == nil {
				ran = &Script{Console: r.Script.Console, Variables: r.Script.Variables}
				errors.As(err, &ran.Error)
			}
			return r, err
		})
		if st, st.Script = found, ran; !there {
			return st, nil, nil
		}
		list, st.Format = r.Result, r.Format.Label()
	} else {
		var err error
		if list, err = spec.Local(); err != nil {
			return st.failed(err), nil, nil
		}
	}
	outcomes, err := spec.Apply(list.Nodes)
	if err != nil && outcomes == nil {
		return st.failed(err), nil, nil
	}
	st.Count, st.Skipped = len(node.Kept(outcomes)), len(list.Skipped)
	for _, o := range outcomes {
		if o.Dropped == "" || !node.IsNotice(o.Name) {
			st.Total++
		}
	}
	if err != nil && st.Error == "" {
		st.Error = err.Error()
	}
	return st, outcomes, list.Skipped
}

// Rules are those of a rule set; nil when they are not known.
func (l *Library) Rules(set *RuleSet) (State, *ruleset.Set) {
	req, remote := l.RuleSets.own(set)
	if !remote {
		return l.rules(set.Spec)
	}
	return l.rules(set.Spec, req)
}

// PreviewRules are those a spec gives that is not saved yet, for the rule set
// with an ID or, without, for a new one.
func (l *Library) PreviewRules(id string, spec ruleset.Spec) (State, *ruleset.Set) {
	return l.rules(spec, l.RuleSets.shows(id, spec)...)
}

// rules reads them as nodes does.
func (l *Library) rules(spec ruleset.Spec, from ...download.Request) (State, *ruleset.Set) {
	var st State
	var set *ruleset.Set
	if len(from) > 0 {
		var there bool
		if st, set, there = first(l, from, l.readRules); !there {
			return st, nil
		}
	} else {
		set = l.written(spec)
	}
	st.Count, st.Skipped, st.Format = len(set.Rules), len(set.Skipped), set.Format
	return st, set
}

var errNoBody = errors.New("下载的内容已丢失，请重新更新")

// hashOf tells the copies of a download apart; "" without one.
func (l *Library) hashOf(req download.Request) string {
	if sn := l.fetcher.State(req); sn != nil {
		return sn.Hash
	}
	return ""
}

// readCopy returns what a copy says to whoever reads it that way. read also tells
// how much memory that takes. A copy it cannot make sense of is not read again,
// unless that is because a script was stopped on its way.
func readCopy[T any](l *Library, req download.Request, way string, read func(body []byte) (T, int, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	r, err := cache.Get(l.read, req.Key(), func() string { return l.hashOf(req) + way }, func() (result, int, error) {
		defer l.fetcher.Alone()()
		full := l.fetcher.Load(req)
		if full == nil {
			return result{}, 0, errNoBody
		}
		v, size, err := read(full.Body)
		if script.Unfinished(err) {
			return result{value: v}, 0, err
		}
		return result{v, err}, size, nil
	})
	if err != nil {
		return r.value, err
	}
	return r.value, r.err
}

func (l *Library) readNodes(ctx context.Context, req download.Request, spec source.Spec) (source.Reading, error) {
	way := ""
	if spec.Script != "" {
		way = fmt.Sprintf(" %x", sha256.Sum256(fmt.Appendf(nil, "%q %q", spec.Script, spec.Env())))
	}
	r, err := readCopy(l, req, way, func(body []byte) (source.Reading, int, error) {
		r, err := spec.Read(ctx, body)
		// The text of an entry has an address and a password in it, which
		// nobody needs to see to know which one it is.
		r.Skipped = r.Refused()
		for i := range r.Skipped {
			r.Skipped[i].Text = r.Skipped[i].Name
		}
		return r, r.Size() + len(r.Script.Console), err
	})
	if script.Abandoned(err) && ctx.Err() == nil {
		// Someone else had it read for both, and did not wait for it.
		return l.readNodes(ctx, req, spec)
	}
	return r, err
}

func (l *Library) readRules(req download.Request) (*ruleset.Set, error) {
	return readCopy(l, req, "", func(body []byte) (*ruleset.Set, int, error) {
		set, err := ruleset.Read(body)
		if err != nil {
			return nil, 0, err
		}
		return set, set.Size(), nil
	})
}

// written reads a list written by hand.
func (l *Library) written(spec ruleset.Spec) *ruleset.Set {
	sum := sha256.Sum256([]byte(spec.Text))
	set, _ := cache.Get(l.read, hex.EncodeToString(sum[:]), cache.Fixed, func() (*ruleset.Set, int, error) {
		set := spec.Local()
		return set, set.Size(), nil
	})
	return set
}
