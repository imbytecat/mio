package node

import (
	"errors"
	"strings"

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
	// SingBox is a sing-box config, or a list of its outbounds.
	SingBox Format = "sing-box"
	// SIP008 is Shadowsocks's online configuration delivery JSON.
	SIP008 Format = "sip008"
	// Surge is a Surge config with a [Proxy] section, or its node lines.
	Surge Format = "surge"
	// Loon is a Loon config with a [Proxy] section, or its node lines.
	Loon Format = "loon"
	// QuanX is Quantumult X's [server_local] section, or its node lines.
	QuanX Format = "quanx"
)

// Label identifies the detected input syntax independently of any output target.
func (f Format) Label() string {
	switch f {
	case Clash:
		return "Mihomo"
	case Links:
		return "节点链接"
	case SingBox:
		return "singbox"
	case SIP008:
		return "SIP008"
	case Surge:
		return "Surge"
	case Loon:
		return "Loon"
	case QuanX:
		return "Quantumult X"
	}
	return string(f)
}

// Skipped is an entry of the input that did not become a node.
type Skipped struct {
	// Line is 1-based, 0 when unknown.
	Line   int    `json:"line,omitempty"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

// Result is what a parse found.
type Result struct {
	// Format is the one the text is written in; for a mix of formats, the
	// one most nodes come from.
	Format  Format
	Nodes   []Node
	Skipped []Skipped
}

var errUnknown = errors.New("无法识别订阅格式，请检查订阅内容")

// Parse reads a subscription in any supported format.
func Parse(body []byte) (Result, error) {
	text := clean(string(body))
	if text == "" {
		return Result{}, errors.New("订阅内容是空的")
	}
	if strings.HasPrefix(text, "<") {
		return Result{}, errors.New("下载到的是网页而不是订阅，请检查地址")
	}
	if r, ok := parseStructured(text); ok {
		return r, nil
	}
	if root := yamlRoot(text); root != nil && root.Kind == yaml.MappingNode {
		if list := valueOf(root, "proxies"); list != nil {
			return proxyList(list)
		}
		// A node line can look like a YAML mapping, with a colon in its name.
		if r, _ := parseLines(text); len(r.Nodes) > 0 {
			return r, nil
		}
		return Result{}, errors.New("订阅内容缺少 proxies 字段")
	}
	if r, recognized := parseLines(text); recognized || len(r.Nodes) > 0 {
		return r, nil
	}
	return Result{}, errUnknown
}

// parseStructured reads the texts that are decided by their shape alone: JSON
// of sing-box and SIP008, and configs of Surge, Loon and Quantumult X, which
// have sections for their nodes. The bool says the text is one of them.
func parseStructured(text string) (Result, bool) {
	if r, ok := parseJSON(text); ok {
		return r, true
	}
	if hasProxySection(text) {
		r, _ := parseLinesPlain(text)
		return r, true
	}
	return Result{}, false
}

// ParsePasted reads what people paste into the panel: anything Parse
// reads, a list of proxies or a single proxy.
func ParsePasted(text string) (Result, error) {
	text = clean(text)
	if r, ok := parseStructured(text); ok {
		return pastedNodes(r)
	}
	if root := yamlRoot(text); root != nil {
		switch root.Kind {
		case yaml.MappingNode:
			if list := valueOf(root, "proxies"); list != nil {
				r, err := proxyList(list)
				if err == nil && len(r.Nodes) == 0 {
					err = errors.New("proxies 中无可用节点")
				}
				return r, err
			}
			if valueOf(root, "type") != nil {
				var single Node
				if root.Decode(&single) == nil {
					return Result{Format: Clash, Nodes: []Node{single}}, nil
				}
			}
			if r, _ := parseLines(text); len(r.Nodes) > 0 {
				return r, nil
			}
			return Result{}, errors.New("请粘贴单个节点、节点列表，或含 proxies 的配置")
		case yaml.SequenceNode:
			r, err := proxyList(root)
			if err != nil || len(r.Skipped) > 0 || len(r.Nodes) == 0 {
				return Result{}, errors.New("节点列表格式有误，每项均须包含 name 和 type")
			}
			return r, nil
		}
	}
	r, _ := parseLines(text)
	return pastedNodes(r)
}

// pastedNodes insists on a node, as pasting nothing usable is a mistake.
func pastedNodes(r Result) (Result, error) {
	if len(r.Nodes) == 0 {
		return r, errors.New("未识别到节点，请检查分享链接或节点配置")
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
		return Result{}, errors.New("proxies 必须为节点列表")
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
