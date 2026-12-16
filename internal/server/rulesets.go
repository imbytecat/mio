package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
)

// The rule library: the rule sets every profile's rules match on.

func (s *Server) ReorderRuleSets(_ context.Context, req *v1.ReorderRuleSetsRequest) (*v1.ReorderRuleSetsResponse, error) {
	return &v1.ReorderRuleSetsResponse{}, s.store.ReorderEntries(store.RuleSets, req.Ids)
}

func (s *Server) DeleteRuleSet(_ context.Context, req *v1.DeleteRuleSetRequest) (*v1.DeleteRuleSetResponse, error) {
	return &v1.DeleteRuleSetResponse{}, s.deleteRuleSet(req.Id)
}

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

func decodeRuleSet(e *store.Entry) (*ruleset.Set, error) {
	var spec ruleset.Spec
	if err := json.Unmarshal([]byte(e.Spec), &spec); err != nil {
		return nil, store.ErrStorage
	}
	spec.Name = e.Name
	return &ruleset.Set{ID: e.ID, Spec: spec, Created: e.Created, Updated: e.Updated}, nil
}

// encodeRuleSet is how a spec is stored; the name has a column of its own.
func encodeRuleSet(spec ruleset.Spec) string {
	spec.Name = ""
	b, _ := json.Marshal(spec)
	return string(b)
}

func (s *Server) loadRuleSet(id string) (*ruleset.Set, error) {
	e, err := s.store.Entry(store.RuleSets, id)
	if err != nil {
		return nil, err
	}
	return decodeRuleSet(e)
}

// libraryRuleSets reads the whole library, skipping what does not decode.
func (s *Server) libraryRuleSets() ([]*ruleset.Set, error) {
	entries, err := s.store.Entries(store.RuleSets)
	if err != nil {
		return nil, err
	}
	out := make([]*ruleset.Set, 0, len(entries))
	for i := range entries {
		if set, err := decodeRuleSet(&entries[i]); err == nil {
			out = append(out, set)
		}
	}
	return out, nil
}

var (
	errNotInLibrary   = errors.New("为内联定义，请先导入规则库")
	errUnknownRuleSet = errors.New("引用的规则集不存在，可能已被删除")
)

// librarySet resolves a rule-provider to the set of the library it uses.
func (s *Server) librarySet(p profile.RuleProvider) (*ruleset.Set, error) {
	id, ok := p.Library()
	if !ok {
		return nil, errNotInLibrary
	}
	set, err := s.loadRuleSet(id)
	if errors.Is(err, store.ErrNotFound) {
		err = errUnknownRuleSet
	}
	return set, err
}

// ruleState describes the set a rule-provider uses, with its rules when
// they are known.
func (s *Server) ruleState(p profile.RuleProvider) (SourceState, *profile.RuleSet) {
	set, err := s.librarySet(p)
	if err != nil {
		return SourceState{Status: "error", Error: err.Error()}, nil
	}
	return s.ruleSetContent(set.Spec)
}

// ruleSetContent reads a set: its state, and its rules when they are
// known. A remote list without a copy starts downloading.
func (s *Server) ruleSetContent(spec ruleset.Spec) (SourceState, *profile.RuleSet) {
	if spec.Kind == ruleset.Manual {
		set, err := s.manualRuleSet(spec)
		if err != nil {
			return SourceState{Status: "error", Error: err.Error()}, nil
		}
		return SourceState{Status: "local", Count: set.Count(), Skipped: len(set.Skipped), Format: set.Format}, set
	}
	req := spec.Request()
	st, sn := s.snapshotState(req)
	if sn == nil {
		return st, nil
	}
	set, err := s.ruleSet(req, sn, spec.Behavior)
	if err != nil {
		st.Status, st.Error = "error", err.Error()
		return st, nil
	}
	st.Count, st.Skipped, st.Format = set.Count(), len(set.Skipped), set.Format
	return st, set
}

