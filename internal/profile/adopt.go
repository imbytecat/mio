package profile

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Profiles keep rule sets and nodes in the libraries. Configs from elsewhere
// have all of it in one place, and so has what people paste into the YAML.
// Adopting moves it to where profiles keep it, with the comments written about
// it.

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
	// Add adds an item of that name, with the wanted key if that can be one and
	// is not taken.
	Add   func(wanted, name string, spec T) (Item[T], error)
	moved Moved
}

// Item is what a config can use from a library.
type Item[T any] struct {
	// Key is what configs call it.
	ID, Key, Name string
	Spec          T
	// Hidden is one the config must not get. Its name is taken all the same.
	Hidden bool
}

// Moved are the items a config uses since it was adopted: the ones added for
// it, and the ones there were.
type Moved struct{ Created, Reused []Named }

// Named is an item without what it gives.
type Named struct{ ID, Key, Name string }

func (it Item[T]) named() Named { return Named{it.ID, it.Key, it.Name} }

// take returns the item to use for what the config calls key, a new one of that
// name when the library has none that gives the same as spec. One that gives any
// of the others will do as well.
func (s *Shelf[T]) take(key, name string, spec T, others ...T) (Item[T], error) {
	want := Item[T]{Key: key, Name: fitting(name, longestName), Spec: spec}
	i := slices.IndexFunc(s.Items, func(it Item[T]) bool {
		return !it.Hidden && (it.Spec.Same(spec) || slices.ContainsFunc(others, it.Spec.Same))
	})
	if i < 0 && s.Like != nil {
		i = slices.IndexFunc(s.Items, func(it Item[T]) bool { return !it.Hidden && s.Like(it, want) })
	}
	if i >= 0 {
		it := s.Items[i]
		if !slices.Contains(s.moved.Created, it.named()) && !slices.Contains(s.moved.Reused, it.named()) {
			s.moved.Reused = append(s.moved.Reused, it.named())
		}
		return it, nil
	}
	it, err := s.Add(key, freeName(name, func(name string) bool {
		return slices.ContainsFunc(s.Items, func(it Item[T]) bool { return it.Name == name })
	}), spec)
	if err != nil {
		return it, err
	}
	s.Items, s.moved.Created = append(s.Items, it), append(s.moved.Created, it.named())
	return it, nil
}

// item is the one with an ID, nil when there is none the config may have.
func (s *Shelf[T]) item(id string) *Item[T] {
	return find(s.Items, func(it Item[T]) bool { return it.ID == id && !it.Hidden })
}

// Adopted is a config that has been adopted.
type Adopted struct {
	// Text is as it was when there was nothing to move.
	Text          []byte
	Sets, Sources Moved
	// Rekeyed are the keys that were no IDs, with those there are instead.
	Rekeyed []Rekeyed
	// Removed are the settings a profile has no place for.
	Removed []string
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
	var removed []string
	if d.at(geoSetting) != nil {
		d.remove(geoSetting)
		removed = []string{geoSetting}
	}
	out := &Adopted{Sets: lib.Sets.moved, Sources: lib.Sources.moved, Removed: removed}
	if out.Text, err = d.write(); err == nil {
		out.Text, out.Rekeyed, err = byIDs(out.Text, lib)
	}
	return out, err
}

func (d *draft) moveRuleSets(sets *Shelf[ruleset.Spec]) error {
	was, moved := d.at("rule-providers"), false
	list := emptied(was)
	for key, value := range tree.Pairs(was) {
		if p := d.RuleProvider(key.Value); p != nil {
			if _, ok := p.Library(); !ok && unadoptable(*p) == "" {
				set, err := sets.take(p.Key, p.Name, setSpec(*p, value))
				if err != nil {
					return err
				}
				key, value, moved = commented(key, value, set.Spec.Text), reference(value, ruleset.Ref(set.ID)), true
			}
		}
		list.Content = append(list.Content, key, value)
	}
	if moved {
		d.set("rule-providers", list)
	}
	return nil
}

