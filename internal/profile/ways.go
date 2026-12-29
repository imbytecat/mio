package profile

import (
	"slices"

	"github.com/imbytecat/mio/internal/node"
)

// ways tells where connections get to from an outbound, as far as that is
// known without the device.
type ways struct {
	groups map[string]crossing
	// deaf are the nodes UDP cannot go through.
	deaf map[string]deaf
}

// crossing is a group. An empty one has no members and does not wait for any:
// Mio writes DIRECT in their place.
type crossing struct {
	typ, selected string
	members       []string
	empty         bool
	disableUDP    bool
}

// deaf is why a node takes no UDP. off says that its switch for that is all it
// takes, which a source can turn on too.
type deaf struct {
	why string
	off bool
}

func (p *Placed) ways() ways {
	w := ways{groups: map[string]crossing{}, deaf: map[string]deaf{}}
	add := func(name string, n node.Node) {
		if why, off := node.WithoutUDP(n); why != "" {
			w.deaf[name] = deaf{why, off}
		}
	}
	for _, g := range p.Groups {
		m := p.Members[g.Name]
		w.groups[g.Name] = crossing{g.Type, g.Selected, m.Members, len(m.Members)+len(m.Pending) == 0, g.DisableUDP}
	}
	for _, own := range p.Proxies {
		if !own.off() {
			add(own.Name, own.Spec)
		}
	}
	for _, nodes := range p.Nodes {
		for _, n := range nodes {
			add(n.As, n.node)
		}
	}
	return w
}

// from follows an outbound through the members groups use until someone
// chooses others. It ends at an outbound that is no group, or at a group that
// finds out on the device which member to use.
func (w ways) from(outbound string) []string {
	way := []string{outbound}
	for {
		g := w.groups[way[len(way)-1]]
		var next string
		switch {
		case g.empty:
			next = "DIRECT"
		case len(g.members) == 0, g.typ != "select" && len(g.members) > 1:
			return way
		case g.typ == "select" && slices.Contains(g.members, g.selected):
			next = g.selected
		default:
			next = g.members[0]
		}
		if slices.Contains(way, next) {
			return way
		}
		way = append(way, next)
	}
}

// leads reports whether an outbound comes to another one.
func (w ways) leads(outbound, to string) bool {
	way := w.from(outbound)
	return way[len(way)-1] == to
}

// skips tells whether Mihomo passes over a rule because of the outbound it is
// for, and why.
func (w ways) skips(outbound, network string) outcome {
	switch {
	case w.leads(outbound, Pass):
		return outcome{v: hit, reason: "“" + outbound + "”默认使用 PASS"}
	case network == "udp":
		return w.stopsUDP(outbound, map[string]outcome{})
	}
	return outcome{}
}

// stopsUDP tells whether UDP does not get through an outbound. known has what
// was found out about others.
func (w ways) stopsUDP(outbound string, known map[string]outcome) outcome {
	if o, ok := known[outbound]; ok {
		return o
	}
	known[outbound] = outcome{} // when it goes round in a circle
	way := w.from(outbound)
	end := way[len(way)-1]
	var out outcome
	if i := w.disabled(way); i >= 0 {
		out = outcome{v: hit, reason: "“" + way[i] + "”禁用了 UDP"}
	} else if why := w.deaf[end].why; why != "" {
		out = outcome{v: hit, reason: "“" + end + "”" + why}
	} else if g := w.groups[end]; g.typ != "load-balance" {
		count := map[verdict]int{}
		for _, member := range g.members {
			count[w.stopsUDP(member, known).v]++
		}
		switch len(g.members) {
		case count[miss]:
		case count[hit]:
			out = outcome{v: hit, reason: "“" + end + "”的成员都不支持 UDP"}
			if w.off(end, map[string]bool{}) {
				out.reason = "“" + end + "”的节点没有开启 UDP"
			}
		default:
			out = outcome{v: unknown, reason: "“" + end + "”的部分成员不支持 UDP"}
		}
	}
	known[outbound] = out
	return out
}

// disabled is the number of the first group on a way that is told to let no
// UDP through, or -1.
func (w ways) disabled(way []string) int {
	return slices.IndexFunc(way, func(name string) bool { return w.groups[name].disableUDP })
}

// off tells whether UDP gets through an outbound once it is turned on for the
// nodes behind it. seen are the outbounds that were looked at.
func (w ways) off(outbound string, seen map[string]bool) bool {
	way := w.from(outbound)
	end := way[len(way)-1]
	if seen[end] || w.disabled(way) >= 0 {
		return false
	}
	seen[end] = true
	return w.deaf[end].off || slices.ContainsFunc(w.groups[end].members, func(member string) bool { return w.off(member, seen) })
}
