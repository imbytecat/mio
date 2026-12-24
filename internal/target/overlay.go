package target

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// overlay lays a section of a profile over a generated mapping. A section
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
// Where that is not what is meant, a key says so: "+rules" puts entries in
// front of the generated ones, "rules+" behind them, and "outbounds!" takes
// the place of whatever is there.
func overlay(base, over *yaml.Node) {
	if over == nil || over.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(over.Content); i += 2 {
		key, how := operator(over.Content[i].Value)
		value := over.Content[i+1]
		at := indexOf(base, key)
		switch {
		case empty(value):
			if at >= 0 {
				base.Content = slices.Delete(base.Content, at, at+2)
			}
		case at < 0:
			name := *over.Content[i]
			name.Value = key
			base.Content = append(base.Content, &name, built(value))
		default:
			base.Content[at+1] = merged(base.Content[at+1], value, how)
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

func merged(base, over *yaml.Node, how rune) *yaml.Node {
	switch how {
	case prepend:
		return joined(entries(built(over)), entries(base))
	case extend:
		return joined(entries(base), entries(built(over)))
	case replace:
		return built(over)
	}
	switch {
	case base.Kind == yaml.MappingNode && over.Kind == yaml.MappingNode:
		overlay(base, over)
		return base
	case base.Kind == yaml.SequenceNode && over.Kind == yaml.SequenceNode:
		key := nameKey(base)
		if key == "" || nameKey(over) != key {
			break
		}
		for _, entry := range over.Content {
			if i := named(base, key, at(entry, key).Value); i < 0 {
				base.Content = append(base.Content, built(entry))
			} else {
				overlay(base.Content[i], entry)
			}
		}
		return base
	case base.Kind == yaml.SequenceNode && over.Kind == yaml.MappingNode:
		key := nameKey(base)
		if key == "" && len(base.Content) > 0 {
			break
		}
		for i := 0; i+1 < len(over.Content); i += 2 {
			entry := named(base, key, over.Content[i].Value)
			if entry < 0 {
				continue
			}
			if value := over.Content[i+1]; empty(value) {
				base.Content = slices.Delete(base.Content, entry, entry+1)
			} else {
				overlay(base.Content[entry], value)
			}
		}
		return base
	}
	return built(over)
}

// named finds an entry of a list by its name.
func named(list *yaml.Node, key, name string) int {
	return slices.IndexFunc(list.Content, func(n *yaml.Node) bool { return at(n, key).Value == name })
}

// empty values take away what was generated.
func empty(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

// built is a value of a section where nothing was generated: signs on its
// keys have nothing to work on.
func built(over *yaml.Node) *yaml.Node {
	switch over.Kind {
	case yaml.MappingNode:
		out := &yaml.Node{Kind: yaml.MappingNode, Tag: over.Tag, Style: over.Style}
		overlay(out, over)
		return out
	case yaml.SequenceNode:
		out := &yaml.Node{Kind: yaml.SequenceNode, Tag: over.Tag, Style: over.Style}
		for _, item := range over.Content {
			out.Content = append(out.Content, built(item))
		}
		return out
	}
	return over
}

// nameKey is the key the entries of a list are named by; "" for a list of
// anything else.
func nameKey(n *yaml.Node) string {
	for _, key := range []string{"tag", "name"} {
		if len(n.Content) > 0 && !slices.ContainsFunc(n.Content, func(entry *yaml.Node) bool {
			v := at(entry, key)
			return v == nil || v.Kind != yaml.ScalarNode
		}) {
			return key
		}
	}
	return ""
}

// entries are the items of a list, or the one value there is.
func entries(n *yaml.Node) []*yaml.Node {
	if n.Kind == yaml.SequenceNode {
		return n.Content
	}
	return []*yaml.Node{n}
}

func joined(a, b []*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: append(slices.Clone(a), b...)}
}

func indexOf(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}