// emptied is a mapping to fill with the entries of another, which there may
// be none of.
func emptied(was *yaml.Node) *yaml.Node {
	out := tree.NewMapping()
	if was != nil {
		page.InPlaceOf(was, out).LineComment, out.FootComment = was.LineComment, was.FootComment
	}
	return out
}

// commented is the key of an entry that moves into a library, with the
// comments from among its settings above it. Those in a payload move along,
// unless the library had the same already: text is what that says.
func commented(key, was *yaml.Node, text string) *yaml.Node {
	settings, inside := *was, ""
	settings.LineComment, settings.Content = "", slices.Clone(was.Content)
	if i := tree.Index(&settings, "payload"); i >= 0 && len(settings.Content[i+1].Content) > 0 {
		payload := *settings.Content[i+1]
		inside = comment.In(&payload)
		payload.Content, payload.FootComment = nil, ""
		settings.Content[i+1] = &payload
	}
	out := *key
	out.HeadComment += comment.Of(&settings) + unsaid(inside, text)
	return &out
}

// unsaid are lines of comments less those that a text has, be it behind
// something.
func unsaid(lines, text string) string {
	known := map[string]bool{"#": true}
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		for i := range l {
			if l[i] == '#' && (i == 0 || l[i-1] == ' ') {
				known[l[i:]] = true
			}
		}
	}
	var b strings.Builder
	for l := range strings.Lines(lines) {
		if l = strings.TrimSpace(l); !known[l] {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// reference is an entry on something in a library, in place of was, with
// other keys and values it needs.
func reference(was *yaml.Node, url string, others ...string) *yaml.Node {
	n := tree.NewMapping()
	n.Style = yaml.FlowStyle
	if was != nil {
		n.LineComment = was.LineComment
	}
	for _, text := range append([]string{"type", "http", "url", url}, others...) {
		n.Content = append(n.Content, tree.Text(text))
	}
	return n
}

// unadoptable says why a provider written into the config cannot move into
// the library; "" when it can.
func unadoptable(p RuleProvider) string {
	switch p.Type {
	case "http":
		if strings.HasPrefix(p.URL, ruleset.Scheme) {
			return "的地址无效"
		}
		if !validURL(p.URL) {
			return "的地址需要以 http:// 或 https:// 开头"
		}
	case "inline":
		if len(setSpec(p, nil).Local().Rules) == 0 {
			return "的 payload 中没有有效的规则"
		}
	case "file":
		return "是设备上的文件，Mio 无法读取"
	default:
		return "的 type 应为 http 或 inline"
	}
	return ""
}

// setSpec is what the library keeps of a provider written into a config.
func setSpec(p RuleProvider, value *yaml.Node) ruleset.Spec {
	spec := ruleset.Spec{Note: p.Note}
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
	seq := tree.Follow(tree.Lookup(tree.Follow(v), "payload"))
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return strings.Join(payload, "\n")
	}
	var b strings.Builder
	for _, item := range seq.Content {
		b.WriteString(item.HeadComment)
		if item.Kind == yaml.ScalarNode {
			b.WriteString(strings.TrimSpace(textOf(item)+" "+item.LineComment) + "\n" + item.FootComment)
		}
	}
	return b.String() + seq.FootComment
}

// longestName is how many characters the library allows in a name.
const longestName = 64

// fitting makes a name fit for the library, in at most that many characters.
func fitting(s string, most int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// freeName is a name fit for the library that is not taken, with a number
// behind it if need be.
func freeName(name string, taken func(string) bool) string {
	free := fitting(name, longestName)
	for i := 2; taken(free); i++ {
		number := " " + strconv.Itoa(i)
		free = fitting(name, longestName-len(number)) + number
	}
	return free
}

// groupRules puts rules under a comment that names them into a group, up to the
// next comment that stands on its own. Those that are commented out go where
// they would be without that. The final MATCH stays outside, so that groups can
// move without it.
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
		off, above := cutOff(item.HeadComment)
		over, last := heading(above), parseRule(item.Value).Type == "MATCH"
		if to != &list && (over.name != "" || over.apart || last) {
			to.FootComment, out.HeadComment = off, above
			to, off = &list, ""
		}
		if over.name != "" && !last {
			group := tree.NewMapping()
			group.HeadComment, out.HeadComment = off+over.above, over.below
			group.Content = append(group.Content, tree.Text("name"), tree.Text(over.name))
			if over.note != "" {
				group.Content = append(group.Content, tree.Text("note"), tree.Text(over.note))
			}
			to = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			group.Content = append(group.Content, tree.Text("rules"), to)
			list.Content = append(list.Content, group)
		}
		rule := &out
		if note := uncommented(item.LineComment); note != "" {
			out.LineComment = ""
			rule = page.InPlaceOf(&out, tree.NewMapping())
			rule.FootComment, out.HeadComment, out.FootComment = out.FootComment, "", ""
			rule.Content = []*yaml.Node{tree.Text("rule"), &out, tree.Text("note"), tree.Text(note)}
		}
		to.Content = append(to.Content, rule)
		changed = changed || to != &list || rule != &out
	}
	if to != &list {
		to.FootComment, list.FootComment = cutOff(list.FootComment)
	}
	if changed {
		d.set("rules", &list)
	}
}

