package node

import (
	"errors"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/common/convert"
	"go.yaml.in/yaml/v3"
)

// Format is how a subscription or a paste writes its nodes.
type Format string

const (
	// Clash is a Clash or Mihomo YAML document with `proxies`; pasted, also
	// a list of proxies or a single one.
	Clash Format = "clash"
	// Links is share links (vmess://, ss://, …), one per line, optionally
	// Base64 encoded as a whole.
	Links Format = "links"
)

// Skipped is an entry of the input that did not become a node.
type Skipped struct {
	// Line is 1-based, 0 when unknown.
	Line   int    `json:"line,omitempty"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// Result is what a parse found.
type Result struct {
	Format  Format
	Nodes   []Node
	Skipped []Skipped
}

var errUnknown = errors.New("无法识别订阅内容：不是 Clash 配置，也不是分享链接")

// Parse reads a subscription in any supported format.
func Parse(body []byte) (Result, error) {
	text := clean(string(body))
	if text == "" {
		return Result{}, errors.New("订阅内容是空的")
	}
	if strings.HasPrefix(text, "<") {
		return Result{}, errors.New("下载到的是网页而不是订阅，请检查地址")
	}
	if root := yamlRoot(text); root != nil && root.Kind == yaml.MappingNode {
		if list := valueOf(root, "proxies"); list != nil {
			return proxyList(list)
		}
		return Result{}, errors.New("订阅内容里没有 proxies 字段")
	}
	if r := parseLines(text); len(r.Nodes) > 0 {
		return r, nil
	}
	return Result{}, errUnknown
}

// ParsePasted reads what people paste into the panel: anything Parse
// reads, a list of proxies or a single proxy.
func ParsePasted(text string) (Result, error) {
	text = clean(text)
	if root := yamlRoot(text); root != nil {
		switch root.Kind {
		case yaml.MappingNode:
			if list := valueOf(root, "proxies"); list != nil {
				r, err := proxyList(list)
				if err == nil && len(r.Nodes) == 0 {
					err = errors.New("proxies 里没有节点")
				}
				return r, err
			}
			if valueOf(root, "type") != nil {
				var single Node
				if root.Decode(&single) == nil {
					return Result{Format: Clash, Nodes: []Node{single}}, nil
				}
			}
			return Result{}, errors.New("请粘贴单个节点、节点列表，或含 proxies 的配置")
		case yaml.SequenceNode:
			r, err := proxyList(root)
			if err != nil || len(r.Skipped) > 0 || len(r.Nodes) == 0 {
				return Result{}, errors.New("节点列表格式有误，每一项都需要 name 和 type")
			}
			return r, nil
		}
	}
	r := parseLines(text)
	if len(r.Nodes) == 0 {
		return r, errors.New("没有识别出节点：支持分享链接、Base64 订阅和 Clash 格式")
	}
	return r, nil
}

func clean(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

// yamlRoot is the top node of text read as YAML, nil when it is not YAML.
func yamlRoot(text string) *yaml.Node {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	return doc.Content[0]
}

func valueOf(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// proxyList reads a YAML list of proxy mappings.
func proxyList(list *yaml.Node) (Result, error) {
	r := Result{Format: Clash, Nodes: []Node{}}
	if list.Kind != yaml.SequenceNode {
		if list.Tag == "!!null" {
			return r, nil
		}
		return Result{}, errors.New("proxies 需要是节点列表")
	}
	for _, item := range list.Content {
		var n Node
		if item.Kind != yaml.MappingNode || item.Decode(&n) != nil {
			r.Skipped = append(r.Skipped, Skipped{Line: item.Line, Text: item.Value, Reason: "不是节点"})
			continue
		}
		r.Nodes = append(r.Nodes, n)
	}
	return r, nil
}

// parseLines reads share links, one per line, the whole text maybe Base64.
func parseLines(text string) Result {
	if decoded, err := convert.TryDecodeBase64(text); err == nil && strings.Contains(string(decoded), "://") {
		text = clean(string(decoded))
	}
	r := Result{Format: Links}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if !strings.Contains(line, "://") {
			r.Skipped = append(r.Skipped, Skipped{Line: i + 1, Text: line, Reason: "不是分享链接"})
			continue
		}
		converted, err := convert.ConvertsV2Ray([]byte(line))
		if err != nil || len(converted) == 0 {
			r.Skipped = append(r.Skipped, Skipped{Line: i + 1, Text: line, Reason: "无法解析这个分享链接"})
			continue
		}
		for _, n := range converted {
			// The converter leaves ports as strings; nodes should read like
			// hand-written ones.
			if port, ok := n["port"].(string); ok {
				if v, err := strconv.Atoi(port); err == nil {
					n["port"] = v
				}
			}
			r.Nodes = append(r.Nodes, n)
		}
	}
	return r
}
