package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// A node's membership comes from the source role even when nodes are renamed.
type namedNode struct {
	name string
	role string
}

func prepareNodes(d *Document, sources []Source, batches map[string][]Node, reserveGroups bool) ([]Node, []namedNode, error) {
	taken := map[string]bool{"GLOBAL": true}
	for _, name := range Builtins {
		taken[name] = true
	}
	if reserveGroups {
		for _, g := range d.Groups {
			taken[g.Name] = true
		}
	}
	via := map[string]string{}
	for _, r := range d.Roles {
		via[r.Name] = r.Via
	}
	var nodes []Node
	var names []namedNode
	for _, source := range sources {
		for _, raw := range batches[source.Name] {
			original, _ := raw["name"].(string)
			if original == "" {
				return nil, nil, errors.New("节点没有名称")
			}
			name := original
			if taken[name] {
				name = original + " [" + source.Name + "]"
				for n := 2; taken[name]; n++ {
					name = fmt.Sprintf("%s [%s %d]", original, source.Name, n)
				}
			}
			taken[name] = true
			node := maps.Clone(raw)
			node["name"] = name
			if dialer := via[source.Role]; dialer != "" {
				node["dialer-proxy"] = dialer
			}
			nodes = append(nodes, node)
			names = append(names, namedNode{name, source.Role})
		}
	}
	if len(nodes) == 0 {
		return nil, nil, errors.New("没有可用节点，保留设备现有配置")
	}
	return nodes, names, nil
}

func poolMembers(pool Pool, nodes []namedNode) []string {
	keywords := pool.Keywords
	if pool.Country != "" {
		region, _ := language.ParseRegion(pool.Country)
		keywords = slices.Concat(keywords, []string{flag(pool.Country), display.English.Regions().Name(region)})
	}
	var members []string
	for _, node := range nodes {
		if len(pool.Roles) > 0 && !slices.Contains(pool.Roles, node.role) || slices.Contains(pool.Except, node.role) {
			continue
		}
		if len(keywords) == 0 || containsKeyword(node.name, keywords) {
			members = append(members, node.name)
		}
	}
	return members
}

func groupsFor(d *Document, policy Policy, nodes []namedNode) []map[string]any {
	members := map[string][]string{}
	for _, pool := range d.Pools {
		members[pool.Name] = poolMembers(pool, nodes)
	}
	groups := make([]map[string]any, 0, len(d.Groups))
	for _, group := range d.Groups {
		opts := policy.Groups[group.Name]
		if opts.Prepend == nil {
			opts.Prepend = group.Prepend
		}
		if opts.Append == nil {
			opts.Append = group.Append
		}
		choices := slices.Concat(opts.Prepend, members[group.Pool], opts.Append)
		if len(choices) == 0 {
			choices = []string{"DIRECT"}
		}
		entry := map[string]any{"name": group.Name, "type": group.Type, "proxies": choices}
		if group.Type == "url-test" && group.Tolerance != nil {
			entry["tolerance"] = *group.Tolerance
		}
		groups = append(groups, entry)
	}
	return groups
}

func cloneOptions(raw any) map[string]any {
	options, _ := raw.(map[string]any)
	result := map[string]any{}
	maps.Copy(result, options)
	return result
}

// Compose creates a new configuration for this request. Never mutate the base
// DNS settings or nodes that might be shared with a different subscription.
func Compose(d *Document, sub Subscription, batches map[string][]Node, lines []string) ([]byte, error) {
	policy := slices.IndexFunc(d.Policies, func(p Policy) bool { return p.Name == sub.Policy })
	if policy < 0 {
		return nil, errors.New("找不到订阅使用的分流策略")
	}
	byName := map[string]Source{}
	for _, s := range d.Sources {
		byName[s.Name] = s
	}
	sources := make([]Source, 0, len(sub.Sources))
	for _, name := range sub.Sources {
		s, ok := byName[name]
		if !ok {
			return nil, errors.New("找不到订阅引用的节点来源")
		}
		sources = append(sources, s)
	}
	nodes, names, err := prepareNodes(d, sources, batches, true)
	if err != nil {
		return nil, err
	}
	config := cloneOptions(d.Mihomo)
	if d.Tailnet != "" {
		for _, node := range nodes {
			if node["type"] != "tailscale" {
				continue
			}
			dns := cloneOptions(config["dns"])
			servers := cloneOptions(dns["nameserver-policy"])
			key := "+." + d.Tailnet
			if _, explicit := servers[key]; !explicit {
				servers[key] = "ts://" + node["name"].(string)
			}
			dns["nameserver-policy"] = servers
			config["dns"] = dns
			break
		}
	}
	config["proxies"] = nodes
	config["proxy-groups"] = groupsFor(d, d.Policies[policy], names)
	body, err := yaml.Marshal(config)
	if err != nil {
		return nil, errors.New("无法生成 Mihomo 配置")
	}
	// Most entries are rules. Quoted JSON scalars are valid YAML and don't
	// require constructing one YAML node for each line of a large ruleset.
	var out bytes.Buffer
	out.Write(body)
	if len(lines) == 0 {
		out.WriteString("rules: []\n")
		return out.Bytes(), nil
	}
	out.WriteString("rules:\n")
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	for _, line := range lines {
		out.WriteString("  - ")
		if err := encoder.Encode(line); err != nil {
			return nil, errors.New("无法写入分流规则")
		}
	}
	return out.Bytes(), nil
}

// Provider is the independently downloadable proxy-provider file.
func Provider(d *Document, source Source, nodes []Node) ([]byte, error) {
	proxies, _, err := prepareNodes(d, []Source{source}, map[string][]Node{source.Name: nodes}, false)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(map[string]any{"proxies": proxies})
}
