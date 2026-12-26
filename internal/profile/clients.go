package profile

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What the sections of clients say about outbounds. They are the client's
// business otherwise, but outbounds have the names of the profile there too.

// clients checks that the outbounds in the sections are there, and that those
// they add have names of their own, which nodes leave to them.
func (d *checker) clients() {
	for _, cl := range clients {
		own := d.c.Section(cl.id)
		if cl.lists == nil {
			continue
		}
		added := map[string]bool{}
		cl.eachAdded(own, func(name string, n *yaml.Node, path []any, gone string) {
			added[name] = true
			kind, taken := d.outbounds[name]
			if !taken && slices.Contains(cl.made, name) {
				kind, taken = "builtin", true
			}
			if taken && !strings.Contains(gone, kind) {
				d.add("error", n.Line, fmt.Sprintf("%s 部分添加的出口「%s」与%s重名。写了 type 的是新出口，修改已有的出口时不要写", cl.id, name, kindNames[kind]), path...)
			}
		})
		there := func(name string) bool { return added[name] || slices.Contains(reserved, name) }
		// What is said about an outbound that is not there comes to nothing.
		var idle [][]any
		cl.eachChanged(own, func(name string, n, entry *yaml.Node, path []any, gone bool) {
			switch _, known := d.outbounds[name]; {
			case gone:
				d.add("warning", n.Line, fmt.Sprintf("%s 部分的 %s 取代了原有的出口，其中的「%s」没有写 type，不会生效", cl.id, path[1], name), path...)
			case there(name) || known:
				return
			default:
				message := fmt.Sprintf("%s 部分修改的出口「%s」不存在，不会生效", cl.id, name)
				if tree.Lookup(entry, "type") != nil {
					message += "。要添加新的出口，请写成列表中的一项"
				}
				d.expect("warning", name, n.Line, message, path...)
			}
			idle = append(idle, path)
		})
		// The client may get nodes from elsewhere, which some places can name.
		elsewhere := tree.Lookup(own, "proxy-providers") != nil
		look := func(whose string) func(string, *yaml.Node, []any, bool) {
			return func(name string, n *yaml.Node, path []any, strict bool) {
				level := "error"
				if !strict {
					level = "warning"
				}
				if there(name) || elsewhere && !strict || slices.ContainsFunc(idle, func(at []any) bool { return slices.Equal(at, path[:min(len(at), len(path))]) }) {
					return
				}
				d.expect(level, name, n.Line, fmt.Sprintf("%s%s 部分使用的出口「%s」不存在", whose, cl.id, name), path...)
			}
		}
		cl.eachOutbound(own, []any{cl.id}, look(""))
		for _, g := range d.c.Groups {
			cl.eachOutbound(g.Section(cl.id), []any{"proxy-groups", g.Index, cl.id}, look("策略组「"+g.Name+"」的 "))
		}
	}
}

// plainKey is a key as Mihomo writes it: others use "_", and "+" and "!" say
// how the value goes over the generated one.
func plainKey(key string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimRight(strings.TrimPrefix(key, "+"), "+!"), "_", "-"))
}

// routes reports whether a section says where connections go.
func (cl client) routes(section *yaml.Node) bool {
	for key, value := range tree.Pairs(section) {
		part := plainKey(key.Value)
		if slices.Contains(cl.routing, part) {
			return true
		}
		for inner := range tree.Pairs(value) {
			if slices.Contains(cl.routing, part+"."+plainKey(inner.Value)) {
				return true
			}
		}
	}
	return false
}

// eachAdded goes through the outbounds a section adds to those of the
// profile. One it only changes has no type. gone are the kinds of outbounds
// the list it is in takes the place of, whose names are free.
func (cl client) eachAdded(section *yaml.Node, fn func(name string, n *yaml.Node, path []any, gone string)) {
	for key, list := range tree.Pairs(section) {
		kinds, ok := cl.lists[plainKey(key.Value)]
		if !ok {
			continue
		}
		if !strings.HasSuffix(key.Value, "!") {
			kinds = ""
		}
		cl.eachEntry(list, func(entry *yaml.Node, path ...any) {
			if tree.Lookup(entry, "type") != nil {
				fn(textOf(tree.Lookup(entry, cl.by)), entry, append([]any{cl.id, key.Value}, path...), kinds)
			}
		})
	}
}

