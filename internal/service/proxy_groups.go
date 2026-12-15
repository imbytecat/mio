package service

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/imbytecat/mio/internal/engine"
)

type ProxyGroupEdit struct {
	Action string        `json:"action" jsonschema:"create 新建、update 编辑或改名、delete 删除代理组"`
	Name   string        `json:"name,omitempty" jsonschema:"编辑或删除时填写原代理组名"`
	Group  *engine.Group `json:"group,omitempty" jsonschema:"新建或编辑时填写完整的代理组配置"`
}

func editProxyGroup(d *engine.Document, c ProxyGroupEdit) (string, error) {
	index := func(name string) int {
		return slices.IndexFunc(d.Groups, func(g engine.Group) bool { return g.Name == name })
	}
	var i int
	switch c.Action {
	case "create":
		if c.Name != "" {
			return "", errors.New("新建代理组只需填写新组配置")
		}
	case "update", "delete":
		i = index(c.Name)
		if i < 0 {
			return "", missing
		}
	default:
		return "", errors.New("请选择新建、编辑或删除代理组")
	}

	draft := *d
	var name, note string
	if c.Action == "delete" {
		draft.Groups = slices.Concat(d.Groups[:i], d.Groups[i+1:])
		note = "删除代理组 · " + c.Name
	} else {
		if c.Group == nil || c.Group.Name == "" {
			return "", errors.New("请填写代理组名称")
		}
		g := *c.Group
		name = g.Name
		if name != c.Name && (index(name) >= 0 || name == "GLOBAL" || slices.Contains(engine.Builtins, name)) {
			return "", fmt.Errorf("代理组名称「%s」已被占用", name)
		}
		g.Sources = slices.Clone(g.Sources)
		g.Prepend = slices.Clone(g.Prepend)
		g.Append = slices.Clone(g.Append)
		if g.Tolerance != nil {
			g.Tolerance = new(*g.Tolerance)
		}
		if g.Lazy != nil {
			g.Lazy = new(*g.Lazy)
		}
		if c.Action == "create" {
			d.Groups = slices.Concat(d.Groups, []engine.Group{g})
			return "新建代理组 · " + name, nil
		}
		draft.Groups = slices.Clone(d.Groups)
		draft.Groups[i] = g
		note = "更新代理组 · " + name
		if name != c.Name {
			note = "代理组 · " + c.Name + " → " + name
		}
	}
	if name != c.Name {
		if err := retargetProxyGroup(&draft, c.Name, name); err != nil {
			return "", err
		}
	}
	*d = draft
	return note, nil
}

// A draft initially shares its lists with the published document. Copy each
// affected list once, just before its first write.
func groupRefEditor[T any](items *[]T) func(int) *T {
	copied := false
	return func(i int) *T {
		if !copied {
			*items = slices.Clone(*items)
			copied = true
		}
		return &(*items)[i]
	}
}

// An empty replacement deletes the group. Only its own policy options and
// explicit subscription selections can be removed without a replacement.
func retargetProxyGroup(d *engine.Document, old, name string) error {
	inUse := func(by string) error {
		return fmt.Errorf("代理组「%s」仍被%s引用，请先修改引用", old, by)
	}
	uses := func(first, last []string) bool {
		return slices.Contains(first, old) || slices.Contains(last, old)
	}
	rename := func(list []string) []string {
		i := slices.Index(list, old)
		if i < 0 {
			return list
		}
		out := slices.Clone(list)
		for ; i < len(out); i++ {
			if out[i] == old {
				out[i] = name
			}
		}
		return out
	}
	for i, g := range d.Groups {
		if name == "" {
			if uses(g.Prepend, g.Append) {
				return inUse("代理组「" + g.Name + "」")
			}
			continue
		}
		d.Groups[i].Prepend = rename(g.Prepend)
		d.Groups[i].Append = rename(g.Append)
	}
	policyAt := groupRefEditor(&d.Policies)
	for i, p := range d.Policies {
		var groups map[string]engine.Options
		for key, opts := range p.Groups {
			if key != old && !uses(opts.Prepend, opts.Append) {
				continue
			}
			if name == "" && key != old {
				return inUse("策略「" + p.Name + "」中的代理组「" + key + "」")
			}
			if groups == nil {
				groups = maps.Clone(p.Groups)
				policyAt(i).Groups = groups
			}
			if key == old {
				delete(groups, old)
				if name == "" {
					continue
				}
				if _, exists := p.Groups[name]; exists {
					return fmt.Errorf("策略「%s」中已有代理组「%s」的设置", p.Name, name)
				}
				key = name
			}
			opts.Prepend = rename(opts.Prepend)
			opts.Append = rename(opts.Append)
			groups[key] = opts
		}
	}
	roleAt := groupRefEditor(&d.Roles)
	for i, role := range d.Roles {
		if role.Via == old {
			if name == "" {
				return inUse("角色「" + role.Name + "」")
			}
			roleAt(i).Via = name
		}
	}
	sectionAt := groupRefEditor(&d.Sections)
	for i, sec := range d.Sections {
		var routes []engine.Route
		for j, route := range sec.Routes {
			if route.Target != old {
				continue
			}
			if name == "" {
				return inUse(fmt.Sprintf("分流组「%s」第 %d 条规则", cmp.Or(sec.Title, sec.Name), j+1))
			}
			if routes == nil {
				routes = slices.Clone(sec.Routes)
				sectionAt(i).Routes = routes
			}
			routes[j].Target = name
		}
	}
	if d.Fallback.China == old {
		if name == "" {
			return inUse("大陆 IP 兜底出口")
		}
		d.Fallback.China = name
	}
	if d.Fallback.Other == old {
		if name == "" {
			return inUse("其他流量兜底出口")
		}
		d.Fallback.Other = name
	}
	overrideAt := groupRefEditor(&d.Overrides)
	for i, o := range d.Overrides {
		if o.Target == old {
			if name == "" {
				return inUse("个人规则「" + o.Host + "」")
			}
			overrideAt(i).Target = name
		}
	}
	expectationAt := groupRefEditor(&d.Expectations)
	for i, e := range d.Expectations {
		if e.Target != nil && *e.Target == old {
			if name == "" {
				return inUse("检查域名「" + e.Host + "」")
			}
			expectationAt(i).Target = new(name)
		}
	}
	subAt := groupRefEditor(&d.Subscriptions)
	for i, sub := range d.Subscriptions {
		if j := slices.Index(sub.Groups, old); j >= 0 {
			groups := slices.Clone(sub.Groups)
			if name == "" {
				groups = slices.Delete(groups, j, j+1)
			} else {
				groups[j] = name
			}
			subAt(i).Groups = groups
		}
	}
	return nil
}
