package service

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

type RouteEdit struct {
	Section string  `json:"section"`
	Index   int     `json:"index"`
	Target  string  `json:"target"`
	Rules   *string `json:"rules,omitempty" jsonschema:"本地匹配条件，每行一条，不含出口"`
}

// Track records an expectation once. It is not a property of a saved rule.
type OverrideEdit struct {
	engine.Override
	Track bool `json:"track,omitempty" jsonschema:"同时记录长期预期，不能用于临时规则"`
}

type Change struct {
	Base               int64                `json:"base" jsonschema:"state 返回的当前配置版本"`
	Route              *RouteEdit           `json:"route,omitempty" jsonschema:"修改分流层中的一条规则，index 从 0 开始"`
	RuleSet            *RuleSetEdit         `json:"ruleSet,omitempty" jsonschema:"在指定层首位创建一个规则集"`
	RemoveRuleSet      string               `json:"removeRuleSet,omitempty" jsonschema:"要删除的规则集 ID"`
	Template           string               `json:"template,omitempty" jsonschema:"分流模板 YAML，保留自己的来源、订阅和 DNS"`
	Source             *engine.Source       `json:"source,omitempty" jsonschema:"创建或修改来源，params 按 state.adapters 填写"`
	Subscription       *engine.Subscription `json:"subscription,omitempty" jsonschema:"创建或修改订阅，同时新建的来源自动追加到 sources"`
	Device             string               `json:"device,omitempty" jsonschema:"同时为该订阅创建分享链接的备注"`
	RemoveSource       string               `json:"removeSource,omitempty" jsonschema:"要删除的来源 ID"`
	RemoveSubscription string               `json:"removeSubscription,omitempty" jsonschema:"要删除的订阅 ID"`
	Override           *OverrideEdit        `json:"override,omitempty" jsonschema:"修改个人规则，target 留空表示删除，expiresAt 为 Unix 秒"`
	Refresh            *engine.Refresh      `json:"refresh,omitempty" jsonschema:"节点与规则刷新间隔，单位为分钟"`
	Restore            int64                `json:"restore,omitempty" jsonschema:"恢复指定历史版本，不恢复已删除链接"`
	Document           string               `json:"document,omitempty" jsonschema:"替换整份配置的 YAML，包含敏感信息"`
}

func replace[T any](items []T, match func(T) bool, value *T) []T {
	out := slices.Clone(items)
	i := slices.IndexFunc(out, match)
	if i < 0 {
		if value != nil {
			return append(out, *value)
		}
		return out
	}
	if value == nil {
		return slices.Delete(out, i, i+1)
	}
	out[i] = *value
	return out
}

// A blank name creates a resource. A supplied ID must already exist for edits.
func prepareChange(d *engine.Document, c *Change) error {
	id := func(prefix string) string { return prefix + "-" + strings.ToLower(rand.Text()[:16]) }
	if c.Subscription != nil {
		sub := *c.Subscription
		if sub.Name == "" {
			sub.Name = id("sub")
		} else if !exists(d, "subscriptions", sub.Name) {
			return missing
		}
		c.Subscription = &sub
	}
	if c.Source != nil {
		src := *c.Source
		if src.Name == "" {
			src.Name = id("src")
			if sub := c.Subscription; sub != nil {
				sub.Sources = append(slices.Clone(sub.Sources), src.Name)
			}
		} else if !exists(d, "providers", src.Name) {
			return missing
		}
		c.Source = &src
	}
	if c.RuleSet != nil && c.RuleSet.Name == "" {
		set := *c.RuleSet
		set.Name = id("set")
		c.RuleSet = &set
	}
	return nil
}

