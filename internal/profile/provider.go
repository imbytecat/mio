package profile

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// ProxyProvider is a proxy-provider. Profiles only use sources of the node
// library, and can do something of their own to the nodes. Others are read to
// move them there.
type ProxyProvider struct {
	// Key is what the config calls it, and Name what people do, see Named.
	Key      string
	Name     string
	Type     string
	URL      string
	Interval int
	Header   map[string][]string
	// Disabled is for one that devices are to have no nodes of for now.
	Disabled bool
	// Without are the names the source has for nodes that are not for others, and
	// Optional says that there is no need to wait for those that are, see With.
	Without  []string
	Optional bool
	node.Processing
	Payload []Proxy
	Line    int

	// node is what is written under its name, and faults are what is wrong
	// with the processing there, by where in it.
	node   *yaml.Node
	faults []fault
}

// Library is the ID of the source of the node library the provider uses;
// false for a provider written into the config and for one waiting for a
// source, see source.Slot.
func (p ProxyProvider) Library() (string, bool) {
	if p.Type != "http" {
		return "", false
	}
	return source.IDOf(p.URL)
}

// Slot reports whether the provider waits for a source of the library.
func (p ProxyProvider) Slot() bool { return p.Type == "http" && source.IsSlot(p.URL) }

// With is the config with other providers in place of its own, for someone else.
func (c *Config) With(providers []ProxyProvider) *Config {
	out := *c
	out.ProxyProviders = providers
	sum := sha256.New()
	io.WriteString(sum, c.Sum)
	for _, p := range providers {
		fmt.Fprintf(sum, "%q %q %q %q\n", p.Key, p.URL, p.Without, p.ExcludeType)
	}
	out.Sum = hex.EncodeToString(sum.Sum(nil))
	return &out
}

func (c *Config) readProxyProviders() {
	for key, value := range tree.Pairs(c.section("proxy-providers", yaml.MappingNode)) {
		if tree.Mapping(value) == nil {
			c.problem(value.Line, "节点来源（proxy-providers）应为键值映射", "proxy-providers", key.Value)
			continue
		}
		p := ProxyProvider{
			Key: key.Value, Name: cmp.Or(textOf(tree.Lookup(value, "name")), key.Value),
			Type: textOf(tree.Lookup(value, "type")), URL: textOf(tree.Lookup(value, "url")),
			Interval: numberOf(tree.Lookup(value, "interval")), Header: headerOf(tree.Lookup(value, "header")),
			Disabled: isOn(tree.Lookup(value, disabled)), Payload: nodesIn(tree.Lookup(value, "payload")), Line: key.Line, node: value,
		}
		p.Processing, p.faults = readProcessing(value)
		c.ProxyProviders = append(c.ProxyProviders, p)
	}
}

// readProcessing reads what a provider does to its nodes, and finds what is
// wrong with the way it is written.
func readProcessing(m *yaml.Node) (node.Processing, []fault) {
	of := func(key string) *yaml.Node { return tree.Lookup(m, key) }
	override := func(key string) *yaml.Node { return tree.Lookup(of("override"), key) }
	out := node.Processing{
		Filter: textOf(of("filter")), ExcludeFilter: textOf(of("exclude-filter")), ExcludeType: textOf(of("exclude-type")),
		Prefix: textOf(override("additional-prefix")), Suffix: textOf(override("additional-suffix")),
		// Mihomo has it in both places, and this one last. Profiles have it in
		// the other.
		Dialer: cmp.Or(textOf(override("dialer-proxy")), textOf(of("dialer-proxy"))),
	}
	in := &inspector{loose: true}
	in.unknown = func(path []any, key *yaml.Node, _ block) {
		if len(path) > 1 {
			in.add("error", key.Line, path, nil, " 不受支持")
		}
	}
	in.look(processing, m, m, nil)
	for i, item := range tree.Items(override("proxy-name")) {
		if tree.Mapping(item) == nil {
			continue
		}
		pattern, target := tree.Lookup(item, "pattern"), tree.Lookup(item, "target")
		if pattern == nil || target == nil {
			in.add("error", item.Line, []any{"override", "proxy-name"}, []any{i}, " 的第 "+strconv.Itoa(i+1)+" 项需要填写 pattern 和 target")
		}
		out.Rename = append(out.Rename, node.Rename{Pattern: textOf(pattern), Target: textOf(target)})
	}
	for _, key := range node.Settable {
		if n := override(key); !tree.IsNull(n) {
			if out.Set == nil {
				out.Set = map[string]bool{}
			}
			out.Set[key] = isOn(n)
		}
	}
	for key, of := range extra {
		if value := of.(scalar).value(override(key)); value != nil {
			if out.Extra == nil {
				out.Extra = map[string]any{}
			}
			out.Extra[key] = value
		}
	}
	return out, in.faults
}

// value is what a setting says, nil when it says nothing or something else
// than it may.
func (s scalar) value(n *yaml.Node) any {
	switch {
	case tree.IsNull(n), n.Value == "", s.wants(n, true) != "":
		return nil
	case s.kind == aSwitch:
		return isOn(n)
	case s.kind == aNumber:
		return numberOf(n)
	case s.is == nil:
		return n.Value
	}
	return tidied(s.is, n.Value)
}