// eachEntry goes through a list of outbounds, with the way to each. One may
// stand by itself, without the list.
func (cl client) eachEntry(list *yaml.Node, fn func(entry *yaml.Node, path ...any)) {
	if cl.isEntry(list) {
		fn(list)
	}
	if list.Kind == yaml.SequenceNode {
		for i, entry := range list.Content {
			fn(entry, i)
		}
	}
}

// isEntry tells an outbound from a mapping that has changes to some by their
// names, which are mappings too.
func (cl client) isEntry(n *yaml.Node) bool {
	return textOf(tree.Lookup(n, cl.by)) != "" || textOf(tree.Lookup(n, "type")) != ""
}

// eachChanged goes through the outbounds a section only changes: by their
// names, or in a list of entries that do not say what they are. gone says that
// the list takes the place of the one they could be in.
func (cl client) eachChanged(section *yaml.Node, fn func(name string, n, entry *yaml.Node, path []any, gone bool)) {
	for key, list := range tree.Pairs(section) {
		if _, ok := cl.lists[plainKey(key.Value)]; !ok {
			continue
		}
		gone := strings.HasSuffix(key.Value, "!")
		cl.eachEntry(list, func(entry *yaml.Node, path ...any) {
			if name := textOf(tree.Lookup(entry, cl.by)); name != "" && tree.Lookup(entry, "type") == nil {
				fn(name, entry, entry, append([]any{cl.id, key.Value}, path...), gone)
			}
		})
		// To put changes in the place of a list cannot be, whatever they are.
		if !gone && !cl.isEntry(list) {
			for name, entry := range tree.Pairs(list) {
				fn(name.Value, name, entry, []any{cl.id, key.Value, name.Value}, gone)
			}
		}
	}
}

// NeedsOutbounds goes through the outbounds that have to be in a config of a
// client, or else it refuses all of it, with the way to where they are named.
func NeedsOutbounds(id string, config *yaml.Node, fn func(name string, path []any)) {
	for _, cl := range clients {
		if cl.id == id {
			cl.eachOutbound(config, nil, func(name string, _ *yaml.Node, path []any, strict bool) {
				if strict && !slices.Contains(cl.own, name) {
					fn(name, path)
				}
			})
		}
	}
}

// eachOutbound goes through the outbounds a section sends connections to.
// strict says that the client refuses the whole file when one is not there.
func (cl client) eachOutbound(section *yaml.Node, at []any, fn func(name string, n *yaml.Node, path []any, strict bool)) {
	var walk func(n *yaml.Node, keys []string, outbound func(text string) string, path []any)
	walk = func(n *yaml.Node, keys []string, outbound func(text string) string, path []any) {
		switch n.Kind {
		case yaml.MappingNode:
			for key, value := range tree.Pairs(n) {
				keys := append(slices.Clip(keys), plainKey(key.Value))
				walk(value, keys, cl.outboundAt(keys), append(slices.Clip(path), key.Value))
			}
		case yaml.SequenceNode:
			for i, item := range n.Content {
				walk(item, keys, outbound, append(slices.Clip(path), i))
			}
		case yaml.ScalarNode:
			if outbound == nil {
				return
			}
			if name := outbound(textOf(n)); name != "" {
				fn(name, n, path, cl.strict == nil || slices.Contains(cl.strict, keys[0]) && keys[len(keys)-1] != "default-selected")
			}
		}
	}
	if section != nil {
		walk(section, nil, nil, at)
	}
}

