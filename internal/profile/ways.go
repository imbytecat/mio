package profile

import (
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// ways tells where connections get to from an outbound, as far as that is
// known without the device.
type ways struct {
	groups map[string]PlannedGroup
	// deaf are the nodes UDP cannot go through.
	deaf map[string]deaf
}

// deaf is a type of node that takes no UDP, and why. off says that its switch
// for that is all it takes, which a source can turn on too.
type deaf struct {
	typ, why string
	off      bool
}

func (p *Placed) ways() ways {
	w := ways{groups: map[string]PlannedGroup{}, deaf: map[string]deaf{}}
	add := func(name string, n node.Node) {
		if why, off := node.WithoutUDP(n); why != "" {
			w.deaf[name] = deaf{node.Str(n["type"]), why, off}
		}
	}
	for _, g := range p.Groups {
		w.groups[g.Name] = PlannedGroup{Name: g.Name, Type: g.Type, Members: p.Members[g.Name].Members, GroupOptions: g.GroupOptions, spec: g.node}
	}
	for _, own := range p.Proxies {
		add(own.Name, own.Spec)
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
		if len(g.Members) == 0 || g.Type != "select" && len(g.Members) > 1 {
			return way
		}
		next := g.ByChoice()[0]
		if slices.Contains(way, next) {
			return way
		}
		way = append(way, next)
	}
}

// skips tells whether Mihomo passes over a rule because of the outbound it is
// for, and why. elsewhere is what the other clients do then.
func (w ways) skips(outbound, network string) (o outcome, elsewhere string) {
	way := w.from(outbound)
	if way[len(way)-1] == Pass {
		return outcome{v: hit, reason: "「" + outbound + "」默认使用 PASS"},
			"sing-box 和 dae 的策略组里没有 PASS，会使用组里的其他成员。"
	}
	if network != "udp" {
		return o, ""
	}
	return w.stopsUDP(outbound, map[string]outcome{}), w.deaf[way[len(way)-1]].elsewhere()
}

// elsewhere is what the clients other than Mihomo do with UDP for such a node,
// or for a group of several, which has no type.
func (d deaf) elsewhere() string {
	const tries = "仍然交给节点，能否连通取决于节点的服务器。"
	switch d.typ {
	case "":
		return "sing-box 会拒绝这个连接（AnyTLS、WireGuard 和 Tailscale 节点除外）。dae " + tries
	case "http", "naive":
		return "在 sing-box 和 dae 中，这个连接会失败。"
	case "anytls":
		return "这类节点在 sing-box 和 dae 中不能关闭 UDP，" + tries
	case "ss", "vmess", "vless", "trojan", "socks5":
		return "sing-box 会拒绝这个连接。dae " + tries
	// These are only in one of them, and all others in none.
	case "ssh", "snell":
		return "sing-box 会拒绝这个连接。"
	case "wireguard", "tailscale":
		return "这类节点在 sing-box 中不能关闭 UDP，" + tries
	case "ssr":
		return "dae " + tries
	}
	return ""
}

// WithoutUDP is the last rule when connections over UDP that come to it pass
// over it, and why; nil when they do not. off says that to turn UDP on for
// nodes helps.
func (p *Plan) WithoutUDP() (last *PlannedRule, reason string, off bool) {
	for i, r := range p.Rules {
		if r.Type != rule.Match && (r.Type != rule.Network || !strings.EqualFold(r.Value, "udp")) || r.Outbound == Pass {
			continue
		}
		skips, _ := p.ways.skips(r.Outbound, "udp")
		if skips.v != hit {
			return nil, "", false
		}
		last, reason = &p.Rules[i], skips.reason
	}
	return last, reason, last != nil && p.ways.off(last.Outbound, map[string]bool{})
}

// off tells whether there is a node behind an outbound whose UDP is only
// switched off. seen are the outbounds that were looked at.
func (w ways) off(outbound string, seen map[string]bool) bool {
	way := w.from(outbound)
	end := way[len(way)-1]
	if seen[end] {
		return false
	}
	seen[end] = true
	return w.deaf[end].off || slices.ContainsFunc(w.groups[end].Members, func(member string) bool { return w.off(member, seen) })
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
	if why := w.deaf[end].why; why != "" {
		out = outcome{v: hit, reason: "「" + end + "」" + why}
	} else if g := w.groups[end]; g.Type != "load-balance" {
		count := map[verdict]int{}
		for _, member := range g.Members {
			count[w.stopsUDP(member, known).v]++
		}
		switch len(g.Members) {
		case count[miss]:
		case count[hit]:
			out = outcome{v: hit, reason: "「" + end + "」的成员都不支持 UDP"}
		default:
			out = outcome{v: unknown, reason: "「" + end + "」的部分成员不支持 UDP"}
		}
	}
	if out.v == miss && slices.ContainsFunc(way, func(name string) bool { return isOn(tree.Lookup(w.groups[name].Section("mihomo"), "disable-udp")) }) {
		out = outcome{v: unknown, reason: "「" + outbound + "」在 Mihomo 中禁用了 UDP"}
	}
	known[outbound] = out
	return out
}
