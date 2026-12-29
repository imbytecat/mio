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

// asRulesSay is what comes of a connection whose outbound is switched off.
const asRulesSay = "暂按分流规则连接"

// mentions checks what the settings name besides DNS servers: outbounds, rule
// sets and sub-rules.
func (d *checker) mentions() {
	d.c.eachText(func(path []any, text *yaml.Node, is *syntax) {
		where, name := d.c.called(path...), ""
		if is.outbound != nil {
			name = is.outbound(text.Value)
		}
		switch {
		case is == rulesText && d.c.subRule(text.Value) == nil:
			d.add("error", text.Line, fmt.Sprintf("%s：子规则“%s”不存在", where, text.Value), path...)
		case is == tunnelText && name != "":
			d.outbound(name, text.Line, where+"：策略", asRulesSay, path...)
		case is == outboundText && name != "":
			d.outbound(name, text.Line, where+"：策略", "该设置暂不生效", path...)
		}
		if is.sets == nil {
			return
		}
		for _, r := range is.rules(text.Value) {
			if r.Type == "RULE-SET" {
				d.setting(r.Value, text.Line, where, is.addresses, path...)
			}
		}
	})
	for _, p := range d.c.ProxyProviders {
		for _, n := range d.c.Nodes[p.Key] {
			if name := node.Str(n.node["target-sub-rule"]); name != "" && d.c.subRule(name) == nil {
				d.add("warning", p.Line, fmt.Sprintf("来源“%s”的节点“%s”指定的子规则“%s”不存在，将改用 rules 中的规则", p.Name, n.As, name), "proxy-providers", p.Key)
			}
		}
	}
}

// setting checks a rule set that a setting goes by, for the addresses in it or
// for the names.
func (d *checker) setting(name string, line int, where string, addresses bool, path ...any) {
	p := d.c.RuleProvider(name)
	if p == nil {
		d.add("error", line, fmt.Sprintf("%s：规则集“%s”不存在", where, name), path...)
		return
	}
	set, err := d.src.RuleSet(*p)
	if err != nil {
		return // The library says so.
	}
	if addresses && !set.HasAddresses() {
		d.add("warning", line, fmt.Sprintf("%s：规则集“%s”不包含 IP 网段，在此处不生效", where, p.Name), path...)
	} else if !addresses && set.OnlyAddresses() {
		d.add("warning", line, fmt.Sprintf("%s：规则集“%s”仅包含 IP 地址，不会匹配任何域名", where, p.Name), path...)
	}
}

// categories checks those of the Geo databases a config names, as far as src
// has these. Mihomo loads nothing at all of a config with a GEOSITE category
// it cannot find, while a country it cannot find matches nothing, unless it
// reads countries from geoip.dat.
func (d *checker) categories() {
	countries, elsewhere := "warning", d.src.OtherCountries
	if isOn(d.c.setting("geodata-mode")) {
		countries, elsewhere = "error", false
	}
	look := func(r rule.Rule, line int, path []any) {
		for r := range r.All() {
			var list geo.Categories
			level, code := "error", strings.TrimPrefix(r.Value, "!")
			switch {
			case r.Type == "GEOSITE":
				// Attributes pick a part of a category, which may be empty.
				code, _, _ = strings.Cut(code, "@")
				if db, err := d.src.GeoSite(); err == nil {
					list = db.Categories
				}
			case (r.Type == "GEOIP" || r.Type == "SRC-GEOIP") && geo.Local(code) == nil && !elsewhere:
				if db, err := d.src.GeoIP(); err == nil {
					list, level = db.Categories, countries
				}
			}
			key := strings.ToLower(strings.TrimSpace(code))
			if _, ok := list[key]; ok || list == nil {
				continue
			}
			msg := fmt.Sprintf("%s 分类“%s”不存在", strings.TrimPrefix(r.Type, "SRC-"), code)
			if meant := list.Nearest(key); meant != "" {
				msg += "，是否应为“" + meant + "”？"
			}
			d.add(level, line, msg, path...)
		}
	}
	d.c.eachCondition(look)
}

// eachCondition goes through what Mihomo compares connections and names with,
// in rules and settings.
func (c *Config) eachCondition(fn func(r rule.Rule, line int, path []any)) {
	c.eachRule(func(r Rule) {
		if !r.Disabled && r.Err == "" {
			fn(r.Condition, r.Line, r.Path)
		}
	})
	c.eachText(func(path []any, text *yaml.Node, is *syntax) {
		if is.rules != nil {
			for _, r := range is.rules(text.Value) {
				fn(r, text.Line, path)
			}
		}
	})
}

// Need is a Geo database that a device does not load a config without, and
// what in the config asks for it first.
type Need struct {
	Database string
	Line     int
	Path     []any
}

// Needs are the Geo databases devices need for a config.
func (c *Config) Needs() []Need {
	var out []Need
	add := func(database string, line int, path []any) {
		if !slices.ContainsFunc(out, func(n Need) bool { return n.Database == database }) {
			out = append(out, Need{database, line, path})
		}
	}
	countries := "mmdb"
	if isOn(c.setting("geodata-mode")) {
		countries = "geoip"
	}
	c.eachCondition(func(r rule.Rule, line int, path []any) {
		for r := range r.All() {
			switch r.Type {
			case "GEOSITE":
				add("geosite", line, path)
			case "GEOIP", "SRC-GEOIP":
				if code, _ := geo.Code(r.Value); code != "lan" {
					add(countries, line, path)
				}
			case "IP-ASN", "SRC-IP-ASN":
				add("asn", line, path)
			}
		}
	})
	// Mihomo compares what the first servers say with a country, unless told not
	// to.
	if list := c.setting("dns", "fallback"); len(tree.Items(list)) > 0 {
		if by := c.setting("dns", "fallback-filter", "geoip"); tree.IsNull(by) || isOn(by) {
			add(countries, list.Line, []any{"dns", "fallback"})
		}
	}
	return out
}

// ruleSetRefs names the rule-providers the config refers to: in rules,
// disabled ones included, and in settings, whether they do anything or not.
func (c *Config) ruleSetRefs() map[string]bool {
	used := map[string]bool{}
	c.eachRule(func(r Rule) {
		for _, name := range r.providers() {
			used[name] = true
		}
	})
	eachText(settings, c.root, nil, func(_ []any, text *yaml.Node, is *syntax) {
		if is.sets != nil {
			for _, r := range is.rules(text.Value) {
				if r.Type == "RULE-SET" {
					used[r.Value] = true
				}
			}
		}
	})
	return used
}

// loops of sub-rules that send connections through each other.
func (c *Config) ruleLoops() []Diagnostic {
	next, at := links{}, map[string]Rule{}
	var names []string
	for _, l := range c.SubRules {
		names = append(names, l.Name)
		for _, r := range l.Rules {
			if r.List != "" && !r.Disabled && r.Err == "" {
				next[l.Name] = append(next[l.Name], r.List)
				if _, ok := at[l.Name+"\n"+r.List]; !ok {
					at[l.Name+"\n"+r.List] = r
				}
			}
		}
	}
	var out []Diagnostic
	for _, way := range next.loops(names) {
		r := at[way[0]+"\n"+way[1]]
		out = append(out, Diagnostic{Level: "error", Path: r.Path, Line: r.Line, Message: "子规则循环调用：" + strings.Join(way, " → ")})
	}
	return out
}
