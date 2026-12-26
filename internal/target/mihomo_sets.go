package target

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The rule sets of Mihomo are of a kind. It finds a name in a set of names
// at once, however long that is, and so an address in a set of addresses.
// Rules of any other kind, or of several, it goes through one by one.
//
// A profile does not say what its sets are made of, and nobody has to know.
// Each becomes a set of the kind its rules fit, and a long one with rules of
// several kinds a set for each kind. Whatever refers to it then refers to all
// of these, or to the ones a setting takes: Mihomo refuses the whole file for
// a set of the wrong kind.

// The kinds of sets.
const (
	ofNames     = "domain"
	ofAddresses = "ipcidr"
	ofRules     = "classical"
)

const ruleProviders = "rule-providers"

// fewRules is how long a set may be to stay in one piece whatever is in it.
var fewRules = 1000

// mihomoSet is what becomes of a rule set of the profile.
type mihomoSet struct {
	*profile.PlannedSet
	parts []part
	// addresses is the name of the part that has all of the addresses.
	addresses string
}

// part is a set of Mihomo.
type part struct {
	name, kind string
	// known says that no address has to be looked up for the part. That is
	// said wherever a set of addresses is used, other kinds have rules that
	// say so.
	known bool
}

// mihomoSets writes rule sets into a file.
type mihomoSets struct {
	notes
	root *yaml.Node
	sets map[string]*mihomoSet
	// used are the names of sets.
	used node.Names
	// lacks are the names of what the file does not have, and here is where
	// the one at hand is.
	lacks lacks
	here  string
}

func newMihomoSets(t *Target, p *profile.Plan, root, section *yaml.Node) *mihomoSets {
	m := &mihomoSets{notes: notes{target: t}, root: root, sets: map[string]*mihomoSet{}, used: node.Names{}}
	// Those the section has something to say about stay in one piece.
	whole := map[string]bool{}
	for own := range signed(section, ruleProviders) {
		for key := range tree.Pairs(own) {
			name, _ := operator(key.Value)
			whole[name] = true
			m.used.Take(name)
		}
	}
	for _, set := range p.Sets {
		m.used.Take(set.Name)
	}
	for i := range p.Sets {
		m.add(&p.Sets[i], whole[p.Sets[i].Name])
	}
	return m
}

// add writes a set in as many parts as suit it.
func (m *mihomoSets) add(set *profile.PlannedSet, whole bool) {
	known := !slices.ContainsFunc(set.Rules, func(r rule.Rule) bool { return r.Type == rule.IPCIDR && !r.NoResolve })
	lists := map[string][]string{}
	for _, r := range set.Rules {
		kind, entry := fitting(plainly(r), known)
		lists[kind] = append(lists[kind], entry)
	}
	if len(lists) != 1 && (whole || len(set.Rules) < fewRules) {
		all := make([]string, len(set.Rules))
		for i, r := range set.Rules {
			all[i] = plainly(r).String()
		}
		lists = map[string][]string{ofRules: all}
	}
	out := &mihomoSet{PlannedSet: set}
	m.sets[set.Name] = out
	name := set.Name
	if len(lists) > 1 {
		// Rules name the parts inside of parentheses, which have to match.
		name = strings.NewReplacer("(", "（", ")", "）").Replace(name)
	}
	for _, kind := range []string{ofNames, ofRules, ofAddresses} {
		entries, ok := lists[kind]
		if !ok {
			continue
		}
		own := set.Name
		if len(out.parts) > 0 {
			own = m.used.Own(name + suffixes[kind])
		} else if name != own {
			own = m.used.Own(name)
		}
		m.write(own, kind, entries)
		out.parts = append(out.parts, part{own, kind, known && kind == ofAddresses})
		if kind == ofAddresses && len(entries) == len(addressesOf(set)) {
			out.addresses = own
		}
	}
}

// suffixes tell the parts of a set apart, the first of which keeps the name.
var suffixes = map[string]string{ofRules: " · 其他", ofAddresses: " · IP"}

