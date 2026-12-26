package target

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What the settings in a section are is between the user and the client. How
// they are put together is not: the client refuses the whole file for a list
// in the place of a mapping. And where nothing is generated, only the client's
// own config can tell whether a section adds an entry or means to change one.

// shape is how a part of a client's config is put together. The zero shape is
// that of anything.
type shape struct {
	form
	// parts are what is known to be in a mapping. each is any other value in
	// it, or any entry of a list. closed says that the client refuses keys that
	// are not among the parts.
	parts  parts
	each   *shape
	closed bool
	// entries says more about those of a list, or of a mapping by their names.
	entries *entryShape
	// adds says that a value goes behind the generated ones without a sign:
	// the rest of the file needs these.
	adds bool
}

type parts map[string]shape

// entryShape is what tells entries apart.
type entryShape struct {
	// by is the key with the name of an entry in a list, and named says that
	// one of its own needs it too, not only one that changes another.
	by    string
	named bool
	// whole tells an entry of its own from one that only changes another.
	// Without it, any entry with a new name is its own.
	whole func(entry *yaml.Node) bool
	// foreign entries are never Mio's, so there are none to change.
	foreign bool
	// known are those the check of configs looks for by itself.
	known bool
}

const (
	lists     = "列表"
	lacksType = " 没有写 type"
)

var (
	aLine  = shape{form: form{"文本", func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode }}}
	aBlock = shape{form: form{"一组键值", func(n *yaml.Node) bool { return n.Kind == yaml.MappingNode }}}
	aList  = shape{form: form{lists, func(n *yaml.Node) bool { return n.Kind == yaml.SequenceNode }}}
)

// blockOf is a mapping that has some lists.
func blockOf(names ...string) shape {
	known := parts{}
	for _, name := range names {
		known[name] = aList
	}
	return aBlock.with(known)
}

// with is for a mapping some of whose keys are known, and only for one with no
// others; and is for more of them.
func (s shape) with(known parts) shape {
	s.parts = known
	return s
}

func (s shape) and(more parts) shape {
	known := maps.Clone(s.parts)
	maps.Copy(known, more)
	return s.with(known)
}

func (s shape) only(known parts) shape {
	s.closed = true
	return s.with(known)
}

// of is for a list or a mapping of the same all over, and having for one of
// entries.
func (s shape) of(each shape) shape {
	s.each = &each
	return s
}

func (s shape) having(entries entryShape) shape {
	s.entries = &entries
	return s.of(aBlock)
}

// own reports whether an entry does not need another to change.
func (e *entryShape) own(entry *yaml.Node) bool { return e.whole == nil || e.whole(entry) }

// typed entries say what they are.
func typed(entry *yaml.Node) bool { return tree.Lookup(entry, "type") != nil }

// entry is the shape of the entries of a list, and in that of a value in a
// mapping, or of a change to an entry under its name.
func (s shape) entry() shape {
	if s.each == nil {
		return shape{}
	}
	return *s.each
}

func (s shape) in(name string) shape {
	if part, known := s.parts[name]; known {
		return part
	}
	return s.entry()
}

// alone reports whether a value of a list is one entry of it without the list.
// What to change in some by their names is a mapping too, with others in it.
func (s shape) alone(n *yaml.Node) bool {
	switch {
	case s.want != lists || n.Kind == yaml.SequenceNode || tree.IsNull(n):
		return false
	case s.entries != nil:
		return textAt(n, s.entries.by) != "" || textAt(n, "type") != ""
	}
	return s.each == nil || s.each.fits(n)
}

// changes reports whether a value says what to change in the entries of a
// list, by their names.
func (s shape) changes(n *yaml.Node, how rune) bool {
	return s.entries != nil && s.want == lists && !s.entries.foreign && n.Kind == yaml.MappingNode && how != replace && !s.alone(n)
}

// own is what a profile says for the client alone, or a group of it, in full:
// with a list around every entry that stands by itself, and with a sign on what
// needs one only.
func (s shape) own(section *yaml.Node) *yaml.Node {
	if section != nil {
		section = tree.Clone(section)
		s.wrap(section)
	}
	return section
}

func (s shape) wrap(n *yaml.Node) {
	switch n.Kind {
	case yaml.SequenceNode:
		for _, entry := range n.Content {
			s.entry().wrap(entry)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			name, how := operator(key.Value)
			part := s.in(name)
			switch {
			case part.adds && how == merge && !tree.IsNull(value):
				n.Content[i] = tree.Text(name + "+")
			case !part.adds && how == replace && value.Kind == yaml.ScalarNode && part.want != lists:
				// One value always takes the place of another.
				n.Content[i] = tree.Text(name)
			}
			if part.alone(value) {
				value = joined(tree.Items(value))
				n.Content[i+1] = value
			}
			part.wrap(value)
		}
	}
}

