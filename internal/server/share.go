package server

import (
	"context"
	"errors"
	"maps"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
)

// Share makes a config fit for others, see profile.Share.
func (s *Server) Share(ctx context.Context, req *v1.ShareRequest) (*v1.ShareResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	sources, sets := map[string]string{}, map[string]ruleset.Spec{}
	for _, p := range c.ProxyProviders {
		if id, ok := p.Library(); ok {
			if src, err := s.library.Sources.Get(id); err == nil {
				sources[p.URL] = src.Spec.Name
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
		}
	}
	for _, p := range c.RuleProviders {
		if id, ok := p.Library(); ok {
			if set, err := s.library.RuleSets.Get(id); err == nil {
				sets[p.URL] = set.Spec
			} else if !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
		}
	}
	// Groups and others may name nodes of its sources, so these have to be known.
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	placed := s.library.Supply(ctx, c).Place()
	var nodes []string
	for _, list := range slices.Concat(slices.Collect(maps.Values(placed.Nodes)), slices.Collect(maps.Values(placed.Off))) {
		for _, n := range list {
			nodes = append(nodes, n.As)
		}
	}
	out, err := profile.Share([]byte(req.Text), nodes, sources, sets)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return &v1.ShareResponse{Text: string(out.Text), Summary: out.Summary, Checks: out.Checks}, nil
}
