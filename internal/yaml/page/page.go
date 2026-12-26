// Package page writes a changed YAML tree over the text it was read from, so
// that whatever did not change stays the way people wrote it.
package page

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A Page is the text a tree was read from. It is there to write another tree
// made of that one: every entry that still says the same keeps its text to the
// letter, and what is new looks like the rest. The panel writes a config in the
// same way, see web/src/lib/yaml/page.ts.
//
// Comments and blank lines belong to the tree for that. The parser puts them
// where a change may lose them, or drops them, so Read does it instead:
//
//   - The HeadComment of a key or an item has the lines above it, from the
//     entry before on. Blank ones are among them, and each has its line break.
//   - The LineComment of a value is the comment behind it, that of a key the
//     one behind the key when the value starts below.
//   - The FootComment of a value has the lines below it, or below the last of
//     its entries. When these have no lines of their own, all the comments
//     among them come first.
//
// Lines go as far to the right as the entry they are about does, and those
// below a value without entries further than that.
type Page struct {
	// root is the tree it was read for.
	root  *yaml.Node
	lines []line
	// entries are those of the text, by where they start.
	entries map[Place]*entry
	// looks are how lists and mappings are set out, by where they start.
	looks map[Place]*look
	// spelled is how values are written.
	spelled map[spelling]string
	// style is how most of it is set out.
	style style
	// before and after are the lines around the tree.
	before, after string
	// emptied says that blank lines go without the blanks in them.
	emptied bool
}

// line is a line of a text, with its line break.
type line struct {
	text string
	// inside says that it starts in the middle of a value.
	inside bool
	// used is how far values reach in it. A # after that starts a comment.
	used int
	// open says that it ends a value which blank lines below would be part of.
	open bool
}

// Place is where a node starts, which tells the nodes of a text apart. The
// first key of a mapping starts where the mapping does.
type Place struct {
	line, column int
	key          bool
}

func PlaceOf(n *yaml.Node, key bool) Place { return Place{n.Line, n.Column, key} }

// InPlaceOf puts a node in the place of another, with what is written above it.
func InPlaceOf(was, n *yaml.Node) *yaml.Node {
	n.Line, n.Column, n.HeadComment = was.Line, was.Column, was.HeadComment
	return n
}

// entry is an entry of a mapping or a list with lines of its own.
type entry struct {
	// node is the key or the item, value that of a key.
	node, value *yaml.Node
	// opens says that the first line only has the key, and the entries of its
	// value are below.
	opens bool
	// The lines from from up to to are its own, less an offset in the first.
	from, to, offset int
}

// look is how a list or a mapping is set out.
type look struct {
	node *yaml.Node
	// keyed says that it is below a key, not behind the dash of an item.
	keyed bool
	// step is how much further to the right its entries are than what it is
	// in, -1 when that does not show.
	step int
	// padding is 1 when there are spaces inside of its brackets, -1 when there
	// are none, and 0 when that does not show.
	padding int
	// tall says that its brackets are on several lines.
	tall bool
}

// spelling tells apart what may be written differently.
type spelling struct {
	value, tag  string
	style       yaml.Style
	inline, key bool
}

const quotedStyle = yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle

// style is how what is new is set out.
type style struct {
	// step is how far entries are set off from the key they are under. Compact
	// lists are not.
	step    int
	compact bool
	// The padding of brackets, that of mappings and that of lists; see look.
	mappings, lists int
}

// styleOf is the style of a part of a text, as far as it shows there.
func styleOf(looks []*look, otherwise style) style {
	out := otherwise
	if i := slices.IndexFunc(looks, func(l *look) bool { return l.keyed && l.step >= 2 && l.step <= 8 }); i >= 0 {
		out.step = looks[i].step
	}
	if i := slices.IndexFunc(looks, func(l *look) bool { return l.keyed && l.node.Kind == yaml.SequenceNode }); i >= 0 {
		out.compact = looks[i].step == 0
	}
	// Most brackets of a kind tell, or at last those of the other kind.
	mappings, lists := padding(looks, yaml.MappingNode), padding(looks, yaml.SequenceNode)
	out.mappings = cmp.Or(mappings, otherwise.mappings, lists)
	out.lists = cmp.Or(lists, otherwise.lists, mappings)
	return out
}

// padding is that of most brackets of a kind.
func padding(looks []*look, kind yaml.Kind) int {
	sum, shows := 0, false
	for _, l := range looks {
		if l.node.Kind == kind && l.padding != 0 {
			sum, shows = sum+l.padding, true
		}
	}
	switch {
	case !shows:
		return 0
	case sum < 0:
		return -1
	}
	return 1
}

// looksIn are those of the lines from from up to to, in their order.
func (p *Page) looksIn(from, to int) []*look {
	var out []*look
	for _, l := range p.looks {
		if l.node.Line > from && l.node.Line <= to {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b *look) int {
		return cmp.Or(cmp.Compare(a.node.Line, b.node.Line), cmp.Compare(a.node.Column, b.node.Column))
	})
	return out
}

// anew is a page that is set out the same, but has nothing in it yet.
func (p *Page) anew() *Page {
	out := *p
	out.entries, out.spelled = nil, nil
	return &out
}

