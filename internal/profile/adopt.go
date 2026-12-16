package profile

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// Profiles build their rules on sets of the rule library, so what a config
// writes itself moves there: rule-providers written into it, and runs of
// rules other than rule sets, Geo categories and MATCH, which become sets
// of their own. Nodes move into the node library alike, see adopt_nodes.go.
// Importing a config adopts it right away; the panel adopts what is typed
// into the YAML when asked.

// Library is where Adopt moves what a config writes itself.
type Library struct {
	// LocalRules leaves editable single conditions in the draft.
	LocalRules bool
	// AddSet returns the ID and name of a set of the rule library with the
	// rules of spec, adding one when the library has none.
	AddSet func(spec ruleset.Spec) (id, name string, err error)
	// AddSource does the same for a source of the node library.
	AddSource func(spec source.Spec) (id, name string, err error)
	// Nodes names the set the nodes of `proxies` become, unless a comment
	// above them does.
	Nodes string
}

// Adopt moves what the config writes itself into the libraries and returns
// it using the libraries instead. Lines it does not move stay as written,
// comments included; the text comes back as it is when there is nothing to
// move.
func Adopt(text []byte, lib Library) ([]byte, error) {
	text = []byte(strings.ReplaceAll(string(text), "\r\n", "\n"))
	c, err := Parse(text)
	if err != nil {
		return nil, err
	}
	a := newAdopter(c, lib)
	if err := a.moveNodes(); err != nil {
		return nil, err
	}
	if err := a.moveProviders(); err != nil {
		return nil, err
	}
	if err := a.moveRules(); err != nil {
		return nil, err
	}
	return a.write(text)
}

type adopter struct {
	c   *Config
	lib Library
	// keys are the names of rule-providers; byID the name a set of the
	// library goes by.
	keys map[string]bool
	byID map[string]string
	// providers are the rule-providers once adopted, in order.
	providers []adoptedProvider
	// runs are rules replaced by rules on sets.
	runs       []run
	movedRules bool

	// sources are the proxy-providers once adopted, in order.
	sources []adoptedSource
	// own is the proxy-provider the nodes of `proxies` became; "" when they
	// stay.
	own string
	// regroup names the groups that drew every node of `proxies`, which use
	// own instead.
	regroup    []string
	movedNodes bool

	// padded is how the config writes flow collections, { a: 1 } or {a: 1},
	// so the entries written in look like the rest.
	padded bool
	// spaced is whether blank lines part its top-level keys.
	spaced bool
}

func newAdopter(c *Config, lib Library) *adopter {
	return &adopter{c: c, lib: lib, keys: map[string]bool{}, byID: map[string]string{}}
}

// write returns the text with what the adoption did, or as it is when it
// did nothing.
func (a *adopter) write(text []byte) ([]byte, error) {
	if !a.movedRules && !a.movedNodes {
		return text, nil
	}
	if out, ok := a.splice(string(text)); ok {
		return []byte(out), nil
	}
	return a.rewrite()
}

type adoptedProvider struct {
	name string
	// The entry as written; nil for a set a run of rules became.
	key, value *yaml.Node
	// id is the set of the library it uses; "" for an entry kept as written.
	id string
	// moved says the entry was written into the config before.
	moved bool
}

// run is rules from first to last, replaced by rules.
type run struct {
	first, last int
	rules       []string
}

func (a *adopter) moveProviders() error {
	m := lookup(a.c.root, "rule-providers")
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		entry := adoptedProvider{name: k.Value, key: k, value: v}
		a.keys[k.Value] = true
		if p := a.c.RuleProvider(k.Value); p != nil {
			if id, ok := p.Library(); ok {
				entry.id = id
			} else if unadoptable(*p) == "" {
				id, _, err := a.lib.AddSet(providerSpec(*p, k, v))
				if err != nil {
					return err
				}
				entry.id, entry.moved, a.movedRules = id, true, true
			}
			if _, ok := a.byID[entry.id]; !ok && entry.id != "" {
				a.byID[entry.id] = k.Value
			}
		}
		a.providers = append(a.providers, entry)
	}
	return nil
}

