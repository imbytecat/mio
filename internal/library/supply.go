package library

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
)

// Supply is what the library has of everything a config uses. Whoever looks at
// a config, publishes it or gets it on a device goes by the same.
type Supply struct {
	profile.Sources
	// Providers and RuleSets tell how each is, by its key in the config.
	Providers, RuleSets map[string]State
	// Nodes are those of the providers, after what the config does to them.
	// Those they do without are node.Off. Those of a provider that is not there
	// are not known.
	Nodes map[string][]node.Node
	// Origins are what these nodes are in the library, in the same order.
	Origins map[string][]Origin

	config *profile.Config
	// off names the providers whose source is switched off.
	off []string
	// databases tell how the Geo databases are that devices need for it.
	databases map[string]State
	// given are the nodes of the providers as the library has them.
	given map[string][]node.Node
}

// Origin is what a node is in the library.
type Origin struct {
	Name string
	// At is its place in the source.
	At int
	// Dropped says why devices do without it, see node.Outcome. The source of it
	// can also be switched off as a whole.
	Dropped string
	// InLibrary says that the library keeps it back, from all configs.
	InLibrary bool
}

// AtHand is for whoever goes by what there is right now. It is a context that
// is over.
var AtHand, _ = context.WithDeadline(context.Background(), time.Time{})

// Supply collects what a config uses, after waiting for what the library has
// never had, for as long as ctx lasts. That starts to download in any case.
func (l *Library) Supply(ctx context.Context, c *profile.Config) *Supply {
	var wg sync.WaitGroup
	wg.Go(func() { l.Ensure(ctx, c) })
	needs := c.Needs()
	for _, need := range needs {
		wg.Go(func() { l.ensureDatabase(ctx, need.Database) })
	}
	wg.Wait()
	out := &Supply{Sources: l.geoSources(ctx), Providers: map[string]State{}, RuleSets: map[string]State{},
		Nodes: map[string][]node.Node{}, Origins: map[string][]Origin{}, given: map[string][]node.Node{}, databases: map[string]State{}}
	from, _ := l.store.GeoAddresses()
	for _, need := range needs {
		out.databases[need.Database], _ = l.look(geoRequest(need.Database, from))
	}
	// The library has names for what the config only has keys for.
	names, setNames := map[string]string{}, map[string]string{}
	for _, p := range c.ProxyProviders {
		src, err := l.SourceOf(p)
		if err != nil {
			out.Providers[p.Key] = missing(err)
			continue
		}
		names[p.URL] = src.Spec.Name
		st, outcomes, _ := l.Nodes(src)
		if outcomes != nil {
			out.given[p.Key] = node.Kept(outcomes)
			// The config reports what cannot be done with them.
			processed, _ := node.Process(node.Given(outcomes, p.Without...), p.Processing)
			out.Nodes[p.Key] = node.Given(processed)
			for _, o := range processed {
				from := outcomes[o.Index]
				out.Origins[p.Key] = append(out.Origins[p.Key], Origin{o.Name, from.Index, cmp.Or(from.Dropped, o.Dropped), st.Status == Off || from.Dropped != ""})
			}
			st.Total, st.Count = len(out.given[p.Key]), len(node.Kept(processed))
		}
		if st.Status == Off || p.Optional && outcomes == nil {
			out.off = append(out.off, p.Key)
		}
		out.Providers[p.Key] = st
	}
	sets := map[string]*ruleset.Set{}
	for _, p := range c.RuleProviders {
		if set, err := l.ruleSetOf(p); err != nil {
			out.RuleSets[p.Key] = missing(err)
		} else {
			out.RuleSets[p.Key], sets[p.Key] = l.Rules(set)
			setNames[p.URL] = set.Spec.Name
		}
	}
	out.config = c.Named(names, setNames)
	out.RuleSet = func(p profile.RuleProvider) (*ruleset.Set, error) {
		if set := sets[p.Key]; set != nil {
			return set, nil
		}
		return nil, errors.New(out.RuleSets[p.Key].why())
	}
	return out
}

// Place puts the nodes where devices find them.
func (s *Supply) Place() *profile.Placed { return s.config.Place(s.Nodes, s.off...) }

// Compare tells what a config does to each node of a provider.
func (s *Supply) Compare(key string) []node.Outcome {
	if p := s.config.ProxyProvider(key); p != nil && s.given[key] != nil {
		out, _ := node.Process(s.given[key], p.Processing)
		return out
	}
	return nil
}

// Err says what is not there that no file can be written without. Of providers
// that are optional, any will do.
func (s *Supply) Err() error {
	var lacks error
	some := false
	for _, p := range s.config.ProxyProviders {
		switch st := s.Providers[p.Key]; {
		case st.Status == Off || p.Disabled:
		case s.Nodes[p.Key] != nil:
			some = some || st.Count > 0
		case lacks == nil || !p.Optional:
			lacks = fmt.Errorf("来源“%s”%s", p.Name, st.why())
			if !p.Optional {
				return lacks
			}
		}
	}
	if lacks != nil && !some {
		return lacks
	}
	for _, p := range s.config.RuleProviders {
		if _, err := s.RuleSet(p); err != nil {
			return fmt.Errorf("规则集“%s”%w", p.Name, err)
		}
	}
	return nil
}

