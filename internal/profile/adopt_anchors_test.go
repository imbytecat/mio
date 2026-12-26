package profile

import "testing"

// What entries share through anchors and merge keys they go on sharing, with
// the change made where it is written.
func TestAdoptKeepsSharing(t *testing.T) {
	const nodes = "proxies:\n  - {name: n, type: direct}\n"
	for _, c := range []struct{ name, text, want string }{
		{"mappings only groups merge, also through each other", `a: &a {type: url-test, lazy: true}
defaults:
  b: &b {<<: *a, hidden: true}
proxy-groups:
  - {<<: *b, name: A, proxies: [DIRECT]}
  - {<<: *a, name: B, proxies: [DIRECT]}
`, `a: &a {type: url-test, mihomo: {lazy: true}}
defaults:
  b: &b {<<: *a, mihomo: {lazy: true, hidden: true}}
proxy-groups:
  - {<<: *b, name: A, proxies: [DIRECT]}
  - {<<: *a, name: B, proxies: [DIRECT]}
`},
		{"a mapping something else merges as well", `base: &base {interval: 300, lazy: true}
proxy-providers:
  a: {<<: *base, type: inline, payload: [x]}
proxy-groups:
  - {<<: *base, name: A, type: url-test, proxies: [DIRECT]}
`, `base: &base {interval: 300, lazy: true}
proxy-providers:
  a: {<<: *base, type: inline, payload: [x]}
proxy-groups:
  - {interval: 300, name: A, type: url-test, proxies: [DIRECT], mihomo: {lazy: true}}
`},
		{"several merged at once, with a setting of its own", `x: &x {hidden: true}
y: &y {lazy: true, hidden: false}
proxy-groups:
  - {<<: [*x, *y], name: A, type: select, proxies: [DIRECT]}
  - {<<: *x, name: B, type: select, proxies: [DIRECT]}
  - {<<: *x, name: C, icon: c, type: select, proxies: [DIRECT]}
`, `x: &x {mihomo: {hidden: true}}
y: &y {mihomo: {lazy: true, hidden: false}}
proxy-groups:
  - {<<: [*x, *y], name: A, type: select, proxies: [DIRECT], mihomo: {hidden: true, lazy: true}}
  - {<<: *x, name: B, type: select, proxies: [DIRECT]}
  - {<<: *x, name: C, type: select, proxies: [DIRECT], mihomo: {hidden: true, icon: c}}
`},
		{"members", "auto: &auto {type: select, include-all-proxies: true}\n" + nodes + `proxy-groups:
  - {<<: *auto, name: A}
  - {<<: *auto, name: B, hidden: true}
`, `auto: &auto {type: select, use: [家里]}
proxy-providers:
  家里: {type: http, url: mio://sources/n1}
proxy-groups:
  - {<<: *auto, name: A}
  - {<<: *auto, name: B, mihomo: {hidden: true}}
`},
		{"groups that take after another", `proxy-groups:
  - &a
    name: A
    type: select # 类型
    # 隐藏
    hidden: true
    proxies: &list
      - DIRECT
      - REJECT
  - <<: *a # 同上
    name: B
    icon: b
  - name: C
    type: select
    proxies: *list # 一样
    hidden: true
`, `proxy-groups:
  - &a
    name: A
    type: select # 类型
    proxies: &list
      - DIRECT
      - REJECT
    mihomo:
      # 隐藏
      hidden: true
  - <<: *a # 同上
    name: B
    mihomo:
      hidden: true
      icon: b
  - name: C
    type: select
    proxies: *list # 一样
    mihomo:
      hidden: true
`},
		{"next to what is merged at the top", `x: &x {type: select, hidden: true}
top: &top {mode: rule, tcp-concurrent: true}
<<: *top
proxy-groups:
  - {<<: *x, name: A, proxies: [DIRECT]}
`, `x: &x {type: select, mihomo: {hidden: true}}
mode: rule
proxy-groups:
  - {<<: *x, name: A, proxies: [DIRECT]}
mihomo:
  tcp-concurrent: true
`},
		{"names nobody needs any more", `sets: &sets {type: http, behavior: domain, interval: &day 86400}
rule-providers:
  a: {<<: *sets, url: "https://a.test/a"}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: *day}
  - {name: B, type: url-test, proxies: [DIRECT], url: &url "https://b.test"}
sing-box:
  x: *url
`, `sets: {type: http, behavior: domain, interval: &day 86400}
rule-providers:
  a: {type: http, url: mio://rulesets/s1}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: *day}
  - {name: B, type: url-test, proxies: [DIRECT], url: &url "https://b.test"}
sing-box:
  x: *url
`},
	} {
		t.Run(c.name, func(t *testing.T) { diff(t, adoptText(t, &library{}, c.text), c.want) })
	}
}
