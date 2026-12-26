package target

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/rule"
)

// Conditions as dae writes them: functions that all have to match on a
// line, and a line for each alternative. Lists are written out, so the file
// needs neither Geo databases nor rule sets on the device.

// condition is a condition as alternatives, each of which are terms that all
// have to match.
type condition [][]term

// on is a condition on one thing.
func on(fn string, params ...param) condition { return condition{{{fn: fn, params: params}}} }

// among is one on a thing whose values have no keys.
func among(fn string, values ...string) condition {
	params := make([]param, len(values))
	for i, v := range values {
		params[i] = param{value: v}
	}
	return on(fn, params...)
}

// either puts alternatives together, those about the same thing in one
// term.
func either(list ...condition) condition {
	var out condition
	at := map[string]int{}
	for _, c := range list {
		for _, terms := range c {
			if len(terms) != 1 || terms[0].not {
				out = append(out, terms)
				continue
			}
			t := terms[0]
			if i, ok := at[t.fn]; ok {
				out[i][0].params = append(out[i][0].params, t.params...)
				continue
			}
			at[t.fn] = len(out)
			t.params = slices.Clone(t.params)
			out = append(out, []term{t})
		}
	}
	for _, i := range at {
		out[i][0].params = distinct(out[i][0].params)
	}
	return out
}

// mostLines is how many lines a condition may take.
const mostLines = 64

// and matches what two conditions do.
func (c condition) and(other condition) (condition, error) {
	if len(c)*len(other) > mostLines {
		return nil, lacking("组合条件太复杂，dae 写不下")
	}
	var out condition
	for _, a := range c {
		for _, b := range other {
			out = append(out, slices.Concat(a, b))
		}
	}
	return out, nil
}

