import { describe, expect, it } from 'vitest'

import type { Inspection } from '@/lib/types'
import { findNamed, namedItems, parseDoc } from '@/lib/yaml'

import { byCodePoint, members, poolOf, toRegExp } from './members'
import { readGroup } from './model'

// The same cases as TestMembers in internal/profile/profile_test.go.
const doc = parseDoc(`
proxies:
  - {name: US-1, type: vmess}
  - {name: HK-1, type: ss}
  - {name: JP-1, type: trojan}
proxy-providers:
  subB: {type: http, url: "https://b.test/sub"}
  subA: {type: http, url: "https://a.test/sub"}
  subC: {type: http, url: "https://c.test/sub"}
proxy-groups:
  - {name: All, type: select, include-all: true}
  - {name: HK, type: url-test, include-all: true, filter: "(?i)hk|香港"}
  - {name: Manual, type: select, proxies: [HK, DIRECT], use: [subA], filter: "JP"}
  - {name: NoVmess, type: select, include-all-proxies: true, exclude-type: "ss|Vmess"}
  - {name: Empty, type: select, include-all-proxies: true, filter: "nothing"}
  - {name: Fallback, type: select, use: [subA], filter: "nothing", empty-fallback: DIRECT}
  - {name: Ordered, type: select, proxies: [JP-1], use: [subA, subB], filter: "US\`HK"}
  - {name: Pending, type: select, use: [subC]}
  - {name: Excluded, type: select, use: [subA, subB], exclude-filter: "US"}
`)

const inspection: Inspection = {
  diagnostics: [],
  providers: {
    subA: { status: 'ok', count: 3 },
    subB: { status: 'stale', count: 2 },
    subC: { status: 'pending', count: 0 },
  },
  ruleSets: {},
  nodes: [
    { name: 'A-HK', type: 'ss', source: 'subA' },
    { name: 'A-US', type: 'ss', source: 'subA' },
    { name: 'A-JP', type: 'vmess', source: 'subA' },
    { name: 'B-US', type: 'ss', source: 'subB' },
    { name: 'B-HK', type: 'trojan', source: 'subB' },
  ],
  groups: {},
}

describe('group members', () => {
  const pool = poolOf(doc, inspection)
  const groups = new Map(namedItems(doc, 'proxy-groups').map((g) => [g.name, readGroup(g)]))
  const check = (name: string, want: string[], pending: string[] = []) => {
    expect(members(groups.get(name)!, pool)).toEqual({ members: want, pending })
  }

  it('follows Mihomo', () => {
    // include-all: sorted proxies, then sorted providers.
    check('All', ['HK-1', 'JP-1', 'US-1', 'A-HK', 'A-US', 'A-JP', 'B-US', 'B-HK'], ['subC'])
    check('HK', ['HK-1', 'A-HK', 'B-HK'], ['subC'])
    // Explicit proxies skip the filter; provider nodes do not.
    check('Manual', ['HK', 'DIRECT', 'A-JP'])
    // exclude-type compares adapter names: "ss" excludes nothing.
    check('NoVmess', ['HK-1', 'JP-1'])
    check('Empty', ['COMPATIBLE'])
    check('Fallback', ['DIRECT'])
    // Several providers and filters: reordered by filter, unmatched last.
    check('Ordered', ['A-US', 'B-US', 'A-HK', 'B-HK', 'JP-1'])
    check('Pending', [], ['subC'])
    check('Excluded', ['A-HK', 'A-JP', 'B-HK'])
  })

  it('matches filters against the name a node has in its provider', () => {
    const renamed = parseDoc(`
proxies:
  - {name: HK, type: ss}
proxy-providers:
  sub: {type: http, url: "https://sub.test"}
proxy-groups:
  - {name: Exact, type: select, use: [sub], filter: "^HK$"}
  - {name: NotTwo, type: select, use: [sub], exclude-filter: "\\(2\\)"}
`)
    const pool = poolOf(renamed, {
      ...inspection,
      providers: { sub: { status: 'ok', count: 1 } },
      nodes: [{ name: 'HK (2)', original: 'HK', type: 'ss', source: 'sub' }],
    })
    const group = (name: string) => readGroup(findNamed(renamed, 'proxy-groups', name)!)
    expect(members(group('Exact'), pool)).toEqual({ members: ['HK (2)'], pending: [] })
    expect(members(group('NotTwo'), pool)).toEqual({ members: ['HK (2)'], pending: [] })
  })

  // The same case as TestMembersThroughDialer.
  it('leaves nodes out of the groups they connect through', () => {
    const chained = parseDoc(`
proxy-providers:
  机场: {type: http, url: mio://sources/airport}
  落地: {type: http, url: mio://sources/exit, dialer-proxy: Dialer}
  中转: {type: http, url: mio://sources/relay}
proxy-groups:
  - {name: UrlTest, type: url-test, include-all: true}
  - {name: Dialer, type: select, proxies: [UrlTest, DIRECT], include-all: true}
  - {name: Proxy, type: select, proxies: [UrlTest, Dialer], include-all: true}
  - {name: Exit, type: select, proxies: [EX-1], use: [落地]}
`)
    const pool = poolOf(chained, {
      ...inspection,
      providers: {
        机场: { status: 'ok', count: 1 },
        落地: { status: 'ok', count: 1 },
        中转: { status: 'local', count: 1 },
      },
      nodes: [
        { name: 'HK-1', type: 'ss', source: '机场' },
        { name: 'EX-1', type: 'ss', source: '落地' },
        { name: 'RE-1', type: 'ss', source: '中转', dialer: 'EX-1' },
      ],
    })
    const group = (name: string) =>
      members(readGroup(findNamed(chained, 'proxy-groups', name)!), pool)
    expect(group('UrlTest')).toEqual({ members: ['HK-1'], pending: [], through: ['RE-1', 'EX-1'] })
    expect(group('Dialer')).toEqual({
      members: ['UrlTest', 'DIRECT', 'HK-1'],
      pending: [],
      through: ['RE-1', 'EX-1'],
    })
    expect(group('Proxy')).toEqual({
      members: ['UrlTest', 'Dialer', 'RE-1', 'HK-1', 'EX-1'],
      pending: [],
    })
    expect(group('Exit')).toEqual({ members: ['EX-1'], pending: [] })
  })

  it('reports filters it cannot preview', () => {
    expect(members({ ...groups.get('HK')!, filter: '(?<=x' }, pool)).toHaveProperty('error')
  })
})

describe('regex and sorting', () => {
  it('turns a leading inline flag into a flag', () => {
    expect(toRegExp('(?i)hk').test('HK-1')).toBe(true)
    expect(toRegExp('hk').test('HK-1')).toBe(false)
  })

  it('sorts like Go', () => {
    // UTF-16 would put the emoji before the full-width parenthesis.
    expect(['🇭🇰 HK', '（备用）'].sort(byCodePoint)).toEqual(['（备用）', '🇭🇰 HK'])
  })
})
