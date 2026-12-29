import { it, expect } from 'vitest'

import type { RuleSet } from '@/lib/types'

import { changes } from './changes'

const told = (before: string, after: string, library?: RuleSet[]) =>
  changes(before, after, library).map(
    ({ part, done }) => `${part} · ${done.map((one) => one.join(' ').trim()).join('，')}`,
  )

it('tells a local edit from added and removed sources', () => {
  const base = 'proxy-providers:\n  Main: { type: http, url: mio://sources/id }\n'
  const draft =
    'proxy-providers:\n  Main: { type: http, url: mio://sources/id, filter: Hong }\n  Other: { type: http, url: mio://sources/other }\n'
  expect(told(base, draft)).toEqual(['节点来源 · 新增 Other，修改 Main'])
  expect(told(draft, base)).toEqual(['节点来源 · 修改 Main，移除 Other'])
  expect(told(base, base)).toEqual([])
  expect(told(base, base + '# only a comment\n')).toEqual(['格式或注释 · 修改'])
  expect(told(base, base + 'mode: [')).toEqual([])
})

it('tells another name from another thing', () => {
  const groups = (...names: string[]) =>
    `proxy-groups:\n${names.map((name) => `  - { name: ${name}, type: select, proxies: [DIRECT] }\n`).join('')}`
  expect(told(groups('A', 'B'), groups('A', 'C'))).toEqual(['策略组 · 重命名 B → C'])
  expect(told(groups('A', 'B'), groups('C'))).toEqual(['策略组 · 重命名 A → C，移除 B'])
  expect(told(groups('A'), groups('B').replace('DIRECT', 'REJECT'))).toEqual([
    '策略组 · 新增 B，移除 A',
  ])
  expect(
    told('proxy-providers:\n  A: { url: x }\n', 'proxy-providers:\n  B: { url: x }\n'),
  ).toEqual(['节点来源 · 重命名 A → B'])
  // A rule that matches something else is another one.
  expect(told('rules:\n  - DOMAIN,a.com,A\n', 'rules:\n  - DOMAIN,b.com,A\n')).toEqual([
    '分流规则 · 新增 b.com → A，移除 a.com → A',
  ])
})

it('tells what was switched off, and what was switched on again', () => {
  const on =
    'proxy-providers:\n  A: { url: x }\nproxy-groups:\n  - { name: B, type: select, proxies: [DIRECT] }\n'
  const off = on.replace('{ url', '{ disabled: true, url').replace('type:', 'disabled: true, type:')
  expect(told(on, off)).toEqual(['节点来源 · 停用 A', '策略组 · 停用 B'])
  expect(told(off, on)).toEqual(['节点来源 · 启用 A', '策略组 · 启用 B'])
  expect(told(on, on.replaceAll(' }', ', disabled: false }'))).toEqual(['格式或注释 · 修改'])
  expect(told(on, off.replace('A:', 'C:').replace('select', 'url-test'))).toEqual([
    '节点来源 · 重命名 A → C，停用 C',
    '策略组 · 修改 B，停用 B',
  ])
})

it('names rules by what they match and where they lead', () => {
  const a = 'rules:\n  - DOMAIN,example.org,A\n  - DOMAIN,example.org,B\n'
  const b = 'rules:\n  - DOMAIN,example.org,B\n  - DOMAIN,example.org,A\n'
  expect(told(a, b)).toEqual(['分流规则 · 调整顺序'])
  expect(told(a, b + '  - MATCH,DIRECT\n')).toEqual(['分流规则 · 新增 MATCH → DIRECT'])
  expect(told(a, 'rules:\n  - DOMAIN,example.org,A\n')).toEqual(['分流规则 · 移除 example.org → B'])
  const added = (...rules: string[]) =>
    told('rules: []\n', `rules:\n${rules.map((rule) => `  - '${rule}'\n`).join('')}`)
  expect(added('GEOSITE,cn,DIRECT', 'DST-PORT,443,REJECT', 'NOPE,x,A')).toEqual([
    '分流规则 · 新增 GEOSITE cn → DIRECT、DST-PORT 443 → REJECT、NOPE x → A',
  ])
  expect(added('IP-CIDR,10.0.0.0/8,A', 'DOMAIN,b,A', 'DOMAIN,c,A', 'DOMAIN,d,A')).toEqual([
    '分流规则 · 新增 10.0.0.0/8 → A、b → A、c → A 等 4 条',
  ])
  expect(added(`DOMAIN-REGEX,${'a'.repeat(50)},A`)).toEqual([
    `分流规则 · 新增 ${'a'.repeat(40)}… → A`,
  ])
})

