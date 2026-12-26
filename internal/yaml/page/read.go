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

const (
	// breaks are what ends a line for the parser.
	breaks = "\n\u0085\u2028\u2029"
	// blanks are all there is in a line with nothing in it.
	blanks = " \t" + breaks
)

// Read reads the text of a tree, and gives the tree its comments. The panel
// reads a config in the same way, see web/src/lib/yaml/page-read.ts.
func Read(text string, root *yaml.Node) *Page {
	p := &Page{root: root, entries: map[Place]*entry{}, looks: map[Place]*look{}, spelled: map[spelling]string{}}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	for text != "" {
		end := strings.IndexAny(text, breaks)
		_, size := utf8.DecodeRuneInString(text[end:])
		p.lines = append(p.lines, line{text: text[:end+size]})
		text = text[end+size:]
	}
	comment.Drop(root)
	r := reader{Page: p}
	r.scan(root, 0, false, false)
	if from, until := r.bounds(root); r.share(root, from, until, "") {
		p.before, p.after = r.text(0, from), r.text(until, len(p.lines))
	} else {
		p.before = r.comments(0, r.aboveGap(len(p.lines)), 0)
	}
	p.style = styleOf(p.looksIn(0, len(p.lines)), style{step: 2})
	return p
}

// blank reports a line with nothing in it.
func (l line) blank() bool { return !l.inside && strings.Trim(l.text, blanks) == "" }

// comment reports a line with nothing but a comment.
func (l line) comment() bool { return !l.inside && strings.HasPrefix(l.text[l.indent():], "#") }

func (l line) idle() bool { return l.blank() || l.comment() }

// indent is how far a line is indented.
func (l line) indent() int { return len(l.text) - len(strings.TrimLeft(l.text, " \t")) }

// noteAt is where the comment in a line starts, -1 when there is none.
func (l line) noteAt() int {
	for i := l.used; i < len(l.text); i++ {
		if l.text[i] == '#' && (i == l.used || strings.IndexByte(" \t,[]{}", l.text[i-1]) >= 0) {
			return i
		}
	}
	return -1
}

// note is the comment in a line.
func (l line) note() string {
	if at := l.noteAt(); at >= 0 {
		return strings.TrimRight(l.text[at:], breaks)
	}
	return ""
}

// inColumn reports whether the comment behind a line is right above or below
// another. Lines between them that have none do not count.
func (p *Page) inColumn(i int) bool {
	columnOf := func(l line) int {
		if at := l.noteAt(); at >= 0 {
			return utf8.RuneCountInString(l.text[:at])
		}
		return -1
	}
	column := columnOf(p.lines[i])
	for _, step := range []int{-1, 1} {
		for j := i + step; j >= 0 && j < len(p.lines); j += step {
			at := columnOf(p.lines[j])
			if at == column {
				return true
			}
			if at >= 0 && !p.lines[j].comment() {
				break
			}
		}
	}
	return false
}

type reader struct {
	*Page
	// The column that was last looked for, and where it is in its line.
	line, column, offset int
}

// text has some lines as they are.
func (r *reader) text(from, to int) string {
	var b strings.Builder
	for _, l := range r.lines[from:to] {
		b.WriteString(l.text)
	}
	return b.String()
}

// comments are those in some lines, and the blank ones, less an indent.
func (r *reader) comments(from, to, indent int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		switch l := r.lines[i]; {
		case l.blank():
			b.WriteString(strings.TrimRight(l.text, breaks) + "\n")
		case l.comment():
			b.WriteString(l.text[min(indent, l.indent()):l.indent()] + l.note() + "\n")
		default:
			b.WriteString(comment.Lines(l.note()))
		}
	}
	return b.String()
}

// find is where a column is in a line. Columns count characters.
func (r *reader) find(line, column int) int {
	if line != r.line || column < r.column {
		r.line, r.column, r.offset = line, 0, 0
	}
	for text := r.lines[line].text; r.column < column && r.offset < len(text); r.column++ {
		_, size := utf8.DecodeRuneInString(text[r.offset:])
		r.offset += size
	}
	return r.offset
}

