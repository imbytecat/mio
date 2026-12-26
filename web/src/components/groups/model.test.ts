import { describe, expect, it } from 'vitest'

import { edit, findNamed, namedItems } from '@/lib/config'
import { parseDoc } from '@/lib/yaml/doc'

import {
  addToList,
  deleteGroup,
  dialingThrough,
  drawOf,
  duplicateGroup,
  hasSetting,
  memberKinds,
  nameProblem,
  renameGroup,
  memberCount,
  readGroup,
  removeFromList,
  setSources,
  withFilters,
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

describe('members', () => {
  it('calls a name missing once all the nodes there may be are known', () => {
    const kinds = (unsure: boolean) => {
      const kindOf = memberKinds(parseDoc(base), ['HK-1'], unsure)
      return ['自动', 'A', 'HK-1', 'DIRECT', 'sub', '节点选择', 'HK-2'].map((name) =>
        kindOf(name, '节点选择'),
      )
    }
    const sure = ['group', 'proxy', 'proxy', 'builtin', 'provider', 'self']
    expect(kinds(false)).toEqual([...sure, 'missing'])
    expect(kinds(true)).toEqual([...sure, 'unknown'])
  })
})

describe('names', () => {
  const doc = parseDoc(base)

  it('rejects names in use', () => {
    expect(nameProblem(doc, ' ', null)).toBe('请填写名称')
    expect(nameProblem(doc, '自动', null)).toBe('已有同名的策略组')
    expect(nameProblem(doc, 'A', null)).toBe('已有同名的节点')
    expect(nameProblem(doc, 'direct', null)).toContain('内置出口')
    expect(nameProblem(doc, 'PASS-RULE', null)).toContain('内置出口')
    expect(nameProblem(doc, 'HK-1', null, ['HK-1'])).toBe('已有同名的节点')
    // Providers are named apart from groups.
    expect(nameProblem(doc, 'sub', null)).toBeNull()
    expect(nameProblem(doc, 'a,b', null)).toContain('逗号')
    expect(nameProblem(doc, '自动', '自动')).toBeNull()
    expect(nameProblem(doc, '新的', '自动')).toBeNull()
  })

  it('rejects those a DNS server that goes through the group could not name', () => {
    const dns = parseDoc(`${base}dns:\n  nameserver: ["https://1.1.1.1/dns-query#自动&h3=true"]\n`)
    for (const name of ['AT&T', 'US=1']) {
      expect(nameProblem(dns, name, '自动')).toContain('DNS')
      expect(nameProblem(dns, name, '节点选择')).toBeNull()
      expect(nameProblem(dns, name, null)).toBeNull()
      expect(nameProblem(doc, name, '自动')).toBeNull()
    }
    expect(nameProblem(dns, 'US #1', '自动')).toBeNull()
  })

  it('rejects what a rule for dae takes for something else', () => {
    const aimed = (rule: string) =>
      parseDoc(`${base}dae:\n  routing: {+rules: ["${rule}"], fallback: 节点选择}\n`)
    const plain = aimed('dport(22) -> 自动(mark: 1)')
    const must = aimed('dport(22) -> must_自动 # 自动')
    for (const name of ['US (1)', 'US #1', 'must_use', 'a -> b', "it's 香港 1"]) {
      expect(nameProblem(plain, name, '自动')).toBeNull()
      expect(nameProblem(must, name, '自动')).toBeNull()
    }
    expect(nameProblem(plain, 'must_rules', '自动')).toContain('dae')
    expect(nameProblem(must, 'rules', '自动')).toContain('dae')
    expect(nameProblem(plain, 'rules', '自动')).toBeNull()
    expect(nameProblem(plain, 'must_rules', null)).toBeNull()
    expect(nameProblem(doc, 'must_rules', '自动')).toBeNull()
  })
})

describe('reading', () => {
  it('takes from the section of Mihomo what its panels hide', () => {
    expect(group(base, '自动').hidden).toBe(false)
    expect(group(base, '只有自动').hidden).toBe(true)
    // In the common part it is no setting.
    expect(group(base.replace('tolerance: 50', 'hidden: true'), '自动').hidden).toBe(false)
  })

  it('finds the nodes of the library that connect through a group', () => {
    const doc = parseDoc(`proxy-providers:
  a: {type: http, url: mio://sources/a}
  b: {type: http, url: mio://sources/b, dialer-proxy: 中转}
`)
    const node = (name: string, provider: string, dialer?: string) => ({
      name,
      provider,
      type: 'ss',
      ...(dialer && { dialer }),
    })
    const nodes = [node('A1', 'a', '中转'), node('A2', 'a'), node('A3', 'a', '中转')]
    // What b connects through is said by the config.
    expect([...dialingThrough(doc, [...nodes, node('B1', 'b', '中转')], '中转')]).toEqual([
      ['a', ['A1', 'A3']],
    ])
    expect(dialingThrough(doc, nodes, '自动').size).toBe(0)
  })

  it('does not count what stands in for members', () => {
    expect(memberCount({ members: ['A', 'B'] })).toBe(2)
    expect(memberCount({ members: ['DIRECT'], fallback: true })).toBe(0)
  })
})

describe('editing', () => {
  const at = (doc: ReturnType<typeof parseDoc>, name: string) =>
    findNamed(doc, 'proxy-groups', name)!.node

  it('creates member lists next to the type', () => {
    const out = edit(base, (doc) => addToList(doc, at(doc, '自动'), 'proxies', 'A'))!
    expect(out).toContain('    type: url-test\n    proxies:\n      - A\n    include-all: true')
    const more = edit(out, (doc) => addToList(doc, at(doc, '自动'), 'proxies', 'B'))!
    expect(more).toContain('      - A\n      - B\n')
  })

  it('takes one name for a list of one, as the server does', () => {
    const text = `proxy-groups:
  - {name: G, type: select, proxies: DIRECT}
  - name: H
    use: p # 自建
`
    expect(group(text, 'G').proxies).toEqual(['DIRECT'])
    expect(drawOf(group(text, 'H'))).toBe('some')
    const more = edit(text, (doc) => {
      addToList(doc, at(doc, 'G'), 'proxies', 'REJECT')
      addToList(doc, at(doc, 'H'), 'use', 'q')
    })
    expect(more).toBe(`proxy-groups:
  - {name: G, type: select, proxies: [DIRECT, REJECT]}
  - name: H
    use: # 自建
      - p
      - q
`)
    const less = edit(text, (doc) => removeFromList(doc, at(doc, 'G'), 'proxies', 0))
    expect(less).toContain('  - {name: G, type: select}\n')
  })

  it('leaves what is commented out of a list where it is', () => {
    const off = `proxy-groups:
  - name: G
    proxies: # 备选
      # - HK
      # - JP
    type: select
`
    const one = off.replace('      # - HK\n', '      - DIRECT\n      # - HK\n')
    expect(edit(off, (doc) => addToList(doc, at(doc, 'G'), 'proxies', 'DIRECT'))).toBe(one)
    expect(edit(one, (doc) => removeFromList(doc, at(doc, 'G'), 'proxies', 0))).toBe(off)
    const below = off.replace('      # - JP\n', '      # - JP\n\n      - DIRECT\n')
    expect(edit(below, (doc) => removeFromList(doc, at(doc, 'G'), 'proxies', 0))).toBe(off)
  })

  it('says which sources a group draws from', () => {
    const from = (text: string, sources: 'all' | string[], name = '自动') =>
      edit(text, (doc) => setSources(doc, at(doc, name), sources))!
    expect(drawOf(group(base, '自动'))).toBe('all')
    const some = from(base, ['sub', 'other'])
    expect(some).toContain(
      '    type: url-test\n    use:\n      - sub\n      - other\n    tolerance',
    )
    expect(drawOf(group(some, '自动'))).toBe('some')
    const none = from(some, [])
    expect(none).toContain('    type: url-test\n    tolerance: 50\n')
    expect(drawOf(group(none, '自动'))).toBe('none')
    expect(from(none, 'all')).toBe(base)

    // The halves Mihomo has go, and lists are written like those there are.
    const halves = base.replace('include-all: true', 'include-all-providers: true')
    expect(drawOf(group(halves, '自动'))).toBe('all')
    expect(from(halves, 'all')).toBe(base)
    expect(from(base, ['sub'], '节点选择')).toContain(
      '    proxies: [自动, A, DIRECT]\n    use: [sub]\n',
    )
  })

  it('says what a draft is with the filters being typed', () => {
    const at = { index: 1, name: '自动' }
    const typed = withFilters(base, at, { filter: '香港|HK', 'exclude-filter': 'x2' })!
    expect(typed).toContain('    tolerance: 50\n    filter: 香港|HK\n    exclude-filter: x2\n')
    expect(withFilters(typed, at, { filter: '', 'exclude-filter': '' })).toBe(base)
    expect(withFilters(base, { index: 9, name: '没有' }, { filter: 'HK' })).toBe(base)
    expect(withFilters('a: [', at, { filter: 'HK' })).toBeNull()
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

  it('has another outbound take the place of a deleted group', () => {
    const text = `dns:
  nameserver: ['https://1.1.1.1/dns-query#G&h3=true']
proxy-providers:
  a: {type: http, url: mio://sources/a, dialer-proxy: G}
proxy-groups:
  - {name: G, type: select, proxies: [A]}
  - {name: P, type: select, proxies: [A]}
rules:
  - MATCH,G
mihomo:
  # 只给它
  proxy-groups: {G: {lazy: false}}
  listeners: [{name: 客厅, type: socks, port: 7000, proxy: G}]
sing-box:
  outbounds: [{tag: G, interrupt_exist_connections: true}]
`
    const at = { index: 0, name: 'G' }
    expect(edit(text, (doc) => deleteGroup(doc, at, 'P'))).toBe(`dns:
  nameserver: [https://1.1.1.1/dns-query#P&h3=true]
proxy-providers:
  a: {type: http, url: mio://sources/a, dialer-proxy: P}
proxy-groups:
  - {name: P, type: select, proxies: [A]}
rules:
  - MATCH,P
mihomo:
  listeners: [{name: 客厅, type: socks, port: 7000, proxy: P}]
`)
    // Without one, that is left for the check to find.
    expect(edit(text, (doc) => deleteGroup(doc, at, ''))).toContain('  - MATCH,G\n')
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

  it('leaves references to the other one while two have a name', () => {
    const text = `proxy-groups:
  - {name: G, type: select, proxies: [A]}
  - {name: G, type: select, proxies: [B]}
  - {type: select, proxies: [G]}
rules:
  - MATCH,G
`
    const second = { index: 1, name: 'G' }
    expect(edit(text, (doc) => renameGroup(doc, second, 'H'))).toBe(
      text.replace(
        '{name: G, type: select, proxies: [B]}',
        '{name: H, type: select, proxies: [B]}',
      ),
    )
    expect(edit(text, (doc) => deleteGroup(doc, second, ''))).toBe(
      text.replace('  - {name: G, type: select, proxies: [B]}\n', ''),
    )
    // One without a name is named by nothing.
    expect(edit(text, (doc) => renameGroup(doc, { index: 2, name: '' }, 'H'))).toBe(
      text.replace('{type: select, proxies: [G]}', '{type: select, proxies: [G], name: H}'),
    )
    const alone = text.replace('  - {name: G, type: select, proxies: [B]}\n', '')
    expect(edit(alone, (doc) => renameGroup(doc, { index: 0, name: 'G' }, 'H'))).toBe(
      alone.replaceAll('G', 'H'),
    )
  })

  it('shows what is written, also when it is no number', () => {
    const { interval, tolerance, url } = group(
      'proxy-groups:\n  - {name: G, type: url-test, interval: 5m, tolerance: 0o20, url: 5}\n',
      'G',
    )
    expect([interval, tolerance, url]).toEqual(['5m', '16', '5'])
  })

  it('copies a group with its formatting', () => {
    const out = edit(base, (doc, shared) =>
      duplicateGroup(doc, shared, { index: 0, name: '节点选择' }, '节点选择 副本'),
    )!
    expect(out).toContain(
      '  - name: 节点选择 副本\n    type: select\n    proxies: [自动, A, DIRECT]',
    )
    expect(out.match(/# 主力/g)).toHaveLength(1)
  })
})

describe('hasSetting', () => {
  const having = (groups: string[]) =>
    [
      { type: 'select', strategy: '' },
      { type: 'url-test', strategy: 'round-robin' },
      { type: 'load-balance', strategy: '' },
      { type: 'load-balance', strategy: 'Round-Robin' },
    ].map((group) => hasSetting(group, { groups }))

  it('goes by the type of a group, and by how it balances load', () => {
    expect(having([])).toEqual([true, true, true, true])
    expect(having(['url-test', 'load-balance'])).toEqual([false, true, true, true])
    expect(having(['consistent-hashing'])).toEqual([false, false, true, false])
    expect(having(['round-robin'])).toEqual([false, false, false, true])
  })
})