// uncommented is what a line has ahead of its comment.
var uncommented = regexp.MustCompile(`(?m)^[^#\n]+`)

// bare is a page with its entries, but with nothing but comments around them:
// next to others, a line of blanks may be part of a text above it, and what a
// document starts with may be about something else.
func (p *Page) bare() *Page {
	out := *p
	out.before, out.after = uncommented.ReplaceAllString(p.before, ""), uncommented.ReplaceAllString(p.after, "")
	out.emptied = true
	return &out
}

// InLines is a config with lines for its sections and for what is in them, also
// when it is in brackets, as JSON is.
func InLines(root *yaml.Node) *yaml.Node {
	if root.Style&yaml.FlowStyle == 0 {
		return root
	}
	out := *root
	out.Style, out.Content = out.Style&^yaml.FlowStyle, slices.Clone(root.Content)
	for i := 1; i < len(out.Content); i += 2 {
		section := *out.Content[i]
		section.Style &^= yaml.FlowStyle
		out.Content[i] = &section
	}
	return &out
}

// Write is the text of a page with a config as it is now, set out by InLines.
func (p *Page) Write(root *yaml.Node) ([]byte, error) { return p.written(InLines(root)) }

// WritePart is the text of a part of a page, or of something new in its style,
// without the lines around the page.
func (p *Page) WritePart(root *yaml.Node) ([]byte, error) {
	part := *p
	part.before, part.after = "", ""
	return part.written(root)
}

func (p *Page) written(root *yaml.Node) ([]byte, error) {
	root = p.settle(root)
	// How a text looks is worth less than what it says.
	for _, on := range []*Page{p, p.bare(), p.bare().anew()} {
		if out := on.text(root); says(out, root) {
			return out, nil
		}
	}
	return nil, errors.New("无法改写这份配置，请简化其中少见的 YAML 写法后重试")
}

func (p *Page) text(root *yaml.Node) []byte {
	w := writer{Page: p, now: p.style}
	w.WriteString(p.before)
	if len(root.Content) == 0 && !says([]byte(p.before), root) {
		// Below a mark that something follows, nothing is not the same.
		w.line(w.inline(root))
	}
	w.block(root, 0, "", true)
	after := p.after
	if w.Len() == 0 {
		after = strings.TrimLeft(after, blanks)
	}
	w.comments(after, 0)
	return []byte(w.String())
}

// says reports whether a text reads as a tree, comments aside. A list is one
// whatever its tag, and so is a mapping.
func says(text []byte, root *yaml.Node) bool {
	var doc yaml.Node
	if yaml.Unmarshal(text, &doc) != nil {
		return false
	}
	if len(doc.Content) == 0 {
		return len(root.Content) == 0
	}
	return equal(root, doc.Content[0], map[[2]*yaml.Node]bool{})
}

// equal reports whether two trees say the same, aliases counting as what
// they name. seen holds what has been compared.
func equal(a, b *yaml.Node, seen map[[2]*yaml.Node]bool) bool {
	a, b = tree.Follow(a), tree.Follow(b)
	pair := [2]*yaml.Node{a, b}
	if seen[pair] {
		return true
	}
	seen[pair] = true
	return a.Kind == b.Kind && (a.Kind != yaml.ScalarNode || a.ShortTag() == b.ShortTag()) && (a.Value == b.Value || tree.IsNull(a)) &&
		slices.EqualFunc(a.Content, b.Content, func(x, y *yaml.Node) bool { return equal(x, y, seen) })
}

// lookOf is how a list or a mapping was set out that was there already.
func (p *Page) lookOf(n *yaml.Node) *look {
	if l := p.looks[PlaceOf(n, false)]; l != nil && l.node.Kind == n.Kind {
		return l
	}
	return nil
}

// flat reports whether a node goes on one line: it has no entries, or has
// them in brackets that are on one line already, without comments and texts
// that take more. What is in brackets is so itself.
func (p *Page) flat(n *yaml.Node) bool { return inBrackets(n) && p.fits(n) }

func (p *Page) fits(n *yaml.Node) bool {
	if l := p.lookOf(n); l != nil && l.tall && len(n.Content) > 0 {
		return false
	}
	return !slices.ContainsFunc(n.Content, func(n *yaml.Node) bool {
		return !p.fits(n) || n.Style&tree.TextStyle != 0 || strings.Contains(n.HeadComment+n.LineComment+n.FootComment, "#")
	})
}

// kept is the entry that is there already and says the same, nil when there is
// none. What is above it does not count.
func (p *Page) kept(n, value *yaml.Node) *entry {
	e := p.entries[PlaceOf(n, value != nil)]
	if e == nil || !sameBelow(n, e.node) || value != nil && !same(value, e.value) {
		return nil
	}
	return e
}

// same reports whether two trees are written the same.
func same(a, b *yaml.Node) bool {
	return a == b || a.HeadComment == b.HeadComment && sameBelow(a, b)
}

// sameBelow is same, whatever is above them. Aliases are by their names.
func sameBelow(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.Style == b.Style && a.Tag == b.Tag && a.Value == b.Value && a.Anchor == b.Anchor &&
		a.LineComment == b.LineComment && a.FootComment == b.FootComment && slices.EqualFunc(a.Content, b.Content, same)
}
