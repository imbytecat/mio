import { describe, expect, it } from 'vitest'

import type { RuleSet, Source } from '@/lib/types'

import { changes } from './changes'

const told = (before: string, after: string, library?: Parameters<typeof changes>[2]) =>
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

it('names what is of the library as it is called there by now', () => {
  const library = {
    sources: [{ id: 'one', name: '机场' } as Source],
    sets: [{ id: 'one', name: '广告拦截' } as RuleSet],
  }
  const added = `mode: rule
rules: ["RULE-SET,ads,REJECT"]
rule-providers:
  ads: { type: http, url: mio://rulesets/one }
proxy-providers:
  sub: { type: http, url: mio://sources/one }
`
  expect(told('mode: rule\n', added, library)).toEqual([
    '节点来源 · 新增 机场',
    '分流规则 · 新增 广告拦截 → REJECT',
    '规则集 · 新增 广告拦截',
  ])
  expect(told('mode: rule\n', added)).toEqual([
    '节点来源 · 新增 sub',
    '分流规则 · 新增 ads → REJECT',
    '规则集 · 新增 ads',
  ])
})

describe('another ID', () => {
  const config = `x-use: &use [机场, 家]
x-rules: &own ["RULE-SET,广告 (2),REJECT"]
proxy-providers:
  机场: { type: http, url: mio://sources/a }
  家: { type: http, url: mio://sources/b }
  own: { type: http, url: https://a.test }
proxy-groups:
  - { name: 选择, type: select, use: *use }
  - { name: 自动, type: url-test, use: [家, 机场, own] }
rule-providers:
  广告 (2): { type: http, url: mio://rulesets/a }
  国内: { type: http, url: mio://rulesets/b }
  own: { type: http, url: https://a.test }
rules:
  - RULE-SET, 国内 , 国内, no-resolve
  - AND,((RULE-SET,广告 (2)),(OR,((RULE-SET,国内),(RULE-SET,own)))),REJECT
  - { rule: 'RULE-SET,广告 (2),REJECT', note: 国内 }
  - { name: 国内, rules: [ 'DOMAIN,国内,DIRECT' ] }
sub-rules:
  国内: *own
dns:
  fake-ip-filter: ['rule-set:国内, 广告 (2)', 国内]
  nameserver-policy: { 'rule-set:国内': 1.1.1.1 }
tun:
  route-address-set: [国内, own]
`
  /** The config as the server writes it when the library has other IDs. */
  const rekeyed = config
    .replaceAll('广告 (2)', 'ads')
    .replaceAll('机场', 'sub')
    .replaceAll('家', 'home')
    .replace('  国内: { type', '  cn: { type')
    .replace('RULE-SET, 国内 , 国内, no-resolve', 'RULE-SET,cn,国内,no-resolve')
    .replace('RULE-SET,国内)', 'RULE-SET,cn)')
    .replace("'rule-set:国内, ads'", "'rule-set:cn,ads'")
    .replace("'rule-set:国内'", "'rule-set:cn'")
    .replace('[国内, own]', '[cn, own]')
  const ids = [
    '节点来源 · 修改 ID 机场 → sub、家 → home',
    '规则集 · 修改 ID 广告 (2) → ads、国内 → cn',
  ]

  it('is all there is to it, whatever goes by that', () => {
    expect(told(config, rekeyed)).toEqual(ids)
    // The other way round as well.
    expect(told(rekeyed, config)).toEqual([
      '节点来源 · 修改 ID sub → 机场、home → 家',
      '规则集 · 修改 ID ads → 广告 (2)、cn → 国内',
    ])
  })

  it('leaves everything else that was changed to be told', () => {
    expect(
      told(
        config,
        rekeyed
          .replace('use: [home, sub, own]', 'use: [home, own]')
          .replace('sources/b }', 'sources/b, filter: x }')
          .replace("'RULE-SET,ads,REJECT', note", "'RULE-SET,ads,DIRECT', note"),
      ),
    ).toEqual([
      '节点来源 · 修改 home，修改 ID 机场 → sub、家 → home',
      '策略组 · 修改 自动',
      '分流规则 · 修改 ads → DIRECT',
      '规则集 · 修改 ID 广告 (2) → ads、国内 → cn',
    ])
  })

  it('may be the one that something else had', () => {
    const groups = 'proxy-groups:\n  - { name: A, type: select, use: [a] }\n'
    const sources = (...of: string[]) =>
      `proxy-providers:\n${of.map((one) => `  ${one.replace('=', ': { type: http, url: mio://sources/')} }\n`).join('')}`
    const both = sources('a=one', 'b=two') + groups
    expect(told(both, sources('b=one', 'a=two') + groups.replace('[a]', '[b]'))).toEqual([
      '节点来源 · 修改 ID a → b、b → a',
    ])
    // The group goes on with what is called a now.
    expect(told(both, sources('b=one', 'a=two') + groups)).toEqual([
      '节点来源 · 修改 ID a → b、b → a',
      '策略组 · 修改 A',
    ])
    expect(told(both, sources('a=two') + groups)).toEqual([
      '节点来源 · 移除 a，修改 ID b → a',
      '策略组 · 修改 A',
    ])
    // One that is there twice keeps the key it still has.
    expect(told(sources('a=one', 'b=one'), sources('b=one'))).toEqual(['节点来源 · 移除 a'])
  })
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
