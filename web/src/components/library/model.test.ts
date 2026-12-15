import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import { groupInfos } from '@/components/proxies/helpers'
import type { Source } from '@/lib/types'
import { edit, parseDoc } from '@/lib/yaml'

import {
  addRefs,
  assignSource,
  changed,
  checkDraft,
  downloadHint,
  formOf,
  idOf,
  kindOf,
  moveToLibrary,
  newNodeText,
  nodesFromYAML,
  providersOf,
  readNodes,
  readUse,
  refOf,
  sameSpec,
  specFromProvider,
  specOf,
  validateForm,
  validProxy,
  withDraft,
  writeNodes,
  writeRef,
  type Draft,
} from './model'

const source = (id: string, name: string, kind: Source['kind'] = 'subscription'): Source => ({
  id,
  name,
  kind,
  created: 0,
  updated: 0,
  users: [],
  state: { status: 'ok', count: 1 },
})

describe('addresses', () => {
  it('reads the source of a provider url', () => {
    expect(idOf(refOf('abcdefghij'))).toBe('abcdefghij')
    expect(idOf('mio://sources/')).toBeNull()
    expect(idOf('mio://sources/a/b')).toBeNull()
    expect(idOf('https://example.com/sub')).toBeNull()
  })

  it('tells library providers from those written into the config', () => {
    const doc = parseDoc(`proxy-providers:
  a: {type: http, url: "mio://sources/abcdefghij"}
  b: {type: http, url: "https://example.com/sub"}
  c: {type: inline, payload: [{name: x, type: direct}]}
`)
    const list = providersOf(doc)
    expect(list.map((p) => [p.name, p.kind])).toEqual([
      ['a', 'library'],
      ['b', 'raw'],
      ['c', 'raw'],
    ])
    expect(list[2]!.kind === 'raw' && list[2]!.nodes).toEqual(['x'])
    expect(kindOf(list[0]!, [source('abcdefghij', 'A', 'nodes')])).toBe('nodes')
    expect(kindOf(list[2]!, undefined)).toBe('nodes')
  })

  it('reads the slot a shared profile left as a library provider without a source', () => {
    const [slot] = providersOf(
      parseDoc('proxy-providers:\n  机场: {type: http, url: "mio://sources/"}\n'),
    )
    expect(slot).toMatchObject({ kind: 'library', name: '机场', id: '' })
  })
})

describe('nodes of a set', () => {
  it('round-trips a block list, comments and all', () => {
    const text = `- name: 家宽 # 电信
  type: socks5
  server: 10.0.0.1
  port: 1080
- {name: 公司, type: http, server: 10.0.0.2, port: 8080}
`
    const nodes = readNodes(text)
    expect(nodes.map((n) => n.summary.name)).toEqual(['家宽', '公司'])
    const written = writeNodes(nodes)
    expect(written).toContain('# 电信')
    expect(parse(written)).toEqual(parse(text))
  })

  it('keeps block scalars valid', () => {
    const text = writeNodes([{ text: 'name: a\ntype: ss\nnote: |\n  line one\n\n  line two\n' }])
    expect(parse(text)).toEqual([{ name: 'a', type: 'ss', note: 'line one\n\nline two\n' }])
  })

  it('names pasted nodes apart from the set', () => {
    const nodes = nodesFromYAML(
      [
        { yaml: '{name: 家宽, type: socks5, server: a, port: 1}', name: '家宽' },
        { yaml: '{name: 家宽, type: socks5, server: b, port: 1}', name: '家宽' },
      ],
      ['家宽'],
    )
    expect(nodes.map((n) => n.summary.name)).toEqual(['家宽 2', '家宽 3'])
  })

  it('saves what is typed in the editor, mistakes aside', () => {
    const set = readNodes('- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}\n')
    const text = newNodeText(set.map((n) => n.summary.name))
    const fresh: Draft = { key: null, text, original: text, touched: false }
    // The template is no node yet; left as it is, it is no change either.
    expect(checkDraft(fresh, set)).toEqual({ error: '缺少 server' })
    expect(withDraft(set, fresh, checkDraft(fresh, set))).toBe(set)

    const written = { ...fresh, text: 'name: 公司\ntype: http\nserver: 10.0.0.2\nport: 8080\n' }
    expect(changed(written)).toBe(true)
    const added = withDraft(set, written, checkDraft(written, set))
    expect(added.map((n) => n.summary.name)).toEqual(['家宽', '公司'])

    const clash = { ...written, text: written.text.replace('公司', '家宽') }
    expect(checkDraft(clash, set)).toEqual({ error: '这组里已经有叫「家宽」的节点了' })
    expect(withDraft(set, clash, checkDraft(clash, set))).toBe(set)

    const first = set[0]!
    const edit: Draft = {
      key: first.key,
      text: first.text.replace('1080', '1081'),
      original: first.text,
      touched: false,
    }
    const edited = withDraft(set, edit, checkDraft(edit, set))
    expect(edited).toHaveLength(1)
    expect(edited[0]).toMatchObject({ key: first.key, summary: { name: '家宽', port: '1081' } })
  })
})

