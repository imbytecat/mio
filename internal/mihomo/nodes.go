package mihomo

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/dlclark/regexp2"
	"github.com/metacubex/mihomo/common/convert"
	"github.com/metacubex/mihomo/log"
	"go.yaml.in/yaml/v3"
)

// Converter warnings can include whole share URLs with credentials.
func init() { log.SetLevel(log.SILENT) }

// Node is what the panel shows about one proxy.
type Node struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int    `json:"port,omitempty"`
	Dialer string `json:"dialer,omitempty"`
	UDP    bool   `json:"udp,omitempty"`
	// Source is the proxy-provider name, empty for entries of `proxies`.
	Source string `json:"source"`
}

// Describe summarizes a proxy mapping. Source is the proxy-provider name.
func Describe(m map[string]any, source string) Node {
	return Node{Name: str(m["name"]), Type: str(m["type"]), Server: str(m["server"]), Port: integer(m["port"]),
		Dialer: str(m["dialer-proxy"]), UDP: boolean(m["udp"]), Source: source}
}

// ReadProviderProxies parses a downloaded subscription the way Mihomo's
// proxy-provider does: a YAML document with `proxies`, otherwise share links
// (optionally Base64 encoded).
func ReadProviderProxies(body []byte) ([]map[string]any, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		proxies, cerr := convert.ConvertsV2Ray(body)
		if cerr != nil {
			if strings.HasPrefix(strings.TrimSpace(string(body)), "<") {
				return nil, errors.New("下载到的是网页而不是订阅，请检查地址")
			}
			return nil, errors.New("无法识别订阅内容：不是 Clash 配置，也不是分享链接")
		}
		return proxies, nil
	}
	if doc.Proxies == nil {
		return nil, errors.New("订阅内容里没有 proxies 字段")
	}
	return doc.Proxies, nil
}

// ReadPasted accepts what people paste into the panel: share links, a
// Base64 subscription, a Clash config with `proxies`, a list of proxies or
// a single proxy. Skipped counts lines that were not understood.
func ReadPasted(text string) (proxies []map[string]any, skipped int, err error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if decoded, err := convert.TryDecodeBase64(text); err == nil && strings.Contains(string(decoded), "://") {
		text = strings.TrimSpace(string(decoded))
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) == nil && len(doc.Content) > 0 {
		root := doc.Content[0]
		switch root.Kind {
		case yaml.MappingNode:
			var config struct {
				Proxies []map[string]any `yaml:"proxies"`
				Type    string           `yaml:"type"`
			}
			if root.Decode(&config) == nil {
				if config.Proxies != nil {
					return config.Proxies, 0, nil
				}
				if config.Type != "" {
					var single map[string]any
					if root.Decode(&single) == nil {
						return []map[string]any{single}, 0, nil
					}
				}
			}
			return nil, 0, errors.New("请粘贴单个节点、节点列表，或含 proxies 的配置")
		case yaml.SequenceNode:
			var list []map[string]any
			if root.Decode(&list) == nil {
				return list, 0, nil
			}
			return nil, 0, errors.New("节点列表格式有误，每一项都需要 name 和 type")
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// One share line can expand into several proxies.
		if strings.Contains(line, "://") {
			if converted, err := convert.ConvertsV2Ray([]byte(line)); err == nil {
				proxies = append(proxies, converted...)
				continue
			}
		}
		skipped++
	}
	if len(proxies) == 0 {
		return nil, skipped, errors.New("没有识别出节点：支持分享链接、Base64 订阅和 Clash 格式")
	}
	return proxies, skipped, nil
}

func compileList(pattern, sep string) ([]*regexp2.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	var list []*regexp2.Regexp
	for _, part := range strings.Split(pattern, sep) {
		re, err := regexp2.Compile(part, regexp2.None)
		if err != nil {
			return nil, fmt.Errorf("正则表达式 %q 有误：%s", part, err.Error())
		}
		list = append(list, re)
	}
	return list, nil
}

func matchAny(list []*regexp2.Regexp, s string) bool {
	for _, re := range list {
		if ok, _ := re.MatchString(s); ok {
			return true
		}
	}
	return false
}

// ApplyProvider keeps and renames proxies like Mihomo's provider parser:
// every filter in order, then exclude-type, exclude-filter, dialer-proxy and
// override. Names are deduplicated by their original value.
func ApplyProvider(p ProxyProvider, proxies []map[string]any) ([]map[string]any, error) {
	filters, err := compileList(p.Filter, "`")
	if err != nil {
		return nil, err
	}
	if filters == nil {
		filters = []*regexp2.Regexp{nil}
	}
	excludes, err := compileList(p.ExcludeFilter, "`")
	if err != nil {
		return nil, err
	}
	var excludeTypes []string
	if p.ExcludeType != "" {
		excludeTypes = strings.Split(p.ExcludeType, "|")
	}
	renames, err := nameRules(p.Override)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []map[string]any
	for _, filter := range filters {
	next:
		for _, raw := range proxies {
			name, ok := raw["name"].(string)
			if !ok {
				continue
			}
			kind, _ := raw["type"].(string)
			for _, t := range excludeTypes {
				if strings.EqualFold(kind, t) {
					continue next
				}
			}
			if matchAny(excludes, name) {
				continue
			}
			if filter != nil {
				if ok, _ := filter.MatchString(name); !ok {
					continue
				}
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			m := maps.Clone(raw)
			if p.DialerProxy != "" {
				m["dialer-proxy"] = p.DialerProxy
			}
			applyOverride(m, p.Override, renames)
			out = append(out, m)
		}
	}
	return out, nil
}

type rename struct {
	pattern *regexp2.Regexp
	target  string
}

func nameRules(override map[string]any) ([]rename, error) {
	list, _ := override["proxy-name"].([]any)
	var out []rename
	for _, item := range list {
		m, _ := item.(map[string]any)
		pattern := str(m["pattern"])
		re, err := regexp2.Compile(pattern, regexp2.None)
		if err != nil {
			return nil, fmt.Errorf("override.proxy-name 的正则 %q 有误", pattern)
		}
		out = append(out, rename{re, str(m["target"])})
	}
	return out, nil
}

var overrideKeys = []string{"tfo", "mptcp", "udp", "udp-over-tcp", "up", "down", "dialer-proxy",
	"skip-cert-verify", "name-cert-verify", "interface-name", "routing-mark", "ip-version"}

func applyOverride(m map[string]any, override map[string]any, renames []rename) {
	for _, key := range overrideKeys {
		if v, ok := override[key]; ok {
			m[key] = v
		}
	}
	name := str(m["name"])
	for _, r := range renames {
		if replaced, err := r.pattern.Replace(name, r.target, 0, -1); err == nil {
			name = replaced
		}
	}
	if prefix, ok := override["additional-prefix"]; ok {
		name = str(prefix) + name
	}
	if suffix, ok := override["additional-suffix"]; ok {
		name += str(suffix)
	}
	m["name"] = name
}
