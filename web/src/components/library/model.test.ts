import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import { groupInfos } from '@/components/proxies/helpers'
import type { Source } from '@/lib/types'
import { edit, parseDoc } from '@/lib/yaml'

import {
  addSource,
  assignSource,
  changed,
  checkDraft,
  distinct,
  downloadHint,
  dropSource,
  formOf,
  groupsForNew,
  idOf,
  kindOf,
  newNodeText,
  nodesFromYAML,
  providersOf,
  readNodes,
  refOf,
  sameSpec,
  setDialer,
  specOf,
  validateForm,
  validProxy,
  withDraft,
  writeNodes,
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

  it('tells library providers from slots and those written into the config', () => {
    const doc = parseDoc(`proxy-providers:
  a: {type: http, url: "mio://sources/abcdefghij", dialer-proxy: 中转}
  b: {type: http, url: "https://example.com/sub"}
  c: {type: inline, payload: [{name: x, type: direct}]}
  d: {type: http, url: "mio://sources/"}
`)
    const list = providersOf(doc)
    expect(list.map((p) => [p.name, p.id, p.dialer])).toEqual([
      ['a', 'abcdefghij', '中转'],
      ['b', null, ''],
      ['c', null, ''],
      ['d', '', ''],
    ])
    expect(kindOf(list[0]!, [source('abcdefghij', 'A', 'nodes')])).toBe('nodes')
    expect(kindOf(list[0]!, undefined)).toBe('subscription')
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

  it('names nodes going into a set apart from what it has', () => {
    const added = nodesFromYAML(
      [
        { yaml: '{name: 家宽, type: socks5, server: a, port: 1}', name: '家宽' },
        { yaml: '{name: 公司, type: http, server: b, port: 2}', name: '公司' },
      ],
      [],
    )
    const into = distinct(added, ['家宽'])
    expect(into.map((n) => n.summary.name)).toEqual(['家宽 2', '公司'])
    expect(parse(into[0]!.text)).toMatchObject({ name: '家宽 2', server: 'a' })
    expect(into[1]).toBe(added[1])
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

  it('checks names against the library', () => {
    const form = formOf(null, 'nodes')
    expect(validateForm(form, [])).toEqual({ nodes: '至少添加一个节点' })
    form.name = 'A'
    expect(validateForm(form, ['A']).name).toBe('节点库里已经有这个名字了')
  })
})

describe('using sources in a profile', () => {
  const groups = (text: string) => groupInfos(parseDoc(text))

  it('joins the groups that list every source, or lets include-all take it', () => {
    const lists = `proxy-groups:
  - {name: 全部, type: select, use: [机场, 家]}
  - {name: 香港, type: url-test, use: [机场], filter: 港}
  - {name: 自动, type: url-test, include-all: true}
`
    expect(groupsForNew(groups(lists), ['机场', '家'])).toEqual(['全部'])
    expect(groupsForNew(groups(lists), ['机场', '家', '备用'])).toEqual([])
    // The first source goes where devices see it.
    const plain = 'proxy-groups:\n  - {name: 选择, type: select, proxies: [DIRECT]}\n'
    expect(groupsForNew(groups(plain), [])).toEqual(['选择'])
    expect(groupsForNew(groups(lists), [])).toEqual([])
  })

  it('adds a source under a name of its own, and takes it away again', () => {
    const base = `proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT], use: [机场]}
  - {name: 家, type: select, proxies: [DIRECT]}
proxy-providers:
  机场: {type: http, url: "mio://sources/aaaaaaaaaa"}
`
    let done: ReturnType<typeof addSource> | undefined
    const out = edit(base, (d) => {
      done = addSource(d, source('bbbbbbbbbb', '家', 'nodes'))
    })!
    expect(done).toEqual({ name: '家 2', joined: ['选择'] })
    expect(out).toContain('家 2: {type: http, url: mio://sources/bbbbbbbbbb}')
    expect(out).toContain('use: [机场, 家 2]')

    const back = edit(out, (d) => dropSource(d, '家 2'))!
    expect(parse(back)).toEqual(parse(base))
    const none = edit(base, (d) => dropSource(d, '机场'))!
    expect(parse(none)).toEqual({
      'proxy-groups': [
        { name: '选择', type: 'select', proxies: ['DIRECT'] },
        { name: '家', type: 'select', proxies: ['DIRECT'] },
      ],
      'proxy-providers': {},
    })
  })

  it('sets what nodes connect through', () => {
    const base = 'proxy-providers:\n  机场: {type: http, url: "mio://sources/aaaaaaaaaa"}\n'
    const out = edit(base, (d) => setDialer(d, '机场', '中转'))!
    expect(parse(out)).toEqual({
      'proxy-providers': {
        机场: { type: 'http', url: 'mio://sources/aaaaaaaaaa', 'dialer-proxy': '中转' },
      },
    })
    expect(parse(edit(out, (d) => setDialer(d, '机场', ''))!)).toEqual(parse(base))
  })

  it('fills a slot with a source of the library, keeping its name and use', () => {
    const shared = `proxy-groups:
  - {name: 选择, type: select, use: [机场]}
proxy-providers:
  机场: {type: http, url: "mio://sources/", dialer-proxy: 中转}
`
    const out = edit(shared, (d) => assignSource(d, '机场', 'bbbbbbbbbb'))!
    expect(parse(out)).toEqual({
      'proxy-groups': [{ name: '选择', type: 'select', use: ['机场'] }],
      'proxy-providers': {
        机场: { type: 'http', url: 'mio://sources/bbbbbbbbbb', 'dialer-proxy': '中转' },
      },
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
