package server

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
)

// The rule library: the rule sets every profile's rules match on.

var ruleKinds = map[ruleset.Kind]v1.RuleSetKind{
	ruleset.Remote: v1.RuleSetKind_RULE_SET_KIND_REMOTE,
	ruleset.Manual: v1.RuleSetKind_RULE_SET_KIND_MANUAL,
}

func ruleSpec(in *v1.RuleSetSpec) (ruleset.Spec, error) {
	if in == nil {
		return ruleset.Spec{}, badRequest("缺少规则集")
	}
	kind, ok := enumKey(ruleKinds, in.Kind)
	if !ok {
		return ruleset.Spec{}, badRequest("请选择规则集来源类型")
	}
	spec := ruleset.Spec{Key: in.Key, Name: in.Name, Kind: kind, Note: in.Note, URL: in.Url, Interval: int(in.IntervalSeconds), Text: in.Text}
	spec.Clean()
	return spec, nil
}

func ruleSpecMessage(in ruleset.Spec) *v1.RuleSetSpec {
	return &v1.RuleSetSpec{Key: in.Key, Name: in.Name, Kind: ruleKinds[in.Kind], Note: in.Note, Url: in.URL, IntervalSeconds: int32(in.Interval), Text: in.Text}
}

// logRuleSet names a set in log attributes, without its address.
func logRuleSet(set *library.RuleSet) []any {
	attrs := []any{"ruleset", set.Spec.Name, "ruleset_id", set.ID}
	if set.Spec.Kind == ruleset.Remote {
		attrs = append(attrs, "origin", logs.Origin(set.Spec.URL))
	}
	return attrs
}

// ruleSetMessage describes a rule set. users has who uses what in the library.
func (s *Server) ruleSetMessage(set *library.RuleSet, users map[string]store.InUse) *v1.RuleSet {
	st, rules := s.library.Rules(set)
	return &v1.RuleSet{Id: set.ID, Rev: set.Rev, Spec: ruleSpecMessage(set.Spec), State: stateMessage(st), Users: users[set.ID].Profiles,
		Resolves: rules == nil || rules.Resolves(), Created: set.Created, Updated: set.Updated}
}

func (s *Server) ruleSetView(set *library.RuleSet) (*v1.RuleSet, error) {
	users, err := s.library.Users()
	if err != nil {
		return nil, err
	}
	return s.ruleSetMessage(set, users), nil
}

func (s *Server) ListRuleSets(context.Context, *v1.ListRuleSetsRequest) (*v1.ListRuleSetsResponse, error) {
	list, err := s.library.RuleSets.List()
	if err != nil {
		return nil, err
	}
	users, err := s.library.Users()
	if err != nil {
		return nil, err
	}
	return &v1.ListRuleSetsResponse{RuleSets: mapSlice(list, func(set *library.RuleSet) *v1.RuleSet { return s.ruleSetMessage(set, users) })}, nil
}

// addRuleSet adds a rule set to the library, or to a plan. key is the one it gets
// if it has none and this can be one.
func (s *Server) addRuleSet(ctx context.Context, to *library.Library, spec ruleset.Spec, key string) (*library.RuleSet, error) {
	spec.Outside = outside(ctx, spec.URL, "", false)
	set, err := to.RuleSets.Add(spec, key)
	if err == nil && to == s.library {
		slog.Info("已添加规则集", logRuleSet(set)...)
	}
	return set, err
}

func (s *Server) CreateRuleSet(ctx context.Context, req *v1.CreateRuleSetRequest) (*v1.CreateRuleSetResponse, error) {
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if req.ValidateOnly {
		spec.Outside = outside(ctx, spec.URL, "", false)
		spec, err := s.library.RuleSets.Try(ctx, "", 0, spec)
		return &v1.CreateRuleSetResponse{RuleSet: &v1.RuleSet{Spec: ruleSpecMessage(spec)}}, err
	}
	set, err := s.addRuleSet(ctx, s.library, spec, "")
	if err != nil {
		return nil, err
	}
	view, err := s.ruleSetView(set)
	return &v1.CreateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) UpdateRuleSet(ctx context.Context, req *v1.UpdateRuleSetRequest) (*v1.UpdateRuleSetResponse, error) {
	old, err := s.library.RuleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	spec.Outside = outside(ctx, spec.URL, old.Spec.URL, old.Spec.Outside)
	if req.ValidateOnly {
		spec, err := s.library.RuleSets.Try(ctx, old.ID, req.Rev, spec)
		return &v1.UpdateRuleSetResponse{RuleSet: &v1.RuleSet{Spec: ruleSpecMessage(spec)}}, err
	}
	set, err := s.library.RuleSets.Update(ctx, old.ID, req.Rev, spec)
	if err != nil {
		return nil, err
	}
	attrs := logRuleSet(set)
	if old.Spec.Name != set.Spec.Name {
		attrs = append(attrs, "was", old.Spec.Name)
	}
	if old.Spec.Key != set.Spec.Key {
		attrs = append(attrs, "key", set.Spec.Key, "key_was", old.Spec.Key)
	}
	slog.Info("已修改规则集", attrs...)
	view, err := s.ruleSetView(set)
	return &v1.UpdateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) DeleteRuleSet(_ context.Context, req *v1.DeleteRuleSetRequest) (*v1.DeleteRuleSetResponse, error) {
	set, err := s.library.RuleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.DeleteRuleSetResponse{}, s.deleteRuleSet(set)
}