// fitting is a rule as an entry of the kind of set it fits best. A set of
// addresses can only have those that are known, or none of them.
func fitting(r rule.Rule, known bool) (kind, entry string) {
	switch r.Type {
	case rule.Domain, rule.DomainPattern:
		return ofNames, r.Value
	case rule.DomainSuffix:
		return ofNames, "+." + r.Value
	case rule.DomainWildcard:
		if parent := r.Below(); parent != "" {
			return ofNames, "." + parent
		}
	case rule.IPCIDR:
		if r.NoResolve == known {
			return ofAddresses, r.Value
		}
	}
	return ofRules, r.String()
}

// plainly writes a condition the way Mihomo always understands. GEOIP,!cn is
// one it only knows with geoip.dat, which it does not use by default: no
// address is in a category of that name then. And lan is in no database.
func plainly(r rule.Rule) rule.Rule {
	if len(r.Rules) > 0 {
		r.Rules = slices.Clone(r.Rules)
		for i, child := range r.Rules {
			r.Rules[i] = plainly(child)
		}
		return r
	}
	code, outside := geo.Code(r.Value)
	if !outside || r.Type != "GEOIP" && r.Type != "SRC-GEOIP" {
		return r
	}
	r.Value = code
	not := rule.Rule{Type: rule.Not, Rules: []rule.Rule{r}}
	if r.Type != "GEOIP" {
		return not
	}
	// What has no address is not outside of a category either.
	addresses := func(all string) rule.Rule { return rule.Rule{Type: rule.IPCIDR, Value: all, NoResolve: r.NoResolve} }
	known := rule.Rule{Type: rule.Or, Rules: []rule.Rule{addresses("0.0.0.0/0"), addresses("::/0")}}
	return rule.Rule{Type: rule.And, Rules: []rule.Rule{known, not}}
}

func addressesOf(set *profile.PlannedSet) []string {
	var out []string
	for _, r := range set.Rules {
		if r.Type == rule.IPCIDR {
			out = append(out, r.Value)
		}
	}
	return out
}

func (m *mihomoSets) write(name, kind string, entries []string) {
	providers := tree.Lookup(m.root, ruleProviders)
	if providers == nil {
		providers = obj()
		m.root.Content = append(m.root.Content, tree.Text(ruleProviders), providers)
	}
	put(providers, name, obj("type", "inline", "behavior", kind, "payload", entries))
}

// refer makes what refers to sets refer to their parts, wherever Mihomo has
// settings for that.
func (m *mihomoSets) refer() {
	sub := tree.Lookup(m.root, "sub-rules")
	lines := func(text string) []string {
		if typ, _, list, _ := rule.Split(text, true); typ == "SUB-RULE" && tree.Lookup(sub, list) == nil {
			m.lacks.add("子规则", list, m.here)
		}
		return []string{rule.Rewrite(text, true, m.condition)}
	}
	m.change(tree.Lookup(m.root, "rules"), "", lines, "rules")
	if sub != nil {
		for i := 0; i+1 < len(sub.Content); i += 2 {
			m.change(sub.Content[i+1], "", lines, "sub-rules", sub.Content[i].Value)
		}
	}
	names := func(text string) []string { return m.named(text, (*mihomoSet).forNames) }
	addresses := func(text string) []string { return m.named(text, m.forAddresses) }
	dns, sniffer := tree.Lookup(m.root, "dns"), tree.Lookup(m.root, "sniffer")
	for _, key := range []string{"nameserver-policy", "proxy-server-nameserver-policy"} {
		m.change(tree.Lookup(dns, key), "域名", names, "dns", key)
	}
	filter := names
	if mode := tree.Lookup(dns, "fake-ip-filter-mode"); mode != nil && strings.EqualFold(mode.Value, "rule") {
		filter = m.line
	}
	m.change(tree.Lookup(dns, "fake-ip-filter"), "域名", filter, "dns", "fake-ip-filter")
	for _, key := range []string{"force-domain", "skip-domain"} {
		m.change(tree.Lookup(sniffer, key), "域名", names, mihomoID, "sniffer", key)
	}
	for _, key := range []string{"skip-src-address", "skip-dst-address"} {
		m.change(tree.Lookup(sniffer, key), "IP 段", addresses, mihomoID, "sniffer", key)
	}
	m.routes(tree.Lookup(m.root, "tun"), "tun")
	if listeners := tree.Lookup(m.root, "listeners"); listeners != nil {
		for _, listener := range listeners.Content {
			m.routes(listener, "listeners")
		}
	}
}

