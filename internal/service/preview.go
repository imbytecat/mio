package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/imbytecat/mio/internal/engine"
	"maps"
	"slices"
	"time"
)

type Effect struct {
	Host   string `json:"host"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type Preview struct {
	LinkID         string          `json:"linkId,omitempty"`
	SourceID       string          `json:"sourceId,omitempty"`
	SubscriptionID string          `json:"subscriptionId,omitempty"`
	RuleSetID      string          `json:"ruleSetId,omitempty"`
	RuleCount      int             `json:"ruleCount,omitempty"`
	Key            string          `json:"key"`
	Note           string          `json:"note"`
	Effects        []Effect        `json:"effects"`
	Warnings       []string        `json:"warnings"`
	Counts         map[string]int  `json:"counts"`
	Inspection     *nodeInspection `json:"inspection,omitempty"`
	Skipped        int             `json:"skipped"`
	Nodes          int             `json:"nodes"`
	Checked        int             `json:"checked"`
}

func (s *Service) preview(ctx context.Context, c Change) (Preview, error) {
	result := Preview{Effects: []Effect{}, Warnings: []string{}, Counts: map[string]int{}}
	v := s.read()
	if c.Base != v.id {
		return result, conflict
	}
	if err := prepareChange(v.doc, &c); err != nil {
		return result, err
	}
	p, err := s.edit(v, c)
	if err != nil {
		return result, err
	}
	result.Note = p.note
	p.owner = draftOwner(ctx)
	if p.device != nil {
		result.LinkID = p.device.ID
	}
	if c.Subscription != nil {
		result.SubscriptionID = c.Subscription.Name
	}
	if c.RuleSet != nil {
		result.RuleSetID = c.RuleSet.Name
		if c.RuleSet.URL != "" && p.doc.Refresh.LocalRulesOnly {
			result.Warnings = append(result.Warnings, "当前只使用本地规则，请在设置中启用远程规则后刷新。")
		}
	}
	if !v.doc.Refresh.LocalRulesOnly && p.doc.Refresh.LocalRulesOnly {
		result.Warnings = append(result.Warnings, "停用远程规则后会清除规则快照，保留规则集定义。")
	}
	remote := remotes(p.doc)
	for name, snap := range p.snapshots {
		if r, ok := remote[name]; !ok || r.key != snap.Key {
			delete(p.snapshots, name)
		} else if r.source != nil && snap.Body != "" && (c.Restore != 0 || c.Document != "") {
			count, err := r.check(snap.Body)
			if err != nil {
				return result, fmt.Errorf("来源 %s：%w", name, err)
			}
			snap.Count = count
			p.snapshots[name] = snap
		}
	}
	if set := c.RuleSet; set != nil {
		if set.Fetch {
			r, ok := remote[set.Name]
			if !ok || r.rule == nil {
				return result, errors.New("请先启用远程规则并填写地址")
			}
			snap, err := s.fetch(ctx, r)
			if err != nil {
				return result, err
			}
			p.snapshots[set.Name] = snap
			result.RuleCount = snap.Count
		} else if set.URL == "" {
			result.RuleCount, err = engine.RuleCount(engine.RuleSet{Rules: set.Rules}, "")
			if err != nil {
				return result, err
			}
		}
	}
	if c.Source != nil {
		src := *c.Source
		result.SourceID = src.Name
		if r, ok := remote[src.Name]; ok {
			snap, err := s.fetch(ctx, r)
			if err != nil {
				return result, err
			}
			p.snapshots[src.Name] = snap
		}
	}
	next := &state{id: v.id, doc: p.doc, snapshots: p.snapshots}
	if c.Source != nil || c.Subscription != nil {
		kind, name := "providers", result.SourceID
		if c.Source == nil {
			kind, name = "subscriptions", result.SubscriptionID
		}
		inspection, err := next.inspectNodes(kind, name)
		if err != nil {
			return result, err
		}
		if len(inspection.Nodes) == 0 {
			return result, errors.New("没有可用节点，请检查来源内容和筛选条件")
		}
		result.Nodes = len(inspection.Nodes)
		for _, src := range inspection.Sources {
			result.Skipped += src.Skipped
		}
		result.Inspection = &inspection
	}
	now := time.Now().Unix()
	before, err := v.rules(now)
	if err != nil {
		return result, err
	}
	after, err := next.rules(now)
	if err != nil {
		return result, err
	}
	hosts := map[string]bool{}
	for _, e := range v.doc.Expectations {
		hosts[e.Host] = true
	}
	for _, e := range p.doc.Expectations {
		hosts[e.Host] = true
	}
	for _, o := range slices.Concat(v.doc.Overrides, p.doc.Overrides) {
		hosts[o.Host] = true
	}
	if o := c.Override; o != nil && o.Target != "" {
		if r := after.Resolve(o.Host); r.Override == nil || r.Override.Host != o.Host {
			return result, fmt.Errorf("更早的「%s」规则已命中，个人规则无法改变这个域名", r.Set)
		}
	}
	for _, host := range slices.Sorted(maps.Keys(hosts)) {
		a, b := before.Resolve(host), after.Resolve(host)
		if a.Target != b.Target || c.Override != nil && host == c.Override.Host {
			result.Effects = append(result.Effects, Effect{Host: host, Before: a.Target, After: b.Target})
		}
	}
	if n := len(after.Resolve("").Missing); n > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("%d 份远程规则尚无快照，预览只用已知规则。", n))
	}
	for _, src := range v.doc.Sources {
		if !exists(p.doc, "providers", src.Name) {
			result.Warnings = append(result.Warnings, "删除来源 "+src.Name+" 和关联分享链接。")
		}
	}
	for _, sub := range v.doc.Subscriptions {
		if !exists(p.doc, "subscriptions", sub.Name) {
			result.Warnings = append(result.Warnings, "删除订阅 "+sub.Name+" 和关联分享链接。")
		}
	}
	for _, set := range v.doc.RuleSets {
		if !exists(p.doc, "rules", set.Name) {
			result.Warnings = append(result.Warnings, "删除规则集 "+set.Name+" 和关联的分享链接。")
		}
	}
	batches := next.batches()
	for _, sub := range p.doc.Subscriptions {
		count := 0
		for _, name := range sub.Sources {
			count += len(batches[name])
		}
		result.Counts[sub.Name] = count
		if count == 0 {
			if c.Subscription != nil && c.Subscription.Name == sub.Name {
				return result, errors.New("这份订阅还没有可用节点，请先刷新来源")
			}
			result.Warnings = append(result.Warnings, "订阅 "+sub.Name+" 暂无可用节点。")
			continue
		}
		selected := next.forSubscription(sub)
		rules, err := selected.rules(now)
		if err != nil {
			return result, err
		}
		body, err := engine.Compose(selected.doc, sub, batches, rules.Lines())
		if err != nil {
			return result, err
		}
		if s.kernel != nil {
			if err = s.kernel.Check(ctx, body); err != nil {
				return result, fmt.Errorf("订阅 %s：%w", sub.Name, err)
			}
			result.Checked++
		}
	}
	result.Key = rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != v {
		return result, conflict
	}
	for key, old := range s.drafts {
		if time.Now().After(old.expires) || old.base != v {
			delete(s.drafts, key)
		}
	}
	if len(s.drafts) >= 12 {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(s.drafts)), func(a, b string) int { return s.drafts[a].expires.Compare(s.drafts[b].expires) })
		delete(s.drafts, oldest)
	}
	p.expires = time.Now().Add(5 * time.Minute)
	for _, o := range slices.Concat(v.doc.Overrides, p.doc.Overrides) {
		if o.ExpiresAt > now && o.ExpiresAt < p.expires.Unix() {
			p.expires = time.Unix(o.ExpiresAt, 0)
		}
	}
	s.drafts[result.Key] = p
	return result, nil
}
