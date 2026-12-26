package profile

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/rule"
)

// hosts are what the config's own hosts say about names, the closest first.
type hosts struct {
	exact map[string][]string
	wide  []widerHost
}

// widerHost is for all names of a pattern.
type widerHost struct {
	names  rule.Rule
	values []string
}

func hostsOf(list []Entry) hosts {
	// Mihomo has this one by itself.
	h := hosts{exact: map[string][]string{"localhost": {"127.0.0.1"}}}
	for _, entry := range list {
		for _, r := range DomainRules(entry.Key) {
			if r.Type == rule.Domain {
				h.exact[r.Value] = entry.Values
			} else {
				h.wide = append(h.wide, widerHost{r, entry.Values})
			}
		}
	}
	return h
}

// of are the addresses of a name, or the other name it stands for.
func (h hosts) of(name string) (addresses []string, other string) {
	name = idn.ASCII(strings.ToLower(name))
	values, ok := h.exact[name]
	if i := slices.IndexFunc(h.wide, func(w widerHost) bool { return w.names.Matches(rule.Query{Host: name}) }); !ok && i >= 0 {
		values = h.wide[i].values
	}
	if len(values) == 1 && !isAddress(values[0]) {
		// The addresses of the device itself are its own business.
		if to, _ := readHost(values[0]); to != "lan" {
			return nil, to
		}
	}
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool { return !isAddress(v) }), ""
}

// addresses follows a name over others to its addresses.
func (h hosts) addresses(name string) []string {
	for range len(h.exact) + len(h.wide) {
		found, other := h.of(name)
		if other == "" {
			return found
		}
		name = other
	}
	return nil
}

// seen is a connection to a name the way rules get to see it: under the other
// name it stands for, with the addresses it has.
func (h hosts) seen(name string) (string, []netip.Addr) {
	if _, other := h.of(name); other != "" {
		name = other
	}
	var out []netip.Addr
	for _, text := range h.addresses(name) {
		ip, _ := netip.ParseAddr(text)
		out = append(out, ip.Unmap())
	}
	return name, out
}

// HostAddresses finds the addresses the config's own hosts give a name. They
// go before any server where a client looks for a node or a server itself,
// also with use-hosts off, which is about answers to others.
func (p *Plan) HostAddresses() func(host string) []string { return hostsOf(p.Settings.Hosts).addresses }
