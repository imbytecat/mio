package profile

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
// refuse the config, or keep Mio from compiling it; warnings point at things
// that are probably mistakes.
//
// placed is what Place gives for the providers whose nodes Mio knows. Their
// nodes can be named like any outbound: as group members, rule targets and
// dialers. While the nodes of a source are not known yet, a name nothing
// else has may be one of them, which is only a warning.
func (c *Config) Check(placed map[string][]ProviderNode) []Diagnostic {
	d := &checker{c: c, out: slices.Clone(c.Problems), placed: placed, nodeOf: map[string]string{}, named: map[string]bool{}}
	d.names()
	d.proxies()
	d.groups()
	d.rules()
	d.proxyProviders()
	d.ruleProviders()
	if d.out == nil {
		d.out = []Diagnostic{}
	}
	return d.out
}

type checker struct {
	c   *Config
	out []Diagnostic
	// outbounds are the names a rule target or group member can be, by
	// kind: builtin, proxy, node or group.
	outbounds map[string]string
	placed    map[string][]ProviderNode
	// nodeOf names the provider of every node it places.
	nodeOf map[string]string
	// pending names the providers whose nodes are not known yet.
	pending []string
	// named holds the outbounds the config names somewhere.
	named map[string]bool
}

func (d *checker) add(level string, line int, msg string, path ...any) {
	d.out = append(d.out, Diagnostic{Level: level, Path: path, Line: line, Message: msg})
}

// outbound checks a name the config uses as an outbound. msg says it is
// missing, which is certain only once the nodes of every source are known.
func (d *checker) outbound(name string, line int, msg string, path ...any) {
	d.named[name] = true
	if _, ok := d.outbounds[name]; ok {
		return
	}
	if len(d.pending) > 0 {
		d.add("warning", line, fmt.Sprintf("%s，来源「%s」尚未下载完成，暂无法确认", msg, strings.Join(d.pending, "」「")), path...)
		return
	}
	d.add("error", line, msg, path...)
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
		d.outbounds[g.Name] = "group"
	}
	// Place gives nodes names nothing else has.
	for _, p := range d.c.ProxyProviders {
		nodes, known := d.placed[p.Name]
		if _, ok := p.Library(); ok && !known {
			d.pending = append(d.pending, p.Name)
		}
		for _, n := range nodes {
			d.outbounds[n.As] = "node"
			d.nodeOf[n.As] = p.Name
		}
	}
}

// proxies checks the nodes written into the config, which have to move into
// the node library.
func (d *checker) proxies() {
	if len(d.c.Proxies) == 0 {
		return
	}
	for i, p := range d.c.Proxies {
		if p.Type == "" && p.Name != "" {
			d.add("error", p.Line, fmt.Sprintf("节点 %s 缺少 type", p.Name), "proxies", i)
		}
	}
	line := lookup(d.c.root, "proxies").Line
	if why := unadoptableProxies(d.c.Proxies); why != "" {
		d.add("error", line, fmt.Sprintf("配置包含 %d 个内联节点，%s，请修正后导入节点库", len(d.c.Proxies), why), "proxies")
		return
	}
	d.out = append(d.out, Diagnostic{Level: "error", Path: []any{"proxies"}, Line: line, Fix: FixAdopt,
		Message: fmt.Sprintf("配置包含 %d 个内联节点，请先导入节点库", len(d.c.Proxies))})
}

func validURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// libraryKeys are what an entry using a source of the library may say: the
// rest is the source's, in the library.
var libraryKeys = []string{"type", "url", "dialer-proxy", "filter", "exclude-filter", "exclude-type", "override"}

func (p ProxyProvider) validateRefinement() error {
	if slices.Contains(p.Keys, "override") && p.Override == nil {
		return fmt.Errorf("override 需要一组键值")
	}
	for _, k := range slices.Sorted(maps.Keys(p.Override)) {
		v := p.Override[k]
		switch {
		case slices.Contains(overrideSettings, k):
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("override.%s 需要 true 或 false", k)
			}
		case k == "additional-prefix" || k == "additional-suffix":
			if _, ok := v.(string); !ok {
				return fmt.Errorf("override.%s 需要字符串", k)
			}
		case k == "proxy-name":
			rules, ok := v.([]any)
			if !ok {
				return fmt.Errorf("override.proxy-name 需要重命名规则列表")
			}
			for _, item := range rules {
				m, _ := item.(map[string]any)
				_, target := m["target"].(string)
				if pattern, ok := m["pattern"].(string); !ok || pattern == "" || !target {
					return fmt.Errorf("重命名规则需要填写 pattern 和 target")
				}
			}
		default:
			return fmt.Errorf("不支持 override.%s", k)
		}
	}
	_, err := node.Process(nil, p.NodeRules())
	return err
}

