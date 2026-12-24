import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import { readGroups } from '@/components/groups/model'
import type { Source } from '@/lib/types'
import { edit, parseDoc } from '@/lib/yaml'

import {
  addSource,
  assignSource,
  changed,
  checkDraft,
  distinct,
  draftOf,
  dropSource,
  formOf,
  groupsForNew,
  idOf,
  kindOf,
  newDraft,
  newForm,
  newNodeText,
  nodesFromYAML,
  providersOf,
  readNodes,
  refOf,
  setDialer,
  specOf,
  validateForm,
  withDraft,
  writeNodes,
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

  it('keeps what is written between the nodes with the one it is about', () => {
    const text = `# 自己搭的

# 家里，电信
# 每月 1 号重启
- name: 家宽
  type: socks5
  server: 10.0.0.1
  port: 1080
# 公司，勿动
- name: 公司
  type: http
  server: 10.0.0.2 # 内网
  port: 0808
  # headers: {}
# 到此为止
`
    const nodes = readNodes(text)
    expect(nodes.map((n) => n.text)).toEqual([
      '# 自己搭的\n\n# 家里，电信\n# 每月 1 号重启\nname: 家宽\ntype: socks5\nserver: 10.0.0.1\nport: 1080\n',
      '# 公司，勿动\nname: 公司\ntype: http\nserver: 10.0.0.2 # 内网\nport: 0808\n# headers: {}\n# 到此为止\n',
    ])
    // Only the last line moves in, below the node it now belongs to.
    expect(writeNodes(nodes)).toBe(text.replace('# 到此', '  # 到此'))
    expect(readNodes(writeNodes(nodes)).map((n) => n.text)).toEqual(nodes.map((n) => n.text))
    expect(writeNodes(nodes.toReversed()).startsWith('# 公司，勿动\n- name: 公司\n')).toBe(true)
  })

  it('writes what nodes share out for each', () => {
    const nodes = readNodes(`- &base
  name: a
  type: ss
  server: a.example.com
  port: 8388
  cipher: aes-128-gcm
  password: &key x
- <<: *base
  name: b
- {<<: *base, name: c, server: c.example.com, password: *key}
`)
    expect(nodes.map((n) => n.summary)).toEqual([
      { name: 'a', type: 'ss', server: 'a.example.com', port: '8388' },
      { name: 'b', type: 'ss', server: 'a.example.com', port: '8388' },
      { name: 'c', type: 'ss', server: 'c.example.com', port: '8388' },
    ])
    const written = writeNodes(nodes.slice(1))
    expect(written).not.toMatch(/[&*]/)
    expect(parse(written)).toMatchObject([
      { name: 'b', cipher: 'aes-128-gcm', password: 'x' },
      { name: 'c', cipher: 'aes-128-gcm', password: 'x' },
    ])
  })

  it('renames a node where it stands', () => {
    const [node] = readNodes('# 家里\n- name: 001 # 主\n  type: direct\n')
    expect(node!.summary.name).toBe('001')
    expect(distinct([node!], ['001'])[0]!.text).toBe('# 家里\nname: 001 2 # 主\ntype: direct\n')
  })

  it('keeps block scalars valid', () => {
    const text = writeNodes([{ text: 'name: a\ntype: ss\nnote: |\n  line one\n\n  line two\n' }])
    expect(parse(text)).toEqual([{ name: 'a', type: 'ss', note: 'line one\n\nline two\n' }])
  })

  it('takes a node written as a document of its own', () => {
    const fields = 'name: a\ntype: http\nserver: b.example\nport: 1\n'
    const flow = '{name: a, type: http, server: b.example, port: 1}\n'
    for (const [typed, stored] of [
      ['---\n' + fields, fields],
      ['\uFEFF# 家里\n---\n' + fields + '...\n', '# 家里\n' + fields],
      ['%YAML 1.2\n--- # 家里\n' + fields, '# 家里\n' + fields],
      ['--- ' + flow, flow],
      [fields + 'note: ---\n', fields + 'note: ---\n'],
    ] as const) {
      expect(checkDraft(newDraft(typed), [])).toMatchObject({
        node: { text: stored, summary: { name: 'a' } },
      })
      expect(parse(writeNodes([{ text: stored }]))).toMatchObject([{ name: 'a', port: 1 }])
    }
  })

  it('calls a node without a name after its server', () => {
    const unnamed = '# 家里\ntype: http\nserver: b.example\nport: 1\n'
    expect(checkDraft(newDraft(unnamed), [])).toMatchObject({
      node: { text: unnamed + 'name: b.example\n', summary: { name: 'b.example' } },
    })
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
    const fresh = newDraft(newNodeText(set.map((n) => n.summary.name)))
    // The template is no node yet; left as it is, it is no change either.
    expect(checkDraft(fresh, set)).toEqual({ error: '请填写服务器域名或 IP' })
    expect(withDraft(set, fresh, checkDraft(fresh, set))).toBe(set)

    const written = { ...fresh, text: 'name: 公司\ntype: http\nserver: 10.0.0.2\nport: 8080\n' }
    expect(changed(written)).toBe(true)
    const added = withDraft(set, written, checkDraft(written, set))
    expect(added.map((n) => n.summary.name)).toEqual(['家宽', '公司'])

    const clash = { ...written, text: written.text.replace('公司', '家宽') }
    expect(checkDraft(clash, set)).toEqual({ error: '当前分组已存在同名节点「家宽」' })
    expect(withDraft(set, clash, checkDraft(clash, set))).toBe(set)

    const first = set[0]!
    const edit = { ...draftOf(first), text: first.text.replace('1080', '1081') }
    const edited = withDraft(set, edit, checkDraft(edit, set))
    expect(edited).toHaveLength(1)
    expect(edited[0]).toMatchObject({ key: first.key, summary: { name: '家宽', port: '1081' } })
  })
})