it('names sets of the library as they are called there by now', () => {
  const set = { id: 'one', name: '广告拦截' } as RuleSet
  expect(
    told(
      'mode: rule\n',
      `mode: rule
rules: ["RULE-SET,ads,REJECT"]
rule-providers:
  ads: { type: http, url: mio://rulesets/one }
`,
      [set],
    ),
  ).toEqual(['分流规则 · 新增 广告拦截 → REJECT', '规则集 · 新增 广告拦截'])
})

it('tells the rules inside groups, and the groups by themselves', () => {
  const base = `rules:
  - name: 广告
    rules:
      - DOMAIN,a.com,REJECT
      - DOMAIN,b.com,REJECT
  - MATCH,DIRECT
`
  const edited = (from: string, to: string) => told(base, base.replace(from, to))
  expect(edited('b.com,REJECT', 'b.com,DIRECT')).toEqual(['分流规则 · 修改 b.com → DIRECT'])
  expect(
    edited('- DOMAIN,b.com,REJECT', '- { rule: "DOMAIN,b.com,REJECT", disabled: true }'),
  ).toEqual(['分流规则 · 停用 b.com → REJECT'])
  expect(
    edited('- DOMAIN,b.com,REJECT', '- { rule: "DOMAIN,b.com,DIRECT", disabled: true }'),
  ).toEqual(['分流规则 · 修改 b.com → DIRECT，停用 b.com → DIRECT'])
  expect(edited('    rules:', '    disabled: true\n    rules:')).toEqual(['规则分组 · 停用 广告'])
  expect(
    edited('  - MATCH', '  - name: 新\n    rules: ["DOMAIN,c.com,DIRECT"]\n  - MATCH'),
  ).toEqual(['分流规则 · 新增 c.com → DIRECT', '规则分组 · 新增 新'])
  expect(edited('  - MATCH', '  - name: 新\n    rules: []\n  - MATCH')).toEqual([
    '规则分组 · 新增 新',
  ])
  expect(edited('      - DOMAIN,b.com', '  - DOMAIN,b.com')).toEqual(['分流规则 · 调整分组'])
  expect(edited('- DOMAIN,a.com,REJECT', '# 备注\n      - DOMAIN,a.com,REJECT')).toEqual([
    '格式或注释 · 修改',
  ])
  expect(told('', base)).toEqual([
    '分流规则 · 新增 a.com → REJECT、b.com → REJECT、MATCH → DIRECT',
    '规则分组 · 新增 广告',
  ])
})

it('says nothing about lists that are empty before and after', () => {
  expect(told('mode: rule\n', 'mode: rule\nrules:\n  - DOMAIN,a.com,A\n')).toEqual([
    '分流规则 · 新增 a.com → A',
  ])
  expect(told('mode: rule\nproxies: []\n', 'mode: rule\n')).toEqual(['格式或注释 · 修改'])
  expect(told('', 'proxies: []\nrules:\n  - DOMAIN,a.com,A\n')).toEqual([
    '分流规则 · 新增 a.com → A',
  ])
})

it('names settings, but not what they are set to', () => {
  expect(
    told('mode: rule\n', 'mode: rule\nsniffer: {enable: true, parse-pure-ip: false}\n'),
  ).toEqual(['设置 · 新增 域名嗅探'])
  expect(told('mode: rule\ntun: {}\n', 'ipv6: false\nmode: global\n')).toEqual([
    '设置 · 新增 ipv6，修改 mode，移除 TUN',
  ])
  expect(told('mode: rule\nipv6: false\n', 'ipv6: false\nmode: rule\n')).toEqual([
    '格式或注释 · 修改',
  ])
})
