import { describe, expect, it } from 'vitest'

import { edit, parseDoc } from '@/lib/yaml'

import { groupInfos } from './helpers'
import { nodesFromYAML, previewSpec, readForm, saveSource, validate, type Form } from './source'

const profile = `proxy-providers:
  机场: {type: http, url: "https://sub.example.com/x", interval: 3600}
  家里:
    type: inline
    payload:
      # 主力
      - {name: 家宽, type: ss, server: 1.2.3.4, port: 8388, cipher: aes-128-gcm, password: x}
      - {name: 备用, type: trojan, server: example.com, port: 443, password: y}
proxy-groups:
  - {name: 选择, type: select, use: [机场, 家里]}
  - {name: 自动, type: url-test, use: [机场]}
  - {name: 全部, type: select, include-all: true}
`

function formOf(text: string, kind: Form['kind'], name: string | null, url = '') {
  const doc = parseDoc(text)
  return readForm(doc, kind, name, groupInfos(doc), url, text)
}

function save(text: string, name: string | null, form: Form, initial: Form) {
  return edit(text, (d) => saveSource(d, name, form, initial, groupInfos(d), text))!
}

describe('readForm', () => {
  it('names new sources after the site or as a set', () => {
    const sub = formOf(profile, 'http', null, 'https://sub.flyairport.com/link/abc')
    expect([sub.name, sub.kind, sub.groups]).toEqual(['flyairport', 'http', ['选择', '自动']])
    const set = formOf(profile, 'inline', null)
    expect([set.name, set.kind, set.nodes]).toEqual(['手动节点', 'inline', []])
  })
  it('reads the nodes of a set and the groups using it', () => {
    const f = formOf(profile, 'inline', '家里')
    expect(f.nodes.map((n) => [n.summary.name, n.summary.type, n.original?.index])).toEqual([
      ['家宽', 'ss', 0],
      ['备用', 'trojan', 1],
    ])
    expect(f.nodes[0]!.text).toContain('name: 家宽\ntype: ss\n')
    expect(f.groups).toEqual(['选择'])
  })
})

describe('saveSource', () => {
  it('keeps untouched nodes as written and follows the list style', () => {
    const initial = formOf(profile, 'inline', '家里')
    const [first, second] = initial.nodes
    const form: Form = {
      ...initial,
      name: '自建',
      groups: ['选择', '自动'],
      nodes: [first!, { ...second!, text: second!.text.replace('port: 443', 'port: 8443') }],
    }
    const out = save(profile, '家里', form, initial)
    expect(out).toContain(
      '  自建:\n    type: inline\n    payload:\n      # 主力\n' +
        '      - {name: 家宽, type: ss, server: 1.2.3.4, port: 8388, cipher: aes-128-gcm, password: x}\n' +
        '      - {name: 备用, type: trojan, server: example.com, port: 8443, password: y}\n',
    )
    expect(out).toContain('- {name: 选择, type: select, use: [机场, 自建]}')
    expect(out).toContain('- {name: 自动, type: url-test, use: [机场, 自建]}')
    expect(out).toContain('- {name: 全部, type: select, include-all: true}')
  })
  it('writes a new set on lines of its own', () => {
    const initial = formOf(profile, 'inline', null)
    const nodes = nodesFromYAML(
      [
        {
          yaml: 'name: 新\ntype: ss\nserver: 5.6.7.8\nport: 1\ncipher: none\npassword: z',
          name: '新',
        },
      ],
      [],
    )
    const out = save(profile, null, { ...initial, nodes, groups: [] }, initial)
    expect(out).toContain(
      '  手动节点:\n    type: inline\n    payload:\n' +
        '      - {name: 新, type: ss, server: 5.6.7.8, port: 1, cipher: none, password: z}\n',
    )
  })
  it('drops nodes removed from the set', () => {
    const initial = formOf(profile, 'inline', '家里')
    const out = save(profile, '家里', { ...initial, nodes: initial.nodes.slice(1) }, initial)
    expect(out).not.toContain('家宽')
    // The comment above the first item belongs to the list and stays.
    expect(out).toContain(
      '    payload:\n      # 主力\n      - {name: 备用, type: trojan, server: example.com, port: 443, password: y}\n',
    )
  })
})

describe('previewSpec', () => {
  it('describes the set with its nodes as edited', () => {
    const doc = parseDoc(profile)
    const initial = formOf(profile, 'inline', '家里')
    const spec = previewSpec(doc, '家里', { ...initial, prefix: 'H ', filter: '家' }, initial)
    expect(spec).toMatchObject({
      type: 'inline',
      filter: '家',
      override: { 'additional-prefix': 'H ' },
    })
    expect((spec.payload as { name: string }[]).map((p) => p.name)).toEqual(['家宽', '备用'])
    // Previewing does not touch the config.
    expect(String(doc)).not.toContain('H ')
  })
  it('describes a new subscription', () => {
    const doc = parseDoc(profile)
    const initial = formOf(profile, 'http', null, 'https://a.example/sub')
    const spec = previewSpec(
      doc,
      null,
      { ...initial, excludeFilter: '剩余', headers: 'User-Agent: clash.meta' },
      initial,
    )
    expect(spec).toEqual({
      type: 'http',
      url: 'https://a.example/sub',
      interval: 86400,
      header: { 'User-Agent': ['clash.meta'] },
      'exclude-filter': '剩余',
    })
  })
})

describe('nodesFromYAML', () => {
  it('renames nodes that clash with taken names or each other', () => {
    const yaml = 'name: x\ntype: ss\nserver: s\nport: 1'
    const nodes = nodesFromYAML(
      [
        { yaml, name: '家宽' },
        { yaml, name: '家宽' },
        { yaml: '- not a map', name: 'bad' },
      ],
      ['家宽'],
    )
    expect(nodes.map((n) => n.summary.name)).toEqual(['家宽 2', '家宽 3'])
    expect(nodes[0]!.text).toBe('name: 家宽 2\ntype: ss\nserver: s\nport: 1\n')
  })
})

describe('validate', () => {
  it('needs nodes in a set and a unique name', () => {
    const f = formOf(profile, 'inline', null)
    expect(validate(f, ['机场', '家里'], ['选择'])).toEqual({ nodes: '至少添加一个节点' })
    expect(validate({ ...f, name: '家里' }, ['机场', '家里'], []).name).toBe(
      '已有同名的订阅或节点组',
    )
    expect(validate({ ...f, name: '选择' }, [], ['选择']).name).toContain('策略组')
  })
})
