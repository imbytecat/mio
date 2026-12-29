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
	sets := map[string]ruleset.Spec{}
	for _, p := range c.RuleProviders {
		id, ok := p.Library()
		if !ok {
			continue
		}
		set, err := s.library.RuleSets.Get(id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sets[id] = set.Spec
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
	out, err := profile.Share([]byte(req.Text), nodes, sets)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return &v1.ShareResponse{Text: string(out.Text), Summary: out.Summary, Checks: out.Checks}, nil
}
