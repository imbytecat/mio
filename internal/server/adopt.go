package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/agent"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// Profiles take their nodes and rule sets from the library. Those a config has
// itself move there, see profile.Adopt. Creating a profile does it right away,
// the panel when asked.

func (s *Server) Adopt(ctx context.Context, req *v1.AdoptRequest) (*v1.AdoptResponse, error) {
	return s.adopt(ctx, adoption{text: req.Text, name: req.Name, move: profile.Adopt})
}

// adoption is a config that moves to the library.
type adoption struct {
	text string
	// name is for the source of the nodes it has itself.
	name string
	move func([]byte, profile.Library) (*profile.Adopted, error)
	// template has the sources for a config made from one. That takes rule sets
	// the library has under the same ID or name.
	template *v1.TemplateSelection
	// keep saves what became of the text. Unless that works out, the library
	// loses what it got for it.
	keep func(text string) error
}

func (s *Server) adopt(ctx context.Context, a adoption) (*v1.AdoptResponse, error) {
	s.adopting.Lock()
	defer s.adopting.Unlock()
	out, undo, err := s.moveTo(ctx, s.library, a)
	if err == nil && a.keep != nil {
		err = a.keep(out.Text)
	}
	if err != nil {
		undo()
		return nil, err
	}
	logMoved("规则移到规则库", out.RuleSets)
	logMoved("节点移到节点库", out.Sources)
	return out, nil
}

func logMoved(what string, m *v1.Moved) {
	if len(m.Created)+len(m.Reused) > 0 {
		slog.Info("已将配置中的"+what, "created", len(m.Created), "reused", len(m.Reused))
	}
}

// planned tells what adopting a config would do, and has the library as it
// would be then.
func (s *Server) planned(ctx context.Context, a adoption) (*v1.AdoptResponse, *library.Library, error) {
	plan := s.library.Plan()
	out, _, err := s.moveTo(ctx, plan, a)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range slices.Concat(out.Sources.Created, out.RuleSets.Created) {
		e.Id = ""
	}
	return out, plan, nil
}

// moveTo moves what a config writes itself to a library. undo takes back what
// that got for it, also when it did not come to an end.
func (s *Server) moveTo(ctx context.Context, to *library.Library, a adoption) (moved *v1.AdoptResponse, undo func(), err error) {
	var added []func() error
	undo = func() {
		for _, remove := range added {
			remove()
		}
	}
	sources, err := to.Sources.List()
	if err != nil {
		return nil, undo, err
	}
	sets, err := to.RuleSets.List()
	if err != nil {
		return nil, undo, err
	}
	hidden, err := s.hiddenFrom(ctx)
	if err != nil {
		return nil, undo, err
	}
	lib := profile.Library{Nodes: a.name}
	sourceItem := func(e *library.Source) profile.Item[source.Spec] {
		return profile.Item[source.Spec]{ID: e.ID, Key: e.Spec.Key, Name: e.Spec.Name, Spec: e.Spec, Hidden: hidden(e.ID)}
	}
	setItem := func(e *library.RuleSet) profile.Item[ruleset.Spec] {
		return profile.Item[ruleset.Spec]{ID: e.ID, Key: e.Spec.Key, Name: e.Spec.Name, Spec: e.Spec, Hidden: hidden(e.ID)}
	}
	lib.Sources.Items, lib.Sets.Items = mapSlice(sources, sourceItem), mapSlice(sets, setItem)
	lib.Sources.Add = func(key, name string, spec source.Spec) (it profile.Item[source.Spec], err error) {
		spec.Name = name
		src, err := s.addSource(ctx, to, spec, key)
		if err != nil {
			return it, fmt.Errorf("来源“%s”：%w", name, err)
		}
		added = append(added, func() error { return s.deleteSource(src) })
		it = sourceItem(src)
		it.Hidden = false
		return it, nil
	}
	lib.Sets.Add = func(key, name string, spec ruleset.Spec) (it profile.Item[ruleset.Spec], err error) {
		spec.Name = name
		set, err := s.addRuleSet(ctx, to, spec, key)
		if err != nil {
			return it, fmt.Errorf("规则集“%s”：%w", name, err)
		}
		added = append(added, func() error { return s.deleteRuleSet(set) })
		it = setItem(set)
		it.Hidden = false
		return it, nil
	}
	var chosen []profile.Item[source.Spec]
	if a.template != nil {
		for _, src := range lib.Sources.Items {
			if slices.Contains(a.template.SourceIds, src.ID) {
				chosen = append(chosen, src)
			}
		}
		if len(chosen) != len(a.template.SourceIds) {
			return nil, undo, badRequest("所选节点来源已变化，请重新选择")
		}
		// They may have been edited since the last profile was made from it.
		lib.Sets.Like = func(have, want profile.Item[ruleset.Spec]) bool {
			return (have.Key == want.Key || have.Name == want.Name) && have.Spec.Kind == want.Spec.Kind
		}
	}
	out, err := a.move([]byte(a.text), lib)
	if err == nil && a.template != nil {
		out.Text, err = profile.UseSources(out.Text, chosen)
	}
	if errors.Is(err, store.ErrStorage) {
		return nil, undo, err
	}
	if err != nil {
		return nil, undo, badRequest(err.Error())
	}
	return &v1.AdoptResponse{Text: string(out.Text), Removed: out.Removed, RuleSets: movedMessage(out.Sets), Sources: movedMessage(out.Sources),
		Rekeyed: mapSlice(out.Rekeyed, func(r profile.Rekeyed) *v1.AdoptResponse_Rekeyed {
			return &v1.AdoptResponse_Rekeyed{From: r.From, To: r.To}
		})}, undo, nil
}

// hiddenFrom tells the entries of the library that whoever asks must not know
// of: those that others use, for an agent with a key to a single profile.
func (s *Server) hiddenFrom(ctx context.Context) (func(id string) bool, error) {
	only := agent.Within(ctx)
	if only == "" {
		return func(string) bool { return false }, nil
	}
	p, err := s.store.Profile(only)
	if err != nil {
		return nil, err
	}
	uses := append(profile.Uses([]byte(p.Draft)), profile.Uses([]byte(p.PublishedBody))...)
	return func(id string) bool { return !slices.Contains(uses, id) }, nil
}

func movedMessage(m profile.Moved) *v1.Moved {
	named := func(n profile.Named) *v1.Moved_Entry { return &v1.Moved_Entry{Id: n.ID, Key: n.Key, Name: n.Name} }
	return &v1.Moved{Created: mapSlice(m.Created, named), Reused: mapSlice(m.Reused, named)}
}
