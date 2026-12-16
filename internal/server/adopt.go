package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// Profiles take their nodes and rule sets from the libraries; what a config
// writes itself moves there, see profile.Adopt. Importing a config does it
// right away, the panel when asked.

func (s *Server) adoptRoutes(api *http.ServeMux) {
	api.HandleFunc("POST /api/adopt", s.admin(withBody(func(_ *http.Request, b struct {
		Text, Name string
		LocalRules bool
	}) (any, error) {
		if _, err := profile.Parse([]byte(b.Text)); err != nil {
			return nil, badRequest(err.Error())
		}
		return s.adopt([]byte(b.Text), b.Name, false, b.LocalRules, nil)
	})))
}

// adoption is what adopting a config did: the config using the libraries,
// and the sets and sources it added to them or found there.
type adoption struct {
	Text     string `json:"text"`
	RuleSets moved  `json:"ruleSets"`
	Sources  moved  `json:"sources"`
}

// moved names what an adoption added to a library and what it took from it.
type moved struct {
	Created []string `json:"created"`
	Reused  []string `json:"reused"`
}

// adopt moves what a config writes itself into the libraries. The nodes of
// its proxies become a set named after the profile, name. A template's rule
// sets are the ones of the same name the library has, edited or not, and a
// profile made from a template uses every source of the node library.
func (s *Server) adopt(text []byte, name string, template, localRules bool, ids []string) (*adoption, error) {
	sets, err := s.librarian(template)
	if err != nil {
		return nil, err
	}
	sources, err := s.sourceLibrarian()
	if err != nil {
		return nil, err
	}
	out, err := profile.Adopt(text, profile.Library{AddSet: sets.add, AddSource: sources.add, Nodes: name, LocalRules: localRules})
	if err != nil {
		return nil, err
	}
	if template {
		var refs []profile.SourceRef
		for _, src := range sources.list {
			if ids == nil || slices.Contains(ids, src.ID) {
				refs = append(refs, profile.SourceRef{ID: src.ID, Name: src.Name})
			}
		}
		if ids != nil && len(refs) != len(ids) {
			return nil, badRequest("选用的节点来源已变化，请重新选择")
		}
		if out, err = profile.UseSources(out, refs); err != nil {
			return nil, err
		}
	}
	a := &adoption{Text: string(out), RuleSets: moved{sets.created, sets.reused}, Sources: moved{sources.created, sources.reused}}
	if n := len(a.RuleSets.Created) + len(a.RuleSets.Reused); n > 0 {
		slog.Info("已把配置里的规则移入规则库", "created", len(a.RuleSets.Created), "reused", len(a.RuleSets.Reused))
	}
	if n := len(a.Sources.Created) + len(a.Sources.Reused); n > 0 {
		slog.Info("已把配置里的节点移入节点库", "created", len(a.Sources.Created), "reused", len(a.Sources.Reused))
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