// routes does so for a virtual network card, whose settings hold the names
// of sets and nothing else.
func (m *mihomoSets) routes(card *yaml.Node, place string) {
	for _, key := range []string{"route-address-set", "route-exclude-address-set"} {
		m.change(tree.Lookup(card, key), "IP 段", func(name string) []string {
			if set := m.sets[name]; set != nil {
				return m.there(m.forAddresses(set))
			}
			return m.there([]string{name})
		}, mihomoID, place, key)
	}
}

// change puts what is made of each text of a list, or of each key of a
// mapping, in its place. What refers to nothing goes, what being the thing
// that is missing.
func (m *mihomoSets) change(n *yaml.Node, what string, to func(string) []string, path ...any) {
	if n == nil || n.Kind == yaml.ScalarNode {
		return
	}
	step := 1
	if n.Kind == yaml.MappingNode {
		step = 2
	}
	where := place(m.root, path)
	out := make([]*yaml.Node, 0, len(n.Content))
	// Of two keys that come to the same, the first one counts.
	keys := map[string]bool{}
	for i := 0; i+step <= len(n.Content); i += step {
		item, rest := n.Content[i], n.Content[i+1:i+step]
		if item.Kind != yaml.ScalarNode {
			out = append(append(out, item), rest...)
			continue
		}
		if m.here = where; step == 1 {
			m.here = fmt.Sprintf("%s[%d]", where, i)
		}
		texts := to(item.Value)
		if len(texts) == 0 {
			m.lost(fmt.Sprintf("%v 中的「%s」没有%s，已去掉", path[len(path)-1], item.Value, profile.Spaced(what)), path...)
		}
		for _, text := range texts {
			if keys[text] {
				continue
			}
			keys[text] = step == 2
			own := item
			if text != item.Value {
				// The plan may have the node as well.
				own = tree.Text(text)
			}
			out = append(append(out, own), rest...)
		}
	}
	n.Content = out
}

// condition is one of a rule, for all parts of the set it names.
func (m *mihomoSets) condition(typ, value string, options []string) (string, string, []string) {
	if typ != "RULE-SET" {
		if r, err := rule.Condition(typ, value, options); err == nil {
			if own := plainly(r); own.Type != r.Type {
				typ, value, _ = strings.Cut(own.String(), ",")
				return typ, value, nil
			}
		}
		return typ, value, options
	}
	set := m.sets[value]
	if set == nil {
		m.there([]string{value})
		return typ, value, options
	}
	conditions := make([]string, len(set.parts))
	for i, p := range set.parts {
		own := options
		m.there([]string{p.name})
		if p.known && !slices.Contains(options, "no-resolve") && !slices.Contains(options, "src") {
			own = append(slices.Clone(options), "no-resolve")
		}
		if len(set.parts) == 1 {
			return typ, p.name, own
		}
		conditions[i] = strings.Join(append([]string{typ, p.name}, own...), ",")
	}
	return rule.Or, "((" + strings.Join(conditions, "),(") + "))", nil
}

// line is a rule on names, a line for each part of the set it names: where
// it stands, rules cannot be put together.
func (m *mihomoSets) line(text string) []string {
	typ, value, to, _ := rule.Split(text, true)
	if typ != "RULE-SET" {
		return []string{text}
	}
	set := m.sets[value]
	if set == nil {
		m.there([]string{value})
		return []string{text}
	}
	out := m.there(set.forNames())
	for i, name := range out {
		out[i] = strings.Join([]string{typ, name, to}, ",")
	}
	return out
}

