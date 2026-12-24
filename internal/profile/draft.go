package profile

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// draft is a config being changed. Its top-level entries are replaced, never
// altered: those that stay keep their text to the letter, comments and blank
// lines included, and an alias goes on meaning what it meant.
type draft struct {
	*Config
	text []byte
	// now is the top-level mapping as it becomes, was the entries it had.
	now *yaml.Node
	was []*yaml.Node

	layout layout
	// lead is the text above the first entry, parts that of each entry; nil
	// when the entries do not have lines of their own.
	lead  []string
	parts []part
}

// part is the text of a top-level entry.
type part struct {
	head []string // the comment right above it
	own  []string
	tail []string // blank lines and comments on their own after it
}

func openDraft(text []byte) (*draft, error) {
	text = []byte(strings.ReplaceAll(string(text), "\r\n", "\n"))
	c, err := Parse(text)
	if err != nil {
		return nil, err
	}
	now := *c.written
	lines := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
	d := &draft{Config: c, text: text, now: &now, layout: layoutOf(lines, c.written)}
	if merges(c.written) {
		// Entries merged at the top have no text of their own to keep.
		now.Content = c.device().root.Content
	} else {
		d.split(lines)
	}
	d.was = now.Content
	now.Content = slices.Clone(now.Content)
	return d, nil
}

// at is the value of a top-level key as it becomes, to be changed entry by
// entry: what an alias names, and what a merge key gives written out.
func (d *draft) at(key string) *yaml.Node {
	n := follow(lookup(d.now, key))
	if merges(n) {
		// Parse has written out all there is, so this cannot fail.
		n, _ = plain(n)
	}
	return n
}

// split tells which lines belong to which entry, and has the comments of
// the tree follow: the parser puts those between entries on either side.
func (d *draft) split(lines []string) {
	root := d.written
	starts := make([]int, 0, len(root.Content)/2)
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Column != 1 || key.Line > len(lines) || i > 0 && key.Line <= root.Content[i-2].Line {
			return
		}
		at := key.Line - 1
		for at > 0 && strings.HasPrefix(lines[at-1], "#") {
			at--
		}
		starts = append(starts, at)
	}
	if len(starts) == 0 {
		return
	}
	d.lead = lines[:starts[0]]
	d.doc.HeadComment, root.HeadComment = comments(d.lead), ""
	d.doc.FootComment, root.FootComment = "", ""
	for i, start := range starts {
		next := len(lines)
		if i+1 < len(starts) {
			next = starts[i+1]
		}
		key, value := root.Content[2*i], root.Content[2*i+1]
		end := next
		for end > key.Line && (strings.TrimSpace(lines[end-1]) == "" || strings.HasPrefix(lines[end-1], "#")) {
			end--
		}
		p := part{head: lines[start : key.Line-1], own: lines[key.Line-1 : end], tail: lines[end:next]}
		d.parts = append(d.parts, p)
		dropFoot(value, p.tail)
		key.HeadComment, key.FootComment = comments(p.head), comments(p.tail)
	}
}

// comments are the comments among lines, a blank line between paragraphs.
func comments(lines []string) string {
	var kept []string
	for _, l := range lines {
		if strings.HasPrefix(l, "#") {
			kept = append(kept, l)
		} else if n := len(kept); n > 0 && kept[n-1] != "" {
			kept = append(kept, "")
		}
	}
	return strings.TrimRight(strings.Join(kept, "\n"), "\n")
}

// dropFoot takes a comment that comes after an entry off the last node in it.
func dropFoot(n *yaml.Node, tail []string) {
	if n.FootComment != "" && !slices.ContainsFunc(strings.Split(n.FootComment, "\n"), func(l string) bool { return !slices.Contains(tail, l) }) {
		n.FootComment = ""
	}
	for _, child := range n.Content[max(0, len(n.Content)-2):] {
		dropFoot(child, tail)
	}
}

// set replaces the value of a top-level key, or adds it above the first of
// before that is there.
func (d *draft) set(key string, value *yaml.Node, before ...string) {
	if i := keyIndex(d.now, key); i >= 0 {
		d.now.Content[i+1] = value
		return
	}
	at := len(d.now.Content)
	for i := at - 2; i >= 0; i -= 2 {
		if slices.Contains(before, d.now.Content[i].Value) {
			at = i
		}
	}
	d.now.Content = slices.Insert(d.now.Content, at, scalar(key), value)
}

func (d *draft) remove(key string) {
	if i := keyIndex(d.now, key); i >= 0 {
		d.now.Content = slices.Delete(d.now.Content, i, i+2)
	}
}

