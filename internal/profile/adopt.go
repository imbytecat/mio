package profile

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// Profiles keep rule sets and nodes in the libraries and Mihomo's own
// settings in Mihomo's section. Configs from elsewhere have all of it in one
// place, and so has what people paste into the YAML. Adopting moves it to
// where profiles keep it, with the comments written about it.

// Library is where Adopt moves the rule sets and the nodes of a config.
type Library struct {
	Sets    Shelf[ruleset.Spec]
	Sources Shelf[source.Spec]
	// Nodes names the source the nodes of `proxies` become.
	Nodes string
}

// Shelf is one of the two libraries.
type Shelf[T interface{ Same(T) bool }] struct {
	Items []Item[T]
	// Like finds an item to use when none gives the same, if it is set.
	Like func(have, want Item[T]) bool
	// Add adds an item and returns its ID.
	Add   func(name string, spec T) (string, error)
	moved Moved
}

// Item is what a config can use from a library.
type Item[T any] struct {
	ID, Name string
	Spec     T
}

// Moved names the items a config uses since it was adopted: the ones added
// for it, and the ones there were.
type Moved struct{ Created, Reused []string }

// take returns the item to use for spec, a new one of that name when the
// library has none.
func (s *Shelf[T]) take(name string, spec T) (Item[T], error) {
	want := Item[T]{Name: setName(name), Spec: spec}
	i := slices.IndexFunc(s.Items, func(it Item[T]) bool { return it.Spec.Same(spec) })
	if i < 0 && s.Like != nil {
		i = slices.IndexFunc(s.Items, func(it Item[T]) bool { return s.Like(it, want) })
	}
	if i >= 0 {
		it := s.Items[i]
		if !slices.Contains(s.moved.Created, it.Name) && !slices.Contains(s.moved.Reused, it.Name) {
			s.moved.Reused = append(s.moved.Reused, it.Name)
		}
		return it, nil
	}
	want.Name = UniqueName(want.Name, func(name string) bool {
		return slices.ContainsFunc(s.Items, func(it Item[T]) bool { return it.Name == name })
	})
	var err error
	if want.ID, err = s.Add(want.Name, spec); err != nil {
		return want, err
	}
	s.Items, s.moved.Created = append(s.Items, want), append(s.moved.Created, want.Name)
	return want, nil
}

// Adopted is a config that has been adopted.
type Adopted struct {
	// Text is as it was when there was nothing to move.
	Text          []byte
	Sets, Sources Moved
	// Settings names the settings that moved into Mihomo's section.
	Settings []string
}

// Adopt moves what a profile writes itself to where profiles keep it.
func Adopt(text []byte, lib Library) (*Adopted, error) { return adopt(text, lib, false) }

// Import adopts a config from elsewhere. In those only comments tell which
// rules belong together, so what they say is read once, here: a short one
// above a rule becomes the name of a group, one behind a rule its note.
func Import(text []byte, lib Library) (*Adopted, error) { return adopt(text, lib, true) }

func adopt(text []byte, lib Library, foreign bool) (*Adopted, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, err
	}
	if err := d.moveNodes(&lib.Sources, lib.Nodes); err != nil {
		return nil, err
	}
	if err := d.moveRuleSets(&lib.Sets); err != nil {
		return nil, err
	}
	if foreign {
		d.groupRules()
	}
	moved, err := d.moveSettings()
	if err != nil {
		return nil, err
	}
	out, err := d.write()
	return &Adopted{out, lib.Sets.moved, lib.Sources.moved, moved}, err
}

func (d *draft) moveRuleSets(sets *Shelf[ruleset.Spec]) error {
	list, moved := blockMapping(), false
	for key, value := range pairs(d.at("rule-providers")) {
		if p := d.RuleProvider(key.Value); p != nil {
			if _, ok := p.Library(); !ok && unadoptable(*p) == "" {
				set, err := sets.take(cmp.Or(p.Title, p.Name), setSpec(*p, value))
				if err != nil {
					return err
				}
				value, moved = reference(value, ruleset.Ref(set.ID)), true
			}
		}
		list.Content = append(list.Content, key, value)
	}
	if moved {
		d.set("rule-providers", list)
	}
	return nil
}

// reference is an entry on something in a library, in place of was, with
// other keys and values it needs.
func reference(was *yaml.Node, url string, others ...string) *yaml.Node {
	n := blockMapping()
	n.Style = yaml.FlowStyle
	if was != nil {
		n.LineComment = was.LineComment
	}
	for _, text := range append([]string{"type", "http", "url", url}, others...) {
		n.Content = append(n.Content, scalar(text))
	}
	return n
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

// setSpec is what the library keeps of a provider written into a config.
func setSpec(p RuleProvider, value *yaml.Node) ruleset.Spec {
	spec := ruleset.Spec{Note: p.Note, Behavior: behaviorOf(p)}
	if p.Type == "http" {
		spec.Kind, spec.URL, spec.Interval = ruleset.Remote, p.URL, max(p.Interval, 0)
	} else {
		spec.Kind, spec.Text = ruleset.Manual, payloadText(value, p.Payload)
	}
	spec.Clean()
	return spec
}

// payloadText is an inline provider's payload as a manual list, the
// comments among its lines included.
func payloadText(v *yaml.Node, payload []string) string {
	seq := follow(lookup(follow(v), "payload"))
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

// setName makes a name fit for the library, where rules name sets between
// commas.
func setName(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "，"))
	if r := []rune(s); len(r) > 64 {
		s = strings.TrimSpace(string(r[:64]))
	}
	return s
}

