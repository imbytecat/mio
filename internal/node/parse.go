package node

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/jsonc"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Format is how a subscription or a paste writes its nodes.
type Format string

const (
	// Clash is a Clash or Mihomo YAML document with `proxies`; pasted or as
	// JSON, also a list of proxies or a single one.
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
	// WireGuard is a config of WireGuard's own apps.
	WireGuard Format = "wireguard"
)

// Label is what people call a format.
func (f Format) Label() string {
	switch f {
	case Clash:
		return "Mihomo"
	case Links:
		return "节点链接"
	case SingBox:
		return "sing-box"
	case SIP008:
		return "SIP008"
	case Surge:
		return "Surge"
	case Loon:
		return "Loon"
	case QuanX:
		return "Quantumult X"
	case WireGuard:
		return "WireGuard"
	}
	return string(f)
}

// Skipped is an entry of the input that did not become a node.
type Skipped struct {
	// Line is 1-based, 0 when unknown.
	Line int
	// Text is the line as written, or what tells an entry that is not one.
	Text string
	// Name is what the entry calls itself, "" when it does not.
	Name   string
	Reason string
	// Key is the setting of the node that is the reason, "" when it is not
	// about one.
	Key string
}

// Result is what a parse found.
type Result struct {
	// Format is the one the text is written in; for a mix of formats, the
	// one most nodes come from. "" is for none that Mio knows.
	Format  Format
	Nodes   []Node
	Skipped []Skipped
}

// take adds a node someone can use to the result, and reports any other as
// skipped.
func (r *Result) take(n Node, line int, name string) {
	n, err := usable(n)
	if err != nil {
		sk := Skipped{Line: line, Text: name, Name: name, Reason: err.Error()}
		if f := (*flaw)(nil); errors.As(err, &f) {
			sk.Key = f.Key
		}
		r.Skipped = append(r.Skipped, sk)
		return
	}
	r.Nodes = append(r.Nodes, n)
}

func (r *Result) skip(line int, name, reason string) {
	r.Skipped = append(r.Skipped, Skipped{Line: line, Text: name, Name: name, Reason: reason})
}

