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

type nodeBatch struct {
	source *Source
	nodes  []Node
}

// Keep the source alongside the allocated name. A label or collision suffix
// is part of the display name, never an indication of origin or membership.
type namedNode struct {
	raw    Node
	source *Source
	name   string
	via    string
}

func prepareNodes(d *Document, batches []nodeBatch, reserveGroups bool) ([]namedNode, error) {
	count := 0
	for _, batch := range batches {
		count += len(batch.nodes)
	}
	taken := make(map[string]bool, count+len(Builtins)+1)
	taken["GLOBAL"] = true
	taken["PASS-RULE"] = true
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
	nodes := make([]namedNode, 0, count)
	for _, batch := range batches {
		source := batch.source
		first := len(nodes)
		var local map[string]string
		for _, raw := range batch.nodes {
			original, _ := raw["name"].(string)
			if original == "" {
				return nil, errors.New("节点没有名称")
			}
			name := original
			if taken[name] {
				name = original + " [" + source.Name + "]"
				for n := 2; taken[name]; n++ {
					name = fmt.Sprintf("%s [%s %d]", original, source.Name, n)
				}
			}
			if name != original && via[source.Role] == "" && !slices.Contains(Builtins, original) {
				if local == nil {
					local = make(map[string]string)
				}
				if _, ok := local[original]; !ok {
					local[original] = name
				}
			}
			taken[name] = true
			dialer := via[source.Role]
			if dialer == "" {
				dialer, _ = raw["dialer-proxy"].(string)
			}
			nodes = append(nodes, namedNode{raw, source, name, dialer})
		}
		if local != nil {
			for i := first; i < len(nodes); i++ {
				if name, ok := local[nodes[i].via]; ok {
					nodes[i].via = name
				}
			}
		}
	}
	return nodes, nil
}

// Inspections can describe an empty source, but never serve an empty download.
func proxies(nodes []namedNode) ([]Node, error) {
	if len(nodes) == 0 {
		return nil, errors.New("没有可用节点，保留设备现有配置")
	}
	out := make([]Node, len(nodes))
	for i, node := range nodes {
		proxy := node.raw
		if node.name != proxy["name"] || node.via != "" && node.via != proxy["dialer-proxy"] {
			proxy = maps.Clone(proxy)
			proxy["name"] = node.name
			if node.via != "" {
				proxy["dialer-proxy"] = node.via
			}
		}
		out[i] = proxy
	}
	return out, nil
}

func poolMembers(pool Pool, nodes []namedNode) []string {
	keywords := pool.Keywords
	if pool.Country != "" {
		region, _ := language.ParseRegion(pool.Country)
		keywords = slices.Concat(keywords, []string{flag(pool.Country), display.English.Regions().Name(region)})
	}
	var members []string
	for _, node := range nodes {
		role := node.source.Role
		if len(pool.Roles) > 0 && !slices.Contains(pool.Roles, role) || slices.Contains(pool.Except, role) {
			continue
		}
		if len(keywords) == 0 || containsKeyword(node.name, keywords) {
			members = append(members, node.name)
		}
	}
	return members
}

type generatedGroup struct {
	Name         string   `yaml:"name"`
	Type         string   `yaml:"type"`
	Proxies      []string `yaml:"proxies"`
	GroupOptions `yaml:",inline"`
}

func groupsFor(d *Document, policy Policy, nodes []namedNode) []generatedGroup {
	groups := make([]generatedGroup, 0, len(d.Groups))
	members := map[string][]string{}
	for _, pool := range d.Pools {
		members[pool.Name] = poolMembers(pool, nodes)
	}
	for _, group := range d.Groups {
		opts := optionsFor(group, policy)
		dynamic := members[group.Pool]
		if len(group.Sources) > 0 {
			dynamic = nil
			for _, node := range nodes {
				if slices.Contains(group.Sources, node.source.Name) {
					dynamic = append(dynamic, node.name)
				}
			}
		}
		choices := slices.Concat(opts.Prepend, dynamic, opts.Append)
		if len(choices) == 0 {
			choices = []string{"DIRECT"}
		}
		groups = append(groups, generatedGroup{Name: group.Name, Type: group.Type, Proxies: choices, GroupOptions: group.GroupOptions})
	}
	return groups
}

func cloneOptions(raw any) map[string]any {
	options, _ := raw.(map[string]any)
	result := map[string]any{}
	maps.Copy(result, options)
	return result
}

func prepareSubscription(d *Document, sub Subscription, load func(Source) []Node) ([]namedNode, []generatedGroup, error) {
	policy := slices.IndexFunc(d.Policies, func(p Policy) bool { return p.Name == sub.Policy })
	if policy < 0 {
		return nil, nil, errors.New("找不到订阅使用的分流策略")
	}
	byName := make(map[string]*Source, len(d.Sources))
	for i := range d.Sources {
		byName[d.Sources[i].Name] = &d.Sources[i]
	}
	batches := make([]nodeBatch, 0, len(sub.Sources))
	for _, name := range sub.Sources {
		source := byName[name]
		if source == nil {
			return nil, nil, errors.New("找不到订阅引用的节点来源")
		}
		batches = append(batches, nodeBatch{source, load(*source)})
	}
	nodes, err := prepareNodes(d, batches, true)
	if err != nil {
		return nil, nil, err
	}
	selected := d.selectedGroups(sub, d.Policies[policy], nodes)
	groups := groupsFor(selected, d.Policies[policy], nodes)
	return nodes, groups, checkDialers(nodes, groups)
}

// Compose creates a new configuration for this request. Never mutate the base
// DNS settings or nodes that might be shared with a different subscription.
func Compose(d *Document, sub Subscription, batches map[string][]Node, lines []string) ([]byte, error) {
	names, groups, err := prepareSubscription(d, sub, func(src Source) []Node { return batches[src.Name] })
	if err != nil {
		return nil, err
	}
	nodes, err := proxies(names)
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
	config["proxy-groups"] = groups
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
	names, err := prepareNodes(d, []nodeBatch{{&source, nodes}}, false)
	if err != nil {
		return nil, err
	}
	out, err := proxies(names)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(map[string]any{"proxies": out})
}
