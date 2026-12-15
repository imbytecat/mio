package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
)

// The rule library: the rule sets every profile's rules match on.

func (s *Server) ruleSetRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/rulesets", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return s.ruleSetViews()
	}))
	api.HandleFunc("POST /api/rulesets", s.admin(withBody(s.createRuleSet)))
	api.HandleFunc("POST /api/rulesets/order", s.admin(withBody(func(_ *http.Request, b struct{ IDs []string }) (any, error) {
		return nil, s.store.ReorderEntries(store.RuleSets, b.IDs)
	})))
	api.HandleFunc("POST /api/rulesets/adopt", s.admin(withBody(s.adoptRules)))
	api.HandleFunc("PUT /api/rulesets/{id}", s.admin(withBody(s.updateRuleSet)))
	api.HandleFunc("DELETE /api/rulesets/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.deleteRuleSet(r.PathValue("id"))
	}))
	api.HandleFunc("POST /api/rulesets/{id}/refresh", s.admin(s.refreshRuleSet))
	api.HandleFunc("POST /api/preview/ruleset", s.admin(withBody(s.previewRuleSet)))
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
	errNotInLibrary   = errors.New("写在配置里，需要移入规则库")
	errUnknownRuleSet = errors.New("用的规则集合不在规则库里，可能已被删除")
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
		return nil, errors.New("还没有下载成功")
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

// ruleSetView is a set as the panel lists it.
type ruleSetView struct {
	*ruleset.Set
	State SourceState `json:"state"`
	// Resolves says the set matches on IP addresses, which a domain only
	// has once it is resolved.
	Resolves bool `json:"resolves"`
	// Users names the profiles that use the set, in their draft or
	// published version.
	Users []string `json:"users"`
}

func (s *Server) ruleSetView(set *ruleset.Set) (ruleSetView, error) {
	st, rules := s.ruleSetContent(set.Spec)
	users, err := s.store.ProfilesMentioning(ruleset.Ref(set.ID))
	if err != nil {
		return ruleSetView{}, err
	}
	return ruleSetView{Set: set, State: st, Resolves: rules != nil && rules.Resolves(), Users: users}, nil
}

