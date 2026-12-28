package node

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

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