// manualRuleSet reads a list written by hand, once for every content.
func (s *Server) manualRuleSet(spec ruleset.Spec) (*profile.RuleSet, error) {
	sum := sha256.Sum256([]byte(spec.Text))
	v, err := s.cache.get("m:"+spec.Behavior+":"+hex.EncodeToString(sum[:]), func() (any, error) {
		return profile.InlineRuleSet(spec.Behavior, spec.Lines())
	})
	set, _ := v.(*profile.RuleSet)
	return set, err
}

// deviceRuleSet returns the rules devices get from a set of the library,
// from Mio's copy as it is.
func (s *Server) deviceRuleSet(id string) (*profile.RuleSet, error) {
	set, err := s.loadRuleSet(id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errUnknownRuleSet
	}
	if err != nil {
		return nil, err
	}
	if set.Kind == ruleset.Manual {
		return s.manualRuleSet(set.Spec)
	}
	req := set.Request()
	sn := s.fetcher.State(req)
	if sn == nil || sn.Fetched == 0 {
		if sn != nil && sn.Error != "" {
			return nil, errors.New("下载失败：" + sn.Error)
		}
		return nil, errors.New("尚未成功下载")
	}
	return s.ruleSet(req, sn, set.Behavior)
}

// logRuleSet names a set in log attributes, without its address.
func logRuleSet(set *ruleset.Set) []any {
	attrs := []any{"ruleset", set.Name, "ruleset_id", set.ID}
	if set.Kind == ruleset.Remote {
		attrs = append(attrs, "origin", logs.Origin(set.URL))
	}
	return attrs
}

func (s *Server) ruleSetView(set *ruleset.Set) (*v1.RuleSet, error) {
	st, rules := s.ruleSetContent(set.Spec)
	users, err := s.store.ProfilesMentioning(ruleset.Ref(set.ID))
	if err != nil {
		return nil, err
	}
	return &v1.RuleSet{Id: set.ID, Spec: &v1.RuleSetSpec{
		Name: set.Name, Kind: ruleKinds[set.Kind], Behavior: behaviors[set.Behavior], Note: set.Note, Url: set.URL,
		IntervalSeconds: int32(set.Interval), Text: set.Text,
	}, State: stateMessage(st), Users: users, Resolves: rules != nil && rules.Resolves(), Created: set.Created, Updated: set.Updated}, nil
}

