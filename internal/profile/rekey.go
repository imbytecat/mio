package profile

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ident"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A config calls what it has from the library by keys, which are the IDs that
// has there. Another one does as well, as long as it could be an ID: a name in
// Chinese is for people, and nothing to type into every rule.

// Rekeyed is a key of a config that was changed.
type Rekeyed struct{ From, To string }

// Rekey has a config call the entry of the library at an address by the ID that
// has now. It gives nil for one that did not call it by the ID from before.
func Rekey(text []byte, address, was, now string) ([]byte, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, err
	}
	if p := d.ProxyProvider(was); p != nil && p.URL == address {
		d.rekey(map[string]string{was: d.freeKey(keysOf(d.at("proxy-providers")), now)}, nil)
	} else if p := d.RuleProvider(was); p != nil && p.URL == address {
		d.rekey(nil, map[string]string{was: free(keysOf(d.at("rule-providers")), now)})
	} else {
		return nil, nil
	}
	return d.write()
}

// free is a key besides some others: an ID, or what is made of some texts.
func free(others []string, id string, texts ...string) string {
	return ident.New(func(key string) bool { return slices.Contains(others, key) }, id, texts...)
}

// freeKey is a key for one more proxy-provider besides some others. No group has
// it as its name, so that nobody takes one for the other.
func (d *draft) freeKey(others []string, id string, texts ...string) string {
	others = slices.Clone(others)
	for _, g := range d.Groups {
		others = append(others, g.Name)
	}
	return free(others, id, texts...)
}

func keysOf(m *yaml.Node) []string {
	var out []string
	for key := range tree.Pairs(m) {
		out = append(out, key.Value)
	}
	return out
}

// byIDs has a config call what it has from a library by the IDs of that, where
// it has a key that could be none. A provider that waits for a source gets one
// that is made up, and keeps the key as its name.
func byIDs(text []byte, lib Library) ([]byte, []Rekeyed, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, nil, err
	}
	var out []Rekeyed
	sources, sets, names := map[string]string{}, map[string]string{}, map[string]string{}
	keys := keysOf(d.at("proxy-providers"))
	for _, p := range d.ProxyProviders {
		if ident.Check(p.Key) == nil {
			continue
		}
		id, _ := p.Library()
		var key string
		if it := lib.Sources.item(id); it != nil {
			key = d.freeKey(keys, it.Key)
		} else if p.Slot() {
			key = d.freeKey(keys, "", p.Name, p.Key, "sub")
			names[key] = p.Name
		} else {
			continue
		}
		sources[p.Key], keys, out = key, append(keys, key), append(out, Rekeyed{p.Key, key})
	}
	keys = keysOf(d.at("rule-providers"))
	for _, p := range d.RuleProviders {
		id, _ := p.Library()
		if it := lib.Sets.item(id); it != nil && ident.Check(p.Key) != nil {
			key := free(keys, it.Key)
			sets[p.Key], keys, out = key, append(keys, key), append(out, Rekeyed{p.Key, key})
		}
	}
	if len(out) == 0 {
		return text, nil, nil
	}
	d.rekey(sources, sets)
	if len(names) > 0 {
		was := d.at("proxy-providers")
		list := emptied(was)
		for key, value := range tree.Pairs(was) {
			if name := names[key.Value]; name != "" {
				if value, err = tree.Plain(value); err != nil {
					return nil, nil, err
				}
				value = withName(value, name)
			}
			list.Content = append(list.Content, key, value)
		}
		d.set("proxy-providers", list)
	}
	text, err = d.write()
	return text, out, err
}

// withName is an entry that says what people call it, unless it did so already.
func withName(entry *yaml.Node, name string) *yaml.Node {
	if tree.Index(entry, "name") >= 0 {
		return entry
	}
	out := *entry
	out.Content = append([]*yaml.Node{tree.Text("name"), tree.Text(name)}, entry.Content...)
	return &out
}