// unadoptable says why a provider written into the config cannot move into
// the library; "" when it can.
func unadoptable(p RuleProvider) string {
	switch p.Type {
	case "http":
		if strings.HasPrefix(p.URL, ruleset.Scheme) {
			return "的规则集地址无效"
		}
		if !validURL(p.URL) {
			return "需要完整的 HTTP 或 HTTPS 地址"
		}
	case "inline":
		set, err := InlineRuleSet(behaviorOf(p), p.Payload)
		if err != nil || set.Count() == 0 {
			return "的 payload 中无有效规则"
		}
	case "file":
		return "为设备本地文件，Mio 无法读取"
	default:
		return "的 type 需要是 http 或 inline"
	}
	return ""
}

// behaviorOf is the provider's behavior, classical when it has none: Mio
// reads every list for classical sets.
func behaviorOf(p RuleProvider) string {
	if validBehavior(p.Behavior) {
		return p.Behavior
	}
	return "classical"
}

// providerSpec is what the library keeps of a provider written into the
// config. A comment above it names it.
func providerSpec(p RuleProvider, k, v *yaml.Node) ruleset.Spec {
	name, note := titled(k.HeadComment, p.Name)
	spec := ruleset.Spec{Name: name, Note: note, Behavior: behaviorOf(p)}
	if p.Type == "http" {
		spec.Kind, spec.URL, spec.Interval = ruleset.Remote, p.URL, max(p.Interval, 0)
	} else {
		spec.Kind, spec.Text = ruleset.Manual, payloadText(v, p.Payload)
	}
	return spec
}

// payloadText is an inline provider's payload as a manual list, the
// comments among its lines included.
func payloadText(v *yaml.Node, payload []string) string {
	if v.Kind == yaml.AliasNode && v.Alias != nil {
		v = v.Alias
	}
	seq := lookup(v, "payload")
	if seq != nil && seq.Kind == yaml.AliasNode {
		seq = seq.Alias
	}
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return strings.Join(payload, "\n")
	}
	var lines []string
	for _, item := range seq.Content {
		if item.Kind != yaml.ScalarNode {
			continue
		}
		if item.HeadComment != "" {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, strings.Split(item.HeadComment, "\n")...)
		}
		line := item.Value
		if item.LineComment != "" {
			line += " " + item.LineComment
		}
		lines = append(lines, line)
		if item.FootComment != "" {
			lines = append(lines, strings.Split(item.FootComment, "\n")...)
		}
	}
	return strings.Join(lines, "\n")
}

// titled reads a name and a note out of the comment above something, as
// in "# 名称\n# 说明": the last paragraph's first line, when short enough to
// be a name.
func titled(comment, fallback string) (name, note string) {
	paragraphs := strings.Split(strings.TrimSpace(comment), "\n\n")
	var lines []string
	for l := range strings.SplitSeq(paragraphs[len(paragraphs)-1], "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return setName(fallback), ""
	}
	title := strings.Trim(lines[0], " #=*~-–—<>|")
	if title == "" || utf8.RuneCountInString(title) > 24 {
		return setName(fallback), joinWrapped(lines)
	}
	return setName(title), joinWrapped(lines[1:])
}

// joinWrapped joins the lines of a wrapped paragraph: with a space between
// words, without one between Chinese characters.
func joinWrapped(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			last, _ := utf8.DecodeLastRuneInString(lines[i-1])
			first, _ := utf8.DecodeRuneInString(l)
			if last < utf8.RuneSelf && first < utf8.RuneSelf {
				b.WriteByte(' ')
			}
		}
		b.WriteString(l)
	}
	return b.String()
}

// setName makes a name fit for the library, where rules name sets between
// commas.
func setName(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "，"))
	if r := []rune(s); len(r) > 64 {
		s = strings.TrimSpace(string(r[:64]))
	}
	return s
}

// uniqueName is base, or base followed by the first number that makes it
// unique.
func uniqueName(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 2; ; i++ {
		if name := base + " " + strconv.Itoa(i); !taken(name) {
			return name
		}
	}
}

