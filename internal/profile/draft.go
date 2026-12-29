package profile

import (
	"cmp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/comment"
	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// draft is a config being changed. Nodes of its tree are replaced, never
// altered, for the page to know what is left of the text.
type draft struct {
	*Config
	text []byte
	page *page.Page
	// now is the top-level mapping as it becomes, was the entries it had.
	now *yaml.Node
	was []*yaml.Node
}

// UnixLines has every line of a text end the way those of drafts do.
func UnixLines(text string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\ufeff"))
}

func openDraft(text []byte) (*draft, error) {
	text = []byte(UnixLines(string(text)))
	// Every line has to end for others to come below it. One of a text in the
	// config would say something else then, so it does from the start.
	whole := strings.TrimSuffix(string(text), "\n") + "\n"
	c, err := Parse([]byte(whole))
	if err != nil {
		return nil, err
	}
	d := &draft{Config: c, text: text, page: page.Read(whole, c.written)}
	now := *page.InLines(c.written)
	now.Content = slices.Clone(now.Content)
	if tree.Merges(&now) {
		// What is merged at the top are sections like any other from now on.
		// Parse has written out all there is, so this cannot fail.
		all, _ := tree.Plain(&now)
		for i, key := range tree.Heads(all) {
			if own := tree.Index(&now, key.Value); own >= 0 {
				all.Content[2*i+1] = now.Content[own+1]
			}
		}
		now = *all
	}
	d.now, d.was = &now, slices.Clone(now.Content)
	return d, nil
}

// at is the value of a top-level key as it becomes, to be changed entry by
// entry: what an alias names, and what a merge key gives written out.
func (d *draft) at(key string) *yaml.Node {
	n := tree.Follow(tree.Lookup(d.now, key))
	if tree.Merges(n) {
		// Parse has written out all there is, so this cannot fail.
		n, _ = tree.Plain(n)
	}
	return n
}

// set replaces the value of a top-level key, or adds it above the first of
// before that is there.
func (d *draft) set(key string, value *yaml.Node, before ...string) {
	if i := tree.Index(d.now, key); i >= 0 {
		d.now.Content[i+1] = value
		return
	}
	at := len(d.now.Content)
	for i := at - 2; i >= 0; i -= 2 {
		if slices.Contains(before, d.now.Content[i].Value) {
			at = i
		}
	}
	head := tree.Text(key)
	if at > 0 && slices.ContainsFunc(tree.Heads(d.now)[1:], func(n *yaml.Node) bool { return comment.IsParted(n.HeadComment) }) {
		// Where blank lines part the sections, one does this too.
		head.HeadComment = "\n"
	}
	d.now.Content = slices.Insert(d.now.Content, at, head, value)
}

func (d *draft) remove(key string) {
	if i := tree.Index(d.now, key); i >= 0 {
		d.now.Content = slices.Delete(d.now.Content, i, i+2)
	}
}

// folded is what the draft becomes, with its entries sharing what they can. Keys
// that held what they shared go when nobody is left to share it.
func (d *draft) folded() *yaml.Node {
	root := cmp.Or(page.Fold(d.written, d.now), d.now)
	held, left := holders(d.written), holders(root)
	return tree.Without(root, func(key string) bool { return held[key] && !left[key] })
}

// write returns the text as it becomes. Its entries share what they can. Where
// that cannot be written, nothing is shared.
func (d *draft) write() ([]byte, error) {
	if slices.Equal(d.was, d.now.Content) {
		return d.text, nil
	}
	if out, err := d.page.Write(d.folded()); err == nil {
		return out, nil
	}
	held := holders(d.written)
	root, err := unshared(tree.Without(d.now, func(key string) bool { return held[key] }))
	if err != nil {
		return nil, err
	}
	return d.page.Write(root)
}
