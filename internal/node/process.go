package node

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/imbytecat/mio/internal/pattern"
)

// Patterns are the expressions of the filters of providers and groups, which
// have a backtick between them.
type Patterns []*regexp2.Regexp

// parsePatterns compiles a backtick-separated list. No patterns is nil.
func parsePatterns(list string) (Patterns, error) {
	if list == "" {
		return nil, nil
	}
	var out Patterns
	for part := range strings.SplitSeq(list, "`") {
		re, err := pattern.Compile(part, regexp2.None)
		if err != nil {
			return nil, err
		}
		out = append(out, re)
	}
	return out, nil
}

func match(re *regexp2.Regexp, s string) bool {
	ok, _ := re.MatchString(s)
	return ok
}

// matchAny reports whether any of the patterns matches s.
func (p Patterns) matchAny(s string) bool {
	return slices.ContainsFunc(p, func(re *regexp2.Regexp) bool { return match(re, s) })
}

// RuleError is what is wrong with an expression of a Processing.
type RuleError struct {
	// Key is what a config has it under.
	Key string
	Err error
}

func (e *RuleError) Error() string { return e.Key + " 的" + e.Err.Error() }

// Filter picks some of a list of nodes. Sources of the library, the sources
// a profile uses and its groups all have one, written the same way.
type Filter struct {
	keep, drop Patterns
	types      []string
	// singles has the expressions of drop, as they are written.
	singles map[string]bool
}

// Mihomo has other names for these types where a group leaves out types.
var typeNames = map[string]string{"shadowsocks": "ss", "shadowsocksr": "ssr", "gostrelay": "gost-relay"}

func typeOf(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return cmp.Or(typeNames[name], name)
}

// NewFilter reads what a config has as filter, exclude-filter and
// exclude-type: patterns for the names to keep and to leave out, and the
// types to leave out with a "|" between them. All of it may be empty.
func NewFilter(filter, excludeFilter, excludeType string) (*Filter, error) {
	keep, err := parsePatterns(filter)
	if err != nil {
		return nil, &RuleError{"filter", err}
	}
	drop, err := parsePatterns(excludeFilter)
	if err != nil {
		return nil, &RuleError{"exclude-filter", err}
	}
	f := &Filter{keep: keep, drop: drop, singles: map[string]bool{}}
	for part := range strings.SplitSeq(excludeFilter, "`") {
		f.singles[part] = true
	}
	for name := range strings.SplitSeq(excludeType, "|") {
		if name = typeOf(name); name != "" {
			f.types = append(f.types, name)
		}
	}
	return f, nil
}

// dropped says what leaves a node out, see Outcome; "" for one to keep.
func (f *Filter) dropped(name, kind string) string {
	switch {
	case f.singles[only(name)]:
		return Disabled
	case slices.Contains(f.types, typeOf(kind)):
		return "exclude-type"
	case f.drop.matchAny(name):
		return "exclude-filter"
	case f.keep != nil && !f.keep.matchAny(name):
		return "filter"
	}
	return ""
}

// only is an expression for one name. In a filter that leaves nodes out, it
// switches that one off. The panel writes the same.
func only(name string) string {
	return "^" + strings.ReplaceAll(regexp.QuoteMeta(name), "`", `\x60`) + "$"
}

// Single has a filter that leaves nodes out switch the one with a name off, or
// on again.
func Single(filter, name string, off bool) string {
	parts, one := strings.Split(filter, "`"), only(name)
	switch {
	case slices.Contains(parts, one) == off:
		return filter
	case off && filter == "":
		return one
	case off:
		return filter + "`" + one
	}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == one }), "`")
}

// Pick gives the places of the nodes to keep in a list of n, in the order
// of the patterns to keep and then of the list. at tells the name and the
// type of a node.
func (f *Filter) Pick(n int, at func(i int) (name, kind string)) []int {
	names, left := make([]string, n), make([]int, 0, n)
	for i := range n {
		name, kind := at(i)
		if names[i] = name; f.dropped(name, kind) == "" {
			left = append(left, i)
		}
	}
	return f.order(left, func(i int) string { return names[i] })
}

// order sorts the places of nodes by the first pattern to keep that matches.
func (f *Filter) order(places []int, name func(i int) string) []int {
	if len(f.keep) < 2 {
		return places
	}
	out := make([]int, 0, len(places))
	for _, re := range f.keep {
		rest := places[:0]
		for _, i := range places {
			if match(re, name(i)) {
				out = append(out, i)
			} else {
				rest = append(rest, i)
			}
		}
		places = rest
	}
	return out
}

// Rename replaces what Pattern matches in names by Target, which can refer to
// groups as $1.
type Rename struct {
	Pattern string `json:"pattern"`
	Target  string `json:"target"`
}