// setLine is a rule as a line of a rule set: its condition without the
// target. Empty for a rule no set can hold, and for the rules a profile
// uses directly.
func setLine(r Rule) string {
	if r.Err != "" || directRules[r.Type] {
		return ""
	}
	line := r.Type + "," + r.Payload
	for _, p := range r.Params {
		if p == "no-resolve" || p == "src" {
			line += "," + p
		}
	}
	if set, err := InlineRuleSet("classical", []string{line}); err != nil || set.Count() != 1 {
		return ""
	}
	return line
}

// What the rules of a run are put into: domain and IP sets are matched
// faster than classical ones. IP rules that do not resolve domains go into
// a set of their own, as the rule on the set says so.
const (
	domainSet     = "domain"
	ipSet         = "ip"
	unresolvedSet = "ip-no-resolve"
	classicalSet  = "classical"
)

var runSets = map[string]struct{ behavior, label string }{
	domainSet:     {"domain", "域名"},
	ipSet:         {"ipcidr", "IP 段"},
	unresolvedSet: {"ipcidr", "IP 段"},
	classicalSet:  {"classical", "其他"},
}

// entryOf sorts a line of a set into the set that matches it fastest, and
// writes it for that set.
func entryOf(r Rule, line string) (string, string) {
	if set, _ := InlineRuleSet("domain", []string{line}); set != nil && set.Count() == 1 {
		return domainSet, set.Entries[0]
	}
	if set, _ := InlineRuleSet("ipcidr", []string{line}); set != nil && set.Count() == 1 {
		if slices.Contains(r.Params, "no-resolve") {
			return unresolvedSet, set.Entries[0]
		}
		return ipSet, set.Entries[0]
	}
	return classicalSet, line
}

// moveRules turns runs of rules that belong in sets into rules on sets. A run
// ends at another target and at a comment, which starts another section.
func (a *adopter) moveRules() error {
	seq := lookup(a.c.root, "rules")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil
	}
	var cur []int
	flush := func() error {
		if len(cur) == 0 {
			return nil
		}
		err := a.run(seq, cur)
		cur = nil
		return err
	}
	for i, r := range a.c.Rules {
		if a.lib.LocalRules && localRules[r.Type] || setLine(r) == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			if r.Target != a.c.Rules[prev].Target || seq.Content[prev].FootComment != "" || seq.Content[i].HeadComment != "" {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		cur = append(cur, i)
	}
	return flush()
}

func (a *adopter) run(seq *yaml.Node, idx []int) error {
	target := a.c.Rules[idx[0]].Target
	base := sectionTitle(seq.Content[idx[0]].HeadComment)
	if base == "" {
		base = target + " 规则"
	}
	var order []string
	lines := map[string][]string{}
	for _, i := range idx {
		r := a.c.Rules[i]
		kind, entry := entryOf(r, setLine(r))
		if c := seq.Content[i].LineComment; c != "" {
			entry += " " + c
		}
		if _, ok := lines[kind]; !ok {
			order = append(order, kind)
		}
		lines[kind] = append(lines[kind], entry)
	}
	out := run{first: idx[0], last: idx[len(idx)-1]}
	for _, kind := range order {
		name := base
		if len(order) > 1 {
			name += "（" + runSets[kind].label + "）"
		}
		spec := ruleset.Spec{Name: setName(name), Kind: ruleset.Manual, Behavior: runSets[kind].behavior,
			Text: strings.Join(lines[kind], "\n")}
		id, got, err := a.lib.AddSet(spec)
		if err != nil {
			return err
		}
		rule := "RULE-SET," + a.keyFor(id, got) + "," + target
		if kind == unresolvedSet {
			rule += ",no-resolve"
		}
		out.rules = append(out.rules, rule)
	}
	a.runs = append(a.runs, out)
	a.movedRules = true
	return nil
}

// sectionTitle reads the title of the section a comment above a rule
// starts, leaving out rules turned off by commenting them out.
func sectionTitle(comment string) string {
	var kept []string
	for l := range strings.SplitSeq(comment, "\n") {
		text := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))
		if !strings.HasPrefix(text, "- ") {
			kept = append(kept, l)
		}
	}
	name, _ := titled(strings.Join(kept, "\n"), "")
	return name
}

