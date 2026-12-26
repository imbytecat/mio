import { describe, expect, it } from 'vitest'

import sections from '../../../internal/profile/sections.go?raw'
// The server has the same test, see internal/profile/references_test.go.
import text from '../../../internal/profile/testdata/references.yaml?raw'
import { CLIENTS, edit } from './config'
import { misfit, outboundsInUse, referencesTo, renameOutbound, replaceOutbound } from './refs'
import { ruleSetNamesInUse } from './rulesets'
import { parseDoc } from './yaml/doc'

// Without what the file says about itself.
const config = text.slice(text.indexOf('\n\n') + 2)
const doc = parseDoc(config)

const names = (kind: string, within = config) => {
  const found = within.matchAll(new RegExp(`\\b(?:must_)?(${kind}-\\d+)`, 'g'))
  return [...new Set([...found].map(([, name]) => name!))].sort()
}

/** The config with every outbound changed, one after another. */
const each = (fn: (d: typeof doc, name: string) => void) =>
  edit(config, (d) => names('out').forEach((name) => fn(d, name)))!

it('has the clients of the server', () => {
  const clients = [
    ...sections.matchAll(
      /^\t\{id: "([^"]+)"(?:, lists: map\[string\]string\{(.*?)\}, by: "(\w+)")?/gm,
    ),
  ]
  const keys = (map = '') => [...map.matchAll(/"([^"]+)":/g)].map(([, key]) => key)
  expect(clients.map(([, id, lists, by = '']) => ({ id, lists: keys(lists), by }))).toEqual(
    CLIENTS.map(({ id, lists, by }) => ({ id, lists, by })),
  )
})

describe('what a section changes', () => {
  // Whatever the signs say, a list is of the outbounds of the profile.
  const config = `proxy-groups:
  - { name: G, type: select, proxies: [A] }
rules: ["MATCH,G"]
mihomo:
  +proxy-groups: { G: { icon: x } }
sing-box:
  outbounds+: [{ tag: G, default: A }, { type: direct, tag: Own }]
  outbounds!: [{ type: selector, tag: G, outbounds: [A] }]
`

  it('follows another name', () => {
    expect(edit(config, (d) => renameOutbound(d, 'G', 'H'))).toBe(config.replaceAll('G', 'H'))
  })

  it('goes with an outbound, but for one of its own', () => {
    const left = parseDoc(edit(config, (d) => replaceOutbound(d, 'G', 'A'))!).toJSON()
    expect(left.mihomo).toBeUndefined()
    expect(left['sing-box']).toEqual({
      'outbounds+': [{ type: 'direct', tag: 'Own' }],
      'outbounds!': [{ type: 'selector', tag: 'G', outbounds: ['A'] }],
    })
  })
})

describe('what a section names', () => {
  const config = `proxy-groups:
  - { name: 'G #1', type: select, proxies: [DIRECT] }
rules: ['MATCH,G #1']
mihomo:
  hosts: { proxy: 'G #1' }
  listeners: [{ name: in, type: hysteria2, port: 1, users: { default: 'G #1' }, proxy: 'G #1' }]
  dns: { nameserver-policy: { proxy: 'G #1' } }
sing-box:
  dns:
    servers+:
      - { type: udp, tag: a, server: 1.1.1.1, detour: 'G #1' }
      - { type: hosts, tag: b, predefined: { proxy: 'G #1' } }
`

  it('is an outbound, with a # in it too, but not under a key someone chose', () => {
    const {
      rules,
      mihomo,
      'sing-box': singBox,
    } = parseDoc(edit(config, (d) => renameOutbound(d, 'G #1', 'H'))!).toJSON()
    expect(rules).toEqual(['MATCH,H'])
    expect(mihomo.hosts).toEqual({ proxy: 'G #1' })
    expect(mihomo.listeners[0]).toMatchObject({ users: { default: 'G #1' }, proxy: 'H' })
    expect(mihomo.dns).toEqual({ 'nameserver-policy': { proxy: 'G #1' } })
    const [a, b] = singBox.dns['servers+']
    expect([a.detour, b.predefined]).toEqual(['H', { proxy: 'G #1' }])
  })
})

