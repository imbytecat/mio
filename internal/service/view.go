package service

import (
	"slices"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

type SourceView struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Adapter string `json:"adapter"`
	Preset  string `json:"preset,omitempty"`
	Role    string `json:"role"`
	Count   int    `json:"count"`
	Saved   int64  `json:"saved"`
	Failure string `json:"failure"`
}

// Compare against the bundled definitions, not the display name or ID prefix.
var presetRules = sync.OnceValue(func() map[string]engine.RuleSet {
	var seed struct {
		Sets []engine.RuleSet `yaml:"ruleSets"`
	}
	if err := yaml.Unmarshal(engine.Seed, &seed); err != nil {
		panic(err)
	}
	out := make(map[string]engine.RuleSet, len(seed.Sets))
	for _, set := range seed.Sets {
		out[set.Name] = set
	}
	return out
})

type SetView struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Note   string `json:"note"`
	Rules  string `json:"rules"`
	Format string `json:"format"`
	Origin string `json:"origin"`
}
type View struct {
	Adapters      []engine.Adapter      `json:"adapters"`
	Sections      []engine.Section      `json:"sections"`
	Fallback      engine.Fallback       `json:"fallback"`
	Sets          []SetView             `json:"sets"`
	Version       int64                 `json:"version"`
	Kernel        string                `json:"kernel"`
	Sources       []SourceView          `json:"sources"`
	Rules         []SourceView          `json:"rules"`
	Subscriptions []engine.Subscription `json:"subscriptions"`
	Roles         []engine.Role         `json:"roles"`
	Groups        []engine.Group        `json:"groups"`
	GroupTypes    []engine.GroupType    `json:"groupTypes"`
	Pools         []engine.Pool         `json:"pools"`
	Policies      []engine.Policy       `json:"policies"`
	Targets       []string              `json:"targets"`
	Overrides     []engine.Override     `json:"overrides"`
	Drift         []Effect              `json:"drift"`
	Links         []Link                `json:"links"`
	History       []Version             `json:"history"`
	Refresh       engine.Refresh        `json:"refresh"`
}

// Published slices are immutable. Send empty lists as [] in the panel API.
func list[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func (s *Service) view(includeLinks bool) (View, error) {
	v := s.read()
	d := v.doc
	out := View{
		Version: v.id, Kernel: s.kernel.Version(), Refresh: d.Refresh, Fallback: d.Fallback,
		Adapters: engine.Adapters(), Policies: d.Policies, Groups: list(d.Groups), GroupTypes: engine.GroupTypes(), Pools: list(d.Pools),
		Sources: make([]SourceView, 0, len(d.Sources)),
		Sets:    make([]SetView, 0, len(d.RuleSets)),
		Rules:   []SourceView{}, Drift: []Effect{},
		Subscriptions: list(d.Subscriptions), Roles: list(d.Roles),
		Overrides: list(d.Overrides), Sections: list(d.Sections),
	}
	for _, g := range d.Groups {
		out.Targets = append(out.Targets, g.Name)
	}
	if !includeLinks {
		// Check URLs and remote icons can contain private query strings.
		out.Groups = slices.Clone(out.Groups)
		for i := range out.Groups {
			out.Groups[i].URL = ""
			out.Groups[i].Icon = ""
		}
	}
	out.Targets = append(out.Targets, engine.Builtins...)
	for _, src := range d.Sources {
		snap := v.snapshots[src.Name]
		if src.Adapter == "nodes" {
			nodes, _, _ := engine.Nodes(src, "")
			snap.Count = len(nodes)
		}
		preset, _ := src.Params["preset"].(string)
		out.Sources = append(out.Sources, SourceView{Name: src.Name, Title: src.Title, Adapter: src.Adapter, Preset: preset, Role: src.Role, Count: snap.Count, Saved: snap.Saved, Failure: snap.Failure})
	}
	for _, set := range d.RuleSets {
		origin := "custom"
		if preset, ok := presetRules()[set.Name]; ok {
			origin = "preset"
			if preset != set {
				origin = "modified"
			}
		}
		out.Sets = append(out.Sets, SetView{set.Name, set.Title, set.Note, set.Rules, set.Format, origin})
		if set.URL != "" && !d.Refresh.LocalRulesOnly {
			snap := v.snapshots[set.Name]
			out.Rules = append(out.Rules, SourceView{Name: set.Name, Title: set.Title, Count: snap.Count, Saved: snap.Saved, Failure: snap.Failure})
		}
	}
	r, err := v.rules(time.Now().Unix())
	if err != nil {
		return out, err
	}
	for _, e := range d.Expectations {
		got := r.Resolve(e.Host)
		if e.Upstream && (d.Refresh.LocalRulesOnly || len(got.Missing) > 0) {
			continue
		}
		want := ""
		if e.Target != nil {
			want = *e.Target
		}
		if got.Target != want {
			out.Drift = append(out.Drift, Effect{Host: e.Host, Before: want, After: got.Target})
		}
	}
	if includeLinks {
		out.Links, err = s.links()
		if err != nil {
			return out, err
		}
	}
	out.History, err = s.history()
	return out, err
}
