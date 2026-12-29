import { describe, expect, it } from 'vitest'

import {
  ensureMap,
  ensureSeq,
  findKeyed,
  findNamed,
  isOff,
  outboundNames,
  seqOf,
  setOff,
  switchedOff,
} from './config'
import { newRuleItem, readRules, writeRules } from './rules'
import type { OffNode } from './types'
import { edit, parseDoc } from './yaml/doc'
import { setValue } from './yaml/values'

const sample = `# 我的配置
mixed-port: 7890
proxies:
  - {name: hk, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-groups:
  - {name: 🚀 节点选择, type: select, proxies: [hk, DIRECT]}
  - name: 自动
    type: url-test
    proxies:
      - 🚀 节点选择
`

describe('edits of a config', () => {
  it('keep the formatting of untouched lines', () => {
    const out = edit(sample, (doc) => {
      setValue(doc, findNamed(doc, 'proxy-groups', '自动')!.node, 'interval', 300)
    })!
    const changed = out.split('\n').filter((l) => !sample.split('\n').includes(l))
    expect(changed).toEqual(['    interval: 300'])
  })

  it('insert new sections in Mihomo order', () => {
    const out = edit('mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'proxy-providers').set(
        'sub',
        doc.createNode({ type: 'http', url: 'https://x.test' }),
      )
    })!
    expect(out.indexOf('proxy-providers')).toBeLessThan(out.indexOf('rules'))
    expect(out.indexOf('mixed-port')).toBeLessThan(out.indexOf('proxy-providers'))
  })

  it('respects four-space indentation and tight flow maps', () => {
    const text = 'proxy-groups:\n    - {name: A, type: select, proxies: [DIRECT]}\n'
    const out = edit(text, (doc) => {
      ensureSeq(doc, 'rules').add('MATCH,A')
    })!
    expect(out).toContain('    - {name: A, type: select, proxies: [DIRECT]}')
    expect(out).toContain('rules:\n    - MATCH,A')
  })

  it('write flow collections as most are written, not as text in quotes looks', () => {
    const text =
      'dns:\n  nameserver: [ https://1.1.1.1/dns-query ]\n' +
      'proxy-groups:\n  - name: HK\n    filter: "[港]|(?<![A-Za-z])HK(?![A-Za-z])"\n'
    const out = edit(text, (doc) => {
      ensureMap(doc, 'proxy-providers').set(
        'sub',
        doc.createNode({ type: 'http', url: 'mio://sources/x' }, { flow: true }),
      )
    })!
    expect(out).toContain('nameserver: [ https://1.1.1.1/dns-query ]')
    expect(out).toContain('sub: { type: http, url: mio://sources/x }')
  })

  it('part new sections with a blank line where the config parts its own', () => {
    const spaced = edit('mixed-port: 7890\n\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'rule-providers').set('a', 1)
    })!
    expect(spaced).toBe('mixed-port: 7890\n\nrule-providers:\n  a: 1\n\nrules:\n  - MATCH,DIRECT\n')
    const dense = edit('mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'rule-providers').set('a', 1)
    })!
    expect(dense).toBe('mixed-port: 7890\nrule-providers:\n  a: 1\nrules:\n  - MATCH,DIRECT\n')
  })

  it('keep the comments of a section with nothing else', () => {
    const off = `rule-providers:
  # 备用
  # ads: {type: http, url: mio://rulesets/r1}
rules:
  # 说明
dns:
  enable: true
`
    expect(readRules(seqOf(parseDoc(off), 'rules'))).toEqual([])
    const added = edit(off, (d) => {
      writeRules(ensureSeq(d, 'rules'), [newRuleItem('MATCH,DIRECT')])
      ensureMap(d, 'rule-providers').set('cn', 1)
    })!
    expect(added).toBe(`rule-providers:
  cn: 1
  # 备用
  # ads: {type: http, url: mio://rulesets/r1}
rules:
  - MATCH,DIRECT
  # 说明
dns:
  enable: true
`)
  })

  it('switch an entry off, and on again as it was', () => {
    const text = `proxy-providers:
  机场: {type: http, url: mio://sources/a, filter: 香港}
  家: {type: http, url: mio://sources/b}
proxy-groups:
  - name: 选择 # 主要的
    type: select
    include-all: true
  - {name: 空}
`
    const all = (doc: Parameters<typeof findNamed>[0]) =>
      [
        ...['机场', '家'].map((key) => findKeyed(doc, 'proxy-providers', key)!),
        ...['选择', '空'].map((name) => findNamed(doc, 'proxy-groups', name)!),
      ].map(({ node }) => node)
    const off = edit(text, (doc) => all(doc).forEach((node) => setOff(node, true)))!
    expect(off).toBe(`proxy-providers:
  机场: {type: http, url: mio://sources/a, disabled: true, filter: 香港}
  家: {type: http, url: mio://sources/b, disabled: true}
proxy-groups:
  - name: 选择 # 主要的
    type: select
    disabled: true
    include-all: true
  - {name: 空, disabled: true}
`)
    expect(all(parseDoc(off)).every(isOff)).toBe(true)
    expect(all(parseDoc(text)).some(isOff)).toBe(false)
    expect(edit(off, (doc) => all(doc).forEach((node) => setOff(node, true)))).toBe(off)
    expect(edit(off, (doc) => all(doc).forEach((node) => setOff(node, false)))).toBe(text)
  })

  it('refuse to edit broken YAML', () => {
    expect(edit('rules: [\n', () => {})).toBeNull()
  })
})

it('tells the nodes a config has switched off from those that never come to it', () => {
  const node = (name: string) => ({ name, type: 'ss', provider: '机场' })
  const off: OffNode[] = [
    { ...node('停用'), dropped: 'disabled' },
    { ...node('经过停用的'), dropped: 'dialer' },
    // Its source is switched off as a whole.
    node('整个来源'),
    { ...node('排除'), dropped: 'exclude' },
    { ...node('没有保留'), dropped: 'filter' },
    { ...node('节点库停用'), dropped: 'disabled', inLibrary: true },
    { ...node('节点库整个停用'), inLibrary: true },
  ]
  expect(switchedOff(off).map((n) => n.name)).toEqual(['停用', '经过停用的', '整个来源'])
})

describe('outbounds of a config', () => {
  it('are told from what is switched off', () => {
    const doc = parseDoc(`proxies: [{name: 甲}, {name: 乙, disabled: true}]
proxy-groups: [{name: 选择}, {name: 香港, disabled: true}, {name: 日本, disabled: false}]
`)
    expect(outboundNames(doc)).toEqual({
      groups: ['选择', '日本'],
      proxies: ['甲'],
      off: ['香港', '乙'],
    })
  })
})
