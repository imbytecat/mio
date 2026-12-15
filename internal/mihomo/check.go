package mihomo

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/node"
)

var groupTypes = []string{"select", "url-test", "fallback", "load-balance"}

// Check returns structural and semantic problems. Errors would make Mihomo
// refuse the config; warnings point at things that are probably mistakes.
func (c *Config) Check() []Diagnostic {
	d := &checker{c: c, out: slices.Clone(c.Problems)}
	d.names()
	d.proxies()
	d.proxyProviders()
	d.groups()
	d.ruleProviders()
	d.rules()
	if d.out == nil {
		d.out = []Diagnostic{}
	}
	return d.out
}

type checker struct {
	c   *Config
	out []Diagnostic
	// outbound names usable as a rule target or group member
	outbounds map[string]string
}

func (d *checker) add(level string, line int, msg string, path ...any) {
	d.out = append(d.out, Diagnostic{Level: level, Path: path, Line: line, Message: msg})
}

func (d *checker) names() {
	d.outbounds = map[string]string{}
	for _, b := range Builtins {
		d.outbounds[b] = "builtin"
	}
	for i, p := range d.c.Proxies {
		if p.Name == "" {
			d.add("error", p.Line, "节点缺少 name", "proxies", i)
			continue
		}
		if kind, taken := d.outbounds[p.Name]; taken {
			if kind == "builtin" {
				d.add("error", p.Line, fmt.Sprintf("节点不能命名为内置出口 %s", p.Name), "proxies", i)
			} else {
				d.add("error", p.Line, fmt.Sprintf("节点名称 %s 重复", p.Name), "proxies", i)
			}
			continue
		}
		d.outbounds[p.Name] = "proxy"
	}
	for i, g := range d.c.Groups {
		if g.Name == "" {
			d.add("error", g.Line, "策略组缺少 name", "proxy-groups", i)
			continue
		}
		if kind, taken := d.outbounds[g.Name]; taken {
			what := map[string]string{"builtin": "内置出口", "proxy": "节点", "group": "策略组"}[kind]
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 与%s重名", g.Name, what), "proxy-groups", i)
			continue
		}
		// The group's own members become a provider named after the group.
		if d.c.ProxyProvider(g.Name) != nil && (len(g.Proxies) > 0 || g.IncludeAll || g.IncludeAllProxies) {
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 与代理集合重名", g.Name), "proxy-groups", i)
		}
		d.outbounds[g.Name] = "group"
	}
}

