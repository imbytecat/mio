package node

import (
	"cmp"
	"errors"
	"slices"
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
	Line int
	// Text is the line as written, or the name of an entry that is not one.
	Text string
	// Name is what the entry calls itself, "" when it does not.
	Name   string
	Reason string
}

// Result is what a parse found.
type Result struct {
	// Format is the one the text is written in; for a mix of formats, the
	// one most nodes come from.
	Format  Format
	Nodes   []Node
	Skipped []Skipped
}

// take adds a node someone can use to the result, and reports any other as
// skipped.
func (r *Result) take(n Node, line int, name string) {
	n, err := usable(n)
	if err != nil {
		r.skip(line, name, err.Error())
		return
	}
	r.Nodes = append(r.Nodes, n)
}

func (r *Result) skip(line int, name, reason string) {
	r.Skipped = append(r.Skipped, Skipped{Line: line, Text: name, Name: name, Reason: reason})
}

// Refused are the nodes among what was skipped. The rest, such as lines with
// news in a subscription, is no loss to anyone.
func (r Result) Refused() []Skipped {
	var out []Skipped
	for _, s := range r.Skipped {
		if !slices.Contains(notNodes, s.Reason) {
			out = append(out, s)
		}
	}
	return out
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
				if err != nil {
					return r, err
				}
				return pastedNodes(r)
			}
			if valueOf(root, "type") != nil || valueOf(root, "server") != nil {
				return pastedNodes(proxies(root))
			}
			if r, _ := parseLines(text); len(r.Nodes) > 0 {
				return r, nil
			}
			return Result{}, errors.New("请粘贴单个节点、节点列表，或含 proxies 的配置")
		case yaml.SequenceNode:
			return pastedNodes(proxies(root.Content...))
		}
	}
	r, _ := parseLines(text)
	return pastedNodes(r)
}

// pastedNodes insists on a node, as pasting nothing usable is a mistake.
func pastedNodes(r Result) (Result, error) {
	if len(r.Nodes) > 0 {
		return r, nil
	}
	if refused := r.Refused(); len(refused) > 0 {
		return r, errors.New("没有可用的节点：" + refused[0].Reason)
	}
	return r, errors.New("未识别到节点，请检查分享链接或节点配置")
}

// notNodes are the reasons that say nothing about a node.
var notNodes = []string{notNode, notLine, notShared}

const (
	notNode   = "不是节点"
	notLine   = "无法识别"
	notShared = "不是分享链接"
)

func clean(text string) string {
	text = strings.TrimPrefix(validText(text), "\ufeff")
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
}

// validText replaces what is not UTF-8, which neither the API nor a config
// can carry: names cut in the middle of an emoji, for example.
func validText(s string) string { return strings.ToValidUTF8(s, "\ufffd") }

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

// resolved is what an alias stands for, or the node itself.
func resolved(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		return n.Alias
	}
	return n
}

// values counts the values of a YAML node, with what its aliases stand for,
// up to a limit.
func values(n *yaml.Node, limit int) int {
	count := 1
	for _, c := range resolved(n).Content {
		if count == limit {
			break
		}
		count += values(c, limit-count)
	}
	return count
}

// Aliases can make a few lines mean millions of values. No node has as many
// as nodeValues, and no list as many as listValues.
const (
	nodeValues = 1 << 16
	listValues = 1 << 21
)

// proxies reads YAML nodes as proxies, with how their values are written, as
// YAML takes names such as 1.10 and passwords such as 0123 for something else
// than text.
func proxies(list ...*yaml.Node) Result {
	r, left := Result{Format: Clash, Nodes: []Node{}}, listValues
	for _, item := range list {
		m := resolved(item)
		if m.Kind != yaml.MappingNode {
			r.skip(item.Line, m.Value, notNode)
			continue
		}
		count := values(m, nodeValues)
		if left -= count; count == nodeValues || left < 0 {
			r.skip(item.Line, "", "内容过多")
			continue
		}
		var y yamlValue
		if err := m.Decode(&y); err != nil {
			r.skip(item.Line, "", "格式有误，或有重复的设置")
			continue
		}
		n, _ := y.value.(map[string]any)
		name, _ := text(n["name"])
		server, _ := text(n["server"])
		r.take(n, item.Line, cmp.Or(name, server))
	}
	return r
}

// proxyList reads a YAML list of proxies, which can be left empty.
func proxyList(list *yaml.Node) (Result, error) {
	list = resolved(list)
	if list.Kind != yaml.SequenceNode && list.Tag != "!!null" {
		return Result{}, errors.New("proxies 必须为节点列表")
	}
	return proxies(list.Content...), nil
}
