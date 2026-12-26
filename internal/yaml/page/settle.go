package page

import (
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What stands on its own above an entry, parted from it by a blank line, is
// about a place in the list. It stays there when the entry goes elsewhere.
// Changes have to think neither of that nor of the blank lines between entries:
// settling sets right what they did. They tell entries apart by where these
// start in the text; what is new has no such place, or takes that of another.

// inOrder finds as many of some numbers as there can be that are in order. Of
// two that have changed places, it is the higher one.
func inOrder(numbers []int) map[int]bool {
	// The first number of a row of every length, the highest there can be.
	var starts []int
	// The number behind each one in its row.
	behind := map[int]int{}
	for _, n := range slices.Backward(numbers) {
		at := len(starts)
		for at > 0 && starts[at-1] <= n {
			at--
		}
		if at > 0 {
			behind[n] = starts[at-1]
		}
		if at == len(starts) {
			starts = append(starts, n)
		} else {
			starts[at] = n
		}
	}
	out := map[int]bool{}
	if len(starts) > 0 {
		for n, ok := starts[len(starts)-1], true; ok; n, ok = behind[n] {
			out[n] = true
		}
	}
	return out
}

// settling is a list or mapping of a page whose entries have changed.
type settling struct {
	node  *yaml.Node
	keyed bool
	// was and is are the heads of its entries, before and now.
	was, is []*yaml.Node
	// places are where the entries were among them, and stay says of those
	// which are still in their order.
	places map[Place]int
	stay   map[int]bool
	// parted says that blank lines parted all of the entries.
	parted bool
	// alone are the lines that stayed above every place, less those of entries
	// that stay themselves.
	alone []string
}

// firstIn is the place of the first entry of the list that is in a node.
func (l *settling) firstIn(n *yaml.Node) (int, bool) {
	keyed := n.Kind == yaml.MappingNode
	for _, head := range tree.Heads(n) {
		if at, ok := l.places[PlaceOf(head, keyed)]; ok {
			return at, true
		}
	}
	for _, child := range n.Content {
		if at, ok := l.firstIn(child); ok {
			return at, true
		}
	}
	return 0, false
}

// seat is where an entry of the text is now, and what it comes behind.
type seat struct {
	head  *yaml.Node
	after Place
}

// settlement sets the lines right above everything that has changed in a tree:
// they are first taken off all that leaves its place, which may be for another
// list, and then given to what stands there.
type settlement struct {
	*Page
	seats   map[Place]seat
	changed []*settling
	// above and below are the lines that nodes get.
	above, below map[*yaml.Node]string
}

// settle is a tree made of the one of the page, with the lines above its
// entries set right.
func (p *Page) settle(root *yaml.Node) *yaml.Node {
	s := settlement{Page: p, seats: map[Place]seat{}, above: map[*yaml.Node]string{}, below: map[*yaml.Node]string{}}
	if s.find(root); len(s.changed) == 0 {
		return root
	}
	for _, l := range s.changed {
		s.lift(l)
	}
	for _, l := range s.changed {
		s.lay(l)
	}
	return s.rebuilt(root)
}

// find goes through a tree for the entries of the text, and for the lists and
// mappings whose entries are others now.
func (s *settlement) find(n *yaml.Node) {
	l := s.lookOf(n)
	if len(n.Content) == 0 && l == nil {
		return
	}
	is, keyed := tree.Heads(n), n.Kind == yaml.MappingNode
	for i, head := range is {
		if head.Line > 0 {
			now := seat{head: head}
			if i > 0 {
				now.after = PlaceOf(is[i-1], keyed)
			}
			s.seats[PlaceOf(head, keyed)] = now
		}
	}
	if l != nil {
		if was := tree.Heads(l.node); !slices.EqualFunc(was, is, func(a, b *yaml.Node) bool { return PlaceOf(a, keyed) == PlaceOf(b, keyed) }) {
			s.changed = append(s.changed, &settling{node: n, keyed: keyed, was: was, is: is})
		}
	}
	for _, child := range n.Content {
		s.find(child)
	}
}

// lift takes the lines that stay above the places of a list off the entries
// that go elsewhere.
func (s *settlement) lift(l *settling) {
	l.places, l.alone = map[Place]int{}, make([]string, len(l.was))
	for i, head := range l.was {
		l.places[PlaceOf(head, l.keyed)] = i
	}
	var order []int
	for _, head := range l.is {
		if i, ok := l.places[PlaceOf(head, l.keyed)]; ok {
			order = append(order, i)
		}
	}
	l.stay = inOrder(order)
	l.parted = len(l.was) > 1 && !slices.ContainsFunc(l.was[1:], func(n *yaml.Node) bool { return !comment.IsParted(n.HeadComment) })
	for i, head := range l.was {
		at := PlaceOf(head, l.keyed)
		now, ok := s.seats[at]
		switch {
		case i == 0 && len(l.is) > 0 && PlaceOf(l.is[0], l.keyed) == at, i > 0 && l.stay[i]:
			continue
		case i > 0 && ok && now.after == PlaceOf(l.was[i-1], l.keyed):
			// What goes elsewhere together keeps what is between it.
			continue
		case ok:
			head = now.head
		}
		alone, own := comment.Apart(head.HeadComment)
		if l.alone[i] = alone; ok {
			s.above[head] = own
		} else if i == 0 && l.node.Line == s.root.Line && l.node.Column == s.root.Column && alone == "" && own != "" {
			// A comment that the text starts with may be about all of it.
			l.alone[i] = own + "\n"
		}
	}
}

// reach says for every entry which places have their lines above it, or above
// an earlier one: those before the number.
func (l *settling) reach() []int {
	out, first := make([]int, len(l.is)), len(l.was)
	step := len(l.node.Content) / max(len(l.is), 1)
	for i, head := range slices.Backward(l.is) {
		at, known := l.places[PlaceOf(head, l.keyed)]
		if known {
			known = l.stay[at]
		} else {
			// What is new may have entries of the list in it, and is where
			// these were.
			at, known = l.firstIn(l.node.Content[(i+1)*step-1])
		}
		if out[i] = first; known {
			first, out[i] = at, at+1
		}
	}
	return out
}

// lay puts the lines that stayed in a list above what stands there now.
func (s *settlement) lay(l *settling) {
	next := 0
	// upTo takes what stayed above the places up to one.
	upTo := func(place int) string {
		lines := ""
		for ; next < place; next++ {
			lines = comment.Stacked(lines, l.alone[next])
		}
		return lines
	}
	reach := l.reach()
	for i, head := range l.is {
		at, known := l.places[PlaceOf(head, l.keyed)]
		lines, ok := s.above[head]
		if !ok {
			lines = head.HeadComment
		}
		top, left := "", ""
		if i == 0 {
			// Nothing gets above the first lines of a list.
			top = upTo(1)
		}
		if !known || l.stay[at] {
			// What is new to the list takes the place of what went from there.
			left = upTo(reach[i])
		}
		switch {
		case i == 0 && at > 0:
			lines = comment.Stacked(comment.Stacked(top, comment.WithoutGap(left)), comment.WithoutGap(lines))
		case i == 0:
			lines = comment.Stacked(comment.Stacked(top, comment.WithoutGap(left)), lines)
		default:
			if lines = comment.Stacked(left, lines); l.parted && !comment.IsParted(lines) {
				lines = "\n" + lines
			}
		}
		s.above[head] = lines
	}
	s.below[l.node] = comment.WithoutEnd(comment.Stacked(upTo(len(l.alone)), l.node.FootComment))
}

// rebuilt is a node with the lines it and all in it get, a copy as far as there
// are any.
func (s *settlement) rebuilt(n *yaml.Node) *yaml.Node {
	out := *n
	out.Content = slices.Clone(n.Content)
	for i, child := range n.Content {
		out.Content[i] = s.rebuilt(child)
	}
	if lines, ok := s.above[n]; ok {
		out.HeadComment = lines
	}
	if lines, ok := s.below[n]; ok {
		out.FootComment = lines
	}
	if out.HeadComment == n.HeadComment && out.FootComment == n.FootComment && slices.Equal(out.Content, n.Content) {
		return n
	}
	return &out
}