// named puts the parts of sets that have something for a setting in the
// place of the sets in "rule-set:a,b".
func (m *mihomoSets) named(text string, parts func(*mihomoSet) []string) []string {
	kind, names, _ := strings.Cut(text, ":")
	if !strings.EqualFold(kind, "rule-set") {
		return []string{text}
	}
	var out []string
	for name := range strings.SplitSeq(names, ",") {
		if set := m.sets[name]; set != nil {
			out = append(out, parts(set)...)
		} else {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []string{kind + ":" + strings.Join(m.there(out), ",")}
}

// there looks for sets that something is about to name, and returns them.
func (m *mihomoSets) there(names []string) []string {
	for _, name := range names {
		if tree.Lookup(tree.Lookup(m.root, ruleProviders), name) == nil {
			m.lacks.add("规则集", name, m.here)
		}
	}
	return names
}

// whole finds what the finished file names and does not have.
func (m *mihomoSets) whole() error {
	proxies, groups := tree.Lookup(m.root, "proxies"), tree.Lookup(m.root, "proxy-groups")
	if err := m.lacks.outbounds(&m.notes, m.root, []*yaml.Node{proxies, groups}, "name", groups, "proxies", "dialer-proxy"); err != nil {
		return err
	}
	for i, group := range tree.Items(groups) {
		m.lacks.members(textAt(group, "name"), group, "proxies", "use", "include-all", "include-all-proxies", "include-all-providers")
		if instead := textAt(group, "empty-fallback"); named(groups, "name", instead) >= 0 {
			m.lacks.flaw("策略组「" + textAt(group, "name") + "」的 empty-fallback 是另一个策略组「" + instead + "」")
		}
		if all := textAt(group, "include-all") + textAt(group, "include-all-providers"); strings.Contains(all, "true") {
			continue // It uses all there are, whatever it names.
		}
		for _, provider := range tree.Items(tree.Lookup(group, "use")) {
			if tree.Lookup(tree.Lookup(m.root, "proxy-providers"), provider.Value) == nil {
				m.lacks.add("代理集合", provider.Value, place(m.root, []any{"proxy-groups", i, "use"}))
			}
		}
	}
	m.lacks.twice(m.target.shape, m.root)
	// These need a server that is asked for the nodes first.
	if dns := tree.Lookup(m.root, "dns"); len(tree.Items(tree.Lookup(dns, "proxy-server-nameserver"))) == 0 {
		if by := tree.Lookup(dns, "respect-rules"); by != nil && by.Value == "true" {
			m.lacks.flaw("dns 中的 respect-rules 缺少 proxy-server-nameserver")
		}
		if by := tree.Lookup(dns, "proxy-server-nameserver-policy"); by != nil && len(by.Content) > 0 {
			m.lacks.flaw("dns 中的 proxy-server-nameserver-policy 缺少 proxy-server-nameserver")
		}
	}
	return m.lacks.err(m.target)
}

// forNames are the parts a name may be in.
func (s *mihomoSet) forNames() []string {
	var out []string
	for _, p := range s.parts {
		if p.kind != ofAddresses && !s.OnlyAddresses() {
			out = append(out, p.name)
		}
	}
	return out
}

// forAddresses is the part that has the addresses, and nothing else. A set in
// one piece gets one for the settings that ask for it.
func (m *mihomoSets) forAddresses(s *mihomoSet) []string {
	if s.addresses == "" {
		list := addressesOf(s.PlannedSet)
		if len(list) == 0 {
			return nil
		}
		s.addresses = m.used.Own(s.Name + suffixes[ofAddresses])
		m.write(s.addresses, ofAddresses, list)
	}
	return []string{s.addresses}
}