// UniqueName is base, or base followed by the first number that makes it
// unique.
func UniqueName(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 2; ; i++ {
		if name := base + " " + strconv.Itoa(i); !taken(name) {
			return name
		}
	}
}

// groupRules puts rules under a comment that names them into a group. The
// final MATCH stays outside, so that groups can move without it.
func (d *draft) groupRules() {
	was := d.at("rules")
	if was == nil || was.Kind != yaml.SequenceNode ||
		slices.ContainsFunc(was.Content, func(item *yaml.Node) bool { return item.Kind != yaml.ScalarNode }) {
		return
	}
	list := *was
	list.Anchor, list.Content = "", nil
	to, changed := &list, false
	for _, item := range was.Content {
		out := *item
		name, note, above := heading(item.HeadComment)
		switch {
		case ParseRule(item.Value).Type == "MATCH":
			to = &list
		case name != "":
			group := blockMapping()
			group.HeadComment, out.HeadComment = above, ""
			group.Content = append(group.Content, scalar("name"), scalar(name))
			if note != "" {
				group.Content = append(group.Content, scalar("note"), scalar(note))
			}
			to = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			group.Content = append(group.Content, scalar("rules"), to)
			list.Content = append(list.Content, group)
		}
		rule := &out
		if note := uncommented(item.LineComment); note != "" {
			out.LineComment = ""
			rule = blockMapping()
			rule.HeadComment, rule.FootComment = out.HeadComment, out.FootComment
			out.HeadComment, out.FootComment = "", ""
			rule.Content = []*yaml.Node{scalar("rule"), &out, scalar("note"), scalar(note)}
		}
		to.Content = append(to.Content, rule)
		changed = changed || to != &list || rule != &out
	}
	if changed {
		d.set("rules", &list)
	}
}

// heading reads the comment above a rule as the name of the rules from there
// on and a note about them, as in "# ==== 广告 ====\n# 拦截广告和跟踪". Only
// its last paragraph can be one, above is the rest. There is no name when
// the comment is too long for one, or a rule that is commented out.
func heading(comment string) (name, note, above string) {
	text := strings.TrimSpace(comment)
	if i := strings.LastIndex(text, "\n\n"); i >= 0 {
		above, text = strings.TrimSpace(text[:i]), text[i+2:]
	}
	var lines []string
	for l := range strings.SplitSeq(text, "\n") {
		l = uncommented(l)
		if ParseRule(strings.TrimSpace(strings.TrimPrefix(l, "- "))).Err == "" {
			return "", "", ""
		}
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return "", "", ""
	}
	name = strings.Trim(lines[0], " #=*~-–—<>|")
	if utf8.RuneCountInString(name) > 24 {
		return "", "", ""
	}
	return name, joinWrapped(lines[1:]), above
}

// uncommented is the text of a comment line.
func uncommented(l string) string {
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))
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

// setKeys are the keys in the sections of clients that hold names of rule
// sets.
var setKeys = []string{"route-address-set", "route-exclude-address-set", "rule_set"}

// ruleSetRefs names the rule-providers the config refers to: in rules,
// disabled ones included, in settings that match on sets, such as the DNS
// policy and the fake-ip filter, and in the sections of clients.
func (c *Config) ruleSetRefs() map[string]bool {
	used := map[string]bool{}
	for _, r := range c.Rules {
		for _, name := range r.Providers() {
			used[name] = true
		}
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			if kind, names := cutKind(n.Value); kind == "RULE-SET" {
				for name := range strings.SplitSeq(names, ",") {
					used[strings.TrimSpace(name)] = true
				}
			}
			for _, name := range ParseRule(n.Value).Providers() {
				used[name] = true
			}
		}
		for i, child := range n.Content {
			walk(child)
			if n.Kind == yaml.MappingNode && i%2 == 1 && slices.Contains(setKeys, n.Content[i-1].Value) {
				for _, item := range append([]*yaml.Node{child}, child.Content...) {
					if item.Kind == yaml.ScalarNode {
						used[item.Value] = true
					}
				}
			}
		}
	}
	for key, value := range pairs(c.root) {
		if key.Value != "rules" && key.Value != "rule-providers" {
			walk(value)
		}
	}
	return used
}