func (d *checker) proxies() {
	dialers := map[string]string{}
	for i, p := range d.c.Proxies {
		if p.Type == "" {
			d.add("error", p.Line, fmt.Sprintf("节点 %s 缺少 type", p.Name), "proxies", i)
		}
		if dialer := str(p.Spec["dialer-proxy"]); dialer != "" {
			if _, ok := d.outbounds[dialer]; !ok {
				d.add("error", p.Line, fmt.Sprintf("节点 %s 的前置代理 %s 不存在", p.Name, dialer), "proxies", i)
			} else if dialer == p.Name {
				d.add("error", p.Line, fmt.Sprintf("节点 %s 不能把自己作为前置代理", p.Name), "proxies", i)
			} else {
				dialers[p.Name] = dialer
			}
		}
	}
	// Mihomo refuses chains that come back to where they started.
	reported := map[string]bool{}
	for i, p := range d.c.Proxies {
		chain := []string{p.Name}
		for next, ok := dialers[p.Name]; ok; next, ok = dialers[next] {
			chain = append(chain, next)
			if next == p.Name {
				if !reported[p.Name] {
					for _, n := range chain {
						reported[n] = true
					}
					d.add("error", p.Line, "前置代理循环："+strings.Join(chain, " → "), "proxies", i)
				}
				break
			}
			if len(chain) > len(dialers)+1 {
				break
			}
		}
	}
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (d *checker) proxyProviders() {
	used := map[string]bool{}
	all := false
	for _, g := range d.c.Groups {
		all = all || g.IncludeAll || g.IncludeAllProviders
		for _, name := range g.Use {
			used[name] = true
		}
	}
	for _, p := range d.c.ProxyProviders {
		path := []any{"proxy-providers", p.Name}
		switch p.Type {
		case "http":
			if !validURL(p.URL) {
				d.add("error", p.Line, fmt.Sprintf("代理集合 %s 需要完整的 http(s) 订阅地址", p.Name), path...)
			}
		case "file":
			d.add("error", p.Line, fmt.Sprintf("代理集合 %s 是设备上的文件，Mio 无法把它编译进配置，请改用 http 或 inline", p.Name), path...)
		case "inline":
			if len(p.Payload) == 0 {
				d.add("warning", p.Line, fmt.Sprintf("代理集合 %s 还没有节点", p.Name), path...)
			}
			d.payload(p)
		case "":
			d.add("error", p.Line, fmt.Sprintf("代理集合 %s 缺少 type（http 或 inline）", p.Name), path...)
		default:
			d.add("error", p.Line, fmt.Sprintf("代理集合 %s 的 type 只能是 http 或 inline", p.Name), path...)
		}
		for _, key := range []struct{ value, label string }{{p.Filter, "filter"}, {p.ExcludeFilter, "exclude-filter"}} {
			if _, err := node.ParsePatterns(key.value); err != nil {
				d.add("error", p.Line, fmt.Sprintf("代理集合 %s 的 %s：%s", p.Name, key.label, err.Error()), path...)
			}
		}
		if err := node.CheckOverride(p.Override); err != nil {
			d.add("error", p.Line, fmt.Sprintf("代理集合 %s：%s", p.Name, err.Error()), path...)
		}
		for _, dialer := range []string{p.DialerProxy, str(p.Override["dialer-proxy"])} {
			if dialer == "" {
				continue
			}
			if _, ok := d.outbounds[dialer]; !ok {
				d.add("error", p.Line, fmt.Sprintf("代理集合 %s 的前置代理 %s 不存在", p.Name, dialer), path...)
			}
		}
		if !all && !used[p.Name] {
			d.add("warning", p.Line, fmt.Sprintf("代理集合 %s 没有被任何策略组使用", p.Name), path...)
		}
	}
}

// payload checks the proxies an inline provider lists.
func (d *checker) payload(p ProxyProvider) {
	seen := map[string]bool{}
	for i, m := range p.Payload {
		path := []any{"proxy-providers", p.Name, "payload", i}
		name := str(m["name"])
		if name == "" {
			d.add("error", p.Line, fmt.Sprintf("代理集合 %s 的第 %d 个节点缺少 name", p.Name, i+1), path...)
			continue
		}
		if seen[name] {
			d.add("warning", p.Line, fmt.Sprintf("代理集合 %s 里有多个节点叫 %s，只有第一个生效", p.Name, name), path...)
		}
		seen[name] = true
		if str(m["type"]) == "" {
			d.add("error", p.Line, fmt.Sprintf("节点 %s 缺少 type", name), path...)
		}
		if dialer := str(m["dialer-proxy"]); dialer != "" {
			if _, ok := d.outbounds[dialer]; !ok {
				d.add("error", p.Line, fmt.Sprintf("节点 %s 的前置代理 %s 不存在", name, dialer), path...)
			}
		}
	}
}

func (d *checker) member(name string, line int, path ...any) {
	if _, ok := d.outbounds[name]; !ok {
		if d.c.ProxyProvider(name) != nil {
			d.add("error", line, fmt.Sprintf("%s 是代理集合，请放到 use 而不是 proxies", name), path...)
			return
		}
		d.add("error", line, fmt.Sprintf("成员 %s 不存在", name), path...)
	}
}

func (d *checker) groups() {
	for i, g := range d.c.Groups {
		path := []any{"proxy-groups", i}
		switch {
		case g.Type == "":
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 缺少 type", g.Name), path...)
		case !slices.Contains(groupTypes, g.Type):
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 的类型 %s 无效", g.Name, g.Type), path...)
		}
		for j, m := range g.Proxies {
			if m == g.Name {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 不能包含自己", g.Name), append(path, "proxies", j)...)
				continue
			}
			d.member(m, g.Line, append(path, "proxies", j)...)
		}
		for j, name := range g.Use {
			if d.c.ProxyProvider(name) == nil {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 使用的代理集合 %s 不存在", g.Name, name), append(path, "use", j)...)
			}
		}
		if len(g.Proxies) == 0 && len(g.Use) == 0 && !g.IncludeAll && !g.IncludeAllProxies && !g.IncludeAllProviders {
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 没有成员：添加 proxies、use 或打开 include-all", g.Name), path...)
		}
		for _, key := range []struct{ value, label string }{{g.Filter, "filter"}, {g.ExcludeFilter, "exclude-filter"}} {
			if _, err := node.ParsePatterns(key.value); err != nil {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 的 %s：%s", g.Name, key.label, err.Error()), path...)
			}
		}
		if g.EmptyFallback != "" {
			if kind := d.outbounds[g.EmptyFallback]; kind == "" || kind == "group" {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 的 empty-fallback 需要是节点或内置出口", g.Name), path...)
			}
		}
	}
	d.cycles()
}

// cycles reports groups that reach themselves through members.
func (d *checker) cycles() {
	edges := map[string][]string{}
	for _, g := range d.c.Groups {
		for _, m := range g.Proxies {
			if d.outbounds[m] == "group" && m != g.Name {
				edges[g.Name] = append(edges[g.Name], m)
			}
		}
	}
	state := map[string]int{} // 1 visiting, 2 done
	var stack []string
	reported := map[string]bool{}
	var visit func(string)
	visit = func(n string) {
		state[n] = 1
		stack = append(stack, n)
		for _, next := range edges[n] {
			switch state[next] {
			case 0:
				visit(next)
			case 1:
				start := slices.Index(stack, next)
				loop := append(slices.Clone(stack[start:]), next)
				if !reported[next] {
					reported[next] = true
					i := slices.IndexFunc(d.c.Groups, func(g Group) bool { return g.Name == next })
					d.add("error", d.c.Groups[i].Line, "策略组循环引用："+strings.Join(loop, " → "), "proxy-groups", i)
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = 2
	}
	for _, g := range d.c.Groups {
		if state[g.Name] == 0 {
			visit(g.Name)
		}
	}
}

func (d *checker) ruleProviders() {
	used := map[string]bool{}
	mark := func(rules []Rule) {
		for _, r := range rules {
			for _, name := range r.Providers() {
				used[name] = true
			}
		}
	}
	mark(d.c.Rules)
	for _, rules := range d.c.SubRules {
		mark(rules)
	}
	for _, p := range d.c.RuleProviders {
		path := []any{"rule-providers", p.Name}
		if !validBehavior(p.Behavior) {
			d.add("error", p.Line, fmt.Sprintf("规则集合 %s 的 behavior 需要是 domain、ipcidr 或 classical", p.Name), path...)
		}
		switch p.Format {
		case "", "yaml", "text":
		case "mrs":
			if p.Behavior == "classical" {
				d.add("error", p.Line, fmt.Sprintf("规则集合 %s：mrs 格式只支持 domain 和 ipcidr", p.Name), path...)
			}
		default:
			d.add("error", p.Line, fmt.Sprintf("规则集合 %s 的 format 需要是 yaml、text 或 mrs", p.Name), path...)
		}
		switch p.Type {
		case "http":
			if !validURL(p.URL) {
				d.add("error", p.Line, fmt.Sprintf("规则集合 %s 需要完整的 http(s) 地址", p.Name), path...)
			}
		case "file":
			d.add("error", p.Line, fmt.Sprintf("规则集合 %s 是设备上的文件，Mio 无法把它编译进配置，请改用 http 或 inline", p.Name), path...)
		case "inline":
			if len(p.Payload) == 0 {
				d.add("warning", p.Line, fmt.Sprintf("规则集合 %s 的 payload 是空的", p.Name), path...)
			}
		default:
			d.add("error", p.Line, fmt.Sprintf("规则集合 %s 的 type 需要是 http 或 inline", p.Name), path...)
		}
		if !used[p.Name] {
			d.add("warning", p.Line, fmt.Sprintf("规则集合 %s 没有被任何规则使用", p.Name), path...)
		}
	}
}

func (d *checker) ruleList(rules []Rule, sub bool, path ...any) {
	matchAt := -1
	for i, r := range rules {
		p := append(slices.Clone(path), i)
		if r.Err != "" {
			d.add("error", r.Line, r.Err, p...)
			continue
		}
		if matchAt >= 0 && !sub {
			d.add("warning", r.Line, "MATCH 之后的规则不会生效", p...)
		}
		if r.Type == "MATCH" && matchAt < 0 {
			matchAt = i
		}
		if r.Type == "SUB-RULE" {
			if _, ok := d.c.SubRules[r.Target]; !ok {
				d.add("error", r.Line, fmt.Sprintf("子规则 %s 不存在", r.Target), p...)
			}
		} else if _, ok := d.outbounds[r.Target]; !ok {
			d.add("error", r.Line, fmt.Sprintf("出口 %s 不存在", r.Target), p...)
		}
		for _, name := range r.Providers() {
			if d.c.RuleProvider(name) == nil {
				d.add("error", r.Line, fmt.Sprintf("规则集合 %s 不存在", name), p...)
			}
		}
	}
	if !sub && len(rules) > 0 && matchAt < 0 {
		d.add("warning", 0, "最后没有 MATCH 规则：没命中任何规则的连接会直连", path...)
	}
}

func (d *checker) rules() {
	d.ruleList(d.c.Rules, false, "rules")
	names := slices.Sorted(maps.Keys(d.c.SubRules))
	for _, name := range names {
		d.ruleList(d.c.SubRules[name], true, "sub-rules", name)
	}
}

// Errors reports whether any diagnostic blocks publishing.
func Errors(list []Diagnostic) int {
	n := 0
	for _, d := range list {
		if d.Level == "error" {
			n++
		}
	}
	return n
}