func (s *Service) edit(base *state, c Change) (*draft, error) {
	actions := 0
	for _, active := range []bool{
		c.Route != nil, c.Document != "", c.Restore != 0, c.Override != nil, c.Refresh != nil,
		c.RemoveSource != "", c.RemoveSubscription != "", c.Source != nil || c.Subscription != nil,
		c.RuleSet != nil, c.RemoveRuleSet != "", c.Template != "",
	} {
		if active {
			actions++
		}
	}
	if actions != 1 || c.Device != "" && c.Subscription == nil {
		return nil, errors.New("请一次提交一项改动")
	}
	doc := *base.doc
	p := &draft{base: base, doc: &doc, snapshots: maps.Clone(base.snapshots)}
	switch {
	case c.RuleSet != nil || c.RemoveRuleSet != "":
		note, err := editRuleSet(&doc, c)
		if err != nil {
			return nil, err
		}
		p.note = note
	case c.Template != "":
		if err := engine.ApplyTemplate(&doc, []byte(c.Template)); err != nil {
			return nil, err
		}
		p.note = "导入分流模板"
	case c.Refresh != nil:
		doc.Refresh = *c.Refresh
		p.note = "更新来源和规则设置"
	case c.Route != nil:
		change := c.Route
		i := slices.IndexFunc(doc.Sections, func(sec engine.Section) bool { return sec.Name == change.Section })
		if i < 0 || change.Index < 0 || change.Index >= len(doc.Sections[i].Routes) {
			return nil, missing
		}
		doc.Sections = slices.Clone(doc.Sections)
		sec := &doc.Sections[i]
		sec.Routes = slices.Clone(sec.Routes)
		route := &sec.Routes[change.Index]
		route.Target = change.Target
		j := slices.IndexFunc(doc.RuleSets, func(set engine.RuleSet) bool { return set.Name == route.Set })
		if j < 0 {
			return nil, missing
		}
		if change.Rules != nil {
			if doc.RuleSets[j].URL != "" {
				return nil, errors.New("远程规则由上游维护")
			}
			doc.RuleSets = slices.Clone(doc.RuleSets)
			doc.RuleSets[j].Rules = *change.Rules
		}
		p.note = doc.RuleSets[j].Title + " → " + route.Target
	case c.Document != "":
		var err error
		p.doc, err = engine.ReadDocument([]byte(c.Document))
		p.note = "导入配置"
		return p, err
	case c.Restore != 0:
		var err error
		p.doc, err = s.document(c.Restore)
		p.note = fmt.Sprintf("恢复版本 %d", c.Restore)
		return p, err
	case c.Override != nil:
		o := c.Override
		doc.Overrides = replace(doc.Overrides, func(x engine.Override) bool { return x.Host == o.Host }, nil)
		p.note = "移除个人规则 " + o.Host
		if o.Target != "" {
			if o.ExpiresAt != 0 && o.ExpiresAt <= time.Now().Unix() {
				return nil, errors.New("临时规则已过期，请重新设置时间")
			}
			doc.Overrides = append(doc.Overrides, o.Override)
			p.note = o.Host + " → " + o.Target
			if o.Track {
				if o.ExpiresAt != 0 {
					return nil, errors.New("请用长期规则更新预期去向")
				}
				doc.Expectations = replace(doc.Expectations, func(e engine.Expectation) bool { return e.Host == o.Host }, &engine.Expectation{Host: o.Host, Target: &o.Target})
			}
		}
	case c.RemoveSource != "":
		doc.Sources = replace(doc.Sources, func(x engine.Source) bool { return x.Name == c.RemoveSource }, nil)
		p.note = "删除来源 " + c.RemoveSource
	case c.RemoveSubscription != "":
		doc.Subscriptions = replace(doc.Subscriptions, func(x engine.Subscription) bool { return x.Name == c.RemoveSubscription }, nil)
		p.note = "删除订阅 " + c.RemoveSubscription
	default:
		if src := c.Source; src != nil {
			doc.Sources = replace(doc.Sources, func(x engine.Source) bool { return x.Name == src.Name }, src)
			p.note = "保存来源 " + cmp.Or(src.Title, src.Name)
		}
		if sub := c.Subscription; sub != nil {
			doc.Subscriptions = replace(doc.Subscriptions, func(x engine.Subscription) bool { return x.Name == sub.Name }, sub)
			p.note = "保存订阅 " + cmp.Or(sub.Title, sub.Name)
			if c.Device != "" {
				device := newLink("subscriptions", sub.Name, c.Device)
				p.device = &device
			}
		}
	}
	return p, engine.Validate(p.doc)
}