// faults finds what is put together in another way. how is what the sign on
// its key says.
func (s shape) faults(n *yaml.Node, how rune, client string, path ...string) []fault {
	below := func(name string) []string { return append(slices.Clip(path), name) }
	var out []fault
	// check is for an entry, at a place of a list or by itself.
	check := func(entry *yaml.Node, at string, item ...any) {
		each, text := s.entry(), ""
		if each.fits != nil && !each.fits(entry) {
			text = profile.Needs(each.want)
		} else if s.entries != nil {
			text = s.entries.lack(entry)
		}
		if text != "" {
			if at != "" {
				text = at + strings.TrimPrefix(text, " ")
			}
			out = append(out, fault{level: "error", text: text, line: entry.Line, path: path, item: item})
			return
		}
		way := path
		if s.entries != nil && textAt(entry, s.entries.by) != "" {
			way = below(textAt(entry, s.entries.by))
		}
		out = append(out, each.faults(entry, merge, client, way...)...)
	}
	switch {
	case s.fits == nil || tree.IsNull(n):
	case s.changes(n, how):
		for name, change := range tree.Pairs(n) {
			out = append(out, s.entry().faults(change, merge, client, below(name.Value)...)...)
		}
	case s.alone(n):
		check(n, "")
	case !s.fits(n):
		out = append(out, fault{level: "error", text: profile.Needs(s.want), line: n.Line, path: path})
	case n.Kind == yaml.SequenceNode:
		for i, entry := range n.Content {
			check(entry, fmt.Sprintf(" 中的第 %d 项", i+1), i)
		}
	default:
		for key, value := range tree.Pairs(n) {
			name, how := operator(key.Value)
			part, known := s.parts[name]
			switch {
			case known:
			case s.each != nil:
				part = *s.each
				if part.fits(value) && s.entries != nil && s.entries.foreign && !s.entries.own(value) {
					out = append(out, fault{level: "error", text: lacksType, line: key.Line, path: below(name)})
				}
			case s.closed:
				out = append(out, fault{level: "warning", text: " 不是已知的设置，会原样交给 " + client + "。名称写错时，它会拒绝整份配置", line: key.Line, path: below(name)})
			}
			out = append(out, part.faults(value, how, client, below(name)...)...)
		}
	}
	return out
}

// lack is what an entry of a list should have and does not.
func (e *entryShape) lack(entry *yaml.Node) string {
	switch own := e.own(entry); {
	case !own && e.foreign:
		return lacksType
	case tree.Lookup(entry, e.by) == nil && (e.named || !own):
		return " 没有写 " + e.by
	}
	return ""
}

// reach is what a part of a section can do: it leaves out what changes entries
// that are not there, and tells idle about each. base is what was generated at
// its place, if anything was. The second result tells whether there is anything
// to do.
func (s shape) reach(over, base *yaml.Node, path string, idle func(list, name string, entry *yaml.Node)) (*yaml.Node, bool) {
	if s.entries == nil && s.parts == nil || over.Kind == yaml.ScalarNode {
		return over, true
	}
	out := *over
	out.Content = nil
	if s.entries == nil {
		// What one key adds to a list, the next can change, but nothing that
		// one takes away.
		after := map[string]*yaml.Node{}
		for key, value := range tree.Pairs(over) {
			name, how := operator(key.Value)
			part, had := s.in(name), tree.Lookup(base, name)
			if left := after[name]; left != nil {
				had = left
			}
			if how == replace {
				had = nil
			}
			value, any := part.reach(value, had, strings.TrimPrefix(path+"."+name, "."), idle)
			if by := part.by(nil); tree.IsNull(value) {
				after[name] = joined(nil)
			} else if by != "" {
				left := slices.DeleteFunc(slices.Clone(tree.Items(had)), func(entry *yaml.Node) bool {
					change := tree.Lookup(value, textAt(entry, by))
					return change != nil && tree.IsNull(change)
				})
				if value.Kind == yaml.SequenceNode {
					left = append(left, value.Content...)
				}
				after[name] = joined(left)
			}
			if any || how == replace {
				out.Content = append(out.Content, key, value)
			}
		}
		return &out, len(out.Content) > 0 || len(over.Content) == 0
	}
	there := func(name string, entry *yaml.Node) bool {
		found := tree.Lookup(base, name) != nil
		if s.want == lists {
			found = named(base, s.entries.by, name) >= 0
		}
		// Taking something away that is not there is no loss.
		if !found && !tree.IsNull(entry) && !s.entries.known {
			idle(path, name, entry)
		}
		return found
	}
	if over.Kind == yaml.SequenceNode {
		for _, entry := range over.Content {
			name, _ := joinedText(tree.Lookup(entry, s.entries.by))
			if s.entries.own(entry) || there(name, entry) {
				out.Content = append(out.Content, entry)
			}
		}
		return &out, len(out.Content) > 0 || len(over.Content) == 0
	}
	for key, entry := range tree.Pairs(over) {
		if s.want != lists && s.entries.own(entry) || there(key.Value, entry) {
			out.Content = append(out.Content, key, entry)
		}
	}
	return &out, len(out.Content) > 0
}

// lay puts a profile's section for the client over what was generated.
func (n *notes) lay(root, section *yaml.Node) {
	if section == nil {
		return
	}
	var messages []string
	places, names := map[string]string{}, map[string][]string{}
	section, _ = n.target.shape.reach(section, root, "", func(list, name string, entry *yaml.Node) {
		message := n.target.ID + " 部分修改的 " + list + " 有些不在配置里，已忽略"
		if typed(entry) {
			message = n.target.ID + " 部分的 " + list + " 写成了一组键值，只能修改已有的项。要添加新的，请写成列表中的一项"
		}
		if names[message] == nil {
			messages, places[message] = append(messages, message), list
		}
		names[message] = append(names[message], name)
	})
	for _, message := range messages {
		n.lost(message+"。涉及 "+counted(names[message], "项"), n.target.ID, places[message])
	}
	n.target.shape.lay(root, section)
}