// Check reports what a config refers to and the library does not have. What is
// still on its way is of the level pending says, or not mentioned for "". A
// Geo database that is not there is of a level of its own: it is no fault of
// the config, and devices may have an older one.
func (s *Supply) Check(pending, database string) []profile.Diagnostic {
	var out []profile.Diagnostic
	add := func(st State, whose string, line int, path ...any) {
		d := profile.Diagnostic{Level: "error", Path: path, Line: line, Message: whose + st.why()}
		switch st.Status {
		case Missing:
			d.Code = profile.MissingSource
		case Failed:
			d.Code = profile.Unavailable
		case Pending:
			if d.Level, d.Code = pending, profile.Unavailable; pending == "" {
				return
			}
		default:
			return
		}
		out = append(out, d)
	}
	// The config itself reports those that name no entry. One that is switched
	// off can do without a download, but it cannot be on something that is gone.
	for _, p := range s.config.ProxyProviders {
		if _, ok := p.Library(); ok && (!p.Disabled || s.Providers[p.Key].Status == Missing) {
			add(s.Providers[p.Key], "来源“"+p.Name+"”", p.Line, "proxy-providers", p.Key)
		}
	}
	for _, p := range s.config.RuleProviders {
		if _, ok := p.Library(); ok {
			add(s.RuleSets[p.Key], "规则集“"+p.Name+"”", p.Line, "rule-providers", p.Key)
		}
	}
	for _, need := range s.config.Needs() {
		st := s.databases[need.Database]
		if st.Status == Failed || st.Status == Pending && pending != "" {
			out = append(out, profile.Diagnostic{Code: profile.Unavailable, Level: database, Path: need.Path, Line: need.Line,
				Message: "GEO 数据库 " + need.Database + " " + st.why() + "。缺少该数据库的设备无法加载配置"})
		}
	}
	return out
}

// downloadsOf are those a config uses, but for the Geo databases. What it has
// switched off keeps its names, so it counts, but nobody has to wait for it.
func (l *Library) downloadsOf(c *profile.Config) []download.Request {
	var out []download.Request
	add := func(req download.Request, remote bool) {
		if i := slices.IndexFunc(out, func(r download.Request) bool { return r.Key() == req.Key() }); i >= 0 {
			out[i].Off = out[i].Off && req.Off
		} else if remote {
			out = append(out, req)
		}
	}
	for _, p := range c.ProxyProviders {
		if src, err := l.SourceOf(p); err == nil {
			req, remote := l.Sources.own(src)
			req.Off = req.Off || p.Disabled
			add(req, remote)
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := l.ruleSetOf(p); err == nil {
			add(l.RuleSets.own(set))
		}
	}
	return out
}

// Ensure downloads what a config uses and the library has never had, for as
// long as ctx lasts.
func (l *Library) Ensure(ctx context.Context, c *profile.Config) {
	var wg sync.WaitGroup
	for _, req := range l.downloadsOf(c) {
		wg.Go(func() { l.fetcher.Ensure(ctx, req) })
	}
	wg.Wait()
}

// Fingerprint changes whenever what a config gets from the library does.
func (l *Library) Fingerprint(c *profile.Config) string {
	h := sha256.New()
	for _, p := range c.ProxyProviders {
		if src, err := l.SourceOf(p); err == nil {
			fmt.Fprintln(h, src.ID, src.Rev)
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := l.ruleSetOf(p); err == nil {
			fmt.Fprintln(h, set.ID, set.Rev)
		}
	}
	// Who looks up the names of nodes can depend on a category, and what is
	// wrong with the config on which databases there are.
	from, _ := l.store.GeoAddresses()
	reqs := l.downloadsOf(c)
	for _, name := range geo.Names {
		reqs = append(reqs, geoRequest(name, from))
	}
	for _, req := range reqs {
		sn := l.fetcher.State(req)
		switch {
		case sn == nil:
			fmt.Fprintln(h)
		case sn.Fetched == 0:
			// Why there is nothing.
			fmt.Fprintf(h, "%q\n", sn.Error)
		default:
			fmt.Fprintln(h, sn.Hash)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// geoSources hands out the Geo databases. It only waits for one that someone
// looks into: devices know the countries from a file Mio cannot read.
func (l *Library) geoSources(ctx context.Context) profile.Sources {
	set, _ := l.store.GeoAddresses()
	from := addresses(set)
	return profile.Sources{
		GeoSite: sync.OnceValues(func() (*geo.Site, error) {
			l.ensureDatabase(ctx, "geosite")
			return openDatabase(l, "geosite", geo.LoadSite)
		}),
		GeoIP: sync.OnceValues(func() (*geo.IP, error) {
			l.ensureDatabase(ctx, "geoip")
			return openDatabase(l, "geoip", geo.LoadIP)
		}),
		OtherCountries: !geo.SameCountries(from.url("geoip"), from.url("mmdb")),
	}
}
