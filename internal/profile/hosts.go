package profile

import (
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// hosts are what the config's own hosts say about names. They go before any
// server where Mihomo looks for a node or a server itself, also with use-hosts
// off, which is about answers to others.
type hosts struct {
	exact map[string][]string
	// wide are those for all names of a pattern, the closest first.
	wide []widerHost
}

type widerHost struct {
	names  rule.Rule
	values []string
}

func hostsOf(list *yaml.Node) hosts {
	// Mihomo has this one by itself.
	h := hosts{exact: map[string][]string{"localhost": {"127.0.0.1"}}}
	for key, value := range tree.Pairs(list) {
		var values []string
		for _, item := range tree.Items(value) {
			if to, ok := readHost(textOf(item)); ok {
				values = append(values, to)
			}
		}
		if r := domainRule(key.Value); r.Type == rule.Domain {
			h.exact[r.Value] = values
		} else {
			h.wide = append(h.wide, widerHost{r, values})
		}
	}
	slices.SortStableFunc(h.wide, func(a, b widerHost) int { return strings.Compare(closeness(a.names), closeness(b.names)) })
	return h
}

// of are the addresses of a name, or the other name it stands for.
func (h hosts) of(name string) (addresses []string, other string) {
	name = idn.ASCII(strings.ToLower(name))
	values, ok := h.exact[name]
	if i := slices.IndexFunc(h.wide, func(w widerHost) bool { return w.names.Matches(rule.Query{Host: name}) }); !ok && i >= 0 {
		values = h.wide[i].values
	}
	// The addresses of the device itself are its own business.
	if len(values) == 1 && !isAddress(values[0]) && values[0] != "lan" {
		return nil, values[0]
	}
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool { return !isAddress(v) }), ""
}

// addresses follows a name over others to its addresses.
func (h hosts) addresses(name string) []netip.Addr {
	for range len(h.exact) + len(h.wide) {
		found, other := h.of(name)
		if name = other; other != "" {
			continue
		}
		var out []netip.Addr
		for _, text := range found {
			ip, _ := netip.ParseAddr(text)
			out = append(out, ip.Unmap())
		}
		return out
	}
	return nil
}

// seen is a connection to a name the way rules get to see it: under the other
// name it stands for, with the addresses it has.
func (h hosts) seen(name string) (string, []netip.Addr) {
	found := h.addresses(name)
	if _, other := h.of(name); other != "" {
		name = other
	}
	return name, found
}
