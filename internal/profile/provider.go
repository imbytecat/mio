package profile

import (
	"cmp"
	"reflect"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// ProxyProvider is a proxy-provider. Profiles only use sources of the node
// library, and can do something of their own to the nodes. Others are read to
// move them there.
type ProxyProvider struct {
	Name     string
	Type     string
	URL      string
	Interval int
	Header   map[string][]string
	node.Processing
	Payload []Proxy
	Line    int

	// node is what is written under its name, and faults are what is wrong
	// with the processing there.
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

func (c *Config) readProxyProviders() {
	for key, value := range tree.Pairs(c.section("proxy-providers", yaml.MappingNode)) {
		if tree.Mapping(value) == nil {
			c.problem(value.Line, "节点来源（proxy-providers）必须为键值映射", "proxy-providers", key.Value)
			continue
		}
		p := ProxyProvider{
			Name: key.Value, Type: textOf(tree.Lookup(value, "type")), URL: textOf(tree.Lookup(value, "url")),
			Interval: numberOf(tree.Lookup(value, "interval")), Header: headerOf(tree.Lookup(value, "header")),
			Payload: nodesIn(tree.Lookup(value, "payload")), Line: key.Line, node: value,
		}
		p.Processing, p.faults = readProcessing(value)
		c.ProxyProviders = append(c.ProxyProviders, p)
	}
}

// processing is how a provider writes a node.Processing. There are the
// settings of node.Settable as well, among the overrides.
type processing struct {
	Filter        string `yaml:"filter"`
	ExcludeFilter string `yaml:"exclude-filter"`
	ExcludeType   string `yaml:"exclude-type"`
	Dialer        string `yaml:"dialer-proxy"`
	Override      struct {
		Rename []node.Rename `yaml:"proxy-name"`
		Prefix string        `yaml:"additional-prefix"`
		Suffix string        `yaml:"additional-suffix"`
		// Mihomo has it in both places, and this one last. Profiles have it
		// in the other.
		Dialer string `yaml:"dialer-proxy"`
	} `yaml:"override"`
}

var processingSettings = func() *setting {
	s := &setting{keys: settingsOf(reflect.TypeFor[processing]())}
	for _, key := range node.Settable {
		s.keys["override"].keys[key] = &setting{typ: reflect.TypeFor[*bool]()}
	}
	return s
}()

// readProcessing reads what a provider does to its nodes, and finds what is
// wrong with the way it is written.
func readProcessing(m *yaml.Node) (node.Processing, []fault) {
	var in processing
	readInto(m, &in)
	out := node.Processing{Filter: in.Filter, ExcludeFilter: in.ExcludeFilter, ExcludeType: in.ExcludeType,
		Rename: in.Override.Rename, Prefix: in.Override.Prefix, Suffix: in.Override.Suffix,
		Dialer: cmp.Or(in.Override.Dialer, in.Dialer)}
	for _, key := range node.Settable {
		if n := tree.Lookup(tree.Lookup(m, "override"), key); !tree.IsNull(n) {
			if out.Set == nil {
				out.Set = map[string]bool{}
			}
			out.Set[key] = isOn(n)
		}
	}
	var faults []fault
	eachSetting(m, processingSettings, nil, func(path []any, key, value *yaml.Node, s *setting) {
		switch {
		case s != nil:
			for _, f := range s.faults(key, value, true) {
				faults = append(faults, fault{f.line, joined(path) + f.text, append(path, f.at...)})
			}
		case len(path) > 1:
			faults = append(faults, fault{key.Line, joined(path) + " 不受支持", path})
		}
	})
	return out, faults
}