// settle finishes a result: nodes that connect through one that was skipped
// are skipped as well, and names that repeat get a number, so that every node
// can be told from the others.
func (r *Result) settle() {
	names, gone := make([]string, len(r.Skipped)), make([]bool, len(r.Nodes))
	for i, s := range r.Skipped {
		names[i] = s.Name
	}
	strand(r.Nodes, gone, names...)
	kept := r.Nodes[:0]
	for i, n := range r.Nodes {
		if gone[i] {
			r.skip(0, Str(n["name"]), fmt.Sprintf("前置代理“%s”不可用", Str(n["dialer-proxy"])))
		} else {
			kept = append(kept, n)
		}
	}
	r.Nodes = kept
	uniqueNames(r.Nodes)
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

// Size is about how much memory a result takes.
func (r Result) Size() int {
	size := 0
	for _, n := range r.Nodes {
		size += sizeOf(n)
	}
	for _, s := range r.Skipped {
		size += 100 + len(s.Text) + len(s.Name)
	}
	return size
}

// sizeOf is about how much a value of a node takes.
func sizeOf(v any) int {
	size := 32
	switch v := v.(type) {
	case string:
		size += len(v)
	case []any:
		for _, item := range v {
			size += sizeOf(item)
		}
	case map[string]any:
		// Even one with a single key has room for eight.
		size += 300
		for key, value := range v {
			size += len(key) + sizeOf(value)
		}
	}
	return size
}

// memberships are the types of nodes that make a device a part of a network,
// where others may reach it, or go through it.
const memberships = "tailscale easytier zerotier"

// Personal are the types of nodes that are nothing for others, as exclude-type
// has them: they make a device a part of a network, or lead to no server.
const Personal = "tailscale|easytier|zerotier|direct|dns|reject|rematch"

// Parse reads a subscription in any supported format.
func Parse(body []byte) (Result, error) {
	r, err := parse(body)
	r.admit()
	return r, err
}

// admit finishes the nodes that come from elsewhere. They cannot have a device
// join a network, which only its owner may decide.
func (r *Result) admit() {
	r.Nodes = slices.DeleteFunc(r.Nodes, func(n Node) bool {
		// Who uses the subscription says which of its nodes are off.
		delete(n, Disabled)
		typ := Str(n["type"])
		joins := oneOf(memberships, typ)
		if joins {
			r.skip(0, Str(n["name"]), "不允许订阅将设备加入 "+TypeName(typ)+" 网络，如有需要请手动添加")
		}
		return joins
	})
	r.settle()
}

func parse(body []byte) (Result, error) {
	text := clean(string(body))
	switch {
	case text == "":
		return Result{}, errors.New("订阅内容为空")
	case strings.HasPrefix(text, "<"):
		return Result{}, errors.New("内容是网页，不是订阅，请检查地址")
	case tooMuch(text):
		return Result{}, tree.ErrTooMuch
	}
	if r, ok := parseStructured(text); ok {
		return r, nil
	}
	if r, ok := parseJSONList(text); ok {
		return r, nil
	}
	root := yamlRoot(text)
	config := root != nil && root.Kind == yaml.MappingNode
	if config {
		if list := tree.Lookup(root, "proxies"); list != nil {
			return proxyList(list)
		}
	}
	// A node line can look like a YAML mapping, with a colon in its name.
	if r, ok := parseLines(text); ok {
		return r, nil
	}
	if config {
		return Result{}, errors.New("订阅内容缺少 proxies 字段")
	}
	return Result{}, errors.New("无法识别订阅的格式")
}

// parseJSONList reads a list of nodes, each a mapping or a link, or a single one,
// which is what APIs and scripts give. JSON has texts that YAML does not.
func parseJSONList(body string) (Result, bool) {
	if body[0] != '[' && body[0] != '{' {
		return Result{}, false
	}
	var v, more any
	in := json.NewDecoder(strings.NewReader(body))
	in.UseNumber()
	if in.Decode(&v) != nil || in.Decode(&more) != io.EOF {
		return Result{}, false
	}
	list, ok := v.([]any)
	if m, _ := v.(map[string]any); m["type"] != nil && (m["name"] != nil || m["server"] != nil) {
		list, ok = []any{m}, true
	}
	r := Result{Nodes: []Node{}}
	if len(list) == 0 {
		r.Format = Clash
	}
	// Without a link or a type in it, it may be a list of anything.
	for _, item := range list {
		switch x := item.(type) {
		case string:
			links, _ := parseLinesPlain(clean(x))
			if r.Nodes, r.Skipped = append(r.Nodes, links.Nodes...), append(r.Skipped, links.Skipped...); len(links.Nodes)+len(links.Refused()) > 0 {
				r.Format = cmp.Or(r.Format, Links)
			}
		case map[string]any:
			if x["type"] != nil {
				r.Format = Clash
			}
			name, _ := text(x["name"])
			server, _ := text(x["server"])
			r.take(jsonValue(x).(map[string]any), 0, cmp.Or(name, server))
		default:
			r.skip(0, "", notNode)
		}
	}
	return r, ok
}

// jsonValue is a value out of JSON as one of YAML is read: its numbers are known
// by how they are written.
func jsonValue(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := strconv.Atoi(v.String()); err == nil {
			return written{n, v.String()}
		}
		x, _ := v.Float64()
		return written{x, v.String()}
	case []any:
		for i, item := range v {
			v[i] = jsonValue(item)
		}
	case map[string]any:
		for key, item := range v {
			v[key] = jsonValue(item)
		}
	}
	return v
}

// parseStructured reads the texts that are decided by their shape alone: JSON
// of sing-box and SIP008, and configs of Surge, Loon, Quantumult X and
// WireGuard, which have sections. The bool says the text is one of them.
func parseStructured(text string) (Result, bool) {
	if r, ok := parseJSON(text); ok {
		return r, true
	}
	if hasProxySection(text) {
		r, _ := parseLinesPlain(text)
		return r, true
	}
	return parseWireGuard(text)
}

// ParsePasted reads what people paste into the panel: anything Parse
// reads, a list of proxies or a single proxy. Pasting nothing usable is a
// mistake.
func ParsePasted(text string) (Result, error) {
	r, err := parsePasted(clean(text))
	if err != nil {
		return r, err
	}
	if r.settle(); len(r.Nodes) > 0 {
		return r, nil
	}
	if refused := r.Refused(); len(refused) > 0 {
		return r, errors.New("没有可用的节点：" + refused[0].Reason)
	}
	if slices.ContainsFunc(r.Skipped, func(s Skipped) bool { return s.Reason == notProxy }) {
		return r, errors.New(notProxy)
	}
	return r, errors.New("未识别到节点，请检查内容")
}

