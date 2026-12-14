package service

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/imbytecat/mio/internal/engine"
)

type RuleSetEdit struct {
	Name    string `json:"name,omitempty" jsonschema:"留空自动分配规则集 ID"`
	Title   string `json:"title,omitempty"`
	Note    string `json:"note,omitempty"`
	Rules   string `json:"rules,omitempty"`
	URL     string `json:"url,omitempty"`
	Format  string `json:"format,omitempty" jsonschema:"远程格式为 surge、domain、ipcidr、clash-classical、clash-domain 或 clash-ipcidr"`
	Section string `json:"section"`
	Target  string `json:"target"`
}

// The caller validates the resulting document, including name collisions,
// rule contents and targets. Imported sets keep their original identifiers.
func editRuleSet(d *engine.Document, c Change) (string, error) {
	if add := c.RuleSet; add != nil {
		i := slices.IndexFunc(d.Sections, func(s engine.Section) bool { return s.Name == add.Section })
		if i < 0 {
			return "", errors.New("请选择已有的分流层")
		}
		set := engine.RuleSet{
			Name: add.Name, Title: add.Title, Note: add.Note,
			Rules: add.Rules, URL: add.URL, Format: add.Format,
		}
		d.RuleSets = slices.Concat(d.RuleSets, []engine.RuleSet{set})
		d.Sections = slices.Clone(d.Sections)
		section := &d.Sections[i]
		route := engine.Route{Set: set.Name, Target: add.Target}
		section.Routes = slices.Concat([]engine.Route{route}, section.Routes)
		return fmt.Sprintf("新增规则集「%s」，放在「%s」首位 → %s", cmp.Or(set.Title, set.Name), cmp.Or(section.Title, section.Name), route.Target), nil
	}

	name := c.RemoveRuleSet
	i := slices.IndexFunc(d.RuleSets, func(s engine.RuleSet) bool { return s.Name == name })
	if i < 0 {
		return "", missing
	}
	title := cmp.Or(d.RuleSets[i].Title, name)
	d.RuleSets = slices.Concat(d.RuleSets[:i], d.RuleSets[i+1:])
	matches := func(r engine.Route) bool { return r.Set == name }
	removed := 0
	for i, section := range d.Sections {
		if !slices.ContainsFunc(section.Routes, matches) {
			continue
		}
		if removed == 0 {
			d.Sections = slices.Clone(d.Sections)
		}
		routes := slices.DeleteFunc(slices.Clone(section.Routes), matches)
		d.Sections[i].Routes = routes
		removed += len(section.Routes) - len(routes)
	}
	return fmt.Sprintf("删除规则集「%s」和 %d 条关联分流", title, removed), nil
}