// Processing is what happens to the nodes of a source, in the order of the
// fields. A source of the library has one, and the way a profile uses it
// another, as Mihomo's proxy-providers do. An empty one leaves nodes as they
// are.
type Processing struct {
	// Which nodes are kept, see NewFilter.
	Filter        string `json:"filter,omitempty"`
	ExcludeFilter string `json:"excludeFilter,omitempty"`
	ExcludeType   string `json:"excludeType,omitempty"`
	// What they are called. Flag is FlagAdd or FlagRemove; one that is added
	// goes in front of the prefix.
	Rename []Rename `json:"rename,omitempty"`
	Flag   string   `json:"flag,omitempty"`
	Prefix string   `json:"prefix,omitempty"`
	Suffix string   `json:"suffix,omitempty"`
	// Set has settings every node gets: those in Settable, and MLKEM.
	Set map[string]bool `json:"set,omitempty"`

	// These depend on where the nodes are used, so only a profile has them.
	// Extra has more settings for every node of a type that knows them, such as
	// the network interface. Dialer is the outbound each connects through.
	Extra  map[string]any `json:"-"`
	Dialer string         `json:"-"`
}

// Settable are the settings a source can give its nodes, in the library and
// where a profile uses it.
var Settable = []string{"udp", "tfo", "mptcp", "skip-cert-verify"}

// MLKEM is the setting for REALITY whose server knows the key exchange
// X25519MLKEM768. Xray does since 25.5.16 and refuses clients without it since
// 26.9.9, sing-box does since 1.12. Mihomo goes without unless told, as many
// servers from before cannot connect with it. Only the library has it for a
// whole source: a provider of Mihomo's has none, and it is about the servers.
const MLKEM = "support-x25519mlkem768"

// Unreadable are the expressions that cannot be read.
func (p Processing) Unreadable() []*RuleError {
	var out []*RuleError
	for _, part := range [][2]string{{"filter", p.Filter}, {"exclude-filter", p.ExcludeFilter}} {
		if _, err := parsePatterns(part[1]); err != nil {
			out = append(out, &RuleError{part[0], err})
		}
	}
	if _, err := p.renames(); err != nil {
		out = append(out, err)
	}
	return out
}

// Check reports the first thing that cannot be done, an expression that
// cannot be read as a RuleError.
func (p Processing) Check() error {
	for key := range p.Set {
		if !slices.Contains(Settable, key) && key != MLKEM {
			return fmt.Errorf("不能统一设置 %s", key)
		}
	}
	if p.Flag != "" && p.Flag != FlagAdd && p.Flag != FlagRemove {
		return fmt.Errorf("国旗设置无效：%s", p.Flag)
	}
	if list := p.Unreadable(); len(list) > 0 {
		return list[0]
	}
	return nil
}

// renames are the patterns of Rename.
func (p Processing) renames() ([]*regexp2.Regexp, *RuleError) {
	out := make([]*regexp2.Regexp, len(p.Rename))
	for i, r := range p.Rename {
		re, err := pattern.Compile(r.Pattern, regexp2.None)
		if err != nil {
			return nil, &RuleError{"override.proxy-name", err}
		}
		out[i] = re
	}
	return out, nil
}

// Same reports whether two do the same.
func (p Processing) Same(o Processing) bool {
	return p.Filter == o.Filter && p.ExcludeFilter == o.ExcludeFilter && p.ExcludeType == o.ExcludeType &&
		slices.Equal(p.Rename, o.Rename) && p.Flag == o.Flag && p.Prefix == o.Prefix && p.Suffix == o.Suffix &&
		maps.Equal(p.Set, o.Set) && maps.Equal(p.Extra, o.Extra) && p.Dialer == o.Dialer
}

// Outcome is what processing does with one node of the source.
type Outcome struct {
	// Index identifies this row before filtering or reordering.
	Index int
	// Name is the node's name in the source.
	Name   string
	Source Node
	// Node is what becomes of it. One that is left out has what it would be, and
	// is Off.
	Node Node
	// Dropped is what a config has the setting under that leaves the node out:
	// filter, exclude-filter or exclude-type; dialer-proxy when the node it
	// connects through is, and Disabled when it is switched off itself, be it by
	// its name in exclude-filter. It is "" for one that is kept.
	Dropped string
}

// Off reports whether devices do without a node: it is switched off, or left out
// by a filter.
func Off(n Node) bool { return n[Disabled] != nil }

// LeftOut reports whether a filter does that, also when it is for this node only.
// Any other that is off is one of those that are left, only out of use for now.
func LeftOut(n Node) bool {
	_, by := n[Disabled].(string)
	return by
}

