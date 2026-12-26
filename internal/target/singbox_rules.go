package target

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
)

// Conditions as sing-box writes them, for its route rules, DNS rules and
// rule sets alike.

// clause is a condition: fields that all have to match, or other clauses
// put together.
type clause struct {
	fields []field
	mode   string // "and" or "or"
	rules  []clause
	invert bool
	// sees says what of a connection the condition looks at.
	sees sight
}

// field is a key of a rule and the values it takes, any of which will do.
// One without values is a switch.
type field struct {
	key     string
	texts   []string
	numbers []int
}

// sight is what a condition looks at.
type sight int

const (
	seesName    sight = 1 << iota // the name asked for
	seesAddress                   // the address of the other side
	seesOther                     // anything else, which DNS queries do not have
)

func has(sees sight, key string, texts ...string) clause {
	return clause{fields: []field{{key: key, texts: texts}}, sees: sees}
}

// sourceSet is a rule set whose addresses are compared with the source.
const sourceSet = "rule_set_ip_cidr_match_source"

// subject is what a field is about. In one rule, fields about the same thing
// are alternatives, and fields about different things all have to match.
func (f field) subject() string {
	switch f.key {
	case "domain", "domain_suffix", "domain_keyword", "domain_regex", "ip_cidr", "ip_is_private", "ip_accept_any":
		return "destination"
	case "source_ip_cidr", "source_ip_is_private":
		return "source"
	case "port", "port_range":
		return "port"
	case "source_port", "source_port_range":
		return "source port"
	}
	return f.key
}

// pooled are the subjects sing-box also looks up in the rule sets of a rule,
// as if their rules were a part of it.
var pooled = []string{"destination", "source", "port", "source port"}

// subject is what all of a clause is about; "" when it is about several
// things, or not a plain rule.
func (c clause) subject() string {
	if c.mode != "" || c.invert || len(c.fields) == 0 {
		return ""
	}
	subject := c.fields[0].subject()
	for _, f := range c.fields[1:] {
		if f.subject() != subject {
			return ""
		}
	}
	return subject
}

// add makes a clause match what another one about the same thing does.
func (c *clause) add(other clause) {
	c.sees |= other.sees
	for _, f := range other.fields {
		i := slices.IndexFunc(c.fields, func(own field) bool { return own.key == f.key })
		if i < 0 {
			c.fields = append(c.fields, f)
			continue
		}
		c.fields[i].texts = append(c.fields[i].texts, f.texts...)
		c.fields[i].numbers = append(c.fields[i].numbers, f.numbers...)
	}
}

// gather puts alternatives about the same thing together, which leaves as
// few rules as can say the same.
func gather(list []clause) []clause {
	var out []clause
	at := map[string]int{}
	for _, c := range list {
		subject := c.subject()
		if i, ok := at[subject]; ok && subject != "" {
			out[i].add(c)
			continue
		}
		at[subject] = len(out)
		own := c
		own.fields = nil
		for _, f := range c.fields {
			own.fields = append(own.fields, field{f.key, slices.Clone(f.texts), slices.Clone(f.numbers)})
		}
		out = append(out, own)
	}
	for _, c := range out {
		for i := range c.fields {
			c.fields[i].texts, c.fields[i].numbers = distinct(c.fields[i].texts), distinct(c.fields[i].numbers)
		}
	}
	return out
}

// distinct drops what is in a list already. It uses the list up.
func distinct[T comparable](list []T) []T {
	seen := make(map[T]bool, len(list))
	return slices.DeleteFunc(list, func(v T) bool {
		again := seen[v]
		seen[v] = true
		return again
	})
}

// empty conditions match everything.
func (c clause) empty() bool { return c.mode == "" && len(c.fields) == 0 }

// opened takes clauses that are put together in a way apart, for a list that
// is put together in the same way.
func opened(list []clause, mode string) []clause {
	var out []clause
	for _, c := range list {
		if c.mode == mode && !c.invert {
			out = append(out, opened(c.rules, mode)...)
		} else {
			out = append(out, c)
		}
	}
	return out
}

// anyOf matches when one of the clauses does.
func anyOf(list ...clause) clause {
	list = gather(opened(list, "or"))
	if len(list) == 1 {
		return list[0]
	}
	out := clause{mode: "or", rules: list}
	for _, c := range list {
		out.sees |= c.sees
	}
	return out
}

