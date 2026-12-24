package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
)

// The rule library: the rule sets every profile's rules match on.

var ruleKinds = map[ruleset.Kind]v1.RuleSetKind{
	ruleset.Remote: v1.RuleSetKind_RULE_SET_KIND_REMOTE,
	ruleset.Manual: v1.RuleSetKind_RULE_SET_KIND_MANUAL,
}
var behaviors = map[string]v1.RuleBehavior{
	"domain":    v1.RuleBehavior_RULE_BEHAVIOR_DOMAIN,
	"ipcidr":    v1.RuleBehavior_RULE_BEHAVIOR_IPCIDR,
	"classical": v1.RuleBehavior_RULE_BEHAVIOR_CLASSICAL,
}
var skipKinds = map[string]v1.SkipKind{
	profile.Misfit:   v1.SkipKind_SKIP_KIND_MISFIT,
	rule.Unsupported: v1.SkipKind_SKIP_KIND_UNSUPPORTED,
	rule.Invalid:     v1.SkipKind_SKIP_KIND_INVALID,
	rule.Ignored:     v1.SkipKind_SKIP_KIND_IGNORED,
}

func ruleSpec(in *v1.RuleSetSpec) (ruleset.Spec, error) {
	if in == nil {
		return ruleset.Spec{}, badRequest("缺少规则集")
	}
	kind, ok := enumKey(ruleKinds, in.Kind)
	if !ok {
		return ruleset.Spec{}, badRequest("请选择规则集来源类型")
	}
	behavior, ok := enumKey(behaviors, in.Behavior)
	if !ok {
		return ruleset.Spec{}, badRequest("内容类型只能是域名、IP 段或完整规则")
	}
	spec := ruleset.Spec{Name: in.Name, Kind: kind, Behavior: behavior, Note: in.Note, URL: in.Url, Interval: int(in.IntervalSeconds), Text: in.Text}
	spec.Clean()
	return spec, nil
}

type ruleSetEntry = store.Entry[ruleset.Spec]

var (
	errNotInLibrary   = errors.New("为内联定义，请先导入规则库")
	errUnknownRuleSet = errors.New("引用的规则集不存在，可能已被删除")
)

// librarySet resolves a rule-provider to the set of the library it uses.
func (s *Server) librarySet(p profile.RuleProvider) (*ruleSetEntry, error) {
	id, ok := p.Library()
	if !ok {
		return nil, errNotInLibrary
	}
	set, err := s.ruleSets.Get(id)
	if errors.Is(err, store.ErrNotFound) {
		err = errUnknownRuleSet
	}
	return set, err
}

// ruleState describes the set a rule-provider uses, with its rules when
// they are known.
func (s *Server) ruleState(p profile.RuleProvider) (*v1.SourceState, *profile.RuleSet) {
	set, err := s.librarySet(p)
	if err != nil {
		return broken(&v1.SourceState{}, err), nil
	}
	return s.ruleSetContent(set.Spec)
}

// ruleSetContent reads a set: its state, and its rules when they are
// known. A remote list without a copy starts downloading.
func (s *Server) ruleSetContent(spec ruleset.Spec) (*v1.SourceState, *profile.RuleSet) {
	st := &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_LOCAL}
	var set *profile.RuleSet
	var err error
	if spec.Kind == ruleset.Manual {
		set, err = s.manualRuleSet(spec)
	} else {
		var sn *store.Snapshot
		if st, sn = s.snapshotState(spec.Request()); sn == nil {
			return st, nil
		}
		set, err = s.ruleSet(spec.Request(), sn, spec.Behavior)
	}
	if err != nil {
		return broken(st, err), nil
	}
	st.Count, st.Skipped, st.Format = int32(set.Count()), int32(len(set.Skipped)), set.Format
	return st, set
}

