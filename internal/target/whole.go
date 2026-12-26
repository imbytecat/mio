package target

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A client refuses the whole of a file that names something it does not have,
// or that does not fit together. Nothing generated is like that. But a section
// can take away what the rest of a file uses, or name what never was there.

// lacks are the things a finished file names but does not have.
type lacks struct {
	order []string
	uses  map[string][]string
	// flaws are what else is wrong with it.
	flaws []string
}

// add notes that something is missing at a place.
func (l *lacks) add(what, name, place string) {
	what += "「" + name + "」"
	if l.uses == nil {
		l.uses = map[string][]string{}
	}
	if l.uses[what] == nil {
		l.order = append(l.order, what)
	}
	l.uses[what] = append(l.uses[what], place)
}

// flaw notes that something else is wrong.
func (l *lacks) flaw(what string) { l.flaws = append(l.flaws, what) }

// err is what is wrong with the file, if anything is.
func (l *lacks) err(t *Target) error {
	var what string
	switch {
	case len(l.order) > 0:
		missing := l.order[0]
		what = "配置里没有" + profile.Spaced(missing) + "，却有 " + counted(l.uses[missing], "处使用它")
	case len(l.flaws) > 0:
		what = l.flaws[0]
	default:
		return nil
	}
	return errors.New(t.ID + " 部分合并后，" + what + "。" + t.Name + " 无法使用这份配置")
}

// twice finds the lists of a file that have two entries with the same name.
func (l *lacks) twice(s shape, n *yaml.Node, path ...string) {
	for key, value := range tree.Pairs(n) {
		part, way := s.parts[key.Value], append(slices.Clip(path), key.Value)
		if part.entries == nil || part.want != lists {
			l.twice(part, value, way...)
			continue
		}
		seen := map[string]bool{}
		for _, entry := range tree.Items(value) {
			for _, name := range tree.Items(tree.Lookup(entry, part.entries.by)) {
				if seen[name.Value] {
					l.flaw(strings.Join(way, ".") + " 中有两项都叫「" + name.Value + "」")
				}
				seen[name.Value] = true
			}
		}
	}
}

// members sees to it that a group has something under one of some keys.
func (l *lacks) members(name string, group *yaml.Node, keys ...string) {
	if !slices.ContainsFunc(keys, func(key string) bool { return len(tree.Items(tree.Lookup(group, key))) > 0 }) {
		l.flaw("策略组「" + name + "」没有成员")
	}
}

// outbounds finds the outbounds that a file names and does not have, and those
// that lead back to themselves. lists have those it has, by the names under a
// key, and groups are the ones that list others under another key. dialer is
// the key with the one that others are reached through. A group does without
// what is gone as long as something is left, so a section may take a node
// away, or name one that its source has no more. None has a member twice.
func (l *lacks) outbounds(n *notes, root *yaml.Node, lists []*yaml.Node, by string, groups *yaml.Node, members, dialer string) error {
	has := map[string]bool{}
	for _, list := range lists {
		for _, entry := range tree.Items(list) {
			name := textAt(entry, by)
			if has[name] && name != "" {
				l.flaw("有两个出口都叫「" + name + "」")
				return l.err(n.target)
			}
			has[name] = true
		}
	}
	missing := map[string]bool{}
	profile.NeedsOutbounds(n.target.ID, root, func(name string, _ []any) { missing[name] = missing[name] || !has[name] })
	for _, group := range tree.Items(groups) {
		list := tree.Lookup(group, members)
		if list == nil || list.Kind != yaml.SequenceNode {
			continue
		}
		// A section may add a member that is there already.
		in := map[string]bool{}
		left := slices.DeleteFunc(slices.Clone(list.Content), func(member *yaml.Node) bool {
			again := in[member.Value]
			in[member.Value] = true
			return again || missing[member.Value]
		})
		if len(left) == 0 {
			continue
		}
		name := textAt(group, by)
		for _, member := range list.Content {
			if missing[member.Value] && name != global {
				n.ofGroup(name, Lost, "策略组的成员「"+member.Value+"」不在配置里，已去掉", n.target.ID)
			}
		}
		list.Content = left
		// The first one stands in for the one to use.
		if i := tree.Index(group, "default"); i >= 0 && !slices.ContainsFunc(left, func(member *yaml.Node) bool { return member.Value == group.Content[i+1].Value }) {
			n.ofGroup(name, Lost, "默认成员「"+group.Content[i+1].Value+"」不在策略组里，将使用第一个成员", n.target.ID)
			group.Content = slices.Delete(group.Content, i, i+2)
		}
	}
	profile.NeedsOutbounds(n.target.ID, root, func(name string, path []any) {
		if missing[name] {
			l.add("出口", name, place(root, path))
		}
	})
	next := map[string][]string{}
	var names []string
	for _, list := range lists {
		for _, entry := range tree.Items(list) {
			name := textAt(entry, by)
			names = append(names, name)
			for _, key := range []string{members, dialer} {
				for _, to := range tree.Items(tree.Lookup(entry, key)) {
					next[name] = append(next[name], to.Value)
				}
			}
		}
	}
	for _, way := range profile.Loops(next, names) {
		l.flaw("出口循环引用：" + strings.Join(way, " → "))
	}
	return nil
}

// place writes where in a file something is, with the names of entries that
// have one: "outbounds[HK].detour".
func place(root *yaml.Node, path []any) string {
	var b strings.Builder
	for _, part := range path {
		i, ok := part.(int)
		if !ok {
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(part.(string))
			root = tree.Lookup(root, part.(string))
			continue
		}
		label := strconv.Itoa(i)
		if root = tree.Items(root)[i]; root.Kind == yaml.MappingNode {
			for _, by := range []string{"tag", "name"} {
				if name := textAt(root, by); name != "" {
					label = name
					break
				}
			}
		}
		b.WriteString("[" + label + "]")
	}
	return b.String()
}

// textAt is the text of a key; "" without one.
func textAt(m *yaml.Node, key string) string {
	if v := tree.Lookup(m, key); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}
