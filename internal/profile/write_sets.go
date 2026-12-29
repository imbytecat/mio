package profile

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/node"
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

// fewRules is how long a set may be to stay in one piece whatever is in it.
var fewRules = 1000

// setWriter writes the rule sets something in the file of a device refers to,
// in the order it does.
type setWriter struct {
	d *device
	// providers has what was written.
	providers *yaml.Node
	// sets are those of the profile by their names there, names are what the
	// file calls these, and used are all the names in the file.
	sets  map[string]*writtenSet
	names map[string]string
	used  node.Names
	// err is why one of them cannot be written.
	err error
}

// writtenSet is what becomes of a rule set of the profile.
type writtenSet struct {
	name  string
	rules []rule.Rule
	parts []setPart
	// addresses is the name of the part that has all of the addresses.
	addresses string
}

// setPart is a set of Mihomo.
type setPart struct {
	name, kind string
	// known says that no address has to be looked up for the part. That is
	// said wherever a set of addresses is used, other kinds have rules that
	// say so.
	known bool
}

func newSetWriter(d *device) *setWriter {
	w := &setWriter{d: d, providers: tree.NewMapping(), sets: map[string]*writtenSet{}, names: map[string]string{}, used: node.Names{}}
	for _, p := range d.RuleProviders {
		w.names[p.Key] = w.used.Own(inFile.Replace(p.Key))
	}
	return w
}

// inFile are the characters that mean something where sets are named, with
// others in their place: the condition of a rule is in parentheses, and a
// colon stands in front of the sets in DNS settings.
var inFile = strings.NewReplacer("(", "（", ")", "）", ":", "：")

// set writes a set in as many parts as suit it, when something refers to it
// for the first time. Nothing becomes of one the profile does not have.
func (w *setWriter) set(name string) *writtenSet {
	if s := w.sets[name]; s != nil {
		return s
	}
	out := &writtenSet{name: w.names[name]}
	w.sets[name] = out
	provider := w.d.RuleProvider(name)
	if provider == nil {
		return out
	}
	set, err := w.d.src.RuleSet(*provider)
	if err != nil {
		w.fail(fmt.Errorf("规则集“%s”%v", provider.Name, err))
		return out
	}
	out.rules = set.Rules
	known := !slices.ContainsFunc(set.Rules, func(r rule.Rule) bool { return r.Type == rule.IPCIDR && !r.NoResolve })
	lists := map[string][]string{}
	for _, r := range set.Rules {
		kind, entry := setEntry(plainly(r), known)
		lists[kind] = append(lists[kind], entry)
	}
	if len(lists) != 1 && len(set.Rules) < fewRules {
		all := make([]string, len(set.Rules))
		for i, r := range set.Rules {
			all[i] = plainly(r).String()
		}
		lists = map[string][]string{ofRules: all}
	}
	for _, kind := range []string{ofNames, ofRules, ofAddresses} {
		entries, ok := lists[kind]
		if !ok {
			continue
		}
		// The first part has the name of the set.
		own := out.name
		if len(out.parts) > 0 {
			own = w.partName(out, kind)
		}
		w.write(own, kind, entries)
		out.parts = append(out.parts, setPart{own, kind, known && kind == ofAddresses})
		if kind == ofAddresses && len(entries) == len(out.prefixes()) {
			out.addresses = own
		}
	}
	return out
}

// fail keeps the first reason why there is no file.
func (w *setWriter) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// partName is a name for one more part of a set.
func (w *setWriter) partName(s *writtenSet, kind string) string {
	if kind == ofAddresses {
		return w.used.Own(s.name + "-ip")
	}
	return w.used.Own(s.name + "-other")
}

// setEntry is a rule as an entry of the kind of set it fits best. A set of
// addresses can only have those that are known, or none of them.
func setEntry(r rule.Rule, known bool) (kind, entry string) {
	switch r.Type {
	case rule.Domain, rule.DomainPattern:
		return ofNames, r.Value
	case rule.DomainSuffix:
		return ofNames, "+." + r.Value
	case rule.DomainWildcard:
		// The wildcard is any text, dots included.
		if parent, ok := strings.CutPrefix(r.Value, "*."); ok && rule.IsDomain(parent) {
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

// write adds a set to the file.
func (w *setWriter) write(name, kind string, entries []string) {
	provider := tree.NewMapping()
	tree.Set(provider, "type", tree.Text("inline"))
	tree.Set(provider, "behavior", tree.Text(kind))
	tree.Set(provider, "payload", tree.Texts(entries))
	tree.Set(w.providers, name, provider)
}

// lines writes rules, with the sets of the file in the place of those of the
// profile.
func (w *setWriter) lines(rules []Rule) *yaml.Node {
	lines := make([]string, len(rules))
	for i, r := range rules {
		lines[i] = rule.Rewrite(rule.InASCII(r.Raw, true), true, w.condition)
	}
	return tree.Texts(lines)
}

// condition is one of a rule, for all parts of the set it names.
func (w *setWriter) condition(typ, value string, options []string) (string, string, []string) {
	if typ != "RULE-SET" {
		if r, err := rule.Condition(typ, value, options); err == nil {
			if own := plainly(r); own.Type != r.Type {
				typ, value, _ = strings.Cut(own.String(), ",")
				return typ, value, nil
			}
		}
		return typ, value, options
	}
	set := w.set(value)
	if len(set.parts) == 0 {
		w.fail(fmt.Errorf("规则集“%s”不存在", value))
	}
	conditions := make([]string, len(set.parts))
	for i, p := range set.parts {
		own := options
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

// refer is the text of a setting the way Mihomo has it, with the sets of the
// file in the place of those of the profile.
func (w *setWriter) refer(is *syntax, text string) []string {
	switch {
	case is == serverText || is == bootstrapText:
		return []string{onInterface(text)}
	case is.sets == nil:
		return []string{text}
	case is.addresses:
		return is.sets(text, w.forAddresses)
	}
	return is.sets(text, w.forNames)
}

// forNames are the parts of a set a name may be in.
func (w *setWriter) forNames(name string) []string {
	var out []string
	if s := w.set(name); slices.ContainsFunc(s.rules, func(r rule.Rule) bool { return r.Type != rule.IPCIDR }) {
		for _, p := range s.parts {
			if p.kind != ofAddresses {
				out = append(out, p.name)
			}
		}
	}
	return out
}

// forAddresses is the part of a set that has the addresses, and nothing else.
// One in one piece gets it for the settings that ask for it.
func (w *setWriter) forAddresses(name string) []string {
	s := w.set(name)
	if s.addresses == "" {
		list := s.prefixes()
		if len(list) == 0 {
			return nil
		}
		s.addresses = w.partName(s, ofAddresses)
		w.write(s.addresses, ofAddresses, list)
	}
	return []string{s.addresses}
}

// prefixes are the addresses in a set.
func (s *writtenSet) prefixes() []string {
	var out []string
	for _, r := range s.rules {
		if r.Type == rule.IPCIDR {
			out = append(out, r.Value)
		}
	}
	return out
}