// namesOutbound are the settings with the name of an outbound. The last ones
// are those of sing-box for the networks that nodes join.
var namesOutbound = regexp.MustCompile(`^(proxy|proxies|outbounds?|final|default|(.+-)?detour|dialer-proxy|empty-fallback|default-selected|endpoint|verify-client-endpoint|preferred-by)$`)

// Aim finds the outbound in a line of dae, between what is in front of it and
// behind it, as in "pname(sshd) && l4proto(tcp) -> must_name(mark: 1) # note",
// or in one that is nothing else; "" when there is none. The names of a profile
// can have in them what ends one for dae, so any that is known is looked for
// first.
func Aim(line string, known func(name string) bool) (front, name, rest string) {
	behind := strings.TrimLeft(line[behindArrow(line):], " \t\r\n")
	front = line[:len(line)-len(behind)]
	must := ""
	if short, ok := strings.CutPrefix(behind, "must_"); ok {
		must, behind = "must_", short
	}
	cut := func(end int) string { return strings.TrimRight(behind[:end], " \t\r\n") }
	first := len(behind)
	if at := strings.IndexAny(behind, "(#"); at >= 0 {
		first = at
	}
	if must+cut(first) == mustRules {
		return front, mustRules, behind[len(cut(first)):]
	}
	for end := len(behind); known != nil && end > 0; end = strings.LastIndexAny(behind[:end], "(#") {
		for _, sign := range []string{must, ""} {
			if name := cut(end); known(sign + name) {
				return front + must[:len(must)-len(sign)], sign + name, behind[len(name):]
			}
		}
	}
	name = cut(first)
	return front + must, name, behind[len(name):]
}

// behindArrow is where the condition of a line of dae ends, which can be as
// long as a whole list of names; 0 when there is none.
func behindArrow(line string) int {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'', '"':
			end := strings.IndexByte(line[i+1:], line[i])
			if end < 0 {
				return 0
			}
			i += end + 1
		case '#':
			return 0
		case '-':
			if strings.HasPrefix(line[i:], "->") {
				return i + len("->")
			}
		}
	}
	return 0
}

// mustRules has dae go by its rules, and is no outbound.
const mustRules = "must_rules"

// named are the settings with keys of their own for what someone names: hosts,
// users of a listener, headers.
var named = []string{"hosts", "predefined", "users", "headers", "header"}

// outboundAt tells what finds the outbound that a value names, or "" for none,
// from the keys that lead to the value; nil where there can be none. The panel
// follows the same ones, see web/src/lib/refs.ts.
func (cl client) outboundAt(keys []string) func(text string) string {
	part, key := keys[0], keys[len(keys)-1]
	switch {
	case cl.id == "dae":
		if part == "routing" && len(keys) == 2 && (key == "rules" || key == "fallback") {
			return func(line string) string {
				_, name, _ := Aim(line, nil)
				return name
			}
		}
	case part == "rules" || part == "sub-rules":
		return func(line string) string {
			typ, _, target, _ := rule.Split(line, true)
			if typ == "SUB-RULE" {
				return ""
			}
			return target
		}
	case key == "tunnels":
		// "tcp/udp,127.0.0.1:6553,1.1.1.1:53,Proxy"
		return func(text string) string {
			if parts := strings.Split(text, ","); len(parts) == 4 {
				return strings.TrimSpace(parts[3])
			}
			return ""
		}
	case part == "dns" && cl.id == "mihomo":
		return func(server string) string {
			switch s, _ := ParseDNSServer(server); {
			case s.OfNode():
				return s.Host
			case s.Outbound != ByRules:
				return s.Outbound
			}
			return ""
		}
	case part == "inbounds" || part == "dns" && (key == "final" || key == "preferred-by"):
		// Another inbound, and servers.
	case slices.ContainsFunc(keys[:len(keys)-1], func(key string) bool { return slices.Contains(named, key) }):
	case namesOutbound.MatchString(key):
		return func(name string) string { return name }
	}
	return nil
}
