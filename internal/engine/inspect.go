package engine

import (
	"fmt"
	"strings"
)

// NodeInfo intentionally excludes protocol-specific settings and credentials.
type NodeInfo struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server"`
	Port   string `json:"port"`
	Source string `json:"source"`
	Role   string `json:"role"`
	Via    string `json:"via"`
}

type GroupInfo struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Proxies []string `json:"proxies"`
}

// Never stringify a nested setting or expose a URL supplied in place of a host.
func endpointPart(value any) string {
	switch v := value.(type) {
	case string:
		if !strings.ContainsAny(v, "/@?#") {
			return v
		}
	case int, int64, uint16, uint64, float64:
		return fmt.Sprint(v)
	}
	return ""
}

func nodeInfo(nodes []namedNode) []NodeInfo {
	out := make([]NodeInfo, len(nodes))
	for i, node := range nodes {
		kind, _ := node.raw["type"].(string)
		out[i] = NodeInfo{
			Name: node.name, Type: kind,
			Server: endpointPart(node.raw["server"]), Port: endpointPart(node.raw["port"]),
			Source: node.source.Name, Role: node.source.Role, Via: node.via,
		}
	}
	return out
}

// InspectProvider allocates names independently of any subscription's groups.
func InspectProvider(d *Document, source Source, nodes []Node) ([]NodeInfo, error) {
	names, err := prepareNodes(d, []nodeBatch{{&source, nodes}}, false)
	if err != nil {
		return nil, err
	}
	return nodeInfo(names), nil
}

// InspectSubscription calls load once per selected source, in rendering order.
func InspectSubscription(d *Document, sub Subscription, load func(Source) []Node) ([]NodeInfo, []GroupInfo, error) {
	nodes, policy, err := prepareSubscription(d, sub, load)
	if err != nil {
		return nil, nil, err
	}
	groups := make([]GroupInfo, 0, len(d.Groups))
	eachGroup(d, policy, nodes, func(group Group, choices []string) {
		groups = append(groups, GroupInfo{group.Name, group.Type, choices})
	})
	return nodeInfo(nodes), groups, nil
}