func parsePasted(text string) (Result, error) {
	if tooMuch(text) {
		return Result{}, tree.ErrTooMuch
	}
	text = listed(text)
	if r, ok := parseStructured(text); ok {
		return r, nil
	}
	if root := yamlRoot(text); root != nil {
		switch root.Kind {
		case yaml.MappingNode:
			if list := tree.Lookup(root, "proxies"); list != nil {
				return proxyList(list)
			}
			if tree.Lookup(root, "type") != nil || tree.Lookup(root, "server") != nil {
				return proxies(root), nil
			}
			if r, _ := parseLines(text); len(r.Nodes) > 0 {
				return r, nil
			}
			return Result{}, errors.New("请粘贴单个节点、节点列表，或含 proxies 的配置")
		case yaml.SequenceNode:
			// It may be links with a dash in front of each.
			r := proxies(root.Content...)
			if links, _ := parseLines(text); len(r.Nodes) == 0 && len(links.Nodes) > 0 {
				r = links
			}
			return r, nil
		}
	}
	r, _ := parseLines(text)
	return r, nil
}

// objects is the place between two objects in lines of their own.
var objects = regexp.MustCompile(`\}[ \t]*\n\s*\{`)

// listed makes a list of objects copied out of a longer one, which have commas
// or lines between them, and often a comma behind the last.
func listed(text string) string {
	if !strings.HasPrefix(text, "{") || jsonc.Strict([]byte(text)) != nil || yamlRoot(text) != nil {
		return text
	}
	list := "[" + objects.ReplaceAllString(text, "},\n{") + "\n]"
	if jsonc.Strict([]byte(list)) == nil && yamlRoot(list) == nil {
		return text
	}
	return list
}

// notNodes are the reasons that say nothing about a node.
var notNodes = []string{notNode, notLine, notLink, notProxy}

const (
	notNode  = "不是节点"
	notLine  = "无法识别"
	notLink  = "不是节点链接"
	notProxy = "这是网址，不是节点链接"
)

// tooMuch tells whether there is more in a text than Mio reads, whatever it is
// written in: a line can be a node, and all of it in Base64.
func tooMuch(text string) bool {
	if tree.Values(text)+strings.Count(text, "\n") > tree.MaxValues {
		return true
	}
	inner, ok := decodeBase64(text)
	return ok && tree.Values(inner)+bytes.Count(inner, []byte("\n")) > tree.MaxValues
}

func clean(text string) string {
	text = strings.TrimPrefix(validText(text), "\ufeff")
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text))
}

// validText replaces what is not UTF-8, which neither the API nor a config
// can carry: names cut in the middle of an emoji, for example.
func validText(s string) string { return strings.ToValidUTF8(s, "\ufffd") }

// yamlRoot is the top node of text read as YAML, nil when it is not YAML.
func yamlRoot(text string) *yaml.Node {
	doc, err := document([]byte(text))
	if err != nil {
		doc, err = document(plainJSON(text))
	}
	if err != nil || len(doc.Content) == 0 {
		return nil
	}
	return doc.Content[0]
}

// document reads the first document in a text. Unlike yaml.Unmarshal, it
// fails when there is something behind it that is none: a line such as
// "[SS] HK = ss, …" starts like a list.
func document(text []byte) (*yaml.Node, error) {
	var doc, next yaml.Node
	in := yaml.NewDecoder(bytes.NewReader(text))
	if err := in.Decode(&doc); err != nil {
		return nil, err
	}
	if err := in.Decode(&next); err != nil && err != io.EOF {
		return nil, err
	}
	return &doc, nil
}

// plainJSON writes JSON again, without the escapes that YAML does not have:
// those of slashes, and those that take two for one character. It gives
// nothing for what is not JSON.
func plainJSON(text string) []byte {
	in := json.NewDecoder(strings.NewReader(text))
	in.UseNumber()
	var v, more any
	var out bytes.Buffer
	if in.Decode(&v) == nil && in.Decode(&more) == io.EOF {
		to := json.NewEncoder(&out)
		to.SetEscapeHTML(false)
		_ = to.Encode(v)
	}
	return out.Bytes()
}

// values counts the values of a YAML node, with what its aliases stand for,
// up to a limit.
func values(n *yaml.Node, limit int) int {
	count := 1
	for _, c := range tree.Follow(n).Content {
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
		m := tree.Follow(item)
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
	list = tree.Follow(list)
	if list.Kind != yaml.SequenceNode && list.Tag != "!!null" {
		return Result{}, errors.New("proxies 应为节点列表")
	}
	return proxies(list.Content...), nil
}