func (d *checker) proxyProviders() {
	// Through whose nodes the nodes of a provider connect.
	via := map[string]string{}
	for _, p := range d.c.ProxyProviders {
		if _, ok := p.Library(); ok && p.DialerProxy != "" {
			d.outbound(p.DialerProxy, p.Line, fmt.Sprintf("%s 的前置代理 %s 不存在", p.Name, p.DialerProxy), "proxy-providers", p.Name)
			if from, ok := d.nodeOf[p.DialerProxy]; ok {
				via[p.Name] = from
			}
		}
	}
	all := slices.ContainsFunc(d.c.Groups, func(g Group) bool { return g.IncludeAll || g.IncludeAllProviders })
	for _, p := range d.c.ProxyProviders {
		path := []any{"proxy-providers", p.Name}
		if p.Slot() {
			d.out = append(d.out, Diagnostic{Code: MissingSource, Level: "error", Path: path, Line: p.Line,
				Message: fmt.Sprintf("%s 尚未关联节点来源，请在「节点」页选择来源", p.Name)})
			continue
		}
		if _, ok := p.Library(); !ok {
			if why := unadoptableProvider(p); why != "" {
				d.add("error", p.Line, fmt.Sprintf("节点来源 %s %s，无法导入节点库，请修改或删除", p.Name, why), path...)
				continue
			}
			d.out = append(d.out, Diagnostic{Level: "error", Path: path, Line: p.Line, Fix: FixAdopt,
				Message: fmt.Sprintf("节点来源 %s 为内联定义，请先导入节点库", p.Name)})
			continue
		}
		if extra := slices.DeleteFunc(slices.Clone(p.Keys), func(k string) bool { return slices.Contains(libraryKeys, k) }); len(extra) > 0 {
			d.add("error", p.Line, fmt.Sprintf("%s 引用节点库时不支持 %s，请在节点库管理来源", p.Name, strings.Join(extra, "、")), path...)
		}
		if err := p.validateRefinement(); err != nil {
			d.add("error", p.Line, fmt.Sprintf("%s：%s", p.Name, err), path...)
		} else if nodes, known := d.placed[p.Name]; known && len(nodes) == 0 && (p.Filter != "" || p.ExcludeFilter != "" || p.ExcludeType != "") {
			d.add("error", p.Line, p.Name+" 在当前配置中无匹配节点，请调整筛选条件", path...)
		}
		used := all || slices.ContainsFunc(d.c.Groups, func(g Group) bool { return slices.Contains(g.Use, p.Name) }) ||
			slices.ContainsFunc(d.placed[p.Name], func(n ProviderNode) bool { return d.named[n.As] })
		if _, known := d.placed[p.Name]; !used && known {
			d.out = append(d.out, Diagnostic{Code: UnusedSource, Level: "warning", Path: path, Line: p.Line,
				Message: fmt.Sprintf("%s 的节点未被策略组引用", p.Name)})
		}
	}
	// Nodes that connect through their own source, at the end of the day,
	// never connect.
	reported := map[string]bool{}
	for _, p := range d.c.ProxyProviders {
		chain := []string{p.Name}
		for at, ok := via[p.Name]; ok && !reported[p.Name]; at, ok = via[at] {
			chain = append(chain, at)
			if at == p.Name {
				msg := fmt.Sprintf("%s 的节点不能将同一来源的节点设为前置代理", p.Name)
				if len(chain) > 2 {
					msg = "前置代理循环：" + strings.Join(chain, " → ")
				}
				for _, name := range chain {
					reported[name] = true
				}
				d.add("error", p.Line, msg, "proxy-providers", p.Name)
				break
			}
			if len(chain) > len(via)+1 {
				break // a circle further along, reported from one of its providers
			}
		}
	}
}