// keyFor is the name the config gives a set of the library, a new
// rule-provider unless one uses the set already.
func (a *adopter) keyFor(id, name string) string {
	if key, ok := a.byID[id]; ok {
		return key
	}
	key := uniqueName(setName(name), func(s string) bool { return a.keys[s] })
	a.keys[key], a.byID[id] = true, key
	a.providers = append(a.providers, adoptedProvider{name: key, id: id, moved: true})
	return key
}

// edit replaces lines[start:end] with with.
type edit struct {
	start, end int
	with       []string
}

// splice writes the adoption into the text, leaving every other line as it
// is. False when the config is written in a way it cannot follow.
func (a *adopter) splice(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	a.padded = paddedFlow(lines, a.c.root)
	a.spaced = spacedKeys(lines, a.c.root)
	var edits []edit
	for _, moved := range []struct {
		did   bool
		edits func([]string) ([]edit, bool)
	}{{a.movedRules, a.ruleEdits}, {a.movedNodes, a.nodeEdits}} {
		if !moved.did {
			continue
		}
		more, ok := moved.edits(lines)
		if !ok {
			return "", false
		}
		edits = append(edits, more...)
	}
	slices.SortFunc(edits, func(x, y edit) int { return y.start - x.start })
	for i, e := range edits {
		if i > 0 && e.end > edits[i-1].start {
			return "", false
		}
		lines = slices.Replace(lines, e.start, e.end, e.with...)
	}
	out := strings.Join(lines, "\n")
	if !a.check(out) {
		return "", false
	}
	return out, true
}

// ruleEdits replaces the runs of rules and the rule-providers.
func (a *adopter) ruleEdits(lines []string) ([]edit, bool) {
	var edits []edit
	if len(a.runs) > 0 {
		seq := lookup(a.c.root, "rules")
		if seq.Style&yaml.FlowStyle != 0 {
			return nil, false
		}
		for _, r := range a.runs {
			first, last := seq.Content[r.first], seq.Content[r.last]
			for i := r.first; i <= r.last; i++ {
				if !ownLine(lines, seq.Content[i]) {
					return nil, false
				}
			}
			// Only the run's own lines and blank ones go.
			for l := first.Line; l < last.Line-1; l++ {
				if t := strings.TrimSpace(lines[l]); t != "" && !strings.HasPrefix(t, "-") {
					return nil, false
				}
			}
			line := lines[first.Line-1]
			indent := line[:strings.Index(line, "-")]
			with := make([]string, len(r.rules))
			for i, rule := range r.rules {
				with[i] = indent + "- " + scalarText(rule)
			}
			edits = append(edits, edit{first.Line - 1, last.Line, with})
		}
	}
	block, ok := a.block(lines, "rule-providers", len(a.providers), func(i int, indent string) ([]string, bool) {
		return a.entryLines(a.providers[i], indent)
	})
	if !ok {
		return nil, false
	}
	return append(edits, block...), true
}

// nodeEdits replaces the proxy-providers and drops `proxies` when its nodes
// moved. Groups drawing those nodes are left to rewrite.
func (a *adopter) nodeEdits(lines []string) ([]edit, bool) {
	if len(a.regroup) > 0 {
		return nil, false
	}
	block, ok := a.block(lines, "proxy-providers", len(a.sources), func(i int, indent string) ([]string, bool) {
		return a.sourceLines(lines, i, indent)
	})
	if !ok || a.own == "" {
		return block, ok
	}
	at := keyIndex(a.c.root, "proxies")
	key := a.c.root.Content[at]
	if key.Column != 1 {
		return nil, false
	}
	// The comment above named the set the nodes became.
	start, end := key.Line-1, blockEnd(lines, a.c.root, at)
	for start > 0 && strings.HasPrefix(lines[start-1], "#") {
		start--
	}
	if keyIndex(a.c.root, "proxy-providers") < 0 {
		// The providers take the place of the nodes.
		return []edit{{start, end, block[0].with}}, true
	}
	// With the blank lines after, when blank lines come before.
	if start > 0 && strings.TrimSpace(lines[start-1]) == "" {
		for end < len(lines) && strings.TrimSpace(lines[end]) == "" {
			end++
		}
	}
	return append(block, edit{start, end, nil}), true
}

