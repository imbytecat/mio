package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var pathName = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,39}$")
var ruleSetID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$")
var Builtins = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE"}

type names map[string]bool

func (m names) add(name string) bool {
	if name == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, ",\r\n") || m[name] {
		return false
	}
	m[name] = true
	return true
}

func Validate(d *Document) error {
	if d.Version != documentVersion {
		return errDocumentVersion
	}
	if len(d.Policies) == 0 {
		return errors.New("请至少配置一套策略")
	}
	if d.Refresh.Nodes < 1 || d.Refresh.Rules < 1 || d.Refresh.Nodes > 10080 || d.Refresh.Rules > 10080 {
		return errors.New("刷新间隔需要在 1 到 10080 分钟之间")
	}
	if _, err := json.Marshal(d); err != nil {
		return errors.New("请检查配置中是否有非文本键或无效数字")
	}
	for _, key := range []string{"proxies", "proxy-groups", "proxy-providers", "rule-providers", "rules"} {
		if _, ok := d.Mihomo[key]; ok {
			return fmt.Errorf("基础配置不能覆盖自动生成的 %s", key)
		}
	}
	if d.Tailnet != "" && !bareDomain.MatchString(d.Tailnet) {
		return errors.New("Tailnet 域名无效")
	}
	roles, pools, policies, groups := names{}, names{}, names{}, names{}
	target := func(v string) bool { return groups[v] || slices.Contains(Builtins, v) }
	for _, g := range d.Groups {
		if target(g.Name) || g.Name == "GLOBAL" || !groups.add(g.Name) || (g.Type != "select" && g.Type != "url-test") || g.Tolerance != nil && (*g.Tolerance < 0 || *g.Tolerance > 10000) {
			return fmt.Errorf("代理组 %s 的名称、类型或容差无效", g.Name)
		}
	}
	for _, r := range d.Roles {
		if !roles.add(r.Name) || r.Via != "" && !groups[r.Via] {
			return fmt.Errorf("角色 %s 重名或前置代理不存在", r.Name)
		}
	}
	for _, p := range d.Pools {
		if !pools.add(p.Name) || p.Country != "" && flag(p.Country) == "" {
			return fmt.Errorf("节点池 %s 名称或国家无效", p.Name)
		}
		for _, name := range slices.Concat(p.Roles, p.Except) {
			if !roles[name] {
				return fmt.Errorf("节点池 %s 引用了未知角色 %s", p.Name, name)
			}
		}
	}
	for _, g := range d.Groups {
		if g.Pool != "" && !pools[g.Pool] {
			return fmt.Errorf("代理组 %s 引用了未知节点池", g.Name)
		}
	}
	for _, p := range d.Policies {
		if !policies.add(p.Name) {
			return errors.New("策略名称重复或为空")
		}
		for g := range p.Groups {
			if !groups[g] {
				return fmt.Errorf("策略 %s 引用了未知代理组 %s", p.Name, g)
			}
		}
		edges := map[string][]string{}
		for _, g := range groupsFor(d, p, nil) {
			name := g["name"].(string)
			for _, next := range g["proxies"].([]string) {
				if !target(next) {
					return fmt.Errorf("代理组 %s 引用了未知选项 %s", name, next)
				}
				if groups[next] {
					edges[name] = append(edges[name], next)
				}
			}
		}
		seen := map[string]int{}
		var cycle func(string) bool
		cycle = func(name string) bool {
			if seen[name] > 0 {
				return seen[name] == 1
			}
			seen[name] = 1
			if slices.ContainsFunc(edges[name], cycle) {
				return true
			}
			seen[name] = 2
			return false
		}
		for name := range edges {
			if cycle(name) {
				return fmt.Errorf("策略 %s 中的代理组 %s 存在循环引用", p.Name, name)
			}
		}
	}
	sources, subs, sets, sections := names{}, names{}, names{}, names{}
	for _, s := range d.Sources {
		if !sources.add(s.Name) || !pathName.MatchString(s.Name) {
			return errors.New("来源标识重复或无效，请用小写字母、数字和连字符，最多 40 位")
		}
		if !roles[s.Role] {
			return fmt.Errorf("来源 %s 的角色不存在", s.Name)
		}
		address, err := SourceURL(s)
		if err != nil {
			return fmt.Errorf("来源 %s：%w", s.Name, err)
		}
		if address == "" {
			nodes, _, err := Nodes(s, "")
			if err != nil {
				return fmt.Errorf("来源 %s：%w", s.Name, err)
			}
			if len(nodes) == 0 {
				return fmt.Errorf("来源 %s 筛选后没有可用节点", s.Name)
			}
		}
	}
	for _, group := range d.Groups {
		seen := names{}
		for _, id := range group.Sources {
			if !sources[id] || !seen.add(id) {
				return fmt.Errorf("代理组 %s 的来源 %s 不存在或重复", group.Name, id)
			}
		}
	}
	for _, s := range d.Subscriptions {
		if !subs.add(s.Name) || !pathName.MatchString(s.Name) {
			return errors.New("订阅标识重复或无效，请用小写字母、数字和连字符，最多 40 位")
		}
		if !policies[s.Policy] || len(s.Sources) == 0 {
			return fmt.Errorf("订阅 %s 请选策略和至少一个来源", s.Name)
		}
		used := names{}
		for _, name := range s.Sources {
			if !sources[name] || !used.add(name) {
				return fmt.Errorf("订阅 %s 引用的来源 %s 不存在或重复", s.Name, name)
			}
		}
	}
	for _, s := range d.RuleSets {
		if !ruleSetID.MatchString(s.Name) || !sets.add(s.Name) || sources[s.Name] {
			return fmt.Errorf("规则集 %s 标识无效或与已有名称冲突", s.Name)
		}
		if s.URL != "" {
			u, err := url.Parse(s.URL)
			if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || s.Rules != "" || !ruleFormat(s.Format) {
				return fmt.Errorf("规则集 %s 请检查网址和下载格式", s.Name)
			}
		} else if s.Format != "" {
			return fmt.Errorf("规则集 %s 缺少下载地址", s.Name)
		} else if _, err := RuleCount(s, ""); err != nil {
			return fmt.Errorf("规则集 %s：%w", s.Name, err)
		}
	}
	personal := false
	for _, s := range d.Sections {
		if personal && s.BeforeOverrides {
			return errors.New("优先于个人规则的分流层需要连续放在最前面")
		}
		if !s.BeforeOverrides {
			personal = true
		}
		if !sections.add(s.Name) {
			return errors.New("分流层名称为空或重复")
		}
		for i, r := range s.Routes {
			if !target(r.Target) {
				return fmt.Errorf("分流层 %s 的出口 %s 不存在", s.Name, r.Target)
			}
			if r.Rule != "" {
				if r.Set != "" || strings.ContainsAny(r.Rule, "\r\n\x00") {
					return errors.New("每条分流只能引用一个规则集或填写一条匹配条件")
				}
				if _, err := parsePredicate(r.Rule, 0); err != nil {
					return fmt.Errorf("分流层 %s 第 %d 条：%w", s.Name, i+1, err)
				}
			} else if !sets[r.Set] {
				return fmt.Errorf("分流层 %s 的规则集 %s 不存在", s.Name, r.Set)
			}
		}
	}
	for _, sub := range d.Subscriptions {
		for _, id := range sub.Groups {
			if !groups[id] {
				return fmt.Errorf("配置 %s 引用的代理组 %s 不存在", sub.Name, id)
			}
		}
		for _, id := range sub.Sections {
			if !sections[id] {
				return fmt.Errorf("配置 %s 引用的分流分组 %s 不存在", sub.Name, id)
			}
		}
	}
	if !target(d.Fallback.China) || !target(d.Fallback.Other) {
		return errors.New("兜底出口不存在")
	}
	overrides, checks := names{}, names{}
	for _, o := range d.Overrides {
		host, err := NormalizeHost(o.Host)
		if err != nil || o.Host != host || !overrides.add(host) || !target(o.Target) || o.ExpiresAt < 0 {
			return errors.New("个人规则的域名重复、格式有误或出口不存在")
		}
	}
	for _, e := range d.Expectations {
		host, err := NormalizeHost(e.Host)
		if err != nil || e.Host != host || !checks.add(host) || e.Target != nil && !target(*e.Target) {
			return fmt.Errorf("检查域名 %s 重复、格式有误或出口不存在", e.Host)
		}
	}
	return nil
}
