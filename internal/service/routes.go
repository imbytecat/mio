package service

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/engine"
)

type RouteEdit struct {
	Action      string `json:"action" jsonschema:"insert 新增、replace 编辑、move 移动、delete 只移除本条分流"`
	Section     string `json:"section" jsonschema:"原分流层 ID，没有分流层时用 main"`
	Index       int    `json:"index" jsonschema:"从 0 开始，新增可插入末尾"`
	Set         string `json:"set,omitempty" jsonschema:"规则集 ID，与 rule 二选一"`
	Rule        string `json:"rule,omitempty" jsonschema:"一条 Mihomo 匹配条件，不含出口"`
	Target      string `json:"target,omitempty" jsonschema:"新增或替换时必填"`
	Destination string `json:"destination,omitempty" jsonschema:"移动后的分流层 ID"`
	Position    *int   `json:"position,omitempty" jsonschema:"移动后的最终索引，按移除原规则后的位置计算"`
	NewSection  string `json:"newSection,omitempty" jsonschema:"移动时直接创建新组，填写显示名，自动放在原分组之后"`
}

func sectionIndex(d *engine.Document, name string) int {
	return slices.IndexFunc(d.Sections, func(sec engine.Section) bool { return sec.Name == name })
}

// Routes and their referenced sets have independent lifetimes. Clone only the
// sections being edited so a preview can never reorder published rules.
func editRoute(d *engine.Document, c RouteEdit) (string, error) {
	if len(d.Sections) == 0 && c.Section == "main" && c.Action == "insert" {
		d.Sections = []engine.Section{{Name: "main", Title: "默认分流"}}
	}
	i := sectionIndex(d, c.Section)
	if i < 0 || c.Index < 0 || c.Index > len(d.Sections[i].Routes) {
		return "", missing
	}
	d.Sections = slices.Clone(d.Sections)
	section := &d.Sections[i]
	label := cmp.Or(section.Title, section.Name)
	switch c.Action {
	case "insert":
		if c.Position != nil || c.Destination != "" {
			return "", errors.New("新增规则时请直接指定分流层和位置")
		}
	case "delete", "replace", "move":
		if c.Index == len(section.Routes) {
			return "", missing
		}
		prev := section.Routes[c.Index]
		if c.Action == "move" {
			if c.Position == nil || c.Set != "" || c.Rule != "" || c.Target != "" {
				return "", errors.New("移动时只填写原位置和新位置")
			}
			c.Set, c.Rule, c.Target = prev.Set, prev.Rule, prev.Target
		}
		section.Routes = slices.Concat(section.Routes[:c.Index], section.Routes[c.Index+1:])
		if c.Action == "delete" {
			return fmt.Sprintf("移除「%s」第 %d 条分流 · %s", label, c.Index+1, cmp.Or(prev.Rule, prev.Set)), nil
		}
	default:
		return "", errors.New("请选择添加、编辑或删除分流")
	}
	if c.NewSection != "" {
		if c.Action != "move" || c.Destination != "" || strings.TrimSpace(c.NewSection) == "" {
			return "", errors.New("请选择目标组或新建分组")
		}
		c.Destination = insertSection(d, i+1, section.BeforeOverrides, strings.TrimSpace(c.NewSection))
	}
	j := sectionIndex(d, cmp.Or(c.Destination, c.Section))
	if j < 0 {
		return "", missing
	}
	dest := &d.Sections[j]
	at := c.Index
	if c.Position != nil {
		at = *c.Position
	}
	if at < 0 || at > len(dest.Routes) {
		return "", errors.New("分流位置超出范围")
	}
	route := engine.Route{Set: c.Set, Rule: strings.TrimSpace(c.Rule), Target: c.Target}
	dest.Routes = slices.Concat(dest.Routes[:at], []engine.Route{route}, dest.Routes[at:])
	return fmt.Sprintf("%s · 第 %d 条 · %s → %s", cmp.Or(dest.Title, dest.Name), at+1, cmp.Or(route.Rule, route.Set), route.Target), nil
}
