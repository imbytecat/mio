package profile

import (
	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What a config has at some place, read as what belongs there. Anything else
// counts as nothing: the checks say so.

func decodeMap(n *yaml.Node) (map[string]any, bool) {
	if n.Kind != yaml.MappingNode {
		return nil, false
	}
	var m map[string]any
	if n.Decode(&m) != nil {
		return nil, false
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, true
}

// valueOf is the value of a scalar, nil for anything else.
func valueOf(n *yaml.Node) any {
	if n == nil || n.Kind != yaml.ScalarNode {
		return nil
	}
	var v any
	n.Decode(&v)
	return v
}

// textOf is the text of a scalar as written, whatever it reads like, such as
// a number or a date; "" for anything else.
func textOf(n *yaml.Node) string {
	if tree.IsNull(n) || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

func numberOf(n *yaml.Node) int { return node.Int(valueOf(n)) }

func isOn(n *yaml.Node) bool { return node.Bool(valueOf(n)) }

// textsOf is a list of texts as written; nil for anything else.
func textsOf(n *yaml.Node) []string {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]string, len(n.Content))
	for i, item := range n.Content {
		out[i] = textOf(item)
	}
	return out
}

// headerOf are the headers of a request, each with one value or several.
func headerOf(n *yaml.Node) map[string][]string {
	if tree.Mapping(n) == nil {
		return nil
	}
	h := map[string][]string{}
	for key, value := range tree.Pairs(n) {
		if list := textsOf(value); list != nil {
			h[key.Value] = list
		} else if s := textOf(value); s != "" {
			h[key.Value] = []string{s}
		}
	}
	return h
}

// texts reads a list of values, or a single one. A list without any is not
// nil: it says that there are none, instead of saying nothing.
func texts(n *yaml.Node) []string {
	switch {
	case tree.IsNull(n):
		return nil
	case n.Kind == yaml.ScalarNode:
		return []string{n.Value}
	case n.Kind != yaml.SequenceNode:
		return nil
	}
	out := []string{}
	for _, item := range n.Content {
		if item.Kind == yaml.ScalarNode {
			out = append(out, item.Value)
		}
	}
	return out
}

// empty reports whether a value says nothing.
func empty(n *yaml.Node) bool {
	return tree.IsNull(n) || n.Kind == yaml.ScalarNode && n.Value == ""
}
