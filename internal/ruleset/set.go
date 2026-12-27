package ruleset

import (
	"cmp"
	"errors"
	"slices"

	"github.com/imbytecat/mio/internal/rule"
)

// Set is what a list holds: rules, whatever the app it was written for. A
// list does not say what it is a list of, and nobody has to: Mihomo has sets
// of several kinds, and the rules tell which of them fits.
type Set struct {
	// Format names what the list was written for.
	Format string
	Rules  []rule.Rule
	// Skipped are the lines without a rule for a set.
	Skipped []rule.Skip
}

// Read reads a downloaded list.
func Read(body []byte) (*Set, error) {
	list, err := rule.Parse(body)
	if err != nil {
		return nil, err
	}
	return newSet(list), nil
}

// ReadLines reads a list written by hand, or the payload of a rule-provider.
func ReadLines(lines []string) *Set { return newSet(rule.ParsePayload(lines)) }

func newSet(list *rule.List) *Set {
	s := &Set{Format: list.Format, Rules: make([]rule.Rule, 0, len(list.Rules)), Skipped: list.Skipped}
	seen := make(map[string]bool, len(list.Rules))
	for _, r := range list.Rules {
		text := r.String()
		kind, reason := refused(r, text)
		if kind == "" && seen[text] {
			kind, reason = rule.Ignored, "和前面的条目重复"
		}
		if kind != "" {
			s.Skipped = append(s.Skipped, rule.Skip{Line: r.Line, Kind: kind, Reason: reason})
			continue
		}
		seen[text] = true
		s.Rules = append(s.Rules, r)
	}
	return s
}

// Resolves reports whether Mihomo looks up the addresses of names to compare
// them with the set. A rule on the set may say not to.
func (s *Set) Resolves() bool { return slices.ContainsFunc(s.Rules, rule.Rule.Resolves) }

// HasAddresses reports whether there are addresses in the set, by themselves.
func (s *Set) HasAddresses() bool {
	return slices.ContainsFunc(s.Rules, func(r rule.Rule) bool { return r.Type == rule.IPCIDR })
}

// OnlyAddresses reports whether there is nothing in the set but addresses,
// so that no name is in it.
func (s *Set) OnlyAddresses() bool {
	return len(s.Rules) > 0 && !slices.ContainsFunc(s.Rules, func(r rule.Rule) bool { return r.Type != rule.IPCIDR })
}

// What is a part of a config rather than a set.
var refusals = map[string]string{
	rule.Match:      "规则集中不能有默认规则（MATCH、FINAL）",
	"RULE-SET":      "规则集中不能使用其他规则集",
	rule.SrcRuleSet: "规则集中不能使用其他规则集",
	"SUB-RULE":      "规则集中不能使用子规则",
}

// refused says why no set can have a rule, text being how it is written;
// nothing when one can.
func refused(r rule.Rule, text string) (kind, reason string) {
	for part := range r.All() {
		if reason := cmp.Or(refusals[part.Type], rule.Foreign[part.Type]); reason != "" {
			if len(r.Rules) > 0 {
				reason = "逻辑规则中的条件：" + reason
			}
			return rule.Unsupported, reason
		}
	}
	if !r.InLine(text) {
		return rule.Invalid, rule.NotInLine
	}
	return "", ""
}

// usable fails for a list without a rule.
func (s *Set) usable() error {
	switch {
	case len(s.Rules) > 0:
		return nil
	case len(s.Skipped) > 0:
		return errors.New("没有可以使用的规则：" + s.Skipped[0].Reason)
	}
	return errors.New("没有可以使用的规则")
}