// not matches what a condition does not.
func (c condition) not() (condition, error) {
	out := condition{nil}
	for _, terms := range c {
		var failing condition
		for _, t := range terms {
			t.not = !t.not
			failing = append(failing, []term{t})
		}
		var err error
		if out, err = out.and(failing); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// seen is the part of a condition that is about one thing alone, as a
// condition on another one, such as the address of this side in place of
// that of the other side.
func (c condition) seen(from, as string) condition {
	var out condition
	for _, terms := range c {
		own := make([]term, 0, len(terms))
		for _, t := range terms {
			if t.fn == from {
				t.fn = as
				own = append(own, t)
			}
		}
		if len(own) == len(terms) {
			out = append(out, own)
		}
	}
	return out
}

// condition writes a condition for dae. Whole means that no part of it may
// be missing, as when it is about to be negated. The error is an errUnable
// when dae has no such condition.
func (d *dae) condition(r rule.Rule, whole bool) (condition, error) {
	value := r.Value
	switch r.Type {
	case rule.Domain:
		return on("domain", param{"full", value}), nil
	case rule.DomainSuffix:
		return on("domain", param{"suffix", value}), nil
	case rule.DomainKeyword, rule.ProcessName:
		if _, err := daeQuoted(value); err != nil {
			return nil, unable("同时包含单引号和双引号，或以反斜杠结尾的内容")
		}
		if r.Type == rule.ProcessName {
			return among("pname", value), nil
		}
		return on("domain", param{"keyword", value}), nil
	case rule.DomainPattern, rule.DomainWildcard:
		if parent := r.Below(); parent != "" {
			return on("domain", param{"suffix", "." + parent}), nil
		}
		return on("domain", param{"regex", r.Regex()}), nil
	case rule.DomainRegex:
		pattern, err := nameRegex(value)
		if strings.Contains(pattern, "'") {
			// Only one kind of quotes fits into dae's own.
			pattern = strings.ReplaceAll(pattern, `"`, `\x22`)
		}
		return on("domain", param{"regex", pattern}), err
	case rule.IPCIDR:
		return among("dip", value), nil
	case rule.SrcIPCIDR:
		return among("sip", value), nil
	case "GEOSITE", "GEOIP", "SRC-GEOIP":
		return d.geo(r.Type, value)
	case "RULE-SET", rule.SrcRuleSet:
		return d.set(value, r.Type == rule.SrcRuleSet, whole)
	case rule.DstPort:
		return portList("dport", value), nil
	case rule.SrcPort:
		return portList("sport", value), nil
	case rule.Network:
		return among("l4proto", value), nil
	case "DSCP":
		// One by one, as dae has no ranges of them.
		var marks []string
		list, _ := rule.Ranges(value)
		for _, r := range list {
			for mark := r.From; mark <= r.To; mark++ {
				marks = append(marks, strconv.Itoa(int(mark)))
			}
		}
		return among("dscp", distinct(marks)...), nil
	case rule.Or:
		c, err := anyKnown(&d.notes, r.Rules, whole, d.condition)
		return either(c), err
	case rule.And:
		all := condition{nil}
		for _, child := range r.Rules {
			c, err := d.condition(child, whole)
			if err == nil {
				all, err = all.and(c)
			}
			if err != nil {
				return nil, err
			}
		}
		return all, nil
	case rule.Not:
		c, err := d.condition(r.Rules[0], true)
		if err != nil {
			return nil, err
		}
		return c.not()
	}
	return nil, unable("%s 规则", r.Type)
}

// portList reads "80/443/8000-9000".
func portList(fn, value string) condition {
	list, _ := rule.Ranges(value)
	ports := make([]string, len(list))
	for i, r := range list {
		if ports[i] = strconv.Itoa(int(r.From)); r.To != r.From {
			ports[i] += "-" + strconv.Itoa(int(r.To))
		}
	}
	return among(fn, ports...)
}

// geo is a category of the Geo databases, written out.
func (d *dae) geo(kind, value string) (condition, error) {
	code, outside := geo.Code(value)
	base, source := strings.CutPrefix(kind, "SRC-")
	key := base + ":" + code
	c, ok := d.geoSets[key]
	if !ok {
		rules, err := d.plan.GeoRules(base, code)
		if err != nil {
			return nil, err
		}
		if len(rules) == 0 {
			return nil, lacking("GEO 数据库里没有 %s 分类「%s」", base, code)
		}
		if c, _, err = d.anyOf(rules, nil); err != nil {
			return nil, err
		}
		if len(c) == 0 {
			return nil, lacking("%s 分类「%s」没有 dae 能用的内容", base, code)
		}
		d.geoSets[key] = c
	}
	if source {
		c = c.seen("dip", "sip")
	}
	if !outside {
		return c, nil
	}
	c, err := c.not()
	if err != nil || base == "GEOIP" {
		return c, err
	}
	// What has no name is not outside of a category of names either.
	return on("domain", param{"regex", "^."}).and(c)
}

// anyOf puts a list of rules into one condition, and says whether it lacks
// something. Rules dae has no counterpart for go to lost, if there is one.
func (d *dae) anyOf(rules []rule.Rule, lost func(rule.Rule, error)) (c condition, partial bool, err error) {
	list := make([]condition, 0, len(rules))
	for _, r := range rules {
		c, err := d.condition(r, true)
		if errors.As(err, new(errUnable)) {
			partial = true
			c, err = d.condition(r, false)
		}
		if errors.As(err, new(errUnable)) {
			if lost != nil {
				lost(r, err)
			}
			continue
		}
		if err != nil {
			return nil, false, err
		}
		list = append(list, c)
	}
	return either(list...), partial, nil
}

// ruleList is a rule set as dae has it.
type ruleList struct {
	condition
	// partial lists lack rules dae has no counterpart for.
	partial bool
}

// set is a rule set of the profile, written out.
func (d *dae) set(name string, source, whole bool) (condition, error) {
	key := side{name, source}
	made, ok := d.sets[key]
	if !ok {
		set := d.plan.Set(name)
		if set == nil {
			return nil, lacking("规则集「%s」不存在", name)
		}
		lost := d.refused()
		c, partial, err := d.anyOf(key.rules(set), func(r rule.Rule, err error) { lost.add(r.String(), err, "rule-providers", name) })
		if err != nil {
			return nil, err
		}
		if d.sets[key.other()] == nil {
			lost.report(fmt.Sprintf("规则集「%s」：", name), "条规则")
		}
		made = &ruleList{c, partial}
		d.sets[key] = made
	}
	if whole && made.partial {
		return nil, unable("规则集「%s」里的一部分规则", name)
	}
	c := made.condition
	if len(c) == 0 {
		return nil, lacking("规则集「%s」没有 dae 能用的规则", name)
	}
	return c, nil
}

// weight counts what lines take of the entries dae has for rules. dae puts
// lines that follow each other together when each is about one thing, the
// same one, and they lead to the same place.
type weight struct {
	total int
	// seen are the keys counted for the last line.
	seen    map[string]bool
	fn, out string
}

// daeEntries is how many entries there are.
const daeEntries = 1024

func (w *weight) add(terms []term, outbound string) {
	alone := len(terms) == 1 && !terms[0].not
	if !alone || w.fn != terms[0].fn || w.out != outbound {
		w.seen = map[string]bool{}
	}
	for i, t := range terms {
		if i > 0 {
			w.seen = map[string]bool{}
		}
		for _, p := range t.params {
			switch t.fn {
			case "dport", "sport", "pname", "dscp":
				// Each value has its own.
				w.total++
			default:
				if !w.seen[p.key] {
					w.seen[p.key] = true
					w.total++
				}
			}
		}
	}
	if w.fn, w.out = "", outbound; alone {
		w.fn = terms[0].fn
	}
}
