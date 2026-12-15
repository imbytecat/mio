package mihomo

import (
	"bytes"
	"errors"
	"net/url"
	"slices"
	"sort"

	"go.yaml.in/yaml/v3"
)

type RenderOptions struct {
	// Mode is "mirror", "inline" or "direct".
	Mode string
	// Base is the absolute URL prefix of the device link, used for mirrored
	// providers: Base + "/proxy/<name>" and Base + "/rule/<name>".
	Base string
	// Header becomes a comment at the top of the file.
	Header string
	// ProxyBody and RuleBody return the last good download of an http
	// provider, or nil when it was never fetched.
	ProxyBody func(ProxyProvider) []byte
	RuleBody  func(RuleProvider) []byte
}

// Render produces the file served to a device. It rewrites this Config's
// node tree, so render a freshly parsed Config each time.
func (c *Config) Render(opt RenderOptions) ([]byte, error) {
	switch opt.Mode {
	case "mirror", "inline":
		if opt.Base == "" {
			return nil, errors.New("缺少订阅地址前缀")
		}
		c.rewriteProviders(opt)
	case "direct":
	default:
		return nil, errors.New("未知的链接模式")
	}
	if opt.Header != "" {
		c.doc.HeadComment = joinComments(opt.Header, c.doc.HeadComment)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c.doc); err != nil {
		return nil, errors.New("无法生成配置文件")
	}
	enc.Close()
	return buf.Bytes(), nil
}

func joinComments(a, b string) string {
	if b == "" {
		return a
	}
	return a + "\n\n" + b
}

// Keys a provider no longer needs once its content is embedded.
var remoteKeys = []string{"type", "url", "path", "interval", "header", "proxy", "size-limit", "format", "payload"}

func (c *Config) rewriteProviders(opt RenderOptions) {
	if m := lookup(c.root, "proxy-providers"); m != nil && m.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(m.Content); i += 2 {
			name, value := m.Content[i].Value, m.Content[i+1]
			p := c.ProxyProvider(name)
			if p == nil || p.Type != "http" || value.Kind != yaml.MappingNode {
				continue
			}
			if opt.Mode == "inline" && opt.ProxyBody != nil {
				if body := opt.ProxyBody(*p); body != nil {
					if proxies, err := ReadProviderProxies(body); err == nil && len(proxies) > 0 {
						m.Content[i+1] = inlineProvider(value, proxyList(proxies))
						continue
					}
				}
			}
			mirror(value, opt.Base+"/proxy/"+url.PathEscape(name))
		}
	}
	if m := lookup(c.root, "rule-providers"); m != nil && m.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(m.Content); i += 2 {
			name, value := m.Content[i].Value, m.Content[i+1]
			p := c.RuleProvider(name)
			if p == nil || p.Type != "http" || value.Kind != yaml.MappingNode {
				continue
			}
			if opt.Mode == "inline" && opt.RuleBody != nil {
				if body := opt.RuleBody(*p); body != nil {
					if set, err := ParseRuleSet(p.Behavior, p.Format, body); err == nil && set.Count() > 0 {
						m.Content[i+1] = inlineProvider(value, stringList(set.Entries))
						continue
					}
				}
			}
			mirror(value, opt.Base+"/rule/"+url.PathEscape(name))
		}
	}
}

// mirror points the device at Mio instead of the upstream. Upstream request
// headers often carry credentials and are not needed any more.
func mirror(m *yaml.Node, target string) {
	setKey(m, "url", scalar(target))
	deleteKey(m, "header")
}

func inlineProvider(old *yaml.Node, payload *yaml.Node) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", HeadComment: old.HeadComment, LineComment: old.LineComment}
	n.Content = append(n.Content, scalar("type"), scalar("inline"))
	for i := 0; i+1 < len(old.Content); i += 2 {
		if slices.Contains(remoteKeys, old.Content[i].Value) {
			continue
		}
		n.Content = append(n.Content, old.Content[i], old.Content[i+1])
	}
	n.Content = append(n.Content, scalar("payload"), payload)
	return n
}

func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

func setKey(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			value.LineComment = m.Content[i+1].LineComment
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, scalar(key), value)
}

func deleteKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func stringList(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, item := range items {
		n.Content = append(n.Content, scalar(item))
	}
	return n
}

// Proxies read best as one flow mapping per line, name and type first.
var leadingKeys = []string{"name", "type", "server", "port"}

func proxyList(proxies []map[string]any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, p := range proxies {
		n.Content = append(n.Content, proxyNode(p))
	}
	return n
}

func proxyNode(p map[string]any) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle}
	keys := make([]string, 0, len(p))
	for k := range p {
		if !slices.Contains(leadingKeys, k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range append(slices.Clone(leadingKeys), keys...) {
		v, ok := p[k]
		if !ok {
			continue
		}
		var value yaml.Node
		if value.Encode(v) != nil {
			continue
		}
		m.Content = append(m.Content, scalar(k), &value)
	}
	return m
}

// ProxyYAML renders proxies for the panel to insert into `proxies`.
func ProxyYAML(proxies []map[string]any) []*yaml.Node {
	out := make([]*yaml.Node, len(proxies))
	for i, p := range proxies {
		out[i] = proxyNode(p)
	}
	return out
}
