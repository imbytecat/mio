package node

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// ParseList reads a YAML list of nodes, which is how a set of nodes written
// by hand keeps them, with the names as they are. Entries that are not
// mappings are skipped.
func ParseList(text string) (Result, error) {
	text = clean(text)
	if text == "" {
		return Result{Format: Clash, Nodes: []Node{}}, nil
	}
	if tooMuch(text) {
		return Result{}, tree.ErrTooMuch
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return Result{}, errors.New("节点不是有效的 YAML")
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return Result{}, errors.New("节点应为列表")
	}
	return proxyList(doc.Content[0])
}

// FromYAML reads a single node of a list, which someone may give by its share
// link. All there is of one that cannot be used is the name in its link.
func FromYAML(item *yaml.Node) (Node, error) {
	if text := tree.Follow(item); text.Kind == yaml.ScalarNode && strings.Contains(text.Value, "://") {
		switch r, _ := parseLinesPlain(clean(text.Value)); {
		case len(r.Skipped) > 0:
			return Node{"name": r.Skipped[0].Name}, errors.New(r.Skipped[0].Reason)
		case len(r.Nodes) == 1:
			return r.Nodes[0], nil
		}
		return nil, errors.New("一项只能写一个节点")
	}
	r := proxies(item)
	if len(r.Skipped) > 0 {
		return nil, errors.New(r.Skipped[0].Reason)
	}
	return r.Nodes[0], nil
}

// leadingKeys come first in a node, for people to find it.
var leadingKeys = []string{"name", "type", "server", "port"}

// ToYAML writes a node the way it reads best, as a mapping on one line.
func ToYAML(n Node) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle}
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(n)), func(k string) bool { return slices.Contains(leadingKeys, k) })
	for _, k := range slices.Concat(leadingKeys, keys) {
		v, ok := n[k]
		if !ok {
			continue
		}
		var value yaml.Node
		if value.Encode(v) != nil {
			continue
		}
		m.Content = append(m.Content, tree.Text(k), &value)
	}
	return m
}

// Text is the line of a node in a config.
func Text(n Node) (string, error) {
	out, err := tree.Encode(ToYAML(n))
	return strings.TrimSpace(string(out)), err
}

// Edit changes a node: Set has the settings that get another value, nil for
// those to leave out. One that is a mapping changes no more than what it has.
type Edit struct {
	Name string
	Set  map[string]any
}

// Changes are what is to become of a list of nodes written by hand, in this
// order.
type Changes struct {
	// Without are the names of those to leave out.
	Without []string
	Edits   []Edit
	// With are more for its end.
	With []Node
	// Order has names that come first, in this order. The others follow.
	Order []string
}

// Apply writes a list with the changes. The rest stays as it is.
func (c Changes) Apply(text string) (string, error) {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil {
		return "", errors.New("节点不是有效的 YAML")
	}
	was := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if len(doc.Content) > 0 {
		was = doc.Content[0]
	}
	on, list := page.Read(text, was), *was
	list.Content = slices.Clone(was.Content)
	at := func(name string) (int, error) {
		i := slices.IndexFunc(list.Content, func(item *yaml.Node) bool {
			n, _ := FromYAML(item)
			return Str(n["name"]) == name
		})
		if i < 0 {
			return i, fmt.Errorf("没有名为“%s”的节点", name)
		}
		return i, nil
	}
	for _, name := range c.Without {
		i, err := at(name)
		if err != nil {
			return "", err
		}
		list.Content = slices.Delete(list.Content, i, i+1)
	}
	for _, e := range c.Edits {
		i, err := at(e.Name)
		if err != nil {
			return "", err
		}
		if list.Content[i], err = e.apply(list.Content[i]); err != nil {
			return "", fmt.Errorf("节点“%s”：%w", e.Name, err)
		}
		if n, _ := FromYAML(list.Content[i]); Str(n["name"]) != e.Name {
			follow(list.Content, e.Name, Str(n["name"]))
		}
	}
	for _, n := range c.With {
		list.Content = append(list.Content, ToYAML(n))
	}
	to := 0
	for _, name := range c.Order {
		i, err := at(name)
		if err != nil {
			return "", err
		}
		// One that comes first already may be named again.
		if i >= to {
			item := list.Content[i]
			list.Content = slices.Insert(slices.Delete(list.Content, i, i+1), to, item)
			to++
		}
	}
	out, err := on.Write(&list)
	return string(out), err
}

func (e Edit) apply(item *yaml.Node) (*yaml.Node, error) {
	was, err := tree.Plain(item)
	if err != nil {
		return nil, err
	}
	now := tree.Clone(was)
	if tree.Mapping(now) == nil {
		n, err := FromYAML(item)
		if err != nil {
			return nil, err
		}
		now = ToYAML(n)
		now.HeadComment, now.LineComment, now.FootComment = item.HeadComment, item.LineComment, item.FootComment
	}
	set := maps.Clone(e.Set)
	if set[Disabled] == false {
		// Nodes are on unless they say so.
		set[Disabled] = nil
	}
	if err := put(now, set); err != nil {
		return nil, err
	}
	_, err = FromYAML(now)
	return now, err
}

// follow has nodes that connect through another go on to do so when that gets
// another name.
func follow(items []*yaml.Node, was, now string) {
	for i, item := range items {
		if m, err := tree.Plain(item); err == nil && m.Kind == yaml.MappingNode {
			if via := tree.Lookup(m, "dialer-proxy"); via != nil && via.Value == was {
				items[i] = tree.Clone(m)
				tree.Set(items[i], "dialer-proxy", tree.Text(now))
			}
		}
	}
}

// put gives settings of a mapping other values.
func put(m *yaml.Node, set map[string]any) error {
	for _, key := range slices.Sorted(maps.Keys(set)) {
		i := tree.Index(m, key)
		inner, nested := set[key].(map[string]any)
		switch {
		case set[key] == nil:
			if i >= 0 {
				m.Content = slices.Delete(m.Content, i, i+2)
			}
		case nested && i >= 0 && tree.Mapping(m.Content[i+1]) != nil:
			if err := put(m.Content[i+1], inner); err != nil {
				return err
			}
		case nested:
			value := tree.NewMapping()
			value.Style = yaml.FlowStyle
			if err := put(value, inner); err != nil {
				return err
			}
			tree.Set(m, key, value)
		default:
			var value yaml.Node
			if err := value.Encode(plainNumbers(set[key])); err != nil {
				return err
			}
			if i >= 0 {
				value.LineComment = m.Content[i+1].LineComment
			}
			tree.Set(m, key, &value)
		}
	}
	return nil
}

// plainNumbers is a value with the numbers from JSON as people write them:
// large ones would have an exponent.
func plainNumbers(v any) any {
	switch v := v.(type) {
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<53 {
			return int64(v)
		}
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainNumbers(item)
		}
		return out
	}
	return v
}