func (d *checker) member(name string, line int, path ...any) {
	if _, ok := d.outbounds[name]; !ok && d.c.ProxyProvider(name) != nil {
		d.add("error", line, fmt.Sprintf("%s 为代理集合，请通过 use 引用", name), path...)
		return
	}
	d.outbound(name, line, fmt.Sprintf("成员 %s 不存在", name), path...)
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
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 不能引用自身", g.Name), append(path, "proxies", j)...)
				continue
			}
			d.member(m, g.Line, append(path, "proxies", j)...)
		}
		for j, name := range g.Use {
			if d.c.ProxyProvider(name) == nil {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 使用的节点来源 %s 不存在", g.Name, name), append(path, "use", j)...)
			}
		}
		if len(g.Proxies) == 0 && len(g.Use) == 0 && !g.IncludeAll && !g.IncludeAllProxies && !g.IncludeAllProviders {
			d.add("error", g.Line, fmt.Sprintf("策略组 %s 未配置成员，请设置 proxies、use 或启用 include-all", g.Name), path...)
		}
		// All proxies are the ones written into the config, which have to
		// move into the library.
		if g.IncludeAllProxies && !g.IncludeAll && !g.IncludeAllProviders && len(d.c.Proxies) == 0 {
			d.add("warning", g.Line, fmt.Sprintf("策略组 %s 的 include-all-proxies 仅包含内联节点。请使用 include-all 或 use 引用节点库中的节点", g.Name), path...)
		}
		for _, key := range []struct{ value, label string }{{g.Filter, "filter"}, {g.ExcludeFilter, "exclude-filter"}} {
			if _, err := node.ParsePatterns(key.value); err != nil {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 的 %s：%s", g.Name, key.label, err.Error()), path...)
			}
		}
		if g.EmptyFallback != "" {
			if d.outbounds[g.EmptyFallback] == "group" {
				d.add("error", g.Line, fmt.Sprintf("策略组 %s 的 empty-fallback 需要是节点或内置出口", g.Name), path...)
			} else {
				d.outbound(g.EmptyFallback, g.Line, fmt.Sprintf("策略组 %s 的 empty-fallback %s 不存在", g.Name, g.EmptyFallback), path...)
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
	used := d.c.ruleSetRefs()
	for _, p := range d.c.RuleProviders {
		path := []any{"rule-providers", p.Name}
		if _, ok := p.Library(); ok {
			if !used[p.Name] {
				d.add("warning", p.Line, fmt.Sprintf("规则集 %s 未被引用", p.Name), path...)
			}
			continue
		}
		if why := unadoptable(p); why != "" {
			d.add("error", p.Line, fmt.Sprintf("规则集 %s %s，无法导入规则库，请修改或删除", p.Name, why), path...)
			continue
		}
		d.out = append(d.out, Diagnostic{Level: "error", Path: path, Line: p.Line, Fix: FixAdopt,
			Message: fmt.Sprintf("规则集 %s 为内联定义，请先导入规则库", p.Name)})
	}
}

// Legacy imports can group runs of these individual conditions into sets.
// Rules written in the panel are kept directly in the profile.
var localRules = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true, "IP-CIDR": true, "IP-CIDR6": true,
	"PROCESS-NAME": true, "PROCESS-PATH": true, "DST-PORT": true,
}

var directRules = map[string]bool{"RULE-SET": true, "GEOSITE": true, "GEOIP": true, "MATCH": true}

func (d *checker) rules() {
	matchAt := -1
	for i, r := range d.c.Rules {
		path := []any{"rules", i}
		if r.Err != "" {
			d.add("error", r.Line, r.Err, path...)
			continue
		}
		if matchAt >= 0 {
			d.add("warning", r.Line, "MATCH 之后的规则不会生效", path...)
		}
		switch {
		case r.Type == "MATCH":
			if matchAt < 0 {
				matchAt = i
			}
		case r.Type == "RULE-SET":
			if d.c.RuleProvider(r.Payload) == nil {
				d.add("error", r.Line, fmt.Sprintf("规则集 %s 不存在", r.Payload), path...)
			}
		case directRules[r.Type] || localRules[r.Type]:
		case setLine(r) != "":
			d.out = append(d.out, Diagnostic{Level: "error", Path: path, Line: r.Line, Fix: FixAdopt,
				Message: fmt.Sprintf("%s 规则需通过规则集引用", r.Type)})
		default:
			d.add("error", r.Line, "不支持此复合规则，请改用单一条件或规则集", path...)
		}
		d.outbound(r.Target, r.Line, fmt.Sprintf("出口 %s 不存在", r.Target), path...)
	}
	if len(d.c.Rules) > 0 && matchAt < 0 {
		d.add("warning", 0, "未设置 MATCH 规则，未匹配的连接将直连", "rules")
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