func (s *Server) deleteRuleSet(set *library.RuleSet) error {
	if err := s.library.RuleSets.Delete(set.ID); err != nil {
		return err
	}
	slog.Info("已删除规则集", logRuleSet(set)...)
	return nil
}

func (s *Server) ReorderRuleSets(_ context.Context, req *v1.ReorderRuleSetsRequest) (*v1.ReorderRuleSetsResponse, error) {
	return &v1.ReorderRuleSetsResponse{}, s.library.RuleSets.Reorder(req.Ids)
}

// RefreshRuleSet downloads a remote list now.
func (s *Server) RefreshRuleSet(ctx context.Context, req *v1.RefreshRuleSetRequest) (*v1.RefreshRuleSetResponse, error) {
	set, err := s.library.RuleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s.library.RuleSets.Refresh(ctx, set)
	view, err := s.ruleSetView(set)
	return &v1.RefreshRuleSetResponse{RuleSet: view}, err
}

// How much of a rule set a preview carries. Searching reaches the rest.
const (
	previewEntries = 2000
	previewSkipped = 100
)

var skipKinds = map[string]v1.SkipKind{
	rule.Unsupported: v1.SkipKind_SKIP_KIND_UNSUPPORTED,
	rule.Invalid:     v1.SkipKind_SKIP_KIND_INVALID,
	rule.Ignored:     v1.SkipKind_SKIP_KIND_IGNORED,
}

// The order skipped lines are listed in: what a rule is lost with first, what
// is merely repeated last.
var skipOrder = []v1.SkipKind{v1.SkipKind_SKIP_KIND_UNSUPPORTED, v1.SkipKind_SKIP_KIND_INVALID, v1.SkipKind_SKIP_KIND_IGNORED}

func (s *Server) PreviewRuleSet(ctx context.Context, req *v1.PreviewRuleSetRequest) (*v1.PreviewRuleSetResponse, error) {
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	var was ruleset.Spec
	if old, err := s.library.RuleSets.Get(req.Id); err == nil {
		was = old.Spec
	}
	spec.Outside = outside(ctx, spec.URL, was.URL, was.Outside)
	st, set := s.library.PreviewRules(req.Id, spec)
	view := &v1.PreviewRuleSetResponse{State: stateMessage(st)}
	if set == nil {
		return view, nil
	}
	query := strings.ToLower(strings.TrimSpace(req.Query))
	found := func(text string) bool { return strings.Contains(strings.ToLower(text), query) }
	for _, r := range set.Rules {
		text := r.String()
		if !found(text) && !found(r.Line) {
			continue
		}
		view.Matched++
		if len(view.Entries) == previewEntries {
			continue
		}
		entry := &v1.RuleSetEntry{Rule: text}
		if r.Line != text {
			entry.From = r.Line
		}
		view.Entries = append(view.Entries, entry)
	}
	view.Skipped = skippedRules(set.Skipped, found)
	return view, nil
}

// skippedRules puts the lines together that were skipped for the same reason.
func skippedRules(list []rule.Skip, found func(string) bool) []*v1.SkippedRules {
	type cause struct{ kind, reason string }
	groups := map[cause]*v1.SkippedRules{}
	for _, sk := range list {
		if !found(sk.Line) {
			continue
		}
		why := cause{sk.Kind, sk.Reason}
		if groups[why] == nil {
			groups[why] = &v1.SkippedRules{Kind: skipKinds[sk.Kind], Reason: sk.Reason}
		}
		g := groups[why]
		g.Count++
		if len(g.Lines) < previewSkipped {
			g.Lines = append(g.Lines, sk.Line)
		}
	}
	return slices.SortedFunc(maps.Values(groups), func(a, b *v1.SkippedRules) int {
		return cmp.Or(slices.Index(skipOrder, a.Kind)-slices.Index(skipOrder, b.Kind), int(b.Count-a.Count), strings.Compare(a.Reason, b.Reason))
	})
}
