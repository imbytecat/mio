package target

import (
	"fmt"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Targets build their files as YAML trees, the form sections are in, so a
// section can go over any of them.

// obj makes a mapping, see put.
func obj(pairs ...any) *yaml.Node {
	return put(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, pairs...)
}

// put adds keys and values in turn to the end of a mapping. A key without a
// value, such as nil, "" or an empty list, is left out; numbers and switches
// always count as values, see when.
func put(m *yaml.Node, pairs ...any) *yaml.Node {
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := asNode(pairs[i+1]); v != nil {
			m.Content = append(m.Content, tree.Text(pairs[i].(string)), v)
		}
	}
	return m
}

// set puts a value in the place of the one a key has.
func set(m *yaml.Node, key string, value any) {
	if i := tree.Index(m, key); i >= 0 {
		m.Content[i+1] = asNode(value)
	} else {
		put(m, key, value)
	}
}

// when is a value that is only there on a condition.
func when(ok bool, value any) any {
	if ok {
		return value
	}
	return nil
}

// A number that says nothing below one, and durations of as many.
func positive(n int) any     { return when(n > 0, n) }
func seconds(n int) any      { return when(n > 0, strconv.Itoa(n)+"s") }
func milliseconds(n int) any { return when(n > 0, strconv.Itoa(n)+"ms") }

func integer(n int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
}

// list is a list of values as a node, nil when it is empty.
func list[T any](items []T, node func(T) *yaml.Node) *yaml.Node {
	if len(items) == 0 {
		return nil
	}
	out := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, len(items))}
	for i, item := range items {
		out.Content[i] = node(item)
	}
	return out
}

// asNode is a value as a node, nil when there is none.
func asNode(value any) *yaml.Node {
	switch v := value.(type) {
	case nil:
		return nil
	case *yaml.Node:
		if v == nil || v.Kind != yaml.ScalarNode && len(v.Content) == 0 {
			return nil
		}
		return v
	case []*yaml.Node:
		return list(v, func(n *yaml.Node) *yaml.Node { return n })
	case []string:
		return list(v, tree.Text)
	case []int:
		return list(v, integer)
	case string:
		if v == "" {
			return nil
		}
		return tree.Text(v)
	case int:
		return integer(v)
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
	}
	panic(fmt.Sprintf("target: no node for %T", value))
}