// manualRuleSet reads a list written by hand, once for every content.
func (s *Server) manualRuleSet(spec ruleset.Spec) (*profile.RuleSet, error) {
	sum := sha256.Sum256([]byte(spec.Text))
	v, err := s.cache.get("m:"+spec.Behavior+":"+hex.EncodeToString(sum[:]), "", func() (any, int, error) {
		set, err := profile.InlineRuleSet(spec.Behavior, spec.Lines())
		return set, len(spec.Text), err
	})
	set, _ := v.(*profile.RuleSet)
	return set, err
}

// providerRules returns the rules devices get from a rule-provider, from
// Mio's copy as it is.
func (s *Server) providerRules(p profile.RuleProvider) (*profile.RuleSet, error) {
	set, err := s.librarySet(p)
	if err != nil {
		return nil, err
	}
	if set.Spec.Kind == ruleset.Manual {
		return s.manualRuleSet(set.Spec)
	}
	sn, err := s.copyOf(set.Spec.Request())
	if err != nil {
		return nil, err
	}
	return s.ruleSet(set.Spec.Request(), sn, set.Spec.Behavior)
}

// logRuleSet names a set in log attributes, without its address.
func logRuleSet(set *ruleSetEntry) []any {
	attrs := []any{"ruleset", set.Spec.Name, "ruleset_id", set.ID}
	if set.Spec.Kind == ruleset.Remote {
		attrs = append(attrs, "origin", logs.Origin(set.Spec.URL))
	}
	return attrs
}

func ruleSpecMessage(in ruleset.Spec) *v1.RuleSetSpec {
	return &v1.RuleSetSpec{Name: in.Name, Kind: ruleKinds[in.Kind], Behavior: behaviors[in.Behavior], Note: in.Note, Url: in.URL,
		IntervalSeconds: int32(in.Interval), Text: in.Text}
}

func (s *Server) ruleSetView(set *ruleSetEntry) (*v1.RuleSet, error) {
	st, rules := s.ruleSetContent(set.Spec)
	users, err := s.store.ProfilesMentioning(ruleset.Ref(set.ID))
	if err != nil {
		return nil, err
	}
	return &v1.RuleSet{Id: set.ID, Spec: ruleSpecMessage(set.Spec), State: st, Users: users, Resolves: rules != nil && rules.Resolves(),
		Created: set.Created, Updated: set.Updated}, nil
}

func (s *Server) ListRuleSets(context.Context, *v1.ListRuleSetsRequest) (*v1.ListRuleSetsResponse, error) {
	list, err := s.ruleSets.List()
	if err != nil {
		return nil, err
	}
	out := &v1.ListRuleSetsResponse{}
	for _, set := range list {
		view, err := s.ruleSetView(set)
		if err != nil {
			return nil, err
		}
		out.RuleSets = append(out.RuleSets, view)
	}
	return out, nil
}

var behaviorLabels = map[string]string{"domain": "域名", "ipcidr": "IP 段", "classical": "完整规则"}

// checkRuleSet reports what keeps a spec from being saved.
func (s *Server) checkRuleSet(spec ruleset.Spec) error {
	if err := spec.Validate(); err != nil {
		return badRequest(err.Error())
	}
	// Devices of every profile using it would match nothing.
	if _, set := s.ruleSetContent(spec); set != nil && set.Count() == 0 {
		return badRequest("未找到符合「" + behaviorLabels[spec.Behavior] + "」类型的规则")
	}
	return nil
}

