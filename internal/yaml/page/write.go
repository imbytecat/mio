package page

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// writer writes the text of a page.
type writer struct {
	*Page
	strings.Builder
	// now is the style of the section that is being written.
	now style
	// open says that blank lines would be part of the last value, and inside
	// that a comment would be which is further to the right.
	open, inside bool
}

func (w *writer) line(text string) {
	w.WriteString(text + "\n")
	w.open, w.inside = false, false
}

// comments writes lines at an indent.
func (w *writer) comments(text string, indent int) {
	for l := range strings.Lines(text) {
		if !comment.IsBlank(l) {
			w.WriteString(strings.Repeat(" ", indent))
			if w.inside {
				l = strings.TrimLeft(l, " \t")
			}
			w.open, w.inside = false, false
		} else if w.emptied {
			l = "\n"
		}
		if !w.open {
			w.WriteString(l)
		}
	}
}

// block writes the entries of a collection at an indent. The first goes on the
// line that start has begun, if there is one, and what is above it has been
// written. Those of the root are the sections, each in a style of its own.
func (w *writer) block(n *yaml.Node, indent int, start string, root bool) {
	for i, head := range tree.Heads(n) {
		inLine := i == 0 && start != ""
		lead := strings.Repeat(" ", indent)
		if inLine {
			lead = start
		}
		if n.Kind == yaml.MappingNode {
			if !inLine {
				w.comments(head.HeadComment, indent)
			}
			w.pair(head, n.Content[i*2+1], indent, lead, root)
		} else {
			if !inLine {
				w.comments(w.above(head), indent)
			}
			w.item(head, indent, lead)
		}
	}
	w.comments(n.FootComment, indent)
}

// above are the lines above an item, those of what starts behind its dash
// among them, where there is no place for them.
func (w *writer) above(n *yaml.Node) string {
	out := n.HeadComment
	for w.kept(n, nil) == nil && !w.flat(n) {
		out += comment.Lines(n.LineComment)
		if props(n) != "" {
			break
		}
		first := n.Content[0]
		for l := range strings.Lines(first.HeadComment) {
			// It was further to the right only below the dash.
			out += strings.TrimLeft(l, " \t")
		}
		if n.Kind == yaml.MappingNode {
			break
		}
		n = first
	}
	return out
}

func (w *writer) item(n *yaml.Node, indent int, lead string) {
	if e := w.kept(n, nil); e != nil {
		w.copy(e, indent, lead)
		return
	}
	if w.flat(n) {
		w.leaf(n, "", indent, lead+"-", w.entries[PlaceOf(n, false)])
		return
	}
	if props := props(n); props != "" {
		w.line(lead + "- " + props)
		w.block(n, indent+2, "", false)
		return
	}
	step := 2
	if l := w.lookOf(n); l != nil && !l.keyed && l.step > 0 {
		step = l.step
	}
	w.block(n, indent+step, lead+"-"+strings.Repeat(" ", step-1), false)
}

func (w *writer) pair(key, value *yaml.Node, indent int, lead string, section bool) {
	if e := w.kept(key, value); e != nil {
		w.copy(e, indent, lead)
		return
	}
	was := w.entries[PlaceOf(key, true)]
	if section {
		// It may have another one than the rest.
		if w.now = w.style; was != nil {
			w.now = styleOf(w.looksIn(was.from, was.to), w.style)
		}
	}
	start := lead + w.name(key, false)
	if w.flat(value) {
		w.leaf(value, key.LineComment, indent, start, was)
		return
	}
	w.line(cmp.Or(w.opening(was, key, value, lead), together(start, props(value), key.LineComment, value.LineComment)))
	step := w.now.step
	if value.Kind == yaml.SequenceNode && w.now.compact {
		step = 0
	}
	if l := w.lookOf(value); l != nil && l.keyed {
		step = l.step
	}
	w.block(value, indent+step, "", false)
}

// opening is the line of a key as it was, when only something in its value has
// changed.
func (w *writer) opening(was *entry, key, value *yaml.Node, lead string) string {
	if was == nil || !was.opens || !sameBelow(key, was.node) || props(value) != props(was.value) || value.LineComment != "" {
		return ""
	}
	return lead + strings.TrimSuffix(w.lines[was.from].text[was.offset:], "\n")
}

// leaf writes a value without entries on lines of their own behind lead, note
// among its comments. was is the entry that is there already, if any.
func (w *writer) leaf(n *yaml.Node, note string, indent int, lead string, was *entry) {
	text := ""
	if n.Kind == yaml.ScalarNode {
		text = w.spelling(n, false, false)
	} else {
		text = w.inline(n)
	}
	text, more, long := strings.Cut(text, "\n")
	w.line(w.noted(together(lead, text), together(note, n.LineComment), indent, was))
	below := n.FootComment
	switch {
	case long:
		for l := range strings.Lines(more + "\n") {
			if l != "\n" {
				w.WriteString(strings.Repeat(" ", indent))
			}
			w.WriteString(l)
		}
		w.open, w.inside = strings.Contains(text, "+"), true
		below, indent = comment.Aligned(below), indent+1
	case strings.Contains("\n"+below, "\n#"):
		indent += w.now.step
	}
	w.comments(below, indent)
}