describe('the library form', () => {
  it('saves only what is set', () => {
    const form = formOf(null, 'subscription', 'https://sub.example.com/x', [])
    expect(form.name).toBe('example')
    form.headers = 'User-Agent: clash.meta'
    form.renames = [
      { key: 1, pattern: '^\\[(.+?)\\]', target: '$1 ' },
      { key: 2, pattern: '', target: 'ignored' },
    ]
    form.set = { udp: true, tfo: undefined }
    form.flag = 'add'
    expect(specOf(form)).toEqual({
      name: 'example',
      kind: 'subscription',
      url: 'https://sub.example.com/x',
      header: { 'User-Agent': ['clash.meta'] },
      rename: [{ pattern: '^\\[(.+?)\\]', target: '$1 ' }],
      flag: 'add',
      set: { udp: true },
    })
  })

  it('reads a source back into the same spec', () => {
    const spec = {
      name: '家',
      kind: 'nodes' as const,
      nodes: '- {name: a, type: direct}\n',
      prefix: '家 | ',
      flag: 'remove' as const,
      set: { 'skip-cert-verify': false, udp: true },
    }
    const again = specOf(formOf(spec, 'nodes'))
    // Nodes come back in block style, the way the sheet writes them.
    expect(parse(again.nodes!)).toEqual(parse(spec.nodes))
    expect(sameSpec(again, { ...spec, nodes: again.nodes! })).toBe(true)
    expect(sameSpec(specOf(formOf(again, 'nodes')), again)).toBe(true)
    expect(sameSpec(again, { ...again, prefix: '' })).toBe(false)
    expect(sameSpec(again, { ...again, flag: 'add' })).toBe(false)
    expect(sameSpec({ ...spec, set: { udp: true, 'skip-cert-verify': false } }, spec)).toBe(true)
  })

  it('checks names against the library and the profile', () => {
    const form = formOf(null, 'nodes')
    expect(validateForm(form, [], null)).toEqual({ nodes: '至少添加一个节点' })
    form.name = 'A'
    expect(validateForm(form, ['A'], null).name).toBe('订阅库里已经有这个名字了')
    expect(validateForm(form, [], { providers: ['A'], groups: [] }).name).toContain('代理集合')
    expect(validateForm(form, [], { providers: [], groups: ['A'] }).name).toContain('策略组')
  })
})

