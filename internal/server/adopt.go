package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// Profiles take their nodes and rule sets from the library. Those a config has
// itself move there, see profile.Adopt. Creating a profile does it right away,
// the panel when asked.

func (s *Server) Adopt(_ context.Context, req *v1.AdoptRequest) (*v1.AdoptResponse, error) {
	moved, _, err := s.adopt([]byte(req.Text), req.Name, profile.Adopt, nil)
	return moved, err
}

// adopt moves what a config writes itself, with the nodes in a source of the
// given name. A template takes rule sets the library has under the same name.
// takeBack is for when nobody gets the config after all: the library loses
// what it got for it, but for what has come into use since.
func (s *Server) adopt(text []byte, name string, move func([]byte, profile.Library) (*profile.Adopted, error),
	template *v1.TemplateSelection) (moved *v1.AdoptResponse, takeBack func(), err error) {
	s.adopting.Lock()
	defer s.adopting.Unlock()
	sources, err := s.library.Sources.List()
	if err != nil {
		return nil, nil, err
	}
	sets, err := s.library.RuleSets.List()
	if err != nil {
		return nil, nil, err
	}
	var added []func() error
	undo := func() {
		for _, remove := range added {
			remove()
		}
	}
	lib := profile.Library{Nodes: name}
	lib.Sources.Items = mapSlice(sources, func(e *library.Source) profile.Item[source.Spec] {
		return profile.Item[source.Spec]{ID: e.ID, Name: e.Spec.Name, Spec: e.Spec}
	})
	lib.Sources.Add = func(name string, spec source.Spec) (string, error) {
		spec.Name = name
		src, err := s.addSource(spec)
		if err != nil {
			return "", fmt.Errorf("来源「%s」：%w", name, err)
		}
		added = append(added, func() error { return s.deleteSource(src) })
		return src.ID, nil
	}
	lib.Sets.Items = mapSlice(sets, func(e *library.RuleSet) profile.Item[ruleset.Spec] {
		return profile.Item[ruleset.Spec]{ID: e.ID, Name: e.Spec.Name, Spec: e.Spec}
	})
	lib.Sets.Add = func(name string, spec ruleset.Spec) (string, error) {
		spec.Name = name
		set, err := s.addRuleSet(spec)
		if err != nil {
			return "", fmt.Errorf("规则集「%s」：%w", name, err)
		}
		added = append(added, func() error { return s.deleteRuleSet(set) })
		return set.ID, nil
	}
	var chosen []profile.Item[source.Spec]
	if template != nil {
		for _, src := range lib.Sources.Items {
			if slices.Contains(template.SourceIds, src.ID) {
				chosen = append(chosen, src)
			}
		}
		if len(chosen) != len(template.SourceIds) {
			return nil, nil, badRequest("选用的节点来源已变化，请重新选择")
		}
		// They may have been edited since the last profile was made from it.
		lib.Sets.Like = func(have, want profile.Item[ruleset.Spec]) bool {
			return have.Name == want.Name && have.Spec.Kind == want.Spec.Kind
		}
	}
	out, err := move(text, lib)
	if err == nil && template != nil {
		out.Text, err = profile.UseSources(out.Text, chosen)
	}
	if err != nil {
		undo()
		if !errors.Is(err, store.ErrStorage) {
			err = badRequest(err.Error())
		}
		return nil, nil, err
	}
	return &v1.AdoptResponse{Text: string(out.Text), Removed: out.Removed,
		RuleSets: movedMessage("规则导入规则库", out.Sets), Sources: movedMessage("节点导入节点库", out.Sources)}, undo, nil
}

func movedMessage(what string, m profile.Moved) *v1.Moved {
	if len(m.Created)+len(m.Reused) > 0 {
		slog.Info("已将配置中的"+what, "created", len(m.Created), "reused", len(m.Reused))
	}
	return &v1.Moved{Created: m.Created, Reused: m.Reused}
}
