package server

import (
	"context"
	"slices"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// agentResource is an entry of the shared library. Where it is downloaded
// from and what it holds stay out: the url is how configs refer to it.
type agentResource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Kind string `json:"kind"`
	agentResourceState
}
type agentResourceState struct {
	Status string `json:"status"`
	// Error is why the last download failed.
	Error string `json:"error,omitempty"`
	// Count is how many nodes or rules there are.
	Count int32 `json:"count"`
	// Skipped is how many could not be read or used.
	Skipped int32 `json:"skipped,omitempty"`
}

func resourceState(st *v1.SourceState) agentResourceState {
	return agentResourceState{strings.ToLower(strings.TrimPrefix(st.Status.String(), "SOURCE_STATUS_")), st.Error, st.Count, st.Skipped}
}

type agentLibrary struct {
	Sources  []agentResource `json:"sources"`
	RuleSets []agentResource `json:"rule_sets"`
}

// listLibrary lists what configs can refer to. A key for a single profile
// sees no more than its draft already uses.
func (t agentTools) listLibrary(ctx context.Context, key auth.MCPKey, _ struct{}) (agentLibrary, error) {
	out := agentLibrary{Sources: []agentResource{}, RuleSets: []agentResource{}}
	visible := func(string) bool { return true }
	if key.ProfileID != "" {
		p, err := t.profile(ctx, key, key.ProfileID)
		if err != nil {
			return out, err
		}
		used := profile.Uses([]byte(p.Draft))
		visible = func(id string) bool { return slices.Contains(used, id) }
	}
	sources, err := t.sources.ListSources(ctx, &v1.ListSourcesRequest{})
	if err != nil {
		return out, err
	}
	for _, src := range sources.Sources {
		if visible(src.Id) {
			kind, _ := enumKey(sourceKinds, src.Spec.Kind)
			out.Sources = append(out.Sources, agentResource{src.Spec.Name, source.Ref(src.Id), string(kind), resourceState(src.State)})
		}
	}
	sets, err := t.sets.ListRuleSets(ctx, &v1.ListRuleSetsRequest{})
	if err != nil {
		return out, err
	}
	for _, set := range sets.RuleSets {
		if visible(set.Id) {
			kind, _ := enumKey(ruleKinds, set.Spec.Kind)
			out.RuleSets = append(out.RuleSets, agentResource{set.Spec.Name, ruleset.Ref(set.Id), string(kind), resourceState(set.State)})
		}
	}
	return out, nil
}
