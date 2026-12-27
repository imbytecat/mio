package node

import (
	"cmp"
	"fmt"
	"maps"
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
	f := &Filter{keep: keep, drop: drop}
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
	case slices.Contains(f.types, typeOf(kind)):
		return "exclude-type"
	case f.drop.matchAny(name):
		return "exclude-filter"
	case f.keep != nil && !f.keep.matchAny(name):
		return "filter"
	}
	return ""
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
		return fmt.Errorf("无效的地区标识设置：%s", p.Flag)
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
	// Node is what becomes of it; nil when it is left out.
	Node Node
	// Dropped is what a config has the setting under that leaves the node out:
	// filter, exclude-filter or exclude-type; dialer-proxy when the node it
	// connects through is.
	Dropped string
}

// Process does what p says with nodes. Kept nodes come first, in the order
// the filter gives them, then the dropped ones in source order. Renaming can
// give several the same name. The source is not modified.
func Process(nodes []Node, p Processing) ([]Outcome, error) {
	filter, err := NewFilter(p.Filter, p.ExcludeFilter, p.ExcludeType)
	if err != nil {
		return nil, err
	}
	renames, bad := p.renames()
	if bad != nil {
		return nil, bad
	}
	all, gone := make([]Outcome, len(nodes)), make([]bool, len(nodes))
	for i, n := range nodes {
		o := Outcome{Index: i, Name: Str(n["name"]), Source: n}
		o.Dropped = filter.dropped(o.Name, Str(n["type"]))
		all[i], gone[i] = o, o.Dropped != ""
	}
	if p.Dialer == "" {
		strand(nodes, gone)
	}
	var keep []int
	var dropped []Outcome
	for i, o := range all {
		if gone[i] {
			o.Dropped = cmp.Or(o.Dropped, "dialer-proxy")
			dropped = append(dropped, o)
		} else {
			keep = append(keep, i)
		}
	}
	out := make([]Outcome, 0, len(nodes))
	for _, i := range filter.order(keep, func(i int) string { return all[i].Name }) {
		o := all[i]
		o.Node = maps.Clone(o.Source)
		p.apply(o.Node, renames)
		out = append(out, o)
	}
	if p.Dialer == "" {
		followRenames(out)
	}
	return append(out, dropped...), nil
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
