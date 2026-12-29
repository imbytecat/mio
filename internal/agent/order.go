package agent

import (
	"context"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

type orderArg struct {
	Profiles []string `json:"profiles,omitempty" jsonschema:"配置的名称或 ID"`
	Sources  []string `json:"sources,omitempty" jsonschema:"节点来源的 ref"`
	RuleSets []string `json:"rule_sets,omitempty" jsonschema:"规则集的 ref"`
}

// order has the names of what is in another order now.
type order struct {
	Profiles []string `json:"profiles,omitempty"`
	Sources  []string `json:"sources,omitempty"`
	RuleSets []string `json:"rule_sets,omitempty"`
}

// ahead puts some items of a list in front of the others.
func ahead[T any](all []T, first []string, find func(name string) (int, error)) ([]T, error) {
	var places []int
	for _, name := range first {
		i, err := find(name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(places, i) {
			places = append(places, i)
		}
	}
	out := mapSlice(places, func(i int) T { return all[i] })
	for i, item := range all {
		if !slices.Contains(places, i) {
			out = append(out, item)
		}
	}
	return out, nil
}

// reorder changes the order of profiles and entries of the library.
func (t *tools) reorder(ctx context.Context, key auth.MCPKey, in orderArg) (order, error) {
	if len(in.Profiles)+len(in.Sources)+len(in.RuleSets) == 0 {
		return order{}, errUnchanged
	}
	// Nothing changes before all there is to it is known.
	profiles, err := t.visible(ctx, key)
	if err != nil {
		return order{}, err
	}
	sources, sets, err := t.known(ctx, key)
	if err != nil {
		return order{}, err
	}
	at := func(i int, ref string) (int, error) {
		if i < 0 {
			return i, errNoEntry(ref)
		}
		return i, nil
	}
	if profiles, err = ahead(profiles, in.Profiles, func(name string) (int, error) {
		p, err := t.find(ctx, key, name)
		return slices.IndexFunc(profiles, func(one *v1.ProfileInfo) bool { return one.Id == p.GetId() }), err
	}); err != nil {
		return order{}, err
	}
	if sources, err = ahead(sources, in.Sources, func(ref string) (int, error) {
		return at(slices.IndexFunc(sources, func(src *v1.Source) bool { return source.Ref(src.Id) == ref }), ref)
	}); err != nil {
		return order{}, err
	}
	if sets, err = ahead(sets, in.RuleSets, func(ref string) (int, error) {
		return at(slices.IndexFunc(sets, func(set *v1.RuleSet) bool { return ruleset.Ref(set.Id) == ref }), ref)
	}); err != nil {
		return order{}, err
	}
	var out order
	if len(in.Profiles) > 0 {
		if _, err := t.profiles.ReorderProfiles(ctx, &v1.ReorderProfilesRequest{Ids: mapSlice(profiles, (*v1.ProfileInfo).GetId)}); err != nil {
			return order{}, err
		}
		out.Profiles = mapSlice(profiles, (*v1.ProfileInfo).GetName)
	}
	if len(in.Sources) > 0 {
		if _, err := t.sources.ReorderSources(ctx, &v1.ReorderSourcesRequest{Ids: mapSlice(sources, (*v1.Source).GetId)}); err != nil {
			return order{}, err
		}
		out.Sources = mapSlice(sources, func(src *v1.Source) string { return src.Spec.Name })
	}
	if len(in.RuleSets) > 0 {
		if _, err := t.sets.ReorderRuleSets(ctx, &v1.ReorderRuleSetsRequest{Ids: mapSlice(sets, (*v1.RuleSet).GetId)}); err != nil {
			return order{}, err
		}
		out.RuleSets = mapSlice(sets, func(set *v1.RuleSet) string { return set.Spec.Name })
	}
	return out, nil
}
