import { describe, expect, it } from 'vitest'

// The server has the same test, see internal/profile/references_test.go.
import text from '../../../internal/profile/testdata/references.yaml?raw'
import { misfit, outboundsInUse, referencesTo, renameOutbound, replaceOutbound } from './refs'
import { renameRuleSets, ruleSetsInUse } from './rulesets'
import type { Shared } from './yaml/anchors'
import { edit, parseDoc, type Doc } from './yaml/doc'

// Without what the file says about itself.
const config = text.slice(text.indexOf('\n\n') + 2)
const doc = parseDoc(config)

const names = (kind: string) =>
  [...new Set(config.match(new RegExp(`\\b${kind}-\\d+`, 'g')))].sort()

/** The config with every outbound changed, one after another. */
const each = (fn: (d: Doc, shared: Shared, name: string) => void) =>
  edit(config, (d, shared) => names('out').forEach((name) => fn(d, shared, name)))!

describe('what a config names', () => {
  it('is found: outbounds', () => {
    expect([...outboundsInUse(doc)].sort()).toEqual(['DIRECT', 'PASS-RULE', ...names('out')])
    for (const name of names('out')) {
      const refs = referencesTo(doc, name)
      expect(refs, name).toHaveLength(1)
      expect(String(doc.getIn(refs[0]!.path)), refs[0]!.where).toContain(name)
    }
  })

  it('is found: rule sets', () => {
    const plain = [...ruleSetsInUse(doc)].map((key) => key.replace('(精简)', ''))
    expect(plain.sort()).toEqual(names('set'))
  })

  it('follows another ID of a rule set', () => {
    const keys = new Map([...ruleSetsInUse(doc)].map((key) => [key, key.replace('set', 'to')]))
    const renamed = edit(config, (d, shared) => renameRuleSets(d, shared, keys))!
    expect(parseDoc(renamed).toJSON()).toEqual(
      parseDoc(
        config.replaceAll(/\bset-(?=\d)/g, 'to-').replace('rule-set, to-5 ,', 'RULE-SET,to-5,'),
      ).toJSON(),
    )
    expect(edit(config, (d, shared) => renameRuleSets(d, shared, new Map()))).toBe(config)
  })

  it('follows another name', () => {
    const to = (name: string) => name.replace('out', 'to')
    const renamed = each((d, shared, name) => renameOutbound(d, shared, name, to(name)))
    expect(parseDoc(renamed).toJSON()).toEqual(
      parseDoc(config.replaceAll(/\bout-/g, 'to-')).toJSON(),
    )
    for (const name of names('out')) expect(misfit(doc, name, to(name)), name).toBeNull()
  })

  it('goes with what it is a name of', () => {
    const gone = each((d, shared, name) => replaceOutbound(d, shared, name, 'DIRECT'))
    // Only a node itself has the DNS server of its network.
    const all = parseDoc(config.replaceAll(/(?<!:\/\/)\bout-\d+/g, 'DIRECT')).toJSON()
    // Groups go on without it, everything else uses another one.
    all['proxy-groups'] = [{ name: 'no-3', type: 'select', proxies: ['DIRECT'], icon: 'no-4' }]
    expect(parseDoc(gone).toJSON()).toEqual(all)
  })
})

describe('what anyone has chosen', () => {
  const config = `proxy-groups:
  - { name: 'G #1', type: select, proxies: [DIRECT] }
rules: ['MATCH,G #1']
hosts: { proxy: 'G #1' }
listeners:
  - { name: in, type: hysteria2, port: 1, users: { proxy: 'G #1' }, proxy: 'G #1' }
rule-providers:
  a: { type: http, url: https://a.test, header: { proxy: ['G #1'] }, proxy: 'G #1' }
`

  it('says nothing about what is under it', () => {
    const renamed = edit(config, (d, shared) => renameOutbound(d, shared, 'G #1', 'H'))!
    expect(parseDoc(renamed).toJSON()).toEqual({
      'proxy-groups': [{ name: 'H', type: 'select', proxies: ['DIRECT'] }],
      rules: ['MATCH,H'],
      hosts: { proxy: 'G #1' },
      listeners: [{ name: 'in', type: 'hysteria2', port: 1, users: { proxy: 'G #1' }, proxy: 'H' }],
      'rule-providers': {
        a: { type: 'http', url: 'https://a.test', header: { proxy: ['G #1'] }, proxy: 'H' },
      },
    })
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
      'DNS 服务器“ts://net”',
      'DNS 服务器“tls://1.1.1.1”',
      'DNS 服务器“tailscale://net/”',
    ])
    expect(edit(config, (d, shared) => renameOutbound(d, shared, 'net', '家'))).toBe(
      config.replaceAll('net', '家'),
    )
    expect(misfit(doc, 'net', '家')).toBeNull()
    expect(misfit(doc, 'net', 'my net')).toContain('不能包含空格')
    expect(misfit(doc, 'net', 'a:b')).toContain('不能包含空格')
    expect(misfit(doc, 'net', 'a&b')).toContain('不能包含 & 和 =')
  })

  it('is no way to go for something else', () => {
    expect(edit(config, (d, shared) => replaceOutbound(d, shared, 'net', 'DIRECT'))).toBe(
      config.replace('#net', '#DIRECT'),
    )
  })
})

describe('what entries share', () => {
  const config = `x-base: &base { type: http, proxy: G }
x-members: &members [G, DIRECT]
x-wan: &wan G
x-spare: &spare { proxy: G }
interface-name: *wan
proxies:
  - { name: A, type: direct, interface-name: *wan, dialer-proxy: *wan }
proxy-providers:
  a: { <<: *base, url: https://a.test }
rule-providers:
  b: { type: http, url: https://b.test, proxy: G }
proxy-groups:
  - { name: G, type: select, proxies: [DIRECT] }
  - { name: 甲, type: select, proxies: *members }
  - { name: 乙, type: select, proxies: *members }
rules: ["MATCH,G"]
`

  it('counts for each of them', () => {
    expect(referencesTo(parseDoc(config), 'G').map((r) => r.where)).toEqual([
      '节点“A”的前置代理',
      '“a”的下载出口',
      '“b”的下载出口',
      '策略组“甲”的成员',
      '策略组“乙”的成员',
      '规则 #1',
    ])
  })

  it('follows another name, but nothing else does that says the same', () => {
    expect(edit(config, (d, shared) => renameOutbound(d, shared, 'G', 'H'))).toBe(
      config
        .replace('type: http, proxy: G }', 'type: http, proxy: H }')
        .replace('[G, DIRECT]', '[H, DIRECT]')
        .replace('&wan G', '&wan H')
        .replace('interface-name: *wan\nproxies', 'interface-name: G\nproxies')
        .replace('interface-name: *wan,', 'interface-name: G,')
        .replace('b.test, proxy: G', 'b.test, proxy: H')
        .replace('{ name: G,', '{ name: H,')
        .replace('MATCH,G', 'MATCH,H'),
    )
  })

  it('goes on being shared without a member', () => {
    const left = edit(config, (d, shared) => replaceOutbound(d, shared, 'G', 'DIRECT'))!
    expect(left).toContain('x-members: &members [DIRECT]\n')
    expect(left).toContain('  - { name: 甲, type: select, proxies: *members }\n')
  })
})