// write returns the text as it becomes. A config that cannot be changed
// entry by entry, as aliases name what changed or everything is on one line,
// is written anew, with its aliases written out.
func (d *draft) write() ([]byte, error) {
	if slices.Equal(d.was, d.now.Content) {
		return d.text, nil
	}
	// Keys that held what entries share may have nobody left to share it.
	left := holders(d.now)
	for key, used := range holders(d.written) {
		if used && !left[key] {
			d.remove(key)
		}
	}
	if out, ok := d.patch(); ok {
		if c, err := Parse(out); err == nil && equal(d.now, c.written, map[[2]*yaml.Node]bool{}) {
			return out, nil
		}
	}
	root, err := plain(without(d.now, func(key string) bool { _, held := left[key]; return held }))
	if err != nil {
		return nil, err
	}
	doc := *d.doc
	doc.Content = []*yaml.Node{root}
	return d.layout.encode(&doc)
}

// patch puts the entries that changed into the text.
func (d *draft) patch() ([]byte, bool) {
	if d.parts == nil {
		return nil, false
	}
	spaced := slices.ContainsFunc(d.parts[:len(d.parts)-1], func(p part) bool { return slices.Contains(p.tail, "") })
	out := slices.Clone(d.lead)
	parted := func() bool { return len(out) == 0 || strings.TrimSpace(out[len(out)-1]) == "" }
	// Of an entry that goes, what stands on its own stays.
	done := 0
	skip := func(to int) {
		for ; done < to; done++ {
			tail := d.parts[done].tail
			for parted() && len(tail) > 0 && strings.TrimSpace(tail[0]) == "" {
				tail = tail[1:]
			}
			out = append(out, tail...)
		}
	}
	was := func(key *yaml.Node) int { return slices.Index(d.was, key) }
	for i := 0; i+1 < len(d.now.Content); i += 2 {
		key, value := d.now.Content[i], d.now.Content[i+1]
		if at := was(key); at >= 0 {
			skip(at / 2)
			p := d.parts[at/2]
			own := p.own
			if value != d.was[at+1] {
				var ok bool
				if own, ok = d.entry(key, value); !ok {
					return nil, false
				}
			}
			out = slices.Concat(out, p.head, own, p.tail)
			done++
			continue
		}
		next := len(d.parts)
		for j := i + 2; j < len(d.now.Content); j += 2 {
			if at := was(d.now.Content[j]); at >= 0 {
				next = at / 2
				break
			}
		}
		skip(next)
		own, ok := d.entry(key, value)
		if !ok {
			return nil, false
		}
		if spaced && !parted() {
			out = append(out, "")
		}
		if out = append(out, own...); spaced {
			out = append(out, "")
		}
	}
	skip(len(d.parts))
	return []byte(strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"), true
}

// entry writes a top-level entry, less the comments around it.
func (d *draft) entry(key, value *yaml.Node) ([]string, bool) {
	k := *key
	k.HeadComment, k.FootComment = "", ""
	out, err := d.layout.encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{&k, value}}}})
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n"), err == nil
}

// equal reports whether two trees say the same, aliases counting as what
// they name. seen holds what has been compared.
func equal(a, b *yaml.Node, seen map[[2]*yaml.Node]bool) bool {
	a, b = follow(a), follow(b)
	pair := [2]*yaml.Node{a, b}
	if seen[pair] {
		return true
	}
	seen[pair] = true
	return a.Kind == b.Kind && a.ShortTag() == b.ShortTag() && a.Value == b.Value &&
		slices.EqualFunc(a.Content, b.Content, func(x, y *yaml.Node) bool { return equal(x, y, seen) })
}

// layoutOf reads off how a config is written, the way the panel does.
func layoutOf(lines []string, root *yaml.Node) layout {
	l := layout{padded: paddedFlow(lines, root)}
	for i := 1; i < len(root.Content); i += 2 {
		v := root.Content[i]
		if v.Style&yaml.FlowStyle != 0 || len(v.Content) == 0 || v.Line == root.Content[i-1].Line {
			continue
		}
		if v.Column == 1 {
			l.compact = true
		} else if n := v.Column - 1; l.indent == 0 && n >= 2 && n <= 8 {
			l.indent = n
		}
	}
	if l.indent == 0 {
		l.indent = 2
	}
	return l
}

// paddedFlow reports whether the flow collections under a node are written
// with spaces inside their brackets, { a: 1 } rather than {a: 1}, as most
// of them are; so when there are none, as the panel takes it.
func paddedFlow(lines []string, n *yaml.Node) bool {
	padded, tight := 0, 0
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Style&yaml.FlowStyle != 0 && len(n.Content) > 0 && n.Line >= 1 && n.Line <= len(lines) {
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