// allOf matches when all of the clauses do.
func allOf(list ...clause) clause {
	var plain clause
	var out []clause
	var subjects []string
	for _, c := range opened(list, "and") {
		if c.empty() {
			continue
		}
		if c.mode == "" && !c.invert {
			var own []string
			for _, f := range c.fields {
				own = append(own, f.subject())
			}
			if apart(append(slices.Clone(subjects), slices.Compact(own)...)) {
				plain.fields = append(plain.fields, c.fields...)
				plain.sees |= c.sees
				subjects = append(subjects, slices.Compact(own)...)
				continue
			}
		}
		out = append(out, c)
	}
	if len(plain.fields) > 0 {
		out = append([]clause{plain}, out...)
	}
	switch len(out) {
	case 0:
		return clause{}
	case 1:
		return out[0]
	}
	all := clause{mode: "and", rules: out}
	for _, c := range out {
		all.sees |= c.sees
	}
	return all
}

// apart reports whether subjects can be conditions of one rule: each only
// once, and rule sets away from what sing-box would look up in them.
func apart(subjects []string) bool {
	sets, pool := false, false
	for i, s := range subjects {
		if slices.Contains(subjects[:i], s) {
			return false
		}
		sets = sets || s == "rule_set" || s == sourceSet
		pool = pool || slices.Contains(pooled, s)
	}
	return !sets || !pool && !(slices.Contains(subjects, "rule_set") && slices.Contains(subjects, sourceSet))
}

func not(c clause) clause {
	c.invert = !c.invert
	return c
}

// wide matches whatever a condition matches with the address of a name, or
// only without: that the address is not among some is true of none. An empty
// one matches everything.
func (c clause) wide() clause {
	if c.sees&seesAddress == 0 || c.mode == "" && !c.invert {
		return c
	}
	if c.invert {
		return clause{}
	}
	rules := make([]clause, len(c.rules))
	for i, r := range c.rules {
		rules[i] = r.wide()
	}
	if c.mode == "and" {
		return allOf(rules...)
	}
	if slices.ContainsFunc(rules, clause.empty) {
		return clause{}
	}
	return anyOf(rules...)
}

// response makes the parts of a condition that look at addresses look at
// those of the DNS answer with a tag. That without one is the last answer
// asked for without.
func (c clause) response(tag string) clause {
	if c.mode != "" {
		rules := make([]clause, len(c.rules))
		for i, r := range c.rules {
			rules[i] = r.response(tag)
		}
		c.rules = rules
		return c
	}
	if c.sees&seesAddress != 0 {
		answer := field{key: matchResponse}
		if tag != "" {
			answer.texts = []string{tag}
		}
		c.fields = append(slices.Clone(c.fields), answer)
	}
	return c
}

// found matches when there is an answer with an address.
func found(tag string) clause { return has(seesAddress, "ip_accept_any").response(tag) }

// says matches when an answer has a code: NOERROR for a name that is there,
// if only with other addresses, NXDOMAIN for one that is not, others when a
// server failed.
func says(rcode, tag string) clause { return has(seesAddress, responseCode, rcode).response(tag) }

// Fields that take one value.
const (
	matchResponse = "match_response"
	responseCode  = "response_rcode"
)

// covers reports whether a condition can only match what the other ones,
// which are alternatives, match as well, as far as that is plain to see.
func covers(list []clause, c clause) bool {
	if c.mode == "or" && !c.invert {
		return !slices.ContainsFunc(c.rules, func(r clause) bool { return !covers(list, r) })
	}
	if c.subject() == "" {
		return false
	}
	for _, f := range c.fields {
		for _, text := range f.texts {
			if !slices.ContainsFunc(list, func(own clause) bool {
				return own.subject() != "" && slices.ContainsFunc(own.fields, func(o field) bool {
					return o.key == f.key && slices.Contains(o.texts, text)
				})
			}) {
				return false
			}
		}
	}
	return true
}

// bound reports whether a condition can only be a part of the route, not of
// a rule set.
func (c clause) bound() bool {
	return slices.ContainsFunc(c.rules, clause.bound) || slices.ContainsFunc(c.fields, func(f field) bool {
		switch f.key {
		case "rule_set", sourceSet, "ip_is_private", "source_ip_is_private", "auth_user", "user_id":
			return true
		}
		return false
	})
}

