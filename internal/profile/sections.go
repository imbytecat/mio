package profile

import (
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// client is one Mio writes configs for, and what it knows about the ones
// people write for it. The panel knows the same, see web/src/lib/config.ts, and
// package target has a target for each.
type client struct {
	id string
	// lists are the parts of a config that have outbounds, with the kinds of
	// those that come from a profile, and by is what names one there. There
	// are none for a client that has its own names for them.
	lists map[string]string
	by    string
	// made are those Mio adds to the ones that come from a profile.
	made []string
	// strict are the parts of a config, and of a group in it, for which the
	// client refuses the whole file when they name an outbound that is not
	// there. Without any, that is all of them.
	strict []string
	// own are the outbounds the client has by itself.
	own []string
	// routing are the settings that say where connections go.
	routing []string
}

var clients = []client{
	{id: "mihomo", lists: map[string]string{"proxies": "proxy node", "proxy-groups": "group"}, by: "name",
		strict: []string{"proxies", "proxy-groups", "empty-fallback", "rules", "sub-rules", "tunnels"}, own: reserved,
		routing: []string{"rules", "mode", "hosts"}},
	{id: "sing-box", lists: map[string]string{"outbounds": "builtin proxy node group", "endpoints": ""}, by: "tag",
		made: []string{"GLOBAL"}, routing: []string{"route.rules", "route.final"}},
	{id: "dae", own: []string{"direct", "block", mustRules}, routing: []string{"routing.rules", "routing.fallback"}},
}

// Sections are the keys that hold what belongs to one client only, written
// its own way: at the top of a config for the whole file, and in a group for
// what the group becomes.
//
//	mihomo:
//	  tcp-concurrent: true
//	sing-box:
//	  log: {timestamp: true}
//	proxy-groups:
//	  - name: Auto
//	    type: url-test
//	    include-all: true
//	    dae: {policy: min_avg10}
//
// A section goes over the generated result last, so whatever a client can
// do can be used, without the common part having to know about it.
var Sections = func() (ids []string) {
	for _, c := range clients {
		ids = append(ids, c.id)
	}
	return ids
}()

// sections checks that they hold settings.
func (d *checker) sections() {
	check := func(m *yaml.Node, path ...any) {
		for _, id := range Sections {
			if n := tree.Lookup(m, id); !tree.IsNull(n) && tree.Mapping(n) == nil {
				d.add("error", n.Line, id+" 部分需要是一组键值", append(slices.Clone(path), id)...)
			}
		}
	}
	check(d.c.root)
	for _, g := range d.c.Groups {
		check(g.node, "proxy-groups", g.Index)
	}
}