// rekey has the config call its providers by other keys, wherever it does. Both
// have the new keys by those there are.
func (d *draft) rekey(sources, sets map[string]string) {
	texts := map[*yaml.Node]string{}
	for section, to := range map[string]map[string]string{"proxy-providers": sources, "rule-providers": sets} {
		for key := range tree.Pairs(tree.Mapping(tree.Lookup(d.root, section))) {
			if to[key.Value] != "" {
				texts[key] = to[key.Value]
			}
		}
	}
	for _, g := range d.Groups {
		for _, item := range tree.Items(tree.Lookup(g.node, "use")) {
			if to := sources[textOf(item)]; to != "" {
				texts[item] = to
			}
		}
	}
	eachRuleText(d.root, func(n *yaml.Node) {
		line := strings.TrimSpace(n.Value)
		if now := rule.Rewrite(line, true, func(typ, value string, options []string) (string, string, []string) {
			if typ == "RULE-SET" {
				value = cmp.Or(sets[value], value)
			}
			return typ, value, options
		}); now != line {
			texts[n] = now
		}
	})
	eachText(settings, d.root, nil, func(_ []any, n *yaml.Node, is *syntax) {
		if is.sets == nil {
			return
		}
		named := false
		now := is.sets(n.Value, func(set string) []string {
			named = named || sets[set] != ""
			return []string{cmp.Or(sets[set], set)}
		})
		if named {
			texts[n] = now[0]
		}
	})
	d.respell(texts)
}

// eachRuleText goes through the texts of all rules, also of those that cannot be
// read.
func eachRuleText(root *yaml.Node, fn func(*yaml.Node)) {
	var look func(list *yaml.Node)
	look = func(list *yaml.Node) {
		for _, item := range tree.Items(list) {
			switch {
			case isRuleGroup(item):
				look(tree.Lookup(item, "rules"))
			case tree.Mapping(item) != nil:
				item = tree.Lookup(item, "rule")
			}
			if textOf(item) != "" {
				fn(item)
			}
		}
	}
	look(tree.Lookup(root, "rules"))
	for _, list := range tree.Pairs(tree.Mapping(tree.Lookup(root, "sub-rules"))) {
		look(list)
	}
}

// respell writes other texts in the place of some of the config. What entries
// share is changed for all of them, unless that means something else to some.
func (d *draft) respell(texts map[*yaml.Node]string) {
	places := map[page.Place]string{}
	for n, text := range texts {
		places[page.PlaceOf(n, false)] = text
	}
	alone := respelled(d.root, func(n *yaml.Node) (string, bool) { text, ok := texts[n]; return text, ok })
	// What only holds something for others means nothing itself.
	settings := func(root *yaml.Node) *yaml.Node {
		return tree.Without(root, func(key string) bool { return !known(key) })
	}
	for _, places := range []map[page.Place]string{withShared(d.now, places), places} {
		now := respelled(d.now, func(n *yaml.Node) (string, bool) { text, ok := places[page.PlaceOf(n, false)]; return text, ok })
		if says, err := tree.Plain(now); err == nil && tree.Alike(settings(says), settings(alone)) {
			d.now = now
			return
		}
	}
	d.now = alone
}

// withShared are the texts for some places, and the same for the text that an
// alias in one of these stands for.
func withShared(root *yaml.Node, places map[page.Place]string) map[page.Place]string {
	out := maps.Clone(places)
	var look func(n *yaml.Node)
	look = func(n *yaml.Node) {
		if text, ok := places[page.PlaceOf(n, false)]; ok && n.Kind == yaml.AliasNode {
			if at := page.PlaceOf(n.Alias, false); places[at] == "" {
				out[at] = text
			}
		}
		for _, child := range n.Content {
			look(child)
		}
	}
	look(root)
	return out
}

// respelled is a tree with the texts that other has for some of its nodes.
func respelled(root *yaml.Node, other func(*yaml.Node) (string, bool)) *yaml.Node {
	// changed has the nodes that are others now, for aliases to name these.
	changed := map[*yaml.Node]*yaml.Node{}
	var walk func(n *yaml.Node) *yaml.Node
	walk = func(n *yaml.Node) *yaml.Node {
		text, ok := other(n)
		switch is := changed[n.Alias]; {
		case n.Kind == yaml.AliasNode && ok && (is == nil || is.Value != text):
			out := page.InPlaceOf(n, tree.Text(text))
			out.LineComment, out.FootComment = n.LineComment, n.FootComment
			return out
		case is != nil:
			out := *n
			out.Alias = is
			return &out
		case n.Kind == yaml.ScalarNode && ok:
			changed[n] = retold(n, text)
			return changed[n]
		}
		content := make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			content[i] = walk(child)
		}
		if slices.Equal(content, n.Content) {
			return n
		}
		out := *n
		out.Content = content
		changed[n] = &out
		return &out
	}
	return walk(root)
}