describe('using a source in a profile', () => {
  const base = `proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT], use: [old]}
  - {name: 自动, type: url-test, include-all: true}
proxy-providers:
  old: {type: http, url: "mio://sources/aaaaaaaaaa"}
`

  it('renames, links and joins groups', () => {
    const groups = groupInfos(parseDoc(base))
    const use = { ...readUse(parseDoc(base), 'old', groups), dialer: '中转', hcEnable: true }
    expect(use.groups).toEqual(['选择'])
    const out = edit(base, (d) => writeRef(d, 'old', '机场', 'bbbbbbbbbb', use, groups))!
    expect(parse(out)).toEqual({
      'proxy-groups': [
        { name: '选择', type: 'select', proxies: ['DIRECT'], use: ['机场'] },
        { name: '自动', type: 'url-test', 'include-all': true },
      ],
      'proxy-providers': {
        机场: {
          type: 'http',
          url: 'mio://sources/bbbbbbbbbb',
          'dialer-proxy': '中转',
          'health-check': { enable: true },
        },
      },
    })
  })

  it('fills a slot with a source of the library, keeping its name and use', () => {
    const shared = `proxy-groups:
  - {name: 选择, type: select, use: [机场]}
proxy-providers:
  机场: {type: http, url: "mio://sources/", filter: 香港}
`
    const out = edit(shared, (d) => assignSource(d, '机场', 'bbbbbbbbbb'))!
    expect(parse(out)).toEqual({
      'proxy-groups': [{ name: '选择', type: 'select', use: ['机场'] }],
      'proxy-providers': {
        机场: { type: 'http', url: 'mio://sources/bbbbbbbbbb', filter: '香港' },
      },
    })
  })

  it('fills a slot with a new source, under the name the source got', () => {
    const shared = `proxy-groups:
  - {name: 选择, type: select, use: [机场]}
proxy-providers:
  机场: {type: http, url: "mio://sources/", health-check: {enable: true, interval: 300}}
`
    const groups = groupInfos(parseDoc(shared))
    const use = readUse(parseDoc(shared), '机场', groups)
    expect(use).toMatchObject({ groups: ['选择'], hcEnable: true, hcInterval: '300' })
    const out = edit(shared, (d) => writeRef(d, '机场', '我的机场', 'cccccccccc', use, groups))!
    expect(parse(out)).toEqual({
      'proxy-groups': [{ name: '选择', type: 'select', use: ['我的机场'] }],
      'proxy-providers': {
        我的机场: {
          type: 'http',
          url: 'mio://sources/cccccccccc',
          'health-check': { enable: true, interval: 300 },
        },
      },
    })
  })

  it('adds sources of the library under names of their own', () => {
    const out = edit(base, (d) => {
      expect(
        addRefs(d, [source('cccccccccc', 'old'), source('dddddddddd', '家')], ['选择']),
      ).toEqual(['old 2', '家'])
    })!
    const doc = parse(out) as Record<string, Record<string, unknown>>
    expect(Object.keys(doc['proxy-providers']!)).toEqual(['old', 'old 2', '家'])
    expect(out).toContain('use: [old, old 2, 家]')
  })
})

describe('moving providers into the library', () => {
  const text = `proxy-providers:
  机场:
    type: http
    url: https://example.com/sub
    interval: 86400
    header: {User-Agent: [clash.meta]}
    filter: 港
    health-check: {enable: true, url: https://cp.cloudflare.com}
    override:
      additional-prefix: "A | "
      proxy-name: [{pattern: IPLC, target: 专线}]
      udp: true
      ip-version: ipv4
  家:
    type: inline
    payload:
      - {name: a, type: direct}
`

  it('takes over downloads, nodes and processing', () => {
    const [airport, home] = providersOf(parseDoc(text))
    expect(specFromProvider(airport!, ['机场'])).toEqual({
      name: '机场 2',
      kind: 'subscription',
      url: 'https://example.com/sub',
      header: { 'User-Agent': ['clash.meta'] },
      interval: 86400,
      filter: '港',
      rename: [{ pattern: 'IPLC', target: '专线' }],
      prefix: 'A | ',
      set: { udp: true },
    })
    const set = specFromProvider(home!, [])!
    expect(set.kind).toBe('nodes')
    expect(parse(set.nodes!)).toEqual([{ name: 'a', type: 'direct' }])
  })

  it('leaves the profile only how it uses them', () => {
    const out = edit(text, (d) => moveToLibrary(d, '机场', 'eeeeeeeeee'))!
    expect(
      (parse(out) as Record<string, Record<string, unknown>>)['proxy-providers']!['机场'],
    ).toEqual({
      type: 'http',
      url: 'mio://sources/eeeeeeeeee',
      'health-check': { enable: true, url: 'https://cp.cloudflare.com' },
      override: { 'ip-version': 'ipv4' },
    })
  })
})

describe('downloads', () => {
  it('takes proxies the way the server does', () => {
    for (const ok of [
      'http://127.0.0.1:7890',
      'socks5://u:p@h:1080',
      '192.168.1.2:7890',
      'proxy.lan:8080',
    ])
      expect(validProxy(ok)).toBe(true)
    for (const bad of ['ftp://h:21', '127.0.0.1', 'http://', 'http://h/path'])
      expect(validProxy(bad)).toBe(false)
  })

  it('explains failed downloads', () => {
    expect(downloadHint('上游返回 HTTP 403', false)).toContain('下载设置')
    expect(downloadHint('上游返回 HTTP 403', true)).toContain('代理的 IP')
    expect(downloadHint('上游返回 HTTP 404', false)).toContain('失效')
    expect(downloadHint('无法连接：connection refused', false)).toContain('下载设置')
    expect(downloadHint('通过代理无法连接：connection refused', true)).toContain('代理是否在运行')
    expect(downloadHint('上游返回了空内容', false)).toBeNull()
    expect(downloadHint(undefined, false)).toBeNull()
  })
})
