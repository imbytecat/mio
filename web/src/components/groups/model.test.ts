import { describe, expect, it } from 'vitest'

import { edit, findNamed, namedItems, parseDoc } from '@/lib/yaml'

import {
  addToList,
  deleteGroup,
  duplicateGroup,
  localMessage,
  nameProblem,
  onlyFallback,
  readGroup,
  setFlag,
  setIncludeAll,
} from './model'

const base = `proxies:
  - {name: A, type: ss}
  - {name: B, type: vmess}
  - {name: C, type: trojan}
proxy-providers:
  sub: {type: http, url: "https://example.test/sub"}
proxy-groups:
  # 主力
  - name: 节点选择
    type: select
    proxies: [自动, A, DIRECT]
  - name: 自动
    type: url-test
    include-all: true
    tolerance: 50
  - {name: 只有自动, type: select, proxies: [自动], mihomo: {hidden: true}}
rules:
  - DOMAIN,a.test,自动
  - MATCH,节点选择
`

function group(text: string, name: string) {
  const g = findNamed(parseDoc(text), 'proxy-groups', name)
  if (!g) throw new Error(`no group ${name}`)
  return readGroup(g)
}

describe('names', () => {
  const doc = parseDoc(base)

  it('rejects names in use', () => {
    expect(nameProblem(doc, ' ', null)).toBe('请填写名称')
    expect(nameProblem(doc, '自动', null)).toBe('已有同名的策略组')
    expect(nameProblem(doc, 'A', null)).toBe('已有同名的节点')
    expect(nameProblem(doc, 'direct', null)).toContain('内置出口')
    expect(nameProblem(doc, 'HK-1', null, ['HK-1'])).toBe('已有同名的节点')
    // Providers are named apart from groups.
    expect(nameProblem(doc, 'sub', null)).toBeNull()
    expect(nameProblem(doc, 'a,b', null)).toContain('逗号')
    expect(nameProblem(doc, '自动', '自动')).toBeNull()
    expect(nameProblem(doc, '新的', '自动')).toBeNull()
  })

  it('drops the group name from diagnostics', () => {
    expect(localMessage('策略组 自动 没有成员：添加 proxies', '自动')).toBe(
      '没有成员：添加 proxies',
    )
    expect(localMessage('策略组 自动 的类型 relay2 无效', '自动')).toBe('类型 relay2 无效')
    expect(localMessage('策略组循环引用：自动 → 自动', '自动')).toBe('策略组循环引用：自动 → 自动')
  })
})

describe('reading', () => {
  it('takes from the section of Mihomo what its panels hide', () => {
    expect(group(base, '自动').hidden).toBe(false)
    expect(group(base, '只有自动').hidden).toBe(true)
    // In the common part it is no setting.
    expect(group(base.replace('tolerance: 50', 'hidden: true'), '自动').hidden).toBe(false)
  })

  it('spots a group that got only its empty-fallback', () => {
    const g = group(base, '节点选择')
    expect(onlyFallback(g, ['COMPATIBLE'])).toBe(true)
    expect(onlyFallback(g, ['DIRECT'])).toBe(false)
    expect(onlyFallback(g, [])).toBe(true)
  })
})

describe('editing', () => {
  const at = (doc: ReturnType<typeof parseDoc>, name: string) =>
    findNamed(doc, 'proxy-groups', name)!.node

  it('leaves out flags that are off', () => {
    const on = edit(base, (doc) => setFlag(doc, at(doc, '自动'), 'include-all-proxies', true))!
    expect(on).toContain('include-all-proxies: true')
    const off = edit(on, (doc) => setFlag(doc, at(doc, '自动'), 'include-all-proxies', false))!
    expect(off).toBe(base)
  })

  it('creates member lists next to the type', () => {
    const out = edit(base, (doc) => addToList(doc, at(doc, '自动'), 'proxies', 'A'))!
    expect(out).toContain('    type: url-test\n    proxies:\n      - A\n    include-all: true')
    const more = edit(out, (doc) => addToList(doc, at(doc, '自动'), 'proxies', 'B'))!
    expect(more).toContain('      - A\n      - B\n')
  })

  it('splits include-all when half of it is turned off', () => {
    const out = edit(base, (doc) => setIncludeAll(doc, at(doc, '自动'), 'proxies', false))!
    const g = group(out, '自动')
    expect(g.allProviders).toBe(true)
    expect(g.allProxies).toBe(false)
  })

  it('deletes a group and cleans up after it', () => {
    const out = edit(base, (doc) => deleteGroup(doc, { index: 1, name: '自动' }, 'DIRECT'))!
    const doc = parseDoc(out)
    expect(namedItems(doc, 'proxy-groups').map((g) => g.name)).toEqual(['节点选择', '只有自动'])
    expect(group(out, '节点选择').proxies).toEqual(['A', 'DIRECT'])
    // The list became empty: the key goes.
    expect(out).toContain('- {name: 只有自动, type: select, mihomo: {hidden: true}}')
    expect(out).toContain('DOMAIN,a.test,DIRECT')
    expect(out).toContain('# 主力')
  })

  it('forgets a deleted group wherever others name it', () => {
    const text = `proxy-groups:
  - {name: G, type: select, proxies: [A]}
  - {name: P, type: select, proxies: [G, A], default-selected: G, sing-box: {default: G}}
  - name: Q
    type: select
    proxies: [A]
    sing-box:
      default: G
      interrupt_exist_connections: true
    mihomo: {proxies: [A, G]}
rules:
  - MATCH,P
`
    expect(edit(text, (doc) => deleteGroup(doc, { index: 0, name: 'G' }, ''))).toBe(`proxy-groups:
  - {name: P, type: select, proxies: [A]}
  - name: Q
    type: select
    proxies: [A]
    sing-box:
      interrupt_exist_connections: true
    mihomo: {proxies: [A]}
rules:
  - MATCH,P
`)
  })

  it('copies a group with its formatting', () => {
    const out = edit(base, (doc) =>
      duplicateGroup(doc, { index: 0, name: '节点选择' }, '节点选择 副本'),
    )!
    expect(out).toContain(
      '  - name: 节点选择 副本\n    type: select\n    proxies: [自动, A, DIRECT]',
    )
    expect(out.match(/# 主力/g)).toHaveLength(1)
  })
})
