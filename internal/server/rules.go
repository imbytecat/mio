package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

// How much of a rule set a preview carries. Searching reaches the rest.
const (
	previewEntries = 2000
	previewSkipped = 100
)

type ruleSetRequest struct {
	// Provider is a rule-provider's settings as the editor has them.
	Provider map[string]any `json:"provider"`
	Query    string         `json:"query"`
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

// RuleSetView is how Mio reads one rule-provider: what devices get, and
// every line left out with the reason.
type RuleSetView struct {
	State SourceState `json:"state"`
	// Fit is the behavior that uses the most lines; Keeps how many lines
	// each behavior uses.
	Fit       string         `json:"fit,omitempty"`
	Keeps     map[string]int `json:"keeps"`
	Converted int            `json:"converted"`
	// Matched counts the entries the query finds; Entries are the first.
	Matched int            `json:"matched"`
	Entries []ruleSetEntry `json:"entries"`
	Skipped []ruleSetSkips `json:"skipped"`
}

// The order skipped lines are listed in: what changing the behavior fixes
// first, what is merely repeated last.
var skipOrder = []string{profile.Misfit, rule.Unsupported, rule.Invalid, rule.Ignored}

func (s *Server) ruleSetView(_ *http.Request, b ruleSetRequest) (any, error) {
	state, set := s.ruleState(profile.ReadRuleProvider("", b.Provider))
	view := RuleSetView{State: state, Keeps: map[string]int{}, Entries: []ruleSetEntry{}, Skipped: []ruleSetSkips{}}
	if set == nil {
		return view, nil
	}
	view.Fit, view.Keeps = set.Fit(), set.Keeps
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