// start is where what a node says starts, after its anchor and its tag.
func (r *reader) start(n *yaml.Node) (line, offset int) {
	line = n.Line - 1
	offset = r.find(line, n.Column-1)
	// The first key in a mapping may have an anchor, too.
	anchor := "&" + n.Anchor
	for {
		rest := r.lines[line].text[offset:]
		switch i := strings.IndexAny(rest, " \t"+breaks); {
		case anchor != "&" && strings.HasPrefix(rest, anchor):
			offset, anchor = offset+len(anchor), "&"
		case strings.HasPrefix(rest, "!"):
			offset += i
		case strings.HasPrefix(rest, " "), strings.HasPrefix(rest, "\t"):
			offset++
		case i != 0 && !strings.HasPrefix(rest, "#") || line+1 == len(r.lines):
			return line, offset
		default:
			line, offset = line+1, 0
		}
	}
}

// inBrackets reports whether a list or mapping is written in brackets, as one
// without entries is.
func inBrackets(n *yaml.Node) bool { return len(n.Content) == 0 || n.Style&yaml.FlowStyle != 0 }

// missing reports a value that is not there.
func missing(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Value == "" && n.Style&(quotedStyle|tree.TextStyle) == 0
}

// scan finds out how far the values in a tree reach, and how all of it is
// written. column is that of the entry a node is in.
func (r *reader) scan(n *yaml.Node, column int, inline, key bool) {
	if n.Kind == yaml.ScalarNode && !missing(n) {
		r.value(n, column, inline, key)
	}
	if len(n.Content) == 0 {
		return
	}
	line, offset := r.start(n)
	l := &look{node: n, step: -1}
	r.looks[PlaceOf(n, key)] = l
	if n.Style&yaml.FlowStyle != 0 {
		inline = true
		switch rest := r.lines[line].text[offset+1:]; {
		case strings.HasPrefix(rest, " "):
			l.padding = 1
		case strings.IndexAny(rest, breaks) != 0:
			l.padding = -1
		}
		last := n
		for len(last.Content) > 0 {
			last = last.Content[len(last.Content)-1]
		}
		l.tall = last.Line-1 > line
	}
	for i, child := range n.Content {
		column, key := offset+1, false
		if n.Kind == yaml.MappingNode {
			column, key = n.Content[i&^1].Column, i%2 == 0
		}
		r.scan(child, column, inline, key)
	}
}

func (r *reader) value(n *yaml.Node, column int, inline, key bool) {
	i, at := r.start(n)
	l := &r.lines[i]
	switch {
	case n.Style&tree.TextStyle != 0:
		r.below(i, at, column)
	case n.Style&quotedStyle != 0:
		if last, end := r.quoted(i, at); last == i {
			r.spell(n, l.text[at:end], inline, key)
		}
	case strings.HasPrefix(l.text[at:], n.Value):
		l.used = at + len(n.Value)
		r.spell(n, n.Value, inline, key)
	default:
		// It goes on below, so there is no comment here.
		l.used = len(l.text)
	}
}

// spell remembers how a value is written. One without quotes may need some in
// brackets.
func (r *reader) spell(n *yaml.Node, text string, inline, key bool) {
	if n.Style&yaml.TaggedStyle != 0 {
		return
	}
	for _, in := range []bool{inline, !inline} {
		s := spelling{n.Value, n.ShortTag(), n.Style, in, key}
		if _, ok := r.spelled[s]; !ok && (inline || !in || n.Style&quotedStyle != 0 || !strings.ContainsAny(text, ",[]{}?:#")) {
			r.spelled[s] = text
		}
	}
}

