package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// Profiles take their nodes and rule sets from the libraries; what a config
// writes itself moves there, see profile.Adopt. Importing a config does it
// right away, the panel when asked.

func (s *Server) Adopt(_ context.Context, req *v1.AdoptRequest) (*v1.AdoptResponse, error) {
	return s.adopt([]byte(req.Text), req.Name, nil)
}

// Templates reuse named rule sets. Imported profiles keep editable single
// conditions local and move embedded providers into the shared libraries.
func (s *Server) adopt(text []byte, name string, template *v1.TemplateSelection) (*v1.AdoptResponse, error) {
	sets, err := s.librarian(template != nil)
	if err != nil {
		return nil, err
	}
	sources, err := s.sourceLibrarian()
	if err != nil {
		return nil, err
	}
	var refs []profile.SourceRef
	if template != nil {
		ids := template.SourceIds
		for _, src := range sources.list {
			if slices.Contains(ids, src.ID) {
				refs = append(refs, profile.SourceRef{ID: src.ID, Name: src.Name})
			}
		}
		if len(refs) != len(ids) {
			return nil, badRequest("选用的节点来源已变化，请重新选择")
		}
	}
	out, err := profile.Adopt(text, profile.Library{
		AddSet: sets.add, AddSource: sources.add, Nodes: name, LocalRules: template == nil,
	})
	if err != nil {
		if errors.Is(err, store.ErrStorage) || errors.Is(err, store.ErrNameTaken) {
			return nil, err
		}
		return nil, badRequest(err.Error())
	}
	if template != nil {
		if out, err = profile.UseSources(out, refs); err != nil {
			return nil, badRequest(err.Error())
		}
	}
	a := &v1.AdoptResponse{
		Text:     string(out),
		RuleSets: &v1.Moved{Created: sets.created, Reused: sets.reused},
		Sources:  &v1.Moved{Created: sources.created, Reused: sources.reused},
	}
	if n := len(a.RuleSets.Created) + len(a.RuleSets.Reused); n > 0 {
		slog.Info("已将配置中的规则导入规则库", "created", len(a.RuleSets.Created), "reused", len(a.RuleSets.Reused))
	}
	if n := len(a.Sources.Created) + len(a.Sources.Reused); n > 0 {
		slog.Info("已将配置中的节点导入节点库", "created", len(a.Sources.Created), "reused", len(a.Sources.Reused))
	}
	return a, nil
}

// sourceLibrarian adds the sources adopting asks for to the node library,
// taking one the library has where it gives the same nodes.
type sourceLibrarian struct {
	s               *Server
	list            []*source.Source
	created, reused []string
}

func (s *Server) sourceLibrarian() (*sourceLibrarian, error) {
	list, err := s.librarySources()
	if err != nil {
		return nil, err
	}
	return &sourceLibrarian{s: s, list: list, created: []string{}, reused: []string{}}, nil
}

func (l *sourceLibrarian) add(spec source.Spec) (string, string, error) {
	spec.Clean()
	if i := slices.IndexFunc(l.list, func(src *source.Source) bool { return src.Same(spec) }); i >= 0 {
		src := l.list[i]
		if !slices.Contains(l.reused, src.Name) {
			l.reused = append(l.reused, src.Name)
		}
		return src.ID, src.Name, nil
	}
	base := spec.Name
	for i := 2; slices.ContainsFunc(l.list, func(src *source.Source) bool { return src.Name == spec.Name }); i++ {
		spec.Name = base + " " + strconv.Itoa(i)
	}
	if err := spec.Validate(); err != nil {
		return "", "", fmt.Errorf("「%s」：%w", spec.Name, err)
	}
	row, err := l.s.store.CreateEntry(store.Sources, spec.Name, encodeSpec(spec))
	if err != nil {
		return "", "", err
	}
	src, err := decodeSource(row)
	if err != nil {
		return "", "", err
	}
	slog.Info("已添加"+what(src.Kind), logSource(src)...)
	l.list = append(l.list, src)
	l.created = append(l.created, src.Name)
	return src.ID, src.Name, nil
}