func (s *Server) CreateRuleSet(_ context.Context, req *v1.CreateRuleSetRequest) (*v1.CreateRuleSetResponse, error) {
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if err := s.checkRuleSet(spec); err != nil {
		return nil, err
	}
	set, err := s.ruleSets.Add(spec)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加规则集", logRuleSet(set)...)
	view, err := s.ruleSetView(set)
	return &v1.CreateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) UpdateRuleSet(_ context.Context, req *v1.UpdateRuleSetRequest) (*v1.UpdateRuleSetResponse, error) {
	old, err := s.ruleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if err := s.checkRuleSet(spec); err != nil {
		return nil, err
	}
	set, err := s.ruleSets.Update(old.ID, spec)
	if err != nil {
		return nil, err
	}
	attrs := logRuleSet(set)
	if old.Spec.Name != spec.Name {
		attrs = append(attrs, "was", old.Spec.Name)
	}
	slog.Info("已修改规则集", attrs...)
	view, err := s.ruleSetView(set)
	return &v1.UpdateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) DeleteRuleSet(_ context.Context, req *v1.DeleteRuleSetRequest) (*v1.DeleteRuleSetResponse, error) {
	set, err := s.ruleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.unused(ruleset.Ref(set.ID), "规则集"); err != nil {
		return nil, err
	}
	if err := s.ruleSets.Delete(set.ID); err != nil {
		return nil, err
	}
	slog.Info("已删除规则集", logRuleSet(set)...)
	return &v1.DeleteRuleSetResponse{}, nil
}

// RefreshRuleSet downloads a remote list now.
func (s *Server) RefreshRuleSet(ctx context.Context, req *v1.RefreshRuleSetRequest) (*v1.RefreshRuleSetResponse, error) {
	set, err := s.ruleSets.Get(req.Id)
	if err != nil {
		return nil, err
	}
	if set.Spec.Kind == ruleset.Remote {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, set.Spec.Request())
	}
	view, err := s.ruleSetView(set)
	return &v1.RefreshRuleSetResponse{RuleSet: view}, err
}

// How much of a rule set a preview carries. Searching reaches the rest.
const (
	previewEntries = 2000
	previewSkipped = 100
)

// The order skipped lines are listed in: what changing the behavior fixes
// first, what is merely repeated last.
var skipOrder = []v1.SkipKind{skipKinds[profile.Misfit], skipKinds[rule.Unsupported], skipKinds[rule.Invalid], skipKinds[rule.Ignored]}

func (s *Server) PreviewRuleSet(_ context.Context, req *v1.PreviewRuleSetRequest) (*v1.PreviewRuleSetResponse, error) {
	spec, err := ruleSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	state, set := s.ruleSetContent(spec)
	view := &v1.PreviewRuleSetResponse{State: state}
	if set == nil {
		return view, nil
	}
	view.Fit, view.Resolves = behaviors[set.Fit()], set.Resolves()
	view.Keeps = mapValues(set.Keeps, func(n int) int32 { return int32(n) })
	query := strings.ToLower(strings.TrimSpace(req.Query))
	found := func(texts ...string) bool {
		if query == "" {
			return true
		}
		for _, t := range texts {
			if strings.Contains(strings.ToLower(t), query) {
				return true
			}
		}
		return false
	}
	for i, entry := range set.Entries {
		from := set.Sources[i]
		if from != "" {
			view.Converted++
		}
		if !found(entry, from) {
			continue
		}
		view.Matched++
		if len(view.Entries) < previewEntries {
			view.Entries = append(view.Entries, &v1.RuleSetEntry{Entry: entry, From: from})
		}
	}
	groups := map[[2]string]int{}
	for _, sk := range set.Skipped {
		if !found(sk.Line) {
			continue
		}
		key := [2]string{sk.Kind, sk.Reason}
		i, ok := groups[key]
		if !ok {
			i = len(view.Skipped)
			groups[key] = i
			view.Skipped = append(view.Skipped, &v1.SkippedRules{Kind: skipKinds[sk.Kind], Reason: sk.Reason})
		}
		g := view.Skipped[i]
		g.Count++
		if len(g.Lines) < previewSkipped {
			g.Lines = append(g.Lines, sk.Line)
		}
	}
	slices.SortStableFunc(view.Skipped, func(a, b *v1.SkippedRules) int {
		if d := slices.Index(skipOrder, a.Kind) - slices.Index(skipOrder, b.Kind); d != 0 {
			return d
		}
		return int(b.Count - a.Count)
	})
	return view, nil
}
