package target

import (
	"fmt"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What a profile's section for sing-box does to the rest of its config.

// own is what the profile says for sing-box alone, in the terms of the file,
// where a rule set of the profile can be in parts. A set the section brings
// itself has its name to itself.
func (s *singbox) own() (*yaml.Node, error) {
	section := s.target.shape.own(s.plan.Section(singboxID))
	for route := range signed(section, "route") {
		for sets := range signed(route, "rule_set") {
			for _, set := range tree.Items(sets) {
				for _, tag := range tree.Items(tree.Lookup(set, "tag")) {
					if wholeSet(set) {
						s.ownSets[tag.Value] = true
						s.setTags.Take(tag.Value)
					}
				}
			}
		}
	}
	for _, part := range []string{"route", "dns"} {
		for settings := range signed(section, part) {
			for rules := range signed(settings, "rules") {
				if err := s.refer(rules, part == "dns"); err != nil {
					return nil, err
				}
			}
		}
	}
	for inbounds := range signed(section, "inbounds") {
		for _, inbound := range inbounds.Content {
			for _, key := range []string{"route_address_set", "route_exclude_address_set"} {
				for sets := range signed(inbound, key) {
					err := s.parted(sets, func(sees sight) bool { return sees == seesAddress }, key+" 中的规则集「%s」没有 IP 段，已去掉")
					if err != nil {
						return nil, err
					}
				}
			}
		}
	}
	return section, nil
}

// refer makes the rules of a section, and those inside of them, refer to all
// parts of the rule sets they name. DNS rules have no address to compare with
// those of a set, unless they judge an answer.
func (s *singbox) refer(rules *yaml.Node, dns bool) error {
	var kept []*yaml.Node
	for _, r := range tree.Items(rules) {
		for nested := range signed(r, "rules") {
			if err := s.refer(nested, dns); err != nil {
				return err
			}
		}
		sets := tree.Lookup(r, "rule_set")
		named := len(tree.Items(sets)) > 0
		if named {
			blind := dns && tree.Lookup(r, matchResponse) == nil
			err := s.parted(sets, func(sees sight) bool { return !blind || sees != seesAddress }, "规则集「%s」没有 sing-box 部分的规则能用的内容，已从规则里去掉")
			if err != nil {
				return err
			}
		}
		if !named || len(tree.Items(sets)) > 0 {
			kept = append(kept, r)
		}
	}
	if rules.Kind == yaml.SequenceNode {
		rules.Content = kept
	}
	return nil
}

// parted puts the parts of the profile's rule sets in the place of their names,
// as far as the place has a use for what they look at. lost says that there is
// none for a set.
func (s *singbox) parted(names *yaml.Node, uses func(sight) bool, lost string) error {
	var out []*yaml.Node
	for _, name := range tree.Items(names) {
		if s.ownSets[name.Value] || s.plan.Set(name.Value) == nil {
			out = append(out, tree.Text(name.Value))
			continue
		}
		made, err := s.written(side{name.Value, false})
		if err != nil {
			return err
		}
		if len(made.bound) > 0 {
			s.changed("规则集「"+name.Value+"」里有些规则不能写进 sing-box 的规则集，sing-box 部分用到它的地方不包含这些规则", singboxID)
		}
		found := false
		for _, part := range made.parts {
			if uses(part.sees) {
				out, found = append(out, tree.Text(part.fields[0].texts[0])), true
			}
		}
		if !found {
			s.lost(fmt.Sprintf(lost, name.Value), singboxID)
		}
	}
	if len(out) == 1 && names.Kind == yaml.ScalarNode {
		*names = *out[0]
	} else {
		*names = *joined(out)
	}
	return nil
}

// wholeSet tells a rule set of its own from an entry that only changes one that
// is there. One without a type has its rules in it.
func wholeSet(set *yaml.Node) bool { return typed(set) || tree.Lookup(set, "rules") != nil }

// finish lays the section over the config, and sees to it that what comes of
// that fits together.
func (s *singbox) finish(root, section *yaml.Node) error {
	// Some nodes are endpoints, which nobody else has to know: what changes one
	// may stand among the outbounds, and the other way round.
	for _, lists := range [][2]string{{"outbounds", "endpoints"}, {"endpoints", "outbounds"}} {
		for over := range signed(section, lists[0]) {
			if over != tree.Lookup(section, lists[0]+string(replace)) {
				s.target.shape.in(lists[1]).patch(tree.Lookup(root, lists[1]), over)
			}
		}
	}
	s.lay(root, section)
	s.forget(root)
	return s.whole(root)
}

// whole finds what the finished config names and does not have, and what
// sing-box only fails with once it runs.
func (s *singbox) whole(root *yaml.Node) error {
	var l lacks
	outbounds, endpoints := tree.Lookup(root, "outbounds"), tree.Lookup(root, "endpoints")
	if err := l.outbounds(&s.notes, root, []*yaml.Node{outbounds, endpoints}, "tag", outbounds, "outbounds", "detour"); err != nil {
		return err
	}
	s.grouped(&l, outbounds)
	l.finders(root, slices.Concat(tree.Items(outbounds), tree.Items(endpoints)))
	l.twice(s.target.shape, root)
	named := func(list *yaml.Node) map[string]bool {
		out := map[string]bool{}
		for _, entry := range tree.Items(list) {
			for _, tag := range tree.Items(tree.Lookup(entry, "tag")) {
				out[tag.Value] = true
			}
		}
		return out
	}
	refs := references{lacks: &l, root: root, bare: map[string]bool{}, sets: named(tree.Lookup(tree.Lookup(root, "route"), "rule_set")),
		servers: named(tree.Lookup(tree.Lookup(root, "dns"), "servers")), clients: named(tree.Lookup(root, "http_clients"))}
	for _, out := range tree.Items(outbounds) {
		refs.bare[textAt(out, "tag")] = textAt(out, "type") == "direct" && len(out.Content) == 4
	}
	refs.look(root, nil)
	return l.err(s.target)
}

// grouped sees to it that groups have members, none of the settings that only
// the other type has, and times to test them that go together.
func (s *singbox) grouped(l *lacks, outbounds *yaml.Node) {
	other := map[string]string{"selector": "urltest", "urltest": "selector"}
	for _, out := range tree.Items(outbounds) {
		name, typ := textAt(out, "tag"), textAt(out, "type")
		if other[typ] == "" {
			continue
		}
		l.members(name, out, "outbounds")
		for _, key := range settingsOf[other[typ]] {
			if i := tree.Index(out, key); i >= 0 {
				out.Content = slices.Delete(out.Content, i, i+2)
				s.ofGroup(name, Lost, "「"+key+"」对 "+typ+" 类型的策略组不起作用，已忽略", singboxID)
			}
		}
		if typ == "urltest" {
			s.idle(name, out)
		}
	}
}

// idle sees to it that a group does not go idle before it tests its members
// again. sing-box would not start.
func (s *singbox) idle(name string, out *yaml.Node) {
	between, idle := tree.Lookup(out, "interval"), tree.Lookup(out, "idle_timeout")
	least := 30 * time.Minute
	if idle != nil {
		least = durationOf(idle.Value)
	}
	if between == nil || least < 0 || durationOf(between.Value) <= least {
		return
	}
	if set(out, "idle_timeout", between.Value); idle == nil {
		return
	}
	path := []any{singboxID}
	for _, g := range s.plan.Groups {
		if g.Name == name && mentions(g.Section(singboxID), "idle_timeout") {
			path = []any{"proxy-groups", g.Index, singboxID, "idle_timeout"}
		}
	}
	s.ofGroup(name, Changed, "闲置超时不能小于测速间隔，已改为与测速间隔相同", path...)
}

// finders finds names that nobody is told to look up: several servers have to
// be told apart, and a server given by a name does not find itself.
func (l *lacks) finders(root *yaml.Node, outbounds []*yaml.Node) {
	servers := tree.Items(tree.Lookup(tree.Lookup(root, "dns"), "servers"))
	lost := func(entry *yaml.Node) bool {
		host := textAt(entry, "server")
		return tree.Lookup(entry, "domain_resolver") == nil && tree.Lookup(entry, "detour") == nil && host != "" && !isAddress(host)
	}
	if tree.Lookup(tree.Lookup(root, "route"), "default_domain_resolver") == nil && len(servers) > 1 && slices.ContainsFunc(outbounds, func(out *yaml.Node) bool {
		return lost(out) || textAt(out, "type") == "direct" && tree.Lookup(out, "domain_resolver") == nil && tree.Lookup(out, "detour") == nil
	}) {
		l.flaw("route 缺少 default_domain_resolver，无法确定由哪个服务器解析域名")
	}
	for i, server := range servers {
		if lost(server) {
			l.flaw(place(root, []any{"dns", "servers", i}) + " 的地址是域名，却没有用 domain_resolver 指定由哪个 DNS 服务器解析它")
		}
	}
}

// references goes through a finished config for the names in it.
type references struct {
	*lacks
	root                   *yaml.Node
	sets, servers, clients map[string]bool
	// bare are the direct outbounds without any setting of their own. Going
	// through one is the same as going without, and sing-box takes it for a
	// mistake.
	bare map[string]bool
}

func (r *references) need(what string, has map[string]bool, names *yaml.Node, path []any) {
	for _, name := range tree.Items(names) {
		if name.Kind == yaml.ScalarNode && !has[name.Value] {
			r.add(what, name.Value, place(r.root, path))
		}
	}
}

func (r *references) look(n *yaml.Node, path []any) {
	if n.Kind == yaml.SequenceNode {
		for i, item := range n.Content {
			r.look(item, append(slices.Clip(path), i))
		}
	}
	if n.Kind != yaml.MappingNode {
		return
	}
	ruled := len(path) > 1 && path[1] == "rules"
	for key, value := range tree.Pairs(n) {
		at := append(slices.Clip(path), key.Value)
		switch key.Value {
		case "rule_set", "route_address_set", "route_exclude_address_set":
			r.need("规则集", r.sets, value, at)
		case "domain_resolver", "default_domain_resolver":
			if by := tree.Index(value, "server"); by >= 0 {
				value = value.Content[by+1]
			}
			r.need("DNS 服务器", r.servers, value, at)
		case "server":
			// Elsewhere, that is the address of one.
			if ruled {
				r.need("DNS 服务器", r.servers, value, at)
			}
		case "final":
			if len(path) == 1 && path[0] == "dns" {
				r.need("DNS 服务器", r.servers, value, at)
			}
		case "http_client", "default_http_client":
			r.need("HTTP 客户端", r.clients, value, at)
		case "detour":
			// That of an inbound is another one, and there is none at the top.
			if len(path) > 0 && path[0] != "inbounds" && r.bare[value.Value] {
				r.flaw(place(r.root, at) + " 指向了直连的出口「" + value.Value + "」。不写 detour 就是直连，请删除它")
			}
		}
		r.look(value, at)
	}
}

// forget takes out what finds outbounds through a DNS server of Mio's that the
// section has taken away. sing-box refuses to start with it, and also without
// one for all of them when there are several servers.
func (s *singbox) forget(root *yaml.Node) {
	left := map[string]bool{}
	servers := tree.Lookup(tree.Lookup(root, "dns"), "servers")
	for _, server := range tree.Items(servers) {
		if tag := tree.Lookup(server, "tag"); tag != nil {
			left[tag.Value] = true
		}
	}
	drop := func(m *yaml.Node, key string) bool {
		server := tree.Lookup(m, key)
		if by := tree.Lookup(server, "server"); by != nil {
			server = by
		}
		if server == nil || !s.serverTags.Has(server.Value) || left[server.Value] {
			return false
		}
		i := tree.Index(m, key)
		m.Content = slices.Delete(m.Content, i, i+2)
		return true
	}
	if route := tree.Lookup(root, "route"); drop(route, "default_domain_resolver") && len(tree.Items(servers)) > 1 {
		put(route, "default_domain_resolver", standIn(tree.Lookup(root, "dns")))
	}
	for _, list := range []*yaml.Node{tree.Lookup(root, "outbounds"), tree.Lookup(root, "endpoints"), servers} {
		for _, entry := range tree.Items(list) {
			drop(entry, "domain_resolver")
		}
	}
}

// standIn is the server out of a section's own to find outbounds with: the one
// for any name, or else the first, as long as it needs none of them itself.
func standIn(dns *yaml.Node) string {
	var tags []string
	for _, server := range tree.Items(tree.Lookup(dns, "servers")) {
		if tag, typ := tree.Lookup(server, "tag"), tree.Lookup(server, "type"); tag != nil && typ != nil && tree.Lookup(server, "detour") == nil &&
			typ.Value != "fakeip" && typ.Value != "hosts" {
			tags = append(tags, tag.Value)
		}
	}
	switch final := tree.Lookup(dns, "final"); {
	case final != nil && (len(tags) == 0 || slices.Contains(tags, final.Value)):
		return final.Value
	case len(tags) > 0:
		return tags[0]
	}
	return ""
}