// isOff reports whether a line is a rule that is commented out. As an entry of
// the list, it may also be one that only other apps know.
func isOff(l string) bool {
	text, entry := strings.CutPrefix(uncommented(l), "- ")
	var value string
	if yaml.Unmarshal([]byte(text), &value) == nil {
		text = value
	}
	kind, _, more := strings.Cut(strings.TrimSpace(text), ",")
	return parseRule(text).Err == "" ||
		entry && more && kind != "" && strings.Trim(kind, "ABCDEFGHIJKLMNOPQRSTUVWXYZ-") == ""
}

// cutOff takes the rules off some lines that come before anything else there.
func cutOff(lines string) (rules, rest string) {
	at, end := 0, 0
	for l := range strings.Lines(lines) {
		if end += len(l); isOff(l) {
			at = end
		} else if !comment.IsBlank(l) {
			break
		}
	}
	return lines[:at], lines[at:]
}

// title is what the lines above a rule say about the rules from there on.
type title struct {
	// name is "" when they do not say what these are, or not in a few words.
	name, note string
	// above and below are the other lines, when there is a name.
	above, below string
	// apart says that there is something else, parted from what is above it by
	// a blank line.
	apart bool
}

// heading reads the lines above a rule, as in "# ==== 广告 ====\n#
// 拦截广告和跟踪\n". Each comment in them is about what comes below it, up to
// the next one.
func heading(head string) title {
	var out title
	lines := slices.Collect(strings.Lines(head))
	for from := 0; from < len(lines); from++ {
		first := from
		var words []string
		for ; from < len(lines) && !comment.IsBlank(lines[from]) && !isOff(lines[from]); from++ {
			if undecorated(lines[from]) != "" {
				words = append(words, uncommented(lines[from]))
			}
		}
		if len(words) == 0 {
			continue
		}
		if name := undecorated(words[0]); utf8.RuneCountInString(name) <= 24 {
			out = title{name: name, note: joinWrapped(words[1:]), above: strings.Join(lines[:first], "")}
			for _, l := range lines[from:] {
				if undecorated(l) != "" {
					out.below += strings.TrimLeft(l, " \t")
				}
			}
		} else if first > 0 && comment.IsBlank(lines[first-1]) {
			out = title{apart: true}
		}
	}
	return out
}

// undecorated is the text of a comment line without what people draw around a
// heading.
func undecorated(l string) string { return strings.Trim(l, " \t\n#=*~-–—<>|") }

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