// quoted finds where a value in quotes ends.
func (r *reader) quoted(i, at int) (last, end int) {
	quote := r.lines[i].text[at]
	for at++; ; i, at = i+1, 0 {
		l := &r.lines[i]
		for at < len(l.text) {
			switch {
			case l.text[at] == '\\' && quote == '"':
				at += 2
			case l.text[at] != quote:
				at++
			case quote == '\'' && strings.HasPrefix(l.text[at+1:], "'"):
				at += 2
			default:
				l.used = at + 1
				return i, l.used
			}
		}
		if l.used = len(l.text); i+1 == len(r.lines) {
			return i, l.used
		}
		r.lines[i+1].inside = true
	}
}

// below finds the lines of a value that starts below its | or >, in an entry
// at a column.
func (r *reader) below(i, at, column int) {
	head := r.lines[i].text[at:]
	head = head[:len(head)-len(strings.TrimLeft(head, "|>+-0123456789"))]
	r.lines[i].used = at + len(head)
	indent := -1
	if at := strings.IndexAny(head, "123456789"); at > 0 {
		indent = column - 1 + int(head[at]-'0')
	}
	last, next := i, i+1
	for ; next < len(r.lines); next++ {
		text := strings.TrimRight(r.lines[next].text, breaks)
		spaces := len(text) - len(strings.TrimLeft(text, " "))
		if spaces == len(text) && (indent < 0 || spaces <= indent) {
			continue
		}
		if indent < 0 {
			indent = max(spaces, column)
		}
		if spaces < indent {
			break
		}
		last = next
	}
	open := strings.Contains(head, "+")
	if open {
		last = next - 1
	}
	for j := i + 1; j <= last; j++ {
		r.lines[j].inside, r.lines[j].used = true, len(r.lines[j].text)
	}
	r.lines[last].open = open
}

// first is where the entries of a collection start.
func (r *reader) first(n *yaml.Node) (line, offset int) {
	if n.Kind == yaml.MappingNode {
		return n.Content[0].Line - 1, n.Content[0].Column - 1
	}
	return r.start(n)
}

// aboveGap is the end of some lines, less the blank ones there.
func (r *reader) aboveGap(end int) int {
	for end > 0 && r.lines[end-1].blank() {
		end--
	}
	return end
}

// bounds are the lines the entries of the root are in: a document may have
// marks of where it starts and ends.
func (r *reader) bounds(root *yaml.Node) (from, until int) {
	if len(root.Content) == 0 {
		return 0, 0
	}
	until, _ = r.first(root)
	for i := range until {
		if !r.lines[i].idle() {
			from = i + 1
		}
	}
	for ; until < len(r.lines); until++ {
		mark, _, _ := strings.Cut(strings.TrimRight(r.lines[until].text, breaks), " ")
		if !r.lines[until].inside && (mark == "---" || mark == "...") {
			break
		}
	}
	return from, r.aboveGap(until)
}

// share gives the entries of a collection their lines, which are among those
// from from up to until. above is a comment to put above the first. It reports
// whether each has lines of its own.
func (r *reader) share(n *yaml.Node, from, until int, above string) bool {
	starts, offset := r.starts(n, until)
	if len(starts) == 0 {
		return false
	}
	keyed := n.Kind == yaml.MappingNode
	for i, head := range tree.Heads(n) {
		e := &entry{node: head, from: starts[i], to: until, offset: offset}
		if keyed {
			e.value = n.Content[i*2+1]
		}
		if i+1 < len(starts) {
			e.to = starts[i+1]
		}
		r.end(e)
		head.HeadComment = above + r.comments(from, e.from, offset)
		r.fill(e)
		r.entries[PlaceOf(head, keyed)] = e
		above, from = "", e.to
	}
	n.FootComment = r.comments(from, until, offset)
	return true
}

