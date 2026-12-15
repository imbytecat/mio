package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/metacubex/mihomo/common/convert"
	"github.com/metacubex/mihomo/log"
	"go.yaml.in/yaml/v3"
)

// Node retains the protocol-specific settings in the upstream document. The
// service owns the name and role. Mihomo validates the protocol and its options.
type Node = map[string]any

// Some converter warnings include entire share URLs with credentials.
func init() { log.SetLevel(log.SILENT) }

var lineID = regexp.MustCompile(`(?i)\b(s[0-9]+)\.portablesubmarines\.com(:|$)`)

func param(s Source, key string) string {
	value, _ := s.Params[key].(string)
	return strings.TrimSpace(value)
}

func lines(s Source) (map[string]string, error) {
	raw, present := s.Params["names"]
	if !present {
		return map[string]string{
			"s1": "🇺🇸 United States Direct 1",
			"s2": "🇺🇸 United States Direct 2",
			"s3": "🇺🇸 United States CN2 GIA",
			"s4": "🇯🇵 Japan SoftBank",
			"s5": "🇳🇱 Netherlands CN2 GIA",
		}, nil
	}
	var names map[string]string
	b, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(b, &names) != nil || names == nil {
		return nil, errors.New("线路名称需要填写编号和名称的对照表")
	}
	for id, name := range names {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(name) == "" {
			return nil, errors.New("线路编号和名称都不能为空")
		}
	}
	return names, nil
}

// SourceURL validates the adapter parameters without making a request. An
// empty URL means the administrator supplied the content directly.
func SourceURL(s Source) (string, error) {
	i := slices.IndexFunc(adapters, func(a Adapter) bool { return a.Name == s.Adapter })
	if i < 0 {
		return "", errors.New("不支持这个来源类型")
	}
	schema := adapters[i]
	for key := range s.Params {
		if !slices.ContainsFunc(schema.Fields, func(f Field) bool { return f.Key == key }) {
			return "", errors.New("来源参数与所选类型不符")
		}
	}
	if schema.FixedRole != "" && s.Role != schema.FixedRole {
		return "", errors.New("这个来源仅可用作落地节点")
	}
	switch s.Adapter {
	case "nodes":
		if param(s, "text") == "" {
			return "", errors.New("请粘贴节点列表或分享链接")
		}
		return "", nil
	case "clash":
		address := param(s, "url")
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
			return "", errors.New("订阅地址需要填写完整的 http 或 https 网址")
		}
		switch s.Params["preset"] {
		case nil, "":
			if _, ok := s.Params["names"]; ok {
				return "", errors.New("自定义线路名称需要选择线路命名预设")
			}
		case "justmysocks":
			if _, err := lines(s); err != nil {
				return "", err
			}
		default:
			return "", errors.New("请选择有效的订阅处理预设")
		}
		return address, nil
	case "surfshark", "privatevpn":
		if param(s, "username") == "" || param(s, "password") == "" {
			return "", errors.New("请填写服务用户名和密码")
		}
		if _, err := countries(s); err != nil {
			return "", err
		}
		if s.Adapter == "surfshark" {
			if strings.Contains(param(s, "username"), "@") {
				return "", errors.New("请填写 Surfshark 服务用户名，不能用登录邮箱")
			}
			return "https://api.surfshark.com/v4/server/clusters", nil
		}
		return "https://privatevpn.com/serverlist/", nil
	default:
		return "", errors.New("不支持这个来源类型")
	}
}

