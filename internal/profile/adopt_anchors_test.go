package profile

import "testing"

// What entries share through anchors and merge keys they go on sharing, with
// the change made where it is written.
func TestAdoptKeepsSharing(t *testing.T) {
	const nodes = "proxies:\n  - {name: n, type: direct}\n"
	const own = "proxy-providers:\n  nodes: {type: http, url: mio://sources/n1}\n"
	for _, c := range []struct{ name, text, want string }{
		{"members", "auto: &auto {type: select, include-all-proxies: true}\n" + nodes + `proxy-groups:
  - {<<: *auto, name: A}
  - {<<: *auto, name: B, hidden: true}
`, "auto: &auto {type: select, use: [nodes]}\n" + own + `proxy-groups:
  - {<<: *auto, name: A}
  - {<<: *auto, name: B, hidden: true}
`},
		{"mappings only groups merge, also through each other", `a: &a {type: url-test, include-all-proxies: true}
defaults:
  b: &b {<<: *a, hidden: true}
` + nodes + `proxy-groups:
  - {<<: *b, name: A}
  - {<<: *a, name: B}
`, `a: &a {type: url-test, use: [nodes]}
defaults:
  b: &b {<<: *a, hidden: true}
` + own + `proxy-groups:
  - {<<: *b, name: A}
  - {<<: *a, name: B}
`},
		{"a mapping something else merges as well", `base: &base {interval: 300, include-all-proxies: true}
experimental: {<<: *base}
` + nodes + `proxy-groups:
  - {<<: *base, name: A, type: url-test}
`, `base: &base {interval: 300, include-all-proxies: true}
experimental: {<<: *base}
` + own + `proxy-groups:
  - {interval: 300, use: [nodes], name: A, type: url-test}
`},
		{"several merged at once, with members of their own", `x: &x {include-all-proxies: true}
y: &y {type: select, include-all-providers: true}
` + nodes + `proxy-groups:
  - {<<: [*x, *y], name: A}
  - {<<: [*y, *x], name: B, proxies: [" n ", DIRECT]}
  - {<<: *x, name: C, icon: c, type: select}
`, `x: &x {use: [nodes]}
` + own + `proxy-groups:
  - {include-all: true, type: select, name: A}
  - {type: select, include-all: true, name: B, proxies: ["n", DIRECT]}
  - {<<: *x, name: C, icon: c, type: select}
`},
		{"groups that take after another", nodes + `proxy-groups:
  - &a
    name: A
    type: select # 类型
    # 自己的
    include-all-proxies: true
    proxies: &list
      - DIRECT
      - " n " # 家宽
  - <<: *a # 同上
    name: B
    icon: b
  - name: C
    type: select
    proxies: *list # 一样
    hidden: true
`, own + `proxy-groups:
  - &a
    name: A
    type: select # 类型
    # 自己的
    use: [nodes]
    proxies: &list
      - DIRECT
      - "n" # 家宽
  - <<: *a # 同上
    name: B
    icon: b
  - name: C
    type: select
    proxies: *list # 一样
    hidden: true
`},
		{"next to what is merged at the top", `x: &x {type: select, include-all-proxies: true}
top: &top {mode: rule, tcp-concurrent: true}
<<: *top
` + nodes + `proxy-groups:
  - {<<: *x, name: A, proxies: [DIRECT]}
`, `x: &x {type: select, use: [nodes]}
mode: rule
tcp-concurrent: true
` + own + `proxy-groups:
  - {<<: *x, name: A, proxies: [DIRECT]}
`},
		{"names nobody needs any more", `sets: &sets {type: http, behavior: domain, interval: &day 86400}
rule-providers:
  a: {<<: *sets, url: "https://a.test/a"}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: *day}
  - {name: B, type: url-test, proxies: [DIRECT], url: &url "https://b.test"}
experimental:
  x: *url
`, `sets: {type: http, behavior: domain, interval: &day 86400}
rule-providers:
  a: {type: http, url: mio://rulesets/s1}
proxy-groups:
  - {name: A, type: url-test, proxies: [DIRECT], interval: *day}
  - {name: B, type: url-test, proxies: [DIRECT], url: &url "https://b.test"}
experimental:
  x: *url
`},
		{"one of the names in what is still shared", `base: &base {type: url-test, interval: &often 300}
rule-providers:
  a: {type: http, behavior: domain, url: "https://a.test/a", interval: *often}
proxy-groups:
  - {<<: *base, name: A, proxies: [DIRECT]}
  - {<<: *base, name: B, proxies: [DIRECT]}
`, `base: &base {type: url-test, interval: 300}
rule-providers:
  a: {type: http, url: mio://rulesets/s1}
proxy-groups:
  - {<<: *base, name: A, proxies: [DIRECT]}
  - {<<: *base, name: B, proxies: [DIRECT]}
`},
		{"how nodes are tested, from their provider", `base: &base {type: url-test, use: [p]}
proxy-providers:
  p: {type: http, url: "https://a.test/sub", health-check: {enable: true, url: https://cp.test/204, interval: 60, lazy: false}}
proxy-groups:
  - {<<: *base, name: A}
  - {<<: *base, name: B, interval: 30}
`, `base: &base {type: url-test, use: [p], url: https://cp.test/204, interval: 60, lazy: false}
proxy-providers:
  p: {type: http, url: mio://sources/n1}
proxy-groups:
  - {<<: *base, name: A}
  - {<<: *base, name: B, interval: 30}
`},
	} {
		t.Run(c.name, func(t *testing.T) { diff(t, adoptText(t, &library{}, c.text), c.want) })
	}
}