// block writes a top-level mapping of n entries in place of the one the
// config has, or adds it above the keys that come after it.
func (a *adopter) block(lines []string, name string, n int, entry func(int, string) ([]string, bool)) ([]edit, bool) {
	with := []string{name + ":"}
	indent := "  "
	at := keyIndex(a.c.root, name)
	if at >= 0 {
		if v := a.c.root.Content[at+1]; v.Kind == yaml.MappingNode && v.Style&yaml.FlowStyle == 0 && len(v.Content) > 0 {
			indent = strings.Repeat(" ", max(v.Content[0].Column-1, 1))
		}
	}
	for i := range n {
		more, ok := entry(i, indent)
		if !ok {
			return nil, false
		}
		with = append(with, more...)
	}
	if n == 0 {
		with[0] += " {}"
	}
	if at >= 0 {
		key := a.c.root.Content[at]
		if key.Column != 1 {
			return nil, false
		}
		return []edit{{key.Line - 1, blockEnd(lines, a.c.root, at), with}}, true
	}
	// Above what follows it in a config, with the comment that is about
	// that.
	next := map[string][]string{"proxy-providers": {"proxy-groups", "rule-providers", "rules"}, "rule-providers": {"rules"}}[name]
	for _, key := range next {
		if i := keyIndex(a.c.root, key); i >= 0 {
			pos := a.c.root.Content[i].Line - 1
			for pos > 0 && strings.HasPrefix(lines[pos-1], "#") {
				pos--
			}
			if a.spaced {
				with = append(with, "")
			}
			return []edit{{pos, pos, with}}, true
		}
	}
	pos := len(lines)
	for pos > 0 && lines[pos-1] == "" {
		pos--
	}
	if a.spaced {
		with = append([]string{""}, with...)
	}
	return []edit{{pos, pos, with}}, true
}

// ownLine reports whether an item of a block sequence is a scalar on a line
// of its own, so the line can go without touching anything else.
func ownLine(lines []string, item *yaml.Node) bool {
	if item.Kind != yaml.ScalarNode || item.Line < 1 || item.Line > len(lines) {
		return false
	}
	text := strings.TrimSpace(lines[item.Line-1])
	rest, ok := strings.CutPrefix(text, "-")
	if !ok {
		return false
	}
	rest = strings.TrimSpace(rest)
	if c := item.LineComment; c != "" {
		if !strings.HasSuffix(rest, c) {
			return false
		}
		rest = strings.TrimSpace(strings.TrimSuffix(rest, c))
	}
	var value string
	return yaml.Unmarshal([]byte(rest), &value) == nil && value == item.Value
}

// blockEnd is the line after the value of the top-level key at index i of
// root, leaving out the blank lines and comments that come before the next
// key.
func blockEnd(lines []string, root *yaml.Node, i int) int {
	end := len(lines)
	if i+2 < len(root.Content) {
		end = root.Content[i+2].Line - 1
	}
	for end > root.Content[i].Line {
		if l := lines[end-1]; strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			end--
			continue
		}
		break
	}
	return end
}

// entryLines writes a rule-provider of the adopted config.
func (a *adopter) entryLines(p adoptedProvider, indent string) ([]string, bool) {
	if p.id == "" {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{p.key, p.value}}
		out, err := encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}})
		if err != nil {
			return nil, false
		}
		var lines []string
		for l := range strings.SplitSeq(strings.TrimRight(string(out), "\n"), "\n") {
			lines = append(lines, indent+l)
		}
		return lines, true
	}
	var lines []string
	line := indent + scalarText(p.name) + ": " + a.flow("type: http, url: "+ruleset.Ref(p.id))
	// A set already in the library keeps what was written about it.
	if p.key != nil && !p.moved {
		for l := range strings.SplitSeq(p.key.HeadComment, "\n") {
			if l != "" {
				lines = append(lines, indent+l)
			}
		}
		if c := p.value.LineComment + p.key.LineComment; c != "" {
			line += " " + c
		}
	}
	return append(lines, line), true
}

// flow writes the entries of a flow mapping as the config writes its own.
func (a *adopter) flow(entries string) string {
	if a.padded {
		return "{ " + entries + " }"
	}
	return "{" + entries + "}"
}

