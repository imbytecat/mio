import { it, expect } from 'vitest'

import { changes } from './changes'
it('counts a local edit separately from added and removed sources', () => {
  const base = 'proxy-providers:\n  Main: { type: http, url: mio://sources/id }\n'
  const draft =
    'proxy-providers:\n  Main: { type: http, url: mio://sources/id, filter: Hong }\n  Other: { type: http, url: mio://sources/other }\n'
  expect(changes(base, draft)).toEqual(['节点来源 · 新增 1，修改 1'])
  expect(changes(draft, base)).toEqual(['节点来源 · 修改 1，移除 1'])
  expect(changes(base, base)).toEqual([])
  expect(changes(base, base + '# only a comment\n')).toEqual(['格式或注释'])
})
it('identifies ordering changes and never prints rule contents', () => {
  const a = 'rules:\n  - DOMAIN,example.org,A\n  - DOMAIN,example.org,B\n'
  const b = 'rules:\n  - DOMAIN,example.org,B\n  - DOMAIN,example.org,A\n'
  expect(changes(a, b)).toEqual(['分流规则 · 顺序调整'])
  expect(changes(a, b + '  - MATCH,DIRECT\n')).toEqual(['分流规则 · 新增 1'])
})

it('counts the rules inside groups, and the groups by themselves', () => {
  const base = `rules:
  - name: 广告
    rules:
      - DOMAIN,a.com,REJECT
      - DOMAIN,b.com,REJECT
  - MATCH,DIRECT
`
  const edited = (from: string, to: string) => changes(base, base.replace(from, to))
  expect(edited('b.com,REJECT', 'b.com,DIRECT')).toEqual(['分流规则 · 修改 1'])
  expect(
    edited('- DOMAIN,b.com,REJECT', '- { rule: "DOMAIN,b.com,REJECT", disabled: true }'),
  ).toEqual(['分流规则 · 修改 1'])
  expect(edited('    rules:', '    disabled: true\n    rules:')).toEqual(['规则分组 · 修改 1'])
  expect(
    edited('  - MATCH', '  - name: 新\n    rules: ["DOMAIN,c.com,DIRECT"]\n  - MATCH'),
  ).toEqual(['分流规则 · 新增 1', '规则分组 · 新增 1'])
  expect(edited('      - DOMAIN,b.com', '  - DOMAIN,b.com')).toEqual(['分流规则 · 分组调整'])
  expect(edited('- DOMAIN,a.com,REJECT', '# 备注\n      - DOMAIN,a.com,REJECT')).toEqual([
    '格式或注释',
  ])
  expect(changes('', base)).toEqual(['3 项分流规则', '1 项规则分组'])
})

it('says nothing about lists that are empty before and after', () => {
  expect(changes('mode: rule\n', 'mode: rule\nrules:\n  - MATCH,DIRECT\n')).toEqual([
    '分流规则 · 新增 1',
  ])
  expect(changes('mode: rule\nproxies: []\n', 'mode: rule\n')).toEqual(['格式或注释'])
  expect(changes('', 'proxies: []\nrules:\n  - MATCH,DIRECT\n')).toEqual(['1 项分流规则'])
})

it('names what is one thing, however many settings it has', () => {
  expect(
    changes('mode: rule\n', 'mode: rule\nsniffer: {enable: true, parse-pure-ip: false}\n'),
  ).toEqual(['域名嗅探设置'])
  expect(changes('mode: rule\n', 'mode: global\nipv6: false\n')).toEqual(['其他设置 · 2 项'])
})