// node writes a condition as a rule, to which an action may be added.
func (c clause) node() *yaml.Node {
	if c.mode != "" {
		rules := make([]*yaml.Node, len(c.rules))
		for i, r := range c.rules {
			rules[i] = r.node()
		}
		return obj("type", "logical", "mode", c.mode, "rules", rules, "invert", when(c.invert, true))
	}
	out := obj()
	for _, f := range c.fields {
		switch {
		case f.key == sourceSet:
			put(out, "rule_set", f.texts)
			put(out, sourceSet, true)
		case (f.key == matchResponse || f.key == responseCode) && len(f.texts) > 0:
			put(out, f.key, f.texts[0])
		case len(f.texts) > 0:
			put(out, f.key, f.texts)
		case len(f.numbers) > 0:
			put(out, f.key, f.numbers)
		default:
			put(out, f.key, true)
		}
	}
	put(out, "invert", when(c.invert, true))
	return out
}

// clauses writes a condition for sing-box, as alternatives one of which has
// to match. Whole means that none may be missing, as in a condition that is
// about to be negated. The error is an errUnable when sing-box has no such
// condition.
func (s *singbox) clauses(r rule.Rule, whole bool) ([]clause, error) {
	one := func(c clause) ([]clause, error) { return []clause{c}, nil }
	value := r.Value
	switch r.Type {
	case rule.Domain:
		return one(has(seesName, "domain", value))
	case rule.DomainSuffix:
		return one(has(seesName, "domain_suffix", value))
	case rule.DomainKeyword:
		return one(has(seesName, "domain_keyword", value))
	case rule.DomainPattern, rule.DomainWildcard:
		if parent := r.Below(); parent != "" {
			return one(has(seesName, "domain_suffix", "."+parent))
		}
		return one(has(seesName, "domain_regex", r.Regex()))
	case rule.DomainRegex:
		pattern, err := nameRegex(value)
		return []clause{has(seesName, "domain_regex", pattern)}, err
	case rule.IPCIDR:
		return one(has(seesAddress, "ip_cidr", value))
	case rule.SrcIPCIDR:
		return one(has(seesOther, "source_ip_cidr", value))
	case "GEOSITE", "GEOIP", "SRC-GEOIP":
		c, err := s.geo(r.Type, value)
		return []clause{c}, err
	case "RULE-SET", rule.SrcRuleSet:
		return s.set(value, r.Type == rule.SrcRuleSet, whole)
	case rule.DstPort:
		return one(ports("port", value))
	case rule.SrcPort:
		return one(ports("source_port", value))
	case rule.Network:
		return one(has(seesOther, "network", value))
	case rule.ProcessName:
		names := []clause{has(seesOther, "process_name", value)}
		if packageName.MatchString(value) && !strings.HasSuffix(strings.ToLower(value), ".exe") {
			names = append(names, has(seesOther, "package_name", value))
		}
		return names, nil
	case rule.PackageName:
		return one(has(seesOther, "package_name", value))
	case "PROCESS-PATH":
		return one(has(seesOther, "process_path", value))
	case "PROCESS-PATH-REGEX":
		return []clause{has(seesOther, "process_path_regex", "(?i)"+value)}, goRegex(value)
	case "PROCESS-PATH-WILDCARD":
		return one(has(seesOther, "process_path_regex", "(?i)"+r.Regex()))
	case "UID":
		id, err := strconv.Atoi(value)
		if err != nil {
			return nil, unable("用户 ID 范围")
		}
		return one(clause{fields: []field{{key: "user_id", numbers: []int{id}}}, sees: seesOther})
	case "IN-USER":
		return one(has(seesOther, "auth_user", strings.Split(value, "/")...))
	case rule.Or:
		return anyKnown(&s.notes, r.Rules, whole, s.clauses)
	case rule.And:
		var all []clause
		for _, child := range r.Rules {
			list, err := s.clauses(child, whole)
			if err != nil {
				return nil, err
			}
			all = append(all, anyOf(list...))
		}
		return one(allOf(all...))
	case rule.Not:
		list, err := s.clauses(r.Rules[0], true)
		if err != nil {
			return nil, err
		}
		return one(not(anyOf(list...)))
	}
	return nil, unable("%s 规则", r.Type)
}