func (s *Server) ListRuleSets(context.Context, *v1.ListRuleSetsRequest) (*v1.ListRuleSetsResponse, error) {
	list, err := s.libraryRuleSets()
	if err != nil {
		return nil, err
	}
	out := make([]*v1.RuleSet, 0, len(list))
	for _, set := range list {
		v, err := s.ruleSetView(set)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return &v1.ListRuleSetsResponse{RuleSets: out}, nil
}

var behaviorLabels = map[string]string{"domain": "域名", "ipcidr": "IP 段", "classical": "完整规则"}

// checkRuleSet reports what keeps a spec from being saved.
func (s *Server) checkRuleSet(spec ruleset.Spec) error {
	if err := spec.Validate(); err != nil {
		return badRequest(err.Error())
	}
	// Devices of every profile using it would match nothing.
	st, set := s.ruleSetContent(spec)
	if set != nil && set.Count() == 0 {
		if st.Status == "local" {
			return badRequest(fmt.Sprintf("未找到符合「%s」类型的规则", behaviorLabels[spec.Behavior]))
		}
		return badRequest(fmt.Sprintf("此列表未包含符合「%s」类型的规则", behaviorLabels[spec.Behavior]))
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
	e, err := s.store.CreateEntry(store.RuleSets, spec.Name, encodeRuleSet(spec))
	if err != nil {
		return nil, err
	}
	set, err := decodeRuleSet(e)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加规则集", logRuleSet(set)...)
	view, err := s.ruleSetView(set)
	return &v1.CreateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) UpdateRuleSet(_ context.Context, req *v1.UpdateRuleSetRequest) (*v1.UpdateRuleSetResponse, error) {
	old, err := s.loadRuleSet(req.Id)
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
	if err := s.store.UpdateEntry(store.RuleSets, old.ID, spec.Name, encodeRuleSet(spec)); err != nil {
		return nil, err
	}
	set, err := s.loadRuleSet(old.ID)
	if err != nil {
		return nil, err
	}
	attrs := logRuleSet(set)
	if old.Name != set.Name {
		attrs = append(attrs, "was", old.Name)
	}
	slog.Info("已修改规则集", attrs...)
	view, err := s.ruleSetView(set)
	return &v1.UpdateRuleSetResponse{RuleSet: view}, err
}

func (s *Server) deleteRuleSet(id string) error {
	set, err := s.loadRuleSet(id)
	if err != nil {
		return err
	}
	users, err := s.store.ProfilesMentioning(ruleset.Ref(id))
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return connect.Errorf(connect.CodeFailedPrecondition, "「%s」仍引用此规则集，请先移除相关引用", strings.Join(users, "」「"))
	}
	if err := s.store.DeleteEntry(store.RuleSets, id); err != nil {
		return err
	}
	slog.Info("已删除规则集", logRuleSet(set)...)
	return nil
}

// refreshRuleSet downloads a remote list now.
func (s *Server) RefreshRuleSet(ctx context.Context, req *v1.RefreshRuleSetRequest) (*v1.RefreshRuleSetResponse, error) {
	set, err := s.loadRuleSet(req.Id)
	if err != nil {
		return nil, err
	}
	if set.Kind == ruleset.Remote {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, set.Request())
	}
	view, err := s.ruleSetView(set)
	return &v1.RefreshRuleSetResponse{RuleSet: view}, err
}

// librarian adds the sets adopting asks for to the library, taking what the
// library has where it can.
type librarian struct {
	s    *Server
	sets []*ruleset.Set
	// byName takes a set of the same name and kind for one of a template,
	// which may have been edited since.
	byName          bool
	created, reused []string
}

func (s *Server) librarian(byName bool) (*librarian, error) {
	sets, err := s.libraryRuleSets()
	if err != nil {
		return nil, err
	}
	return &librarian{s: s, sets: sets, byName: byName, created: []string{}, reused: []string{}}, nil
}

func (l *librarian) add(spec ruleset.Spec) (string, string, error) {
	spec.Clean()
	found := slices.IndexFunc(l.sets, func(set *ruleset.Set) bool { return set.Same(spec) })
	if found < 0 && l.byName {
		found = slices.IndexFunc(l.sets, func(set *ruleset.Set) bool {
			return set.Name == spec.Name && set.Kind == spec.Kind && set.Behavior == spec.Behavior
		})
	}
	if found >= 0 {
		set := l.sets[found]
		if !slices.Contains(l.reused, set.Name) {
			l.reused = append(l.reused, set.Name)
		}
		return set.ID, set.Name, nil
	}
	base := spec.Name
	for i := 2; slices.ContainsFunc(l.sets, func(set *ruleset.Set) bool { return set.Name == spec.Name }); i++ {
		spec.Name = base + " " + strconv.Itoa(i)
	}
	if err := spec.Validate(); err != nil {
		return "", "", fmt.Errorf("规则集「%s」：%w", spec.Name, err)
	}
	e, err := l.s.store.CreateEntry(store.RuleSets, spec.Name, encodeRuleSet(spec))
	if err != nil {
		return "", "", err
	}
	set, err := decodeRuleSet(e)
	if err != nil {
		return "", "", err
	}
	l.sets = append(l.sets, set)
	l.created = append(l.created, set.Name)
	return set.ID, set.Name, nil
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
	view := &v1.PreviewRuleSetResponse{State: stateMessage(state)}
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