// noted is a line with a comment behind it. One that stood apart stays in the
// column it shares with others, or else as far apart as it was.
func (w *writer) noted(text, note string, indent int, was *entry) string {
	if note == "" || was == nil {
		return together(text, note)
	}
	before, ok := strings.CutSuffix(strings.TrimSuffix(w.lines[was.from].text[was.offset:], "\n"), note)
	if !ok || !strings.HasSuffix(before, "  ") {
		return together(text, note)
	}
	gap := len(before) - len(strings.TrimRight(before, " "))
	if w.inColumn(was.from) {
		gap = max(1, indent+utf8.RuneCountInString(before)-utf8.RuneCountInString(text))
	}
	return text + strings.Repeat(" ", gap) + note
}

// copy writes an entry as it was, at another indent.
func (w *writer) copy(e *entry, indent int, lead string) {
	w.WriteString(lead + w.lines[e.from].text[e.offset:])
	more, less := strings.Repeat(" ", max(0, indent-e.offset)), max(0, e.offset-indent)
	for _, l := range w.lines[e.from+1 : e.to] {
		if strings.Trim(l.text, breaks) != "" {
			w.WriteString(more)
		}
		w.WriteString(l.text[min(less, len(l.text)-len(strings.TrimLeft(l.text, " "))):])
	}
	w.open, w.inside = w.lines[e.to-1].open, w.lines[e.to-1].inside
}

// name is a key with its colon.
func (w *writer) name(key *yaml.Node, inline bool) string {
	switch key.Kind {
	case yaml.AliasNode:
		// The colon could be part of the name.
		return w.inline(key) + " :"
	case yaml.ScalarNode:
		return w.spelling(key, inline, true) + ":"
	}
	return w.inline(key) + ":"
}

// inline writes a node on one line.
func (w *writer) inline(n *yaml.Node) string {
	switch n.Kind {
	case yaml.AliasNode:
		return "*" + n.Value
	case yaml.ScalarNode:
		return w.spelling(n, true, false)
	}
	parts := make([]string, 0, len(n.Content))
	open, shut, padding := "[", "]", w.now.lists
	if n.Kind == yaml.MappingNode {
		open, shut, padding = "{", "}", w.now.mappings
		for key, value := range tree.Pairs(n) {
			parts = append(parts, w.name(key, true)+" "+w.inline(value))
		}
	} else {
		for _, item := range n.Content {
			parts = append(parts, w.inline(item))
		}
	}
	if l := w.lookOf(n); l != nil {
		padding = cmp.Or(l.padding, padding)
	}
	if padding >= 0 && len(parts) > 0 {
		open, shut = open+" ", " "+shut
	}
	return together(props(n), open+strings.Join(parts, ", ")+shut)
}

// spelling is a value as the text has it, or else as the encoder writes it.
func (w *writer) spelling(n *yaml.Node, inline, key bool) string {
	s := spelling{n.Value, n.ShortTag(), n.Style, inline, key}
	text, ok := w.spelled[s]
	if ok && n.Anchor == "" {
		return text
	}
	// An item of a list on its own.
	one := *n
	one.HeadComment, one.LineComment, one.FootComment = "", "", ""
	if key && tree.IsNull(n) {
		one.Value = "null"
	}
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{&one}}
	if inline {
		list.Style = yaml.FlowStyle
	}
	switch {
	case (inline || key) && strings.Contains(n.Value, "\n"):
		one.Style = n.Style&yaml.TaggedStyle | yaml.DoubleQuotedStyle
	case key:
		one.Style &^= tree.TextStyle
	}
	out, _ := tree.Encode(list)
	text = strings.TrimSuffix(string(out), "\n")
	if inline {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "["), "]")
	} else {
		text = strings.TrimPrefix(strings.TrimPrefix(text, "-"), " ")
	}
	if n.Anchor == "" {
		if w.spelled == nil {
			w.spelled = map[spelling]string{}
		}
		w.spelled[s] = text
	}
	return text
}

// props are the anchor and the tag written ahead of a collection.
func props(n *yaml.Node) string {
	anchor, tag := "", ""
	if n.Anchor != "" {
		anchor = "&" + n.Anchor
	}
	if n.Style&yaml.TaggedStyle != 0 {
		if tag = n.ShortTag(); !strings.HasPrefix(tag, "!") {
			tag = "!<" + tag + ">"
		}
	}
	return together(anchor, tag)
}

// together are parts of a line, those that are there.
func together(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " ")
}