// anyKnown reads the alternatives of a condition, and notes those the client
// has no counterpart for. It fails when none may be missing, or none is
// left.
func anyKnown[C ~[]E, E any](n *notes, rules []rule.Rule, whole bool, read func(rule.Rule, bool) (C, error)) (C, error) {
	var out C
	var lost []string
	var first error
	for _, r := range rules {
		c, err := read(r, whole)
		switch e, missing := errors.AsType[errUnable](err); {
		case err == nil:
			out = append(out, c...)
		case whole || !missing:
			return nil, err
		default:
			first = cmp.Or(first, err)
			lost = append(lost, e.in(n.target.ID)+"，已去掉 OR 规则里的这个条件："+r.String())
		}
	}
	if len(out) == 0 {
		return nil, first
	}
	for _, message := range lost {
		n.lost(message)
	}
	return out, nil
}

// packageName looks like the name of an Android app, which Mihomo matches
// as the name of a process.
var packageName = regexp.MustCompile(`^[A-Za-z]\w*(\.[A-Za-z]\w*)+$`)

// goRegex fails for what only Mihomo reads, such as lookarounds: the other
// clients are written in plain Go.
func goRegex(value string) error {
	if _, err := regexp.Compile(value); err != nil {
		return unable("使用环视等语法的正则表达式")
	}
	return nil
}

// nameRegex is a pattern for names, which the clients compare in lower case.
func nameRegex(value string) (string, error) {
	if value != strings.ToLower(value) {
		value = "(?i)" + value
	}
	return value, goRegex(value)
}

// ports reads "80/443/8000-9000".
func ports(key, value string) clause {
	list, _ := rule.Ranges(value)
	single, ranges := field{key: key}, field{key: key + "_range"}
	for _, r := range list {
		if r.From == r.To {
			single.numbers = append(single.numbers, int(r.From))
		} else {
			ranges.texts = append(ranges.texts, fmt.Sprintf("%d:%d", r.From, r.To))
		}
	}
	c := clause{sees: seesOther}
	if len(single.numbers) > 0 {
		c.fields = append(c.fields, single)
	}
	if len(ranges.texts) > 0 {
		c.fields = append(c.fields, ranges)
	}
	return c
}

// geo is a condition on a category of the Geo databases.
func (s *singbox) geo(kind, value string) (clause, error) {
	code, outside := geo.Code(value)
	base, source := strings.CutPrefix(kind, "SRC-")
	var c clause
	// What sing-box calls private is what Mihomo calls lan.
	switch lan := base == "GEOIP" && code == "lan"; {
	case lan && source:
		c = has(seesOther, "source_ip_is_private")
	case lan:
		c = has(seesAddress, "ip_is_private")
	default:
		tag, err := s.category(base, code)
		switch {
		case err != nil:
			return clause{}, err
		case base == "GEOSITE":
			c = has(seesName, "rule_set", tag)
		case source:
			c = has(seesOther, sourceSet, tag)
		default:
			c = has(seesAddress, "rule_set", tag)
		}
	}
	if !outside {
		return c, nil
	}
	// What has no name, or no address, is not outside of a category of them
	// either.
	known := clause{}
	switch c.sees {
	case seesName:
		known = has(seesName, "domain_regex", ".")
	case seesAddress:
		known = has(seesAddress, "ip_cidr", "0.0.0.0/0", "::/0")
	}
	return allOf(known, not(c)), nil
}

// category gives the tag of a category, which sing-box gets from Mio as a
// rule set of its own: written out, one can be as long as the rest of the
// file many times over. Those that take no database are short.
func (s *singbox) category(base, code string) (string, error) {
	file := strings.ToLower(base) + "-" + code
	if tag := s.geoSets[file]; tag != "" {
		return tag, nil
	}
	rules, err := s.plan.GeoRules(base, code)
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return "", lacking("GEO 数据库里没有 %s 分类「%s」", base, code)
	}
	if base == "GEOIP" && geo.Local(code) != nil {
		var ranges []clause
		for _, r := range rules {
			ranges = append(ranges, has(seesAddress, "ip_cidr", r.Value))
		}
		s.geoSets[file] = s.inlined(file, ranges)
		return s.geoSets[file], nil
	}
	tag := s.setTags.Own(file)
	s.geoSets[file] = tag
	s.remote = append(s.remote, obj("type", "remote", "tag", tag, "format", "binary", "url", s.plan.GeoFile(file+binarySet)))
	return tag, nil
}

// side is a rule set as compared with one side of a connection.
type side struct {
	name   string
	source bool
}

