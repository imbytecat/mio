package profile

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// CheckSources checks what the config takes from the Geo databases and its
// rule sets, as far as src has them. Mihomo loads nothing at all of a config
// with a GEOSITE category it cannot find, while a country it cannot find
// matches nothing, unless it reads countries from geoip.dat.
func (c *Config) CheckSources(src Sources) []Diagnostic {
	countries, elsewhere := "warning", src.OtherCountries
	if isOn(tree.Lookup(c.Section("mihomo"), "geodata-mode")) {
		countries, elsewhere = "error", false
	}
	var out []Diagnostic
	for _, u := range c.geoUses() {
		var list geo.Categories
		level := "error"
		if u.kind == "GEOSITE" {
			db, err := src.GeoSite()
			if err != nil {
				continue
			}
			list = db.Categories
		} else if !elsewhere {
			db, err := src.GeoIP()
			if err != nil {
				continue
			}
			list, level = db.Categories, countries
		} else {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(u.code))
		if _, ok := list[code]; ok {
			continue
		}
		msg := fmt.Sprintf("%s 分类「%s」不存在", u.kind, u.code)
		if meant := list.Nearest(code); meant != "" {
			msg += "，是否应为「" + meant + "」？"
		}
		out = append(out, Diagnostic{Level: level, Path: u.path, Line: u.line, Message: msg})
	}
	for _, use := range c.nameUses() {
		p := c.RuleProvider(use.Value)
		if use.Type != "RULE-SET" || p == nil {
			continue
		}
		if set, err := src.RuleSet(*p); err == nil && set.OnlyAddresses() {
			out = append(out, Diagnostic{Level: "warning", Path: use.path, Line: use.line,
				Message: fmt.Sprintf("规则集「%s」只包含 IP 地址，用在 %s 中不会匹配任何域名", use.Value, use.setting())})
		}
	}
	return out
}

// geoUse is a place where a config names a category.
type geoUse struct {
	// kind is GEOSITE or GEOIP.
	kind, code string
	path       []any
	line       int
}

// geoUses lists the categories that rules and DNS settings name, as far as
// clients look at them.
func (c *Config) geoUses() []geoUse {
	var out []geoUse
	add := func(r rule.Rule, line int, path []any) {
		for r := range r.All() {
			switch code := strings.TrimPrefix(r.Value, "!"); {
			case r.Type == "GEOSITE":
				// Attributes pick a part of a category, which may be empty.
				code, _, _ = strings.Cut(code, "@")
				out = append(out, geoUse{"GEOSITE", code, path, line})
			case (r.Type == "GEOIP" || r.Type == "SRC-GEOIP") && geo.Local(code) == nil:
				out = append(out, geoUse{"GEOIP", code, path, line})
			}
		}
	}
	for _, r := range c.Rules {
		if !r.Disabled && r.Err == "" {
			add(r.Condition, r.Line, r.Path)
		}
	}
	for _, use := range c.nameUses() {
		add(use.Rule, use.line, use.path)
	}
	if len(tree.Items(c.setting("dns", "fallback"))) > 0 {
		for i, n := range tree.Items(c.setting("dns", "fallback-filter", "geosite")) {
			add(rule.Rule{Type: "GEOSITE", Value: textOf(n)}, n.Line, []any{"dns", "fallback-filter", "geosite", i})
		}
		if n := c.setting("dns", "fallback-filter", "geoip-code"); !empty(n) {
			add(rule.Rule{Type: "GEOIP", Value: textOf(n)}, n.Line, []any{"dns", "fallback-filter", "geoip-code"})
		}
	}
	return out
}

// nameUse is a condition on names in a setting.
type nameUse struct {
	rule.Rule
	path []any
	line int
}

// setting is the name of the setting it is in.
func (u nameUse) setting() string { return joined(u.path[:len(u.path)-1]) }

// nameUses lists the names that DNS settings are about, as far as clients
// look at them, and those Mihomo's sniffer goes by.
func (c *Config) nameUses() []nameUse {
	var out []nameUse
	add := func(n *yaml.Node, path ...any) {
		for _, r := range DomainRules(textOf(n)) {
			out = append(out, nameUse{r, path, n.Line})
		}
	}
	for part, sniffer := range tree.Pairs(c.Section("mihomo")) {
		for key, list := range tree.Pairs(sniffer) {
			if at := plainKey(part.Value) + "." + plainKey(key.Value); at != "sniffer.force-domain" && at != "sniffer.skip-domain" {
				continue
			}
			for i, n := range tree.Items(list) {
				add(n, "mihomo", part.Value, key.Value, i)
			}
		}
	}
	for key := range tree.Pairs(c.setting("dns", "nameserver-policy")) {
		add(key, "dns", "nameserver-policy", key.Value)
	}
	if !strings.EqualFold(textOf(c.setting("dns", "enhanced-mode")), "fake-ip") {
		return out
	}
	ruled := strings.EqualFold(textOf(c.setting("dns", "fake-ip-filter-mode")), "rule")
	for i, n := range tree.Items(c.setting("dns", "fake-ip-filter")) {
		if !ruled {
			add(n, "dns", "fake-ip-filter", i)
		} else if r := ParseRule(textOf(n)); r.Err == "" {
			out = append(out, nameUse{r.Condition, []any{"dns", "fake-ip-filter", i}, n.Line})
		}
	}
	return out
}
