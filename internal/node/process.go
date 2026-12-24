package node

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dlclark/regexp2"
)

// Patterns are regular expressions in Mihomo's dialect (.NET style, through
// regexp2), as in the backtick-separated filters of providers and groups.
type Patterns []*regexp2.Regexp

// ParsePatterns compiles a backtick-separated list. No patterns is nil.
func ParsePatterns(list string) (Patterns, error) {
	if list == "" {
		return nil, nil
	}
	var out Patterns
	for part := range strings.SplitSeq(list, "`") {
		re, err := regexp2.Compile(part, regexp2.None)
		if err != nil {
			return nil, fmt.Errorf("正则表达式 %q 有误：%s", part, err.Error())
		}
		out = append(out, re)
	}
	return out, nil
}

// Match reports whether re matches s; a nil re matches everything.
func Match(re *regexp2.Regexp, s string) bool {
	if re == nil {
		return true
	}
	ok, _ := re.MatchString(s)
	return ok
}

// MatchAny reports whether any of the patterns matches s.
func (p Patterns) MatchAny(s string) bool {
	return slices.ContainsFunc(p, func(re *regexp2.Regexp) bool { return Match(re, s) })
}

// Rules is how a provider keeps and renames the nodes of its source, the
// way Mihomo's proxy-provider does it.
type Rules struct {
	// KeepDuplicates preserves distinct library nodes renamed to the same
	// name. The profile disambiguates their final names during placement.
	KeepDuplicates bool
	// Filter keeps nodes whose name matches, pattern by pattern in order.
	Filter string
	// ExcludeFilter drops nodes whose name matches.
	ExcludeFilter string
	// ExcludeType drops nodes of these types, separated by "|".
	ExcludeType string
	// DialerProxy is set on every node kept.
	DialerProxy string
	// Override sets fields on every node kept, and renames them through
	// proxy-name, additional-prefix and additional-suffix.
	Override map[string]any
	// Flag is Mio's own: FlagAdd or FlagRemove, applied after proxy-name.
	// An added flag goes in front of the prefix.
	Flag string
}

// Outcome is what processing does with one node of the source.
type Outcome struct {
	// Index identifies this row before filtering or reordering.
	Index int
	// Name is the node's name in the source.
	Name   string
	Source Node
	// Node is what devices get, rules applied; nil when the node is left
	// out.
	Node Node
	// Dropped says why the node is left out: "type" (ExcludeType),
	// "exclude" (ExcludeFilter), "filter" (no filter matches) or
	// "duplicate" (an earlier node has the same name).
	Dropped string
}

// Process keeps and renames nodes like Mihomo's provider parser: every
// filter in order, then exclude-type, exclude-filter, dialer-proxy and
// override, with Mio's flags. Names are deduplicated by their original
// value. Kept nodes come first, in Mihomo's order, then the dropped ones in
// source order. The source is not modified.
func Process(nodes []Node, r Rules) ([]Outcome, error) {
	filters, err := ParsePatterns(r.Filter)
	if err != nil {
		return nil, err
	}
	excludes, err := ParsePatterns(r.ExcludeFilter)
	if err != nil {
		return nil, err
	}
	var excludeTypes []string
	if r.ExcludeType != "" {
		excludeTypes = strings.Split(r.ExcludeType, "|")
	}
	renames, err := nameRules(r.Override)
	if err != nil {
		return nil, err
	}
	reasons := make([]string, len(nodes))
	for i, n := range nodes {
		name := Str(n["name"])
		switch {
		case slices.ContainsFunc(excludeTypes, func(t string) bool { return strings.EqualFold(Str(n["type"]), t) }):
			reasons[i] = "type"
		case excludes.MatchAny(name):
			reasons[i] = "exclude"
		case filters != nil && !filters.MatchAny(name):
			reasons[i] = "filter"
		}
	}
	if filters == nil {
		filters = Patterns{nil}
	}
	out := make([]Outcome, 0, len(nodes))
	kept := make([]bool, len(nodes))
	seen := map[string]bool{}
	for _, filter := range filters {
		for i, n := range nodes {
			name := Str(n["name"])
			if kept[i] || reasons[i] != "" || (!r.KeepDuplicates && seen[name]) || !Match(filter, name) {
				continue
			}
			seen[name], kept[i] = true, true
			m := maps.Clone(n)
			if r.DialerProxy != "" {
				m["dialer-proxy"] = r.DialerProxy
			}
			applyOverride(m, r.Override, renames, r.Flag)
			out = append(out, Outcome{Index: i, Name: name, Source: n, Node: m})
		}
	}
	if _, set := r.Override["dialer-proxy"]; !set && r.DialerProxy == "" {
		followRenames(out)
	}
	for i, n := range nodes {
		if !kept[i] {
			out = append(out, Outcome{Index: i, Name: Str(n["name"]), Source: n, Dropped: cmp.Or(reasons[i], "duplicate")})
		}
	}
	return out, nil
}

// followRenames has nodes that connect through another of the list go on to
// do so, whatever that one is called now.
func followRenames(kept []Outcome) {
	now := map[string]string{}
	for _, o := range kept {
		if _, ok := now[o.Name]; !ok {
			now[o.Name] = Str(o.Node["name"])
		}
	}
	for _, o := range kept {
		if name, ok := now[Str(o.Source["dialer-proxy"])]; ok {
			o.Node["dialer-proxy"] = name
		}
	}
}

// Kept returns the transformed nodes in output order, omitting rejected rows.
func Kept(outcomes []Outcome) []Node {
	out := make([]Node, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Node != nil {
			out = append(out, o.Node)
		}
	}
	return out
}

// CheckOverride reports a proxy-name rule that does not compile.
func CheckOverride(override map[string]any) error {
	_, err := nameRules(override)
	return err
}

type rename struct {
	pattern *regexp2.Regexp
	target  string
}

func nameRules(override map[string]any) ([]rename, error) {
	list, _ := override["proxy-name"].([]any)
	var out []rename
	for _, item := range list {
		m, _ := item.(map[string]any)
		pattern := Str(m["pattern"])
		re, err := regexp2.Compile(pattern, regexp2.None)
		if err != nil {
			return nil, fmt.Errorf("override.proxy-name 的正则 %q 有误", pattern)
		}
		out = append(out, rename{re, Str(m["target"])})
	}
	return out, nil
}

// The override keys Mihomo copies onto every node.
var overrideKeys = []string{"tfo", "mptcp", "udp", "udp-over-tcp", "up", "down", "dialer-proxy",
	"skip-cert-verify", "name-cert-verify", "interface-name", "routing-mark", "ip-version"}

func applyOverride(m Node, override map[string]any, renames []rename, flagMode string) {
	for _, key := range overrideKeys {
		if v, ok := override[key]; ok && (key != "udp" || mayRelayUDP(m)) {
			m[key] = v
		}
	}
	name := Str(m["name"])
	for _, r := range renames {
		if replaced, err := r.pattern.Replace(name, r.target, 0, -1); err == nil {
			name = replaced
		}
	}
	name, flag := flagged(name, flagMode)
	if prefix, ok := override["additional-prefix"]; ok {
		name = Str(prefix) + name
	}
	if suffix, ok := override["additional-suffix"]; ok {
		name += Str(suffix)
	}
	if flag != "" {
		name = flag + " " + name
	}
	m["name"] = name
}

// mayRelayUDP is false for the nodes Mihomo refuses with UDP switched on:
// the first versions of Snell have none.
func mayRelayUDP(n Node) bool { return Str(n["type"]) != "snell" || Int(n["version"]) > 2 }