// Nodes returns the nodes kept by the source filters and the count of share
// lines the converter could not read. Intentionally filtered nodes don't count
// as import errors. Dialers are applied later, when the policy is known.
func Nodes(s Source, body string) ([]Node, int, error) {
	if _, err := SourceURL(s); err != nil {
		return nil, 0, err
	}
	var nodes []Node
	var skipped int
	var err error
	if s.Adapter == "surfshark" || s.Adapter == "privatevpn" {
		nodes, err = catalogNodes(s, body)
	} else {
		if s.Adapter == "nodes" {
			body = param(s, "text")
		}
		nodes, skipped, err = readNodes(body)
	}
	if err != nil {
		return nil, skipped, err
	}
	if len(nodes) == 0 {
		return nil, skipped, errors.New("来源中没有可用节点")
	}
	var aliases map[string]string
	if param(s, "preset") == "justmysocks" {
		aliases, err = lines(s)
		if err != nil {
			return nil, skipped, err
		}
	}
	var renamed map[string]string
	kept := nodes[:0]
	for i, node := range nodes {
		if node == nil {
			return nil, skipped, fmt.Errorf("第 %d 个节点不是一组设置", i+1)
		}
		name, ok := node["name"].(string)
		if !ok {
			switch node["name"].(type) {
			case int, uint64, float64:
				name = fmt.Sprint(node["name"])
			}
		}
		if strings.TrimSpace(name) == "" {
			return nil, skipped, fmt.Errorf("第 %d 个节点缺少名称 name", i+1)
		}
		kind, _ := node["type"].(string)
		if strings.TrimSpace(kind) == "" {
			return nil, skipped, fmt.Errorf("第 %d 个节点缺少协议 type", i+1)
		}
		original := name
		if aliases != nil {
			server, _ := node["server"].(string)
			for _, field := range []string{server, name} {
				if parts := lineID.FindStringSubmatch(field); parts != nil {
					if alias := aliases[strings.ToLower(parts[1])]; alias != "" {
						name = alias
					}
					break
				}
			}
		}
		if len(s.Include) > 0 && !containsKeyword(name, s.Include) || containsKeyword(name, s.Exclude) {
			continue
		}
		if s.Label != "" {
			name += " @" + s.Label
		}
		if name != original {
			if renamed == nil {
				renamed = make(map[string]string)
			}
			renamed[original] = name
		}
		node["name"] = name
		kept = append(kept, node)
	}
	if renamed != nil {
		renameDialers(kept, renamed)
	}
	return kept, skipped, nil
}

func containsKeyword(name string, keywords []string) bool {
	for _, key := range keywords {
		if key != "" && strings.Contains(name, key) {
			return true
		}
	}
	return false
}

// The input can be YAML, plain share lines, or a Base64 envelope. Never
// propagate parser errors or invalid lines: both can contain credentials.
func readNodes(text string) ([]Node, int, error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if decoded, err := convert.TryDecodeBase64(text); err == nil {
		text = strings.TrimSpace(string(decoded))
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) == nil && len(doc.Content) > 0 {
		root := doc.Content[0]
		switch root.Kind {
		case yaml.MappingNode:
			var config struct {
				Proxies []Node
				Type    string
			}
			if root.Decode(&config) == nil {
				if config.Proxies != nil {
					return config.Proxies, 0, nil
				}
				if config.Type != "" {
					var node Node
					if root.Decode(&node) == nil {
						return []Node{node}, 0, nil
					}
				}
			}
			return nil, 0, errors.New("请提供单个 Clash 节点或含 proxies 的节点列表")
		case yaml.SequenceNode:
			var nodes []Node
			if root.Decode(&nodes) == nil {
				return nodes, 0, nil
			}
			return nil, 0, errors.New("节点列表格式有误，请检查每一项的名称和协议")
		}
	}
	var nodes []Node
	skipped := 0
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// A single share line can expand into multiple nodes. Count failed
		// input lines directly instead of subtracting the two list lengths.
		if strings.Contains(line, "://") {
			converted, err := convert.ConvertsV2Ray([]byte(line))
			if err == nil {
				nodes = append(nodes, converted...)
				continue
			}
		}
		skipped++
	}
	if len(nodes) == 0 {
		return nil, skipped, errors.New("未识别出节点，请提供 Clash 配置、分享链接或 Base64 订阅")
	}
	return nodes, skipped, nil
}
