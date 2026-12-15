import { describe, expect, it } from 'vitest'

import { edit, findNamed, namedItems, parseDoc, seqOf } from '@/lib/yaml'

import {
  addToList,
  cloneGroup,
  convertRelay,
  deleteGroup,
  inertKeys,
  localMessage,
  nameProblem,
  onlyFallback,
  readGroup,
  relayProblem,
  renameDefaultSelected,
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
  - {name: 只有自动, type: select, proxies: [自动], default-selected: 自动}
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
    expect(nameProblem(doc, 'sub', null)).toContain('代理集合')
    expect(nameProblem(doc, 'a,b', null)).toContain('逗号')
    expect(nameProblem(doc, '自动', '自动')).toBeNull()
    expect(nameProblem(doc, '新的', '自动')).toBeNull()
  })

  it('drops the group name from diagnostics', () => {
    expect(localMessage('策略组 自动 没有成员：添加 proxies', '自动')).toBe(
      '没有成员：添加 proxies',
    )
    expect(localMessage('策略组 自动 的类型 relay2 无效', '自动')).toBe('类型 relay2 无效')
    expect(localMessage('策略组 自动：relay 已被移除', '自动')).toBe('relay 已被移除')
    expect(localMessage('策略组循环引用：自动 → 自动', '自动')).toBe('策略组循环引用：自动 → 自动')
  })
})

describe('reading', () => {
  it('knows defaults and keys the type ignores', () => {
    const g = group(base, '自动')
    expect(g.lazy).toBe(true)
    expect(g.includeAll).toBe(true)
    expect(inertKeys(g)).toEqual([])
    const select = group(base.replace('type: url-test', 'type: select'), '自动')
    expect(inertKeys(select)).toEqual(['tolerance'])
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

  it('leaves default flags out', () => {
    const out = edit(base, (doc) => {
      setFlag(doc, at(doc, '自动'), 'lazy', true, true)
      setFlag(doc, at(doc, '自动'), 'hidden', true)
    })!
    expect(out).not.toContain('lazy')
    expect(out).toContain('hidden: true')
    const off = edit(out, (doc) => setFlag(doc, at(doc, '自动'), 'hidden', false))!
    expect(off).not.toContain('hidden')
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
    expect(g.includeAll).toBe(false)
    expect(g.includeAllProviders).toBe(true)
    expect(g.includeAllProxies).toBe(false)
  })

  it('follows a rename in default-selected', () => {
    const out = edit(base, (doc) => renameDefaultSelected(doc, '自动', '最快'))!
    expect(out).toContain('default-selected: 最快')
  })

  it('deletes a group and cleans up after it', () => {
    const out = edit(base, (doc) => deleteGroup(doc, { index: 1, name: '自动' }, 'DIRECT'))!
    const doc = parseDoc(out)
    expect(namedItems(doc, 'proxy-groups').map((g) => g.name)).toEqual(['节点选择', '只有自动'])
    expect(group(out, '节点选择').proxies).toEqual(['A', 'DIRECT'])
    // The list became empty: the key goes, and so does the stale default.
    expect(out).toContain('- {name: 只有自动, type: select}')
    expect(out).toContain('DOMAIN,a.test,DIRECT')
    expect(out).toContain('# 主力')
  })

  it('copies a group with its formatting', () => {
    const out = edit(base, (doc) => {
      const g = findNamed(doc, 'proxy-groups', '节点选择')!
      seqOf(doc, 'proxy-groups')!.items.splice(g.index + 1, 0, cloneGroup(g.node, '节点选择 副本'))
    })!
    expect(out).toContain(
      '  - name: 节点选择 副本\n    type: select\n    proxies: [自动, A, DIRECT]',
    )
    expect(out.match(/# 主力/g)).toHaveLength(1)
  })
})

describe('relay', () => {
  const relay = base.replace(
    '  - {name: 只有自动, type: select, proxies: [自动], default-selected: 自动}',
    '  - {name: 链, type: relay, proxies: [自动, B, C]}',
  )

  it('turns a chain into dialer-proxy settings', () => {
    const doc = parseDoc(relay)
    expect(relayProblem(doc, ['自动', 'B', 'C'])).toBeNull()
    expect(relayProblem(doc, ['A', '自动'])).toContain('不是 proxies 里的节点')
    expect(relayProblem(doc, ['A'])).toContain('少于两个')
    const out = edit(relay, (d) =>
      convertRelay(d, findNamed(d, 'proxy-groups', '链')!.node, ['自动', 'B', 'C']),
    )!
    expect(out).toContain('{name: B, type: vmess, dialer-proxy: 自动}')
    expect(out).toContain('{name: C, type: trojan, dialer-proxy: B}')
    expect(out).toContain('{name: 链, type: select, proxies: [C]}')
  })

  it('will not overwrite another dialer-proxy', () => {
    const taken = relay.replace(
      '{name: C, type: trojan}',
      '{name: C, type: trojan, dialer-proxy: A}',
    )
    expect(relayProblem(parseDoc(taken), ['自动', 'B', 'C'])).toContain('已有前置代理 A')
  })
})