func (s side) other() side { return side{s.name, !s.source} }

func (s side) rules(set *profile.PlannedSet) []rule.Rule {
	if !s.source {
		return set.Rules
	}
	out := make([]rule.Rule, len(set.Rules))
	for i, r := range set.Rules {
		out[i] = r.Mirrored()
	}
	return out
}

// ruleSet is a rule set of the profile as sing-box has it.
type ruleSet struct {
	// parts refer to the sets it is in: DNS rules can only use what looks at
	// names, what looks at addresses, and the rest apart.
	parts []clause
	// bound are the conditions that are in none of them.
	bound []clause
	// partial sets lack rules sing-box has no counterpart for.
	partial bool
}

// set refers to a rule set of the profile, which goes into the file the
// first time.
func (s *singbox) set(name string, source, whole bool) ([]clause, error) {
	made, err := s.written(side{name, false})
	if err != nil {
		return nil, err
	}
	onlyAddresses := len(made.parts) == 1 && made.parts[0].sees == seesAddress && len(made.bound) == 0
	if source && !onlyAddresses {
		if made, err = s.written(side{name, true}); err != nil {
			return nil, err
		}
	}
	if whole && made.partial {
		return nil, unable("规则集「%s」里的一部分规则", name)
	}
	if source && onlyAddresses {
		return []clause{has(seesOther, sourceSet, made.parts[0].fields[0].texts...)}, nil
	}
	if len(made.parts)+len(made.bound) == 0 {
		return nil, lacking("规则集「%s」没有 sing-box 能用的规则", name)
	}
	return slices.Concat(made.parts, made.bound), nil
}

// written is a rule set of the profile, which goes into the file the first
// time.
func (s *singbox) written(key side) (*ruleSet, error) {
	if made := s.sets[key]; made != nil {
		return made, nil
	}
	set := s.plan.Set(key.name)
	if set == nil {
		return nil, lacking("规则集「%s」不存在", key.name)
	}
	var names, addresses, others []clause
	out := &ruleSet{}
	lost := s.refused()
	for _, r := range key.rules(set) {
		list, err := s.clauses(r, true)
		if errors.As(err, new(errUnable)) {
			out.partial = true
			list, err = s.clauses(r, false)
		}
		if errors.As(err, new(errUnable)) {
			lost.add(r.String(), err, "rule-providers", set.Name)
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			switch listed := c.mode == "" && !c.invert; {
			case c.bound(), c.sees&seesAddress != 0 && (c.sees != seesAddress || !listed):
				out.bound = append(out.bound, c)
			case c.sees == seesAddress:
				addresses = append(addresses, c)
			case c.sees == seesName:
				names = append(names, c)
			default:
				others = append(others, c)
			}
		}
	}
	name := set.Name
	if s.sets[key.other()] == nil {
		lost.report(fmt.Sprintf("规则集「%s」：", name), "条规则")
	}
	if key.source {
		name += " · 来源"
	}
	for _, part := range []struct {
		sees sight
		kind string
		list []clause
	}{{seesName, ofNames, names}, {seesOther, ofRules, others}, {seesAddress, ofAddresses, addresses}} {
		if len(part.list) == 0 {
			continue
		}
		tag := name
		if len(out.parts) > 0 {
			tag += suffixes[part.kind]
		}
		out.parts = append(out.parts, has(part.sees, "rule_set", s.inlined(tag, part.list)))
	}
	out.bound = gather(out.bound)
	s.sets[key] = out
	return out, nil
}

// inlined writes conditions into a rule set, one of which has to match, and
// gives its tag.
func (s *singbox) inlined(name string, list []clause) string {
	list = gather(list)
	rules := make([]*yaml.Node, len(list))
	for i, c := range list {
		rules[i] = c.node()
	}
	tag := s.setTags.Own(name)
	s.inline = append(s.inline, obj("type", "inline", "tag", tag, "rules", rules))
	return tag
}

// packed is a condition on names whose list is in a rule set, for one that
// is a part of many rules.
func (s *singbox) packed(name string, c clause) clause {
	var list, out []clause
	for _, part := range opened([]clause{c}, "or") {
		if part.bound() {
			out = append(out, part)
		} else {
			list = append(list, part)
		}
	}
	if len(list) > 0 {
		out = append(out, has(seesName, "rule_set", s.inlined(name, list)))
	}
	return anyOf(out...)
}