// paddedFlow reports whether the flow collections under a node are written
// with spaces inside their brackets, { a: 1 } rather than {a: 1}, as most
// of them are; so when there are none, as the panel takes it.
func paddedFlow(lines []string, n *yaml.Node) bool {
	padded, tight := 0, 0
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		collection := n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode
		if collection && n.Style&yaml.FlowStyle != 0 && len(n.Content) > 0 && n.Line >= 1 && n.Line <= len(lines) {
			// Columns count characters, from an anchor or a tag before the bracket.
			line := []rune(lines[n.Line-1])
			at := n.Column - 1
			for at >= 0 && at < len(line) && (line[at] == '&' || line[at] == '!') {
				for at < len(line) && line[at] != ' ' {
					at++
				}
				for at < len(line) && line[at] == ' ' {
					at++
				}
			}
			if at >= 0 && at+1 < len(line) && (line[at] == '{' || line[at] == '[') {
				if line[at+1] == ' ' {
					padded++
				} else {
					tight++
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(n)
	return padded >= tight
}

// spacedKeys reports whether a blank line comes before some top-level key
// of the root, or the comment above it.
func spacedKeys(lines []string, root *yaml.Node) bool {
	for i := 2; i < len(root.Content); i += 2 {
		pos := root.Content[i].Line - 1
		for pos > 0 && pos <= len(lines) && strings.HasPrefix(lines[pos-1], "#") {
			pos--
		}
		if pos > 0 && pos <= len(lines) && strings.TrimSpace(lines[pos-1]) == "" {
			return true
		}
	}
	return false
}

// scalarText writes a string as YAML, quoted only when it has to be.
func scalarText(s string) string {
	out, err := encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}}})
	if err != nil {
		return strconv.Quote(s)
	}
	return strings.TrimRight(string(out), "\n")
}

// check reports whether an adopted text says what the adoption meant: the
// rules in their new number, every provider using the library, and the
// nodes of `proxies` gone.
func (a *adopter) check(text string) bool {
	c, err := Parse([]byte(text))
	if err != nil {
		return false
	}
	if a.movedRules {
		want := len(a.c.Rules)
		for _, r := range a.runs {
			want += len(r.rules) - (r.last - r.first + 1)
		}
		if len(c.Rules) != want || len(c.RuleProviders) != len(a.providers) {
			return false
		}
		for i, p := range a.providers {
			got := c.RuleProviders[i]
			if id, _ := got.Library(); got.Name != p.name || id != p.id {
				return false
			}
		}
	}
	if a.movedNodes {
		m := lookup(c.root, "proxy-providers")
		if m == nil || len(m.Content) != 2*len(a.sources) || (a.own != "" && lookup(c.root, "proxies") != nil) {
			return false
		}
		for i, s := range a.sources {
			if m.Content[2*i].Value != s.name {
				return false
			}
			if s.id == "" {
				continue
			}
			got := c.ProxyProvider(s.name)
			if id, _ := got.Library(); got == nil || id != s.id || got.DialerProxy != s.dialer {
				return false
			}
		}
	}
	return true
}

// rewrite writes the adoption into the node tree and encodes it again, for
// configs splice cannot follow. Blank lines and the layout of flow
// collections are lost; comments stay.
func (a *adopter) rewrite() ([]byte, error) {
	if a.movedRules {
		a.rewriteRules()
	}
	if a.movedNodes {
		m := a.mapping("proxy-providers", "proxy-groups")
		m.Content = nil
		for _, s := range a.sources {
			k, v := sourceNode(s)
			m.Content = append(m.Content, k, v)
		}
		if a.own != "" {
			i := keyIndex(a.c.root, "proxies")
			a.c.root.Content = slices.Delete(a.c.root.Content, i, i+2)
		}
	}
	if err := a.c.unalias(); err != nil {
		return nil, err
	}
	// After the aliases, which may hold what a group draws with.
	a.regroupNodes(a.c.root)
	return encode(a.c.doc)
}