describe('the library form', () => {
  it('saves only what is set', () => {
    const form = newForm('subscription', ['example'], 'https://sub.example.com/x')
    expect(form.name).toBe('example 2')
    form.headers = 'User-Agent: clash.meta'
    form.renames = [
      { pattern: '^\\[(.+?)\\]', target: '$1 ' },
      { pattern: '', target: '' },
    ]
    form.set = { udp: true, tfo: undefined }
    form.flag = 'add'
    expect(specOf(form)).toEqual({
      name: 'example 2',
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
    const again = specOf(formOf(spec))
    // Nodes come back in block style, the way the sheet writes them.
    expect(again).toEqual({ ...spec, nodes: again.nodes })
    expect(parse(again.nodes!)).toEqual(parse(spec.nodes))
    expect(specOf(formOf(again))).toEqual(again)
    const sub = { name: '机场', kind: 'subscription' as const, url: 'https://a.example/x' }
    expect(specOf(formOf({ ...sub, interval: 86400 }))).toEqual({ ...sub, interval: 86400 })
    expect(specOf(formOf({ ...sub, interval: 3600 }))).toEqual(sub)
  })

  it('checks names against the library', () => {
    const form = newForm('nodes', [])
    expect(validateForm(form, [])).toEqual({ nodes: '至少添加一个节点' })
    form.name = 'A'
    expect(validateForm(form, ['A']).name).toBe('节点库中已存在同名来源')
  })

  it('says what a subscription is missing', () => {
    const form = newForm('subscription', [], 'https://sub.example.com/x')
    form.renames = [{ pattern: '', target: '香港' }]
    form.headers = 'User-Agent'
    form.proxy = '127.0.0.1'
    expect(Object.keys(validateForm(form, []))).toEqual(['proxy', 'headers', 'renames'])
  })
})

describe('using sources in a profile', () => {
  const forNew = (text: string, providers: string[]) =>
    groupsForNew(readGroups(parseDoc(text)), providers).map((g) => g.name)

  it('joins the groups that list every source, or lets include-all take it', () => {
    const lists = `proxy-groups:
  - {name: 全部, type: select, use: [机场, 家]}
  - {name: 香港, type: url-test, use: [机场], filter: 港}
  - {name: 自动, type: url-test, include-all: true}
`
    expect(forNew(lists, ['机场', '家'])).toEqual(['全部'])
    expect(forNew(lists, ['机场', '家', '备用'])).toEqual([])
    // The first source goes where devices see it.
    const plain = 'proxy-groups:\n  - {name: 选择, type: select, proxies: [DIRECT]}\n'
    expect(forNew(plain, [])).toEqual(['选择'])
    expect(forNew(lists, [])).toEqual([])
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
