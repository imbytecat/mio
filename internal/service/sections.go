package service

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/engine"
)

type SectionEdit struct {
	Action      string `json:"action" jsonschema:"insert 新建、move 排序、rename 改名、delete 删除空组"`
	Name        string `json:"name,omitempty" jsonschema:"已存在的分组 ID"`
	Title       string `json:"title,omitempty"`
	Destination string `json:"destination,omitempty" jsonschema:"移动到目标分组的原位置，同步采用该组相对个人规则的优先级"`
}

func insertSection(d *engine.Document, at int, before bool, label string) string {
	id := "section-" + strings.ToLower(rand.Text()[:16])
	sec := engine.Section{Name: id, BeforeOverrides: before, Title: label}
	d.Sections = slices.Insert(d.Sections, at, sec)
	return id
}

func editSection(d *engine.Document, c SectionEdit) (string, error) {
	d.Sections = slices.Clone(d.Sections)
	name := strings.TrimSpace(c.Title)
	if c.Action == "insert" {
		if name == "" {
			return "", errors.New("请输入分组名")
		}
		insertSection(d, len(d.Sections), false, name)
		return "新建分组 · " + name, nil
	}
	i := sectionIndex(d, c.Name)
	if i < 0 {
		return "", missing
	}
	sec := d.Sections[i]
	label := cmp.Or(sec.Title, sec.Name)
	switch c.Action {
	case "rename":
		if name == "" {
			return "", errors.New("请输入分组名")
		}
		d.Sections[i].Title = name
		return label + " → " + name, nil
	case "delete":
		if len(sec.Routes) > 0 {
			return "", errors.New("请先移出组内规则")
		}
		d.Sections = slices.Delete(d.Sections, i, i+1)
		d.Subscriptions = slices.Clone(d.Subscriptions)
		for k, sub := range d.Subscriptions {
			if pos := slices.Index(sub.Sections, c.Name); pos >= 0 {
				d.Subscriptions[k].Sections = slices.Delete(slices.Clone(sub.Sections), pos, pos+1)
			}
		}
		return "删除空分组 · " + label, nil
	case "move":
		j := sectionIndex(d, c.Destination)
		if j < 0 {
			return "", missing
		}
		sec.BeforeOverrides = d.Sections[j].BeforeOverrides
		d.Sections = slices.Delete(d.Sections, i, i+1)
		d.Sections = slices.Insert(d.Sections, j, sec)
		return fmt.Sprintf("移动分组 · %s → 第 %d 组", label, j+1), nil
	default:
		return "", errors.New("未知分组操作")
	}
}
