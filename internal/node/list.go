package node

import (
	"errors"

	"go.yaml.in/yaml/v3"
)

// ParseList reads a YAML list of nodes, which is how a set of nodes written
// by hand keeps them. Entries that are not mappings are skipped.
func ParseList(text string) (Result, error) {
	text = clean(text)
	if text == "" {
		return Result{Format: Clash, Nodes: []Node{}}, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return Result{}, errors.New("节点不是有效的 YAML")
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return Result{}, errors.New("节点必须使用列表格式")
	}
	return proxyList(doc.Content[0])
}

// FromYAML reads a single node of a list.
func FromYAML(item *yaml.Node) (Node, error) {
	r := proxies(item)
	if len(r.Skipped) > 0 {
		return nil, errors.New(r.Skipped[0].Reason)
	}
	return r.Nodes[0], nil
}