// starts are the lines the entries of a collection start on, and where in
// these. There are none for one in brackets, or written in a way nobody does.
func (r *reader) starts(n *yaml.Node, until int) (lines []int, offset int) {
	if inBrackets(n) {
		return nil, 0
	}
	first, offset := r.first(n)
	if n.Kind == yaml.MappingNode {
		if line, _ := r.start(n); line != first {
			// Above the first key is a mark that it is one.
			return nil, 0
		}
		for key := range tree.Pairs(n) {
			text := r.lines[key.Line-1].text
			indent := text[:min(offset, len(text))]
			if len(lines) == 0 {
				// It may be the first in an item.
				indent = strings.ReplaceAll(indent, "-", " ")
			}
			if key.Column-1 != offset || strings.Trim(indent, " ") != "" {
				return nil, 0
			}
			lines = append(lines, key.Line-1)
		}
		return lines, offset
	}
	lines = []int{first}
	for i := first + 1; i < until; i++ {
		text := strings.TrimRight(r.lines[i].text, breaks)
		if rest := strings.TrimLeft(text, " "); !r.lines[i].inside && len(text)-len(rest) == offset && dashed(rest) {
			lines = append(lines, i)
		}
	}
	if len(lines) != len(n.Content) {
		return nil, 0
	}
	return lines, offset
}

// dashed reports whether a text starts as an item of a list does.
func dashed(text string) bool { return text == "-" || strings.HasPrefix(text, "- ") }

// end finds the end of an entry in the lines up to the next. Comments below its
// last value belong to it when they are further to the right. So do items that
// someone turned off right below its list, or where one could be, wherever
// they are.
func (r *reader) end(e *entry) {
	next := e.to
	for e.to > e.from+1 && r.lines[e.to-1].idle() {
		e.to--
	}
	below := e.value != nil && (missing(e.value) || e.value.Kind == yaml.SequenceNode && !inBrackets(e.value))
	// off is where the dash of such an item is, whose other lines are further
	// to the right, and -1 after something else, which left says there was.
	off, left := -1, false
	for i := e.to; i < next; i++ {
		l := r.lines[i]
		if l.blank() {
			if left {
				return
			}
			below = false
			continue
		}
		its := l.indent() > e.offset
		if !its && below {
			text := strings.TrimLeft(l.note(), "#")
			said := strings.TrimLeft(text, " ")
			if at := len(text) - len(said); dashed(said) {
				off = at
			} else if at <= off {
				off = -1
			}
			its = off >= 0
		}
		if !its && !below {
			return
		}
		if left = !its; its {
			e.to = i + 1
		}
	}
}

// fill gives what is in an entry its comments.
func (r *reader) fill(e *entry) {
	n, note := cmp.Or(e.value, e.node), r.lines[e.from].note()
	if !inBrackets(n) {
		first, offset := r.first(n)
		above := ""
		if first > e.from && e.value == nil {
			// An item has nothing it could stand behind but the dash.
			above = comment.Lines(note)
		}
		if r.share(n, e.from+1, e.to, above) {
			if e.value != nil {
				e.node.LineComment = note
				e.opens = !slices.ContainsFunc(r.lines[e.from+1:first], func(l line) bool { return !l.idle() })
			}
			if e.value != nil || first == e.from {
				l := r.lookOf(n)
				l.keyed, l.step = e.value != nil, offset-e.offset
			}
			return
		}
	}
	last := e.to - 1
	for last > e.from && r.lines[last].idle() {
		last--
	}
	start := n.Line - 1
	if !missing(n) {
		start, _ = r.start(n)
	}
	if n.Style&tree.TextStyle != 0 {
		last = start
	}
	if l := r.lookOf(n); l != nil && last > start {
		l.tall = true
	}
	n.LineComment = r.lines[last].note()
	inner := ""
	switch {
	case last == e.from:
	case start == e.from:
		inner = comment.Lines(note)
	case e.value != nil:
		e.node.LineComment = note
	default:
		n.LineComment = together(note, n.LineComment)
	}
	for i := e.from + 1; i < last; i++ {
		inner += comment.Lines(r.lines[i].note())
	}
	n.FootComment = inner + r.comments(last+1, e.to, e.offset)
}