// Process does what p says with nodes. They come in the order the filter gives
// them, those that are switched off where they would be, and behind them those
// that filters leave out, in source order. Renaming can give several the same
// name. The source is not modified.
func Process(nodes []Node, p Processing) ([]Outcome, error) {
	filter, err := NewFilter(p.Filter, p.ExcludeFilter, p.ExcludeType)
	if err != nil {
		return nil, err
	}
	renames, bad := p.renames()
	if bad != nil {
		return nil, bad
	}
	all, left, off := make([]Outcome, len(nodes)), make([]bool, len(nodes)), make([]bool, len(nodes))
	for i, n := range nodes {
		o := Outcome{Index: i, Name: Str(n["name"]), Source: n, Node: maps.Clone(n)}
		if o.Dropped = filter.dropped(o.Name, Str(n["type"])); LeftOut(n) {
			o.Dropped = Str(n[Disabled])
		}
		p.apply(o.Node, renames)
		all[i], left[i] = o, o.Dropped != ""
	}
	// A node cannot do without the one it connects through.
	if p.Dialer == "" {
		strand(nodes, left)
	}
	for i, n := range nodes {
		off[i] = left[i] || Off(n)
	}
	if p.Dialer == "" {
		strand(nodes, off)
	}
	var there []int
	for i, n := range nodes {
		o := &all[i]
		if off[i] {
			o.Dropped, o.Node[Disabled] = cmp.Or(o.Dropped, "dialer-proxy"), true
		}
		if left[i] {
			o.Node[Disabled] = o.Dropped
		} else {
			there = append(there, i)
		}
		if Bool(n[Disabled]) {
			o.Dropped = Disabled
		}
	}
	out := make([]Outcome, 0, len(nodes))
	for _, i := range filter.order(there, func(i int) string { return all[i].Name }) {
		out = append(out, all[i])
	}
	if p.Dialer == "" {
		followRenames(out)
	}
	for i, o := range all {
		if left[i] {
			out = append(out, o)
		}
	}
	return out, nil
}

// strand marks the nodes that connect through one that is gone as gone too,
// and so on. others are the names of more that are, which are not in the list.
func strand(nodes []Node, gone []bool, others ...string) {
	for more := true; more; {
		more = false
		there := map[string]bool{}
		for _, name := range others {
			there[name] = false
		}
		for i, n := range nodes {
			name := Str(n["name"])
			there[name] = there[name] || !gone[i]
		}
		for i, n := range nodes {
			via := Str(n["dialer-proxy"])
			if still, known := there[via]; via != "" && known && !still && !gone[i] {
				gone[i], more = true, true
			}
		}
	}
}

// followRenames has nodes that connect through another of the list go on to
// do so, whatever that one is called now.
func followRenames(list []Outcome) {
	now := map[string]string{}
	for _, o := range list {
		if _, ok := now[o.Name]; !ok {
			now[o.Name] = Str(o.Node["name"])
		}
	}
	for _, o := range list {
		if name, ok := now[Str(o.Source["dialer-proxy"])]; ok {
			o.Node["dialer-proxy"] = name
		}
	}
}

// Kept are the nodes that are not left out, in output order.
func Kept(outcomes []Outcome) []Node {
	out := make([]Node, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Dropped == "" {
			out = append(out, o.Node)
		}
	}
	return out
}

// Given are all nodes in output order. Those that are Off stay so, whatever else
// is done with them, and those with one of the names without has, by which the
// source calls them, are left out.
func Given(outcomes []Outcome, without ...string) []Node {
	left := map[string]bool{}
	for _, name := range without {
		left[name] = true
	}
	out := make([]Node, len(outcomes))
	for i, o := range outcomes {
		if out[i] = o.Node; left[o.Name] {
			out[i] = maps.Clone(o.Node)
			out[i][Disabled] = "exclude-filter"
		}
	}
	return out
}

// apply changes one node. renames has the patterns of p.Rename.
func (p Processing) apply(m Node, renames []*regexp2.Regexp) {
	if p.Dialer != "" {
		m["dialer-proxy"] = p.Dialer
	}
	for key, on := range p.Set {
		switch {
		case key == MLKEM:
			setMLKEM(m, on)
		case key != "udp" || mayRelayUDP(m):
			m[key] = on
		}
	}
	for key, value := range p.Extra {
		if knows(Str(m["type"]), key) {
			m[key] = value
		}
	}
	name := Str(m["name"])
	for i, re := range renames {
		if replaced, err := re.Replace(name, p.Rename[i].Target, 0, -1); err == nil {
			name = replaced
		}
	}
	name, flag := flagged(name, p.Flag)
	name = p.Prefix + name + p.Suffix
	if flag != "" {
		name = flag + " " + name
	}
	// A node keeps a name of which the renames leave nothing.
	m["name"] = cmp.Or(strings.TrimSpace(name), Str(m["name"]))
}

// setMLKEM changes the setting where a node has REALITY, also for the way down
// of XHTTP. What m has inside is shared with its source.
func setMLKEM(m Node, on bool) {
	if o, _ := m["reality-opts"].(Node); Str(o["public-key"]) != "" {
		o = maps.Clone(o)
		o[MLKEM], m["reality-opts"] = on, o
	}
	x, _ := m["xhttp-opts"].(Node)
	if down, ok := x["download-settings"].(Node); ok {
		x, down = maps.Clone(x), maps.Clone(down)
		setMLKEM(down, on)
		x["download-settings"], m["xhttp-opts"] = down, x
	}
}

// knows reports whether nodes of a type have a setting.
func knows(typ, key string) bool {
	is := func(s setting) bool { return s.key == key }
	return slices.ContainsFunc(common, is) || slices.ContainsFunc(types[typ].settings, is)
}

// mayRelayUDP is false for the nodes Mihomo refuses with UDP switched on:
// the first versions of Snell have none.
func mayRelayUDP(n Node) bool { return Str(n["type"]) != "snell" || Int(n["version"]) > 2 }
