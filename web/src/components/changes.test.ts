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