func (s *Server) ruleSetViews() ([]ruleSetView, error) {
	list, err := s.libraryRuleSets()
	if err != nil {
		return nil, err
	}
	out := make([]ruleSetView, 0, len(list))
	for _, set := range list {
		v, err := s.ruleSetView(set)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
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
	st, set := s.ruleSetContent(spec)
	if set != nil && set.Count() == 0 {
		if st.Status == "local" {
			return badRequest(fmt.Sprintf("没有一行能放进「%s」类型的集合", behaviorLabels[spec.Behavior]))
		}
		return badRequest(fmt.Sprintf("这个列表没有一行能放进「%s」类型的集合", behaviorLabels[spec.Behavior]))
	}
	return nil
}

func (s *Server) createRuleSet(_ *http.Request, spec ruleset.Spec) (any, error) {
	spec.Clean()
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
	slog.Info("已添加规则集合", logRuleSet(set)...)
	return s.ruleSetView(set)
}

func (s *Server) updateRuleSet(r *http.Request, spec ruleset.Spec) (any, error) {
	old, err := s.loadRuleSet(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	spec.Clean()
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
	slog.Info("已修改规则集合", attrs...)
	return s.ruleSetView(set)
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
		return apiError{http.StatusConflict, fmt.Sprintf("「%s」还在用这个规则集合，先从这些配置的规则里去掉它", strings.Join(users, "」「"))}
	}
	if err := s.store.DeleteEntry(store.RuleSets, id); err != nil {
		return err
	}
	slog.Info("已删除规则集合", logRuleSet(set)...)
	return nil
}

// refreshRuleSet downloads a remote list now.
func (s *Server) refreshRuleSet(_ http.ResponseWriter, r *http.Request) (any, error) {
	set, err := s.loadRuleSet(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if set.Kind == ruleset.Remote {
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, set.Request())
	}
	return s.ruleSetView(set)
}

// What adopting a config's rules did to the library.
type adoption struct {
	Text    string   `json:"text"`
	Created []string `json:"created"`
	Reused  []string `json:"reused"`
}

// adoptRules moves what a config writes itself into the library, see
// profile.Adopt, and returns the config using the library instead.
func (s *Server) adoptRules(_ *http.Request, b struct{ Text string }) (any, error) {
	if _, err := profile.Parse([]byte(b.Text)); err != nil {
		return nil, badRequest(err.Error())
	}
	l, err := s.librarian(false)
	if err != nil {
		return nil, err
	}
	out, err := profile.Adopt([]byte(b.Text), l.add)
	if err != nil {
		return nil, err
	}
	l.log()
	return adoption{Text: string(out), Created: l.created, Reused: l.reused}, nil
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
		return "", "", fmt.Errorf("规则集合「%s」：%w", spec.Name, err)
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

func (l *librarian) log() {
	if len(l.created)+len(l.reused) > 0 {
		slog.Info("已把配置里的规则移入规则库", "created", len(l.created), "reused", len(l.reused))
	}
}

// How much of a rule set a preview carries. Searching reaches the rest.
const (
	previewEntries = 2000
	previewSkipped = 100
)

type ruleSetPreviewRequest struct {
	Spec  ruleset.Spec `json:"spec"`
	Query string       `json:"query"`
}

type ruleSetEntry struct {
	Entry string `json:"entry"`
	// From is the line the entry was converted from, when it differs.
	From string `json:"from,omitempty"`
}

type ruleSetSkips struct {
	Kind   string   `json:"kind"`
	Reason string   `json:"reason"`
	Count  int      `json:"count"`
	Lines  []string `json:"lines"`
}

// ruleSetPreview is how Mio reads a set being edited: what devices get,
// and every line left out with the reason.
type ruleSetPreview struct {
	State SourceState `json:"state"`
	// Fit is the behavior that uses the most lines; Keeps how many lines
	// each behavior uses.
	Fit       string         `json:"fit,omitempty"`
	Keeps     map[string]int `json:"keeps"`
	Converted int            `json:"converted"`
	Resolves  bool           `json:"resolves"`
	// Matched counts the entries the query finds; Entries are the first.
	Matched int            `json:"matched"`
	Entries []ruleSetEntry `json:"entries"`
	Skipped []ruleSetSkips `json:"skipped"`
}

// The order skipped lines are listed in: what changing the behavior fixes
// first, what is merely repeated last.
var skipOrder = []string{profile.Misfit, rule.Unsupported, rule.Invalid, rule.Ignored}

func (s *Server) previewRuleSet(_ *http.Request, b ruleSetPreviewRequest) (any, error) {
	spec := b.Spec
	spec.Clean()
	view := ruleSetPreview{Keeps: map[string]int{}, Entries: []ruleSetEntry{}, Skipped: []ruleSetSkips{}}
	if !slices.Contains(ruleset.Behaviors, spec.Behavior) {
		view.State = SourceState{Status: "error", Error: "内容类型只能是域名、IP 段或完整规则"}
		return view, nil
	}
	var set *profile.RuleSet
	view.State, set = s.ruleSetContent(spec)
	if set == nil {
		return view, nil
	}
	view.Fit, view.Keeps, view.Resolves = set.Fit(), set.Keeps, set.Resolves()
	query := strings.ToLower(strings.TrimSpace(b.Query))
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
			view.Entries = append(view.Entries, ruleSetEntry{Entry: entry, From: from})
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
			view.Skipped = append(view.Skipped, ruleSetSkips{Kind: sk.Kind, Reason: sk.Reason, Lines: []string{}})
		}
		g := &view.Skipped[i]
		g.Count++
		if len(g.Lines) < previewSkipped {
			g.Lines = append(g.Lines, sk.Line)
		}
	}
	slices.SortStableFunc(view.Skipped, func(a, b ruleSetSkips) int {
		if d := slices.Index(skipOrder, a.Kind) - slices.Index(skipOrder, b.Kind); d != 0 {
			return d
		}
		return b.Count - a.Count
	})
	return view, nil
}
