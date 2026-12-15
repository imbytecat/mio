package service

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/imbytecat/mio/internal/engine"
)

type RuleSetEdit struct {
	Name    string `json:"name,omitempty" jsonschema:"留空自动分配规则集 ID"`
	Title   string `json:"title,omitempty"`
	Note    string `json:"note,omitempty"`
	Rules   string `json:"rules,omitempty"`
	URL     string `json:"url,omitempty"`
	Format  string `json:"format,omitempty" jsonschema:"远程格式 surge、domain、ipcidr、clash-classical、clash-domain、clash-ipcidr、mrs-domain 或 mrs-ipcidr"`
	Section string `json:"section,omitempty" jsonschema:"新建时可同时在此分组添加引用"`
	Index   int    `json:"index,omitempty" jsonschema:"新建时组内插入位置，从 0 开始，默认组首"`
	Target  string `json:"target,omitempty"`
	Fetch   bool   `json:"fetch,omitempty" jsonschema:"明确要求试读远程内容，须先启用远程规则"`
	update  bool
}

func (s *Service) ruleDetails(r *http.Request) (any, error) {
	v := s.read()
	for _, set := range v.doc.RuleSets {
		if set.Name != r.PathValue("name") {
			continue
		}
		snap := v.snapshots[set.Name]
		var text string
		var err error
		if set.URL != "" && snap.Body != "" {
			text, err = engine.RuleText(set, snap.Body)
			if err != nil {
				return nil, err
			}
		}
		return struct {
			engine.RuleSet
			Snapshot string `json:"snapshot"`
			Count    int    `json:"count"`
		}{set, text, snap.Count}, nil
	}
	return nil, missing
}

// The caller validates the resulting document, including name collisions,
// rule contents and targets. Imported sets keep their original identifiers.
func editRuleSet(d *engine.Document, c Change) (string, error) {
	if add := c.RuleSet; add != nil {
		set := engine.RuleSet{
			Name: add.Name, Title: add.Title, Note: add.Note,
			Rules: add.Rules, URL: add.URL, Format: add.Format,
		}
		label := cmp.Or(set.Title, set.Name)
		if add.update {
			if add.Section != "" || add.Target != "" || add.Index != 0 {
				return "", errors.New("修改规则集不会改变分流顺序，请单独编辑引用")
			}
			d.RuleSets = replace(d.RuleSets, func(x engine.RuleSet) bool { return x.Name == set.Name }, &set)
			return "更新规则集「" + label + "」", nil
		}
		d.RuleSets = slices.Concat(d.RuleSets, []engine.RuleSet{set})
		if add.Section == "" && add.Target == "" && add.Index == 0 {
			return "新增规则集「" + label + "」", nil
		}
		if _, err := editRoute(d, RouteEdit{Action: "insert", Section: add.Section, Index: add.Index, Target: add.Target, Set: set.Name}); err != nil {
			return "", err
		}
		section := d.Sections[sectionIndex(d, add.Section)]
		return fmt.Sprintf("新增规则集「%s」 · %s 第 %d 条 → %s", label, cmp.Or(section.Title, section.Name), add.Index+1, add.Target), nil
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
