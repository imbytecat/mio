package profile

import (
	"slices"

	"go.yaml.in/yaml/v3"
)

// Sections are the keys that hold what belongs to one output format only,
// written its own way: at the top of a config for the whole file, and in a
// group for what the group becomes. Package target has one target for each.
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
var Sections = []string{"mihomo", "sing-box", "dae"}

// sections checks that they hold settings.
func (d *checker) sections() {
	check := func(m *yaml.Node, path ...any) {
		for _, id := range Sections {
			if n := lookup(m, id); !isNull(n) && mapping(n) == nil {
				d.add("error", n.Line, id+" 部分需要是一组键值", append(slices.Clone(path), id)...)
			}
		}
	}
	check(d.c.root)
	for _, g := range d.c.Groups {
		check(g.node, "proxy-groups", g.index)
	}
}
