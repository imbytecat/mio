package target

import (
	"iter"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// lay puts what a profile says for a client alone over a generated mapping. It
// is written as a part of the client's own config:
//
//   - mappings merge key by key;
//   - lists whose entries have names merge entry by entry, and new entries
//     go to the end;
//   - a mapping over such a list changes the entries it names, as long as
//     they are there: "inbounds: {tun-in: {mtu: 1400}}";
//   - any other value takes the place of the generated one, and an empty
//     one takes it away.
//
// Where that is not what is meant, a key says so: "+rules" puts new entries in
// front of the generated ones, "rules+" behind them, but for those that have to
// be the first or the last, and "outbounds!" takes the place of whatever is
// there.
func (s shape) lay(base, over *yaml.Node) {
	if over == nil || over.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(over.Content); i += 2 {
		key, how := operator(over.Content[i].Value)
		value, part := over.Content[i+1], s.in(key)
		if part.want == aBlock.want && how != replace {
			how = merge // There is nothing in it to go in front of, or behind.
		}
		at := tree.Index(base, key)
		switch {
		case tree.IsNull(value):
			if at >= 0 {
				base.Content = slices.Delete(base.Content, at, at+2)
			}
		case at < 0:
			name := *over.Content[i]
			name.Value = key
			if value = part.built(value); how == prepend || how == extend {
				value = joined(tree.Items(value))
			}
			base.Content = append(base.Content, &name, value)
		default:
			base.Content[at+1] = part.merged(base.Content[at+1], value, how)
		}
	}
}

// How a value goes over a generated one.
const (
	merge   = 0
	prepend = '<'
	extend  = '>'
	replace = '!'
)

// operator reads how a key of a section wants its value used. The sign only
// counts on a word: "+.example.com" is a domain.
func operator(key string) (string, rune) {
	how, name := rune(merge), key
	if rest, ok := strings.CutPrefix(key, "+"); ok {
		how, name = prepend, rest
	} else if rest, ok := strings.CutSuffix(key, "+"); ok {
		how, name = extend, rest
	} else if rest, ok := strings.CutSuffix(key, "!"); ok {
		how, name = replace, rest
	}
	if first, _ := utf8.DecodeRuneInString(name); how == merge || !unicode.IsLetter(first) {
		return key, merge
	}
	return name, how
}

// signed goes through the values of a key in a section, whatever the signs on
// it say.
func signed(section *yaml.Node, key string) iter.Seq[*yaml.Node] {
	return func(yield func(*yaml.Node) bool) {
		for written, value := range tree.Pairs(section) {
			if name, _ := operator(written.Value); name == key && !yield(value) {
				return
			}
		}
	}
}

// mentions reports whether a section says anything about a key.
func mentions(section *yaml.Node, key string) bool {
	for range signed(section, key) {
		return true
	}
	return false
}

// wants is all that a section says about the settings in one of its parts.
func (s shape) wants(section *yaml.Node, part string) *yaml.Node {
	out := obj()
	for settings := range signed(section, part) {
		s.in(part).lay(out, settings)
	}
	return out
}

// The lines of generated entries that nothing goes in front of, or behind.
const (
	ahead  = -1
	behind = -2
)

func (s shape) merged(base, over *yaml.Node, how rune) *yaml.Node {
	list, key := base.Kind == yaml.SequenceNode, s.by(base)
	switch {
	case how == replace:
	case base.Kind == yaml.MappingNode && over.Kind == yaml.MappingNode:
		s.lay(base, over)
		return base
	case list && over.Kind == yaml.MappingNode && (key != "" || how == merge && len(base.Content) == 0):
		// Whatever the sign: there is nothing new in it.
		for i := 0; i+1 < len(over.Content); i += 2 {
			entry := named(base, key, over.Content[i].Value)
			if entry < 0 {
				continue
			}
			if value := over.Content[i+1]; tree.IsNull(value) {
				base.Content = slices.Delete(base.Content, entry, entry+1)
			} else {
				s.entry().change(base.Content[entry], value)
			}
		}
		return base
	case how != merge || list && over.Kind == yaml.SequenceNode && key != "" && !slices.ContainsFunc(over.Content, func(entry *yaml.Node) bool { return entry.Kind != yaml.MappingNode }):
		var more []*yaml.Node
		for _, entry := range tree.Items(over) {
			if key == "" || !s.patched(base, key, entry) {
				more = append(more, s.entry().built(entry))
			}
		}
		had := tree.Items(base)
		at := len(had)
		if how == prepend {
			at = 0
			for at < len(had) && had[at].Line == ahead {
				at++
			}
		} else {
			for at > 0 && had[at-1].Line == behind {
				at--
			}
		}
		return joined(had[:at], more, had[at:])
	}
	return s.built(over)
}

// change lays what a section says about an entry over it. One that is made
// something else has no use for the settings only what it was knows: sing-box
// refuses the whole file for them.
func (s shape) change(entry, over *yaml.Node) {
	if was, is := textAt(entry, "type"), textAt(over, "type"); is != "" && is != was {
		for _, key := range settingsOf[was] {
			if i := tree.Index(entry, key); i >= 0 {
				entry.Content = slices.Delete(entry.Content, i, i+2)
			}
		}
	}
	s.lay(entry, over)
}

// settingsOf are the settings that only one type of groups, or of rule sets,
// has in sing-box.
var settingsOf = map[string][]string{
	"selector": {"default"},
	"urltest":  {"url", "interval", "tolerance", "idle_timeout"},
	"inline":   {"rules"},
	"local":    {"path", "format"},
	"remote":   {"url", "format", "update_interval", "download_detour", "http_client"},
}

// patch changes the entries of a list that a section names, and adds nothing to
// it.
func (s shape) patch(list, over *yaml.Node) {
	switch {
	case list == nil || over == nil:
	case over.Kind == yaml.MappingNode:
		s.merged(list, over, merge)
	default:
		for _, entry := range over.Content {
			s.patched(list, s.by(list), entry)
		}
	}
}

// patched changes the entry of a list that has the name of another one, if there
// is any.
func (s shape) patched(list *yaml.Node, key string, entry *yaml.Node) bool {
	name := tree.Lookup(entry, key)
	if name == nil {
		return false
	}
	i := named(list, key, name.Value)
	if i >= 0 {
		s.entry().change(list.Content[i], entry)
	}
	return i >= 0
}

// named finds an entry of a list by its name; -1 without one. A section can
// have taken the names of others away.
func named(list *yaml.Node, key, name string) int {
	if list == nil {
		return -1
	}
	return slices.IndexFunc(list.Content, func(n *yaml.Node) bool { v := tree.Lookup(n, key); return v != nil && v.Value == name })
}

// built is a value of a section where nothing was generated: signs on its
// keys have nothing to work on.
func (s shape) built(over *yaml.Node) *yaml.Node {
	switch over.Kind {
	case yaml.MappingNode:
		out := &yaml.Node{Kind: yaml.MappingNode, Tag: over.Tag, Style: over.Style}
		s.lay(out, over)
		return out
	case yaml.SequenceNode:
		out := &yaml.Node{Kind: yaml.SequenceNode, Tag: over.Tag, Style: over.Style}
		for _, item := range over.Content {
			out.Content = append(out.Content, s.entry().built(item))
		}
		return out
	}
	return over
}

// by is the key the entries of a list are named by; "" for a list of anything
// else. Where nothing is known of the list, its entries tell.
func (s shape) by(list *yaml.Node) string {
	switch {
	case s.entries != nil:
		return s.entries.by
	case s.want == lists || list == nil:
		return ""
	}
	return nameKey(list)
}

// nameKey is the key all entries of a list are named by; "" without one.
func nameKey(n *yaml.Node) string {
	for _, key := range []string{"tag", "name"} {
		if len(n.Content) > 0 && !slices.ContainsFunc(n.Content, func(entry *yaml.Node) bool {
			v := tree.Lookup(entry, key)
			return v == nil || v.Kind != yaml.ScalarNode
		}) {
			return key
		}
	}
	return ""
}

func joined(parts ...[]*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: slices.Concat(parts...)}
}