// mapping is the top-level mapping name, block style, added above the
// first of next the config has when it has none.
func (a *adopter) mapping(name string, next ...string) *yaml.Node {
	m := lookup(a.c.root, name)
	if m == nil || m.Kind != yaml.MappingNode {
		m = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if i := keyIndex(a.c.root, name); i >= 0 {
			a.c.root.Content[i+1] = m
		} else {
			at := len(a.c.root.Content)
			for _, key := range slices.Backward(next) {
				if i := keyIndex(a.c.root, key); i >= 0 {
					at = i
				}
			}
			a.c.root.Content = slices.Insert(a.c.root.Content, at, scalar(name), m)
		}
	}
	m.Style = 0
	return m
}

// rewriteRules writes the rule-providers and the runs of rules into the
// node tree.
func (a *adopter) rewriteRules() {
	m := a.mapping("rule-providers", "rules")
	m.Content = nil
	for _, p := range a.providers {
		if p.id == "" {
			m.Content = append(m.Content, p.key, p.value)
			continue
		}
		key := scalar(p.name)
		if p.key != nil {
			key.HeadComment, key.LineComment = p.key.HeadComment, p.key.LineComment
			if p.moved {
				key.HeadComment = ""
			}
		}
		ref := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle,
			Content: []*yaml.Node{scalar("type"), scalar("http"), scalar("url"), scalar(ruleset.Ref(p.id))}}
		m.Content = append(m.Content, key, ref)
	}
	if seq := lookup(a.c.root, "rules"); seq != nil && len(a.runs) > 0 {
		var items []*yaml.Node
		next := 0
		for _, r := range a.runs {
			items = append(items, seq.Content[next:r.first]...)
			for i, rule := range r.rules {
				n := scalar(rule)
				if i == 0 {
					n.HeadComment = seq.Content[r.first].HeadComment
				}
				items = append(items, n)
			}
			next = r.last + 1
		}
		seq.Content = append(items, seq.Content[next:]...)
	}
}

// disabledRuleSet finds the set of a rule turned off by commenting it out,
// as the panel does: "# - RULE-SET,name,target".
var disabledRuleSet = regexp.MustCompile(`(?m)^\s*#\s*-\s*RULE-SET\s*,\s*([^,#]*[^,#\s])`)

// ruleSetRefs names the rule-providers the config refers to: in rules,
// those turned off included, and in settings that match on sets, such as
// the DNS policy, the fake-ip filter, the sniffer and the routes of tun.
func (c *Config) ruleSetRefs() map[string]bool {
	used := map[string]bool{}
	for _, r := range c.Rules {
		for _, name := range r.Providers() {
			used[name] = true
		}
	}
	for _, comment := range c.ruleComments() {
		for _, m := range disabledRuleSet.FindAllStringSubmatch(comment, -1) {
			used[m[1]] = true
		}
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		switch n.Kind {
		case yaml.ScalarNode:
			if len(n.Value) > 9 && strings.EqualFold(n.Value[:9], "rule-set:") {
				for name := range strings.SplitSeq(n.Value[9:], ",") {
					used[strings.TrimSpace(name)] = true
				}
			}
		case yaml.MappingNode, yaml.SequenceNode:
			for _, child := range n.Content {
				walk(child)
			}
		}
	}
	for i := 0; i+1 < len(c.root.Content); i += 2 {
		switch key, value := c.root.Content[i].Value, c.root.Content[i+1]; key {
		case "rules", "rule-providers":
		case "tun":
			for _, k := range []string{"route-address-set", "route-exclude-address-set"} {
				if seq := lookup(value, k); seq != nil && seq.Kind == yaml.SequenceNode {
					for _, item := range seq.Content {
						used[item.Value] = true
					}
				}
			}
		default:
			walk(value)
		}
	}
	return used
}

// ruleComments are the comments among and around the rules, where the panel
// keeps the rules it turned off.
func (c *Config) ruleComments() []string {
	i := keyIndex(c.root, "rules")
	if i < 0 {
		return nil
	}
	var out []string
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		out = append(out, n.HeadComment, n.LineComment, n.FootComment)
		for _, child := range n.Content {
			walk(child)
		}
	}
	walk(c.root.Content[i])
	walk(c.root.Content[i+1])
	// What follows the last rule may belong to the next key, or the end.
	if i+2 < len(c.root.Content) {
		out = append(out, c.root.Content[i+2].HeadComment)
	} else {
		out = append(out, c.root.FootComment, c.doc.FootComment)
	}
	return out
}