describe('what a section for dae says', () => {
  const config = `proxies:
  - { name: must_a, type: ss, server: a.test, port: 1, cipher: none, password: a }
proxy-groups:
  - { name: G, type: select, proxies: [must_a] }
  - { name: G (1), type: select, proxies: [must_a] }
dae:
  group: { G: { policy: min }, G (1): { policy: min }, own: { filter: name(a), policy: min } }
  routing:
    rules:
      - dport(1) -> G
      - dport(2) -> G (1)
      - 'domain(regex: "->G") -> must_G (1) (mark: 1) # G'
      - dport(3) -> must_a
      - dport(4) -> own
    fallback: 'G (1) # G'
`

  it('follows another name, whatever is in it', () => {
    const renamed = edit(config, (d) => renameOutbound(d, 'G (1)', '#2 (a->b)'))!
    const { group, routing } = parseDoc(renamed).toJSON().dae
    expect(Object.keys(group)).toEqual(['G', '#2 (a->b)', 'own'])
    expect(routing).toEqual({
      rules: [
        'dport(1) -> G',
        'dport(2) -> #2 (a->b)',
        'domain(regex: "->G") -> must_#2 (a->b) (mark: 1) # G',
        'dport(3) -> must_a',
        'dport(4) -> own',
      ],
      fallback: '#2 (a->b) # G',
    })
    const back = edit(renamed, (d) => renameOutbound(d, '#2 (a->b)', 'G (1)'))!
    expect(parseDoc(back).toJSON()).toEqual(parseDoc(config).toJSON())
  })

  it('tells must_ in a name from that in front of one', () => {
    const { rules } = parseDoc(edit(config, (d) => renameOutbound(d, 'must_a', 'b'))!).toJSON().dae
      .routing
    expect(rules[3]).toBe('dport(3) -> b')
    expect(misfit(parseDoc(config), 'G (1)', 'rules')).toContain('不能是 rules')
    expect(misfit(parseDoc(config), 'G (1)', 'must_(#')).toBeNull()
  })

  it('goes with a group, but for one of its own', () => {
    const left = parseDoc(edit(config, (d) => replaceOutbound(d, 'G', 'G (1)'))!).toJSON().dae
    expect(Object.keys(left.group)).toEqual(['G (1)', 'own'])
    expect(left.routing.rules[0]).toBe('dport(1) -> G (1)')
    const taken = parseDoc(edit(config, (d) => renameOutbound(d, 'G', 'own'))!).toJSON().dae
    expect(taken.group).toEqual({ own: { policy: 'min' }, 'G (1)': { policy: 'min' } })
  })
})

describe('the DNS server of a network', () => {
  const config = `dns:
  nameserver: [ts://net, tls://1.1.1.1#net, 1.1.1.1]
  nameserver-policy: { +.a.test: tailscale://net/#ecs=1.1.1.0/24 }
rules: ["MATCH,DIRECT"]
`

  it('names the node that is in it', () => {
    const doc = parseDoc(config)
    expect(referencesTo(doc, 'net').map((r) => r.where)).toEqual([
      'DNS 服务器「ts://net」',
      'DNS 服务器「tls://1.1.1.1」',
      'DNS 服务器「tailscale://net/」',
    ])
    expect(edit(config, (d) => renameOutbound(d, 'net', '家'))).toBe(config.replaceAll('net', '家'))
    expect(misfit(doc, 'net', '家')).toBeNull()
    expect(misfit(doc, 'net', 'my net')).toContain('不能包含空格')
    expect(misfit(doc, 'net', 'a:b')).toContain('不能包含空格')
    expect(misfit(doc, 'net', 'a&b')).toContain('不能包含 & 和 =')
  })

  it('is no way to go for something else', () => {
    expect(edit(config, (d) => replaceOutbound(d, 'net', 'DIRECT'))).toBe(
      config.replace('#net', '#DIRECT'),
    )
  })
})

describe('what providers download through', () => {
  // Mio does not use it, but someone's config from elsewhere may still have it.
  const config = `x-base: &base { type: http, proxy: G }
proxy-providers:
  a: { <<: *base, url: https://a.test }
rule-providers:
  b: { type: http, url: https://b.test, proxy: G }
proxy-groups:
  - { name: G, type: select, proxies: [DIRECT] }
rules: ["MATCH,G"]
`

  it('is found', () => {
    expect(referencesTo(parseDoc(config), 'G').map((r) => r.where)).toEqual([
      '「a」的下载出口',
      '「b」的下载出口',
      '规则 #1',
    ])
  })

  it('follows another name, where it is shared too', () => {
    expect(edit(config, (d) => renameOutbound(d, 'G', 'H'))).toBe(config.replaceAll(/\bG\b/g, 'H'))
  })
})

describe('what a config names', () => {
  it('is found: outbounds', () => {
    const others = ['DIRECT', 'no-14', 'no-25']
    expect([...outboundsInUse(doc)].sort()).toEqual([...others, ...names('out')].sort())
    for (const name of names('out')) {
      const refs = referencesTo(doc, name)
      expect(refs, name).toHaveLength(1)
      expect(String(doc.getIn(refs[0]!.path)), refs[0]!.where).toContain(name)
    }
  })

  it('is found: rule sets', () => {
    const plain = [...ruleSetNamesInUse(doc)].map((name) => name.replace('(精简)', ''))
    expect(plain.sort()).toEqual(names('set'))
  })

  it('follows another name', () => {
    const renamed = each((d, name) => renameOutbound(d, name, name.replace('out', 'to')))
    expect(parseDoc(renamed).toJSON()).toEqual(
      parseDoc(config.replaceAll(/\b(must_)?out-/g, '$1to-')).toJSON(),
    )
  })

  it('goes with what it is a name of', () => {
    const gone = each((d, name) => replaceOutbound(d, name, 'DIRECT'))
    // Only a node itself has the DNS server of its network, and what else there is in it.
    const others = config.replaceAll(
      /(?<!\/\/|endpoint: \[?|preferred_by: \[)\b(must_)?out-\d+/g,
      '$1DIRECT',
    )
    const all = parseDoc(others).toJSON()
    // Groups go on without it, everything else uses another one.
    all['proxy-groups'] = [
      {
        name: 'no-3',
        type: 'select',
        proxies: ['DIRECT'],
        mihomo: { icon: 'no-4' },
        dae: { name: 'no-5' },
      },
    ]
    expect(parseDoc(gone).toJSON()).toEqual(all)
  })
})
