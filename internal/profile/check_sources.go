package profile

import (
	"fmt"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
)

// CheckSources checks what the config takes from its Geo databases and rule
// sets, as far as src has them. Mihomo loads nothing at all of a config with
// a GEOSITE category it cannot find, while a country it cannot find matches
// nothing, unless it reads countries from geoip.dat.
func (c *Config) CheckSources(src Sources) []Diagnostic {
	countries := "warning"
	// Mihomo reads countries from the mmdb file, which Mio cannot. One that
	// comes with the geoip.dat file has the same.
	geoip := DefaultGeoURL("geoip")
	elsewhere := c.GeoURL("geoip") == geoip && path.Dir(c.GeoURL("mmdb")) != path.Dir(geoip)
	if isOn(lookup(c.Section("mihomo"), "geodata-mode")) {
		countries, elsewhere = "error", false
	}
	var out []Diagnostic
	for _, u := range c.geoUses() {
		var list categories
		level := "error"
		if u.kind == "GEOSITE" {
			db, err := src.GeoSite()
			if err != nil {
				continue
			}
			list = db.categories
		} else if !elsewhere {
			db, err := src.GeoIP()
			if err != nil {
				continue
			}
			list, level = db.categories, countries
		} else {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(u.code))
		if _, ok := list[code]; ok {
			continue
		}
		msg := fmt.Sprintf("%s 分类 %s 不存在", u.kind, u.code)
		if meant := list.nearest(code); meant != "" {
			msg += "，是否应为 " + meant + "？"
		}
		out = append(out, Diagnostic{Level: level, Path: u.path, Line: u.line, Message: msg})
	}
	for _, use := range c.nameUses() {
		p := c.RuleProvider(use.Value)
		if use.Type != "RULE-SET" || p == nil {
			continue
		}
		if set, err := src.RuleSet(*p); err == nil && set.Behavior == "ipcidr" {
			out = append(out, Diagnostic{Level: "error", Path: use.path, Line: use.line,
				Message: fmt.Sprintf("规则集 %s 只包含 IP 地址，不能用在 %s 中匹配域名", use.Value, joined(use.path[:2]))})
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
			case (r.Type == "GEOIP" || r.Type == "SRC-GEOIP") && !strings.EqualFold(code, "lan"):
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
	if len(items(c.setting("dns", "fallback"))) > 0 {
		for i, n := range items(c.setting("dns", "fallback-filter", "geosite")) {
			add(rule.Rule{Type: "GEOSITE", Value: textOf(n)}, n.Line, []any{"dns", "fallback-filter", "geosite", i})
		}
		if n := c.setting("dns", "fallback-filter", "geoip-code"); !empty(n) {
			add(rule.Rule{Type: "GEOIP", Value: textOf(n)}, n.Line, []any{"dns", "fallback-filter", "geoip-code"})
		}
	}
	return out
}

// nameUse is a condition on names in the DNS settings.
type nameUse struct {
	rule.Rule
	path []any
	line int
}

// nameUses lists the names that DNS settings are about, as far as clients
// look at them.
func (c *Config) nameUses() []nameUse {
	var out []nameUse
	add := func(n *yaml.Node, path ...any) {
		for _, r := range DomainRules(textOf(n)) {
			out = append(out, nameUse{r, path, n.Line})
		}
	}
	for key := range pairs(c.setting("dns", "nameserver-policy")) {
		add(key, "dns", "nameserver-policy", key.Value)
	}
	if !strings.EqualFold(textOf(c.setting("dns", "enhanced-mode")), "fake-ip") {
		return out
	}
	ruled := strings.EqualFold(textOf(c.setting("dns", "fake-ip-filter-mode")), "rule")
	for i, n := range items(c.setting("dns", "fake-ip-filter")) {
		if !ruled {
			add(n, "dns", "fake-ip-filter", i)
		} else if r := ParseRule(textOf(n)); r.Err == "" {
			out = append(out, nameUse{r.Condition, []any{"dns", "fake-ip-filter", i}, n.Line})
		}
	}
	return out
}

// items are the entries of a list. A single value stands for a list of one.
func items(n *yaml.Node) []*yaml.Node {
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.SequenceNode {
		return []*yaml.Node{n}
	}
	return n.Content
}

// nearest is the category a name was probably meant to be, or "" when none
// is much like it.
func (c categories) nearest(code string) string {
	if rest := strings.TrimPrefix(code, "geosite:"); c[rest] != nil {
		return rest
	}
	best, least := "", len(code)/3+1
	for _, other := range c.Codes() {
		if d := distance(code, other); d < least {
			best, least = other, d
		}
	}
	return best
}

// distance counts the letters to add, drop or change to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := diagonal
			if a[i] != b[j] {
				change++
			}
			diagonal = row[j+1]
			row[j+1] = min(change, row[j]+1, diagonal+1)
		}
	}
	return row[len(b)]
}
