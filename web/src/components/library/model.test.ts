import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import { readGroups } from '@/components/groups/model'
import type { Source, SourceSpec } from '@/lib/types'
import { edit, parseDoc } from '@/lib/yaml/doc'

import {
  addSource,
  alone,
  alters,
  assignSource,
  blankForm,
  changed,
  checkDraft,
  distinct,
  downloadText,
  draftOf,
  dropNode,
  dropSource,
  edited,
  forcedText,
  formOf,
  groupsForNew,
  idFor,
  idOf,
  moveSource,
  named,
  namesOf,
  namingText,
  newDraft,
  newNodeText,
  nodesFromYAML,
  nowOf,
  placesOf,
  providersOf,
  readNodes,
  refOf,
  specOf,
  switched,
  validateForm,
  withDraft,
  writeNodes,
  type SourceForm,
} from './model'
import { exampleFor } from './script'

const source = (
  id: string,
  key: string,
  name = key,
  kind: Source['kind'] = 'subscription',
): Source => ({
  id,
  key,
  name,
  kind,
  rev: 1,
  created: 0,
  updated: 0,
  users: [],
  shares: [],
  state: { status: 'ok', count: 1 },
})

it('leaves out what is no node of a new subscription, unless told otherwise', () => {
  const notices = '到期|流量'
  const blank = blankForm('subscription', notices)
  expect(specOf(edited(blank, { url: 'https://a.example/sub' }))).toMatchObject({
    kind: 'subscription',
    excludeFilter: notices,
  })
  expect(specOf(edited(blank, { excludeFilter: '' }))).not.toHaveProperty('excludeFilter')
  expect(blankForm('script', notices).excludeFilter).toBe(notices)
  expect(blankForm('nodes', notices).excludeFilter).toBe('')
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
    expect(list.map((p) => [p.key, p.id, p.dialer])).toEqual([
      ['a', 'abcdefghij', '中转'],
      ['b', null, ''],
      ['c', null, ''],
      ['d', '', ''],
    ])
  })

  it('calls providers as the library does, or by what a config says', () => {
    const doc = parseDoc(`proxy-providers:
  main: {type: http, url: "mio://sources/a", name: 旧名称}
  hk: {type: http, url: "mio://sources/b", filter: 香港}
  jp: {type: http, url: "mio://sources/b", filter: 日本}
  gone: {type: http, url: "mio://sources/c"}
  sub: {type: http, url: "mio://sources/", name: 备用}
  spare: {type: http, url: "mio://sources/", name: 备用}
`)
    const list = providersOf(doc, [source('a', 'x', '机场'), source('b', 'y', '家')])
    expect(list.map((p) => p.name)).toEqual([
      '机场',
      '家（hk）',
      '家（jp）',
      'gone',
      '备用（sub）',
      '备用（spare）',
    ])
    expect(['main', 'gone', 'no'].map(namesOf(list))).toEqual(['机场', 'gone', 'no'])
  })

  it('finds a provider again when its source has another ID', () => {
    const at = (text: string) => providersOf(parseDoc(`proxy-providers: {${text}}\n`))
    const [was] = at('a: {type: http, url: "mio://sources/one"}')
    const now = 'b: {type: http, url: "mio://sources/one"}'
    expect(nowOf(at(now), was!)?.key).toBe('b')
    expect(nowOf(at(`${now}, a: {type: http, url: "mio://sources/"}`), was!)?.key).toBe('a')
    // Two that wait for a source have nothing in common.
    const [slot] = at('c: {type: http, url: "mio://sources/"}')
    expect(nowOf(at('d: {type: http, url: "mio://sources/"}'), slot!)).toBeUndefined()
  })
})

describe('nodes of a set', () => {
  it('round-trips a block list, comments and all', () => {
    const text = `- name: 家宽 # 电信
  type: socks5
  server: 10.0.0.1
  port: 1080
# 楼下
- {name: 公司, type: http, server: 10.0.0.2, port: 8080} # 内网
`
    const nodes = readNodes(text)
    expect(nodes.map((n) => n.summary.name)).toEqual(['家宽', '公司'])
    const written = writeNodes(nodes)
    expect(written).toContain('name: 家宽 # 电信\n')
    // One that gets lines of its own has what was behind it above.
    expect(written).toContain('# 楼下\n# 内网\n- name: 公司\n')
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
      { name: 'a', type: 'ss', server: 'a.example.com', port: '8388', disabled: false },
      { name: 'b', type: 'ss', server: 'a.example.com', port: '8388', disabled: false },
      { name: 'c', type: 'ss', server: 'c.example.com', port: '8388', disabled: false },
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
    // One that nobody typed gives way to others.
    const set = readNodes('- {name: b.example, type: http, server: b.example, port: 2}\n')
    expect(checkDraft(newDraft(unnamed), set, ['b.example 2'])).toMatchObject({
      node: { text: unnamed + 'name: b.example 3\n', summary: { name: 'b.example 3' } },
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
    expect(checkDraft(fresh, set)).toEqual({ error: '请填写服务器域名或 IP', at: 'server' })
    expect(withDraft(set, fresh, checkDraft(fresh, set))).toBe(set)

    const written = { ...fresh, text: 'name: 公司\ntype: http\nserver: 10.0.0.2\nport: 8080\n' }
    expect(changed(written)).toBe(true)
    const added = withDraft(set, written, checkDraft(written, set))
    expect(added.map((n) => n.summary.name)).toEqual(['家宽', '公司'])

    const clash = { ...written, text: written.text.replace('公司', '家宽') }
    expect(checkDraft(clash, set)).toEqual({ error: '已有同名的节点“家宽”', at: 'name' })
    expect(withDraft(set, clash, checkDraft(clash, set))).toBe(set)

    const first = set[0]!
    const edit = { ...draftOf(first), text: first.text.replace('1080', '1081') }
    const edited = withDraft(set, edit, checkDraft(edit, set))
    expect(edited).toHaveLength(1)
    expect(edited[0]).toMatchObject({ key: first.key, summary: { name: '家宽', port: '1081' } })
  })

  it('has the nodes that connect through another one follow its new name', () => {
    const set = readNodes(`- {name: 家宽, type: socks5, server: 10.0.0.1, port: 1080}
# 经过家宽
- {name: 公司, type: http, server: 10.0.0.2, port: 1, dialer_proxy: 家宽} # 留着
- {name: 备用, type: http, server: 10.0.0.3, port: 1, dialer-proxy: 公司}
`)
    const draft = { ...draftOf(set[0]!), text: set[0]!.text.replace('家宽', '家') }
    const now = withDraft(set, draft, checkDraft(draft, set))
    expect(writeNodes(now)).toBe(writeNodes(set).replaceAll(/: 家宽$/gm, ': 家'))
    expect(now[1]!.text).toContain('dialer_proxy: 家\n')
    expect(now[2]).toBe(set[2])
  })
})

describe('nodes that are switched off', () => {
  it('stay in their set, and say so near their beginning', () => {
    const text = '# 主\n- name: 家宽\n  type: socks5\n  server: 10.0.0.1 # 楼上\n  port: 1080\n'
    const [node] = readNodes(text)
    const off = switched(node!, true)
    expect(off.summary.disabled).toBe(true)
    expect(writeNodes([off])).toBe(text.replace('socks5\n', 'socks5\n  disabled: true\n'))
    const on = switched(off, false)
    expect(on.summary.disabled).toBe(false)
    expect(writeNodes([on])).toBe(text)
  })

  it('are on again however that was written', () => {
    const [node] = readNodes('- {name: 家宽, type: direct, Disabled: true}\n')
    expect(node!.summary.disabled).toBe(true)
    expect(parse(switched(node!, false).text)).toEqual({ name: '家宽', type: 'direct' })
  })
})

describe('the library form', () => {
  const form = (spec: Partial<SourceSpec>, edit: Partial<SourceForm> = {}): SourceForm =>
    edited(formOf({ key: '', name: '', kind: 'subscription', ...spec }), edit)

  it('saves only what is set', () => {
    const typed = form(
      { name: 'example', url: 'https://sub.example.com/x' },
      {
        headers: 'User-Agent: clash.meta',
        renames: [
          { pattern: '^\\[(.+?)\\]', target: '$1 ' },
          { pattern: '', target: '' },
        ],
        set: { udp: true, tfo: undefined },
        flag: 'add',
      },
    )
    expect(specOf(typed)).toEqual({
      key: '',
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
      key: 'home',
      name: '家',
      kind: 'nodes' as const,
      nodes: '- {name: a, type: direct}\n',
      prefix: '家 | ',
      flag: 'remove' as const,
      set: { 'skip-cert-verify': false, udp: true },
    }
    const again = specOf(formOf(spec))
    expect(specOf(formOf({ ...spec, disabled: true })).disabled).toBe(true)
    // Nodes come back in block style, the way the sheet writes them.
    expect(again).toEqual({ ...spec, nodes: again.nodes })
    expect(parse(again.nodes!)).toEqual(parse(spec.nodes))
    expect(specOf(formOf(again))).toEqual(again)
    const url = 'https://a.example/x'
    const sub = { key: 'a', name: '机场', kind: 'subscription' as const, url }
    expect(specOf(formOf({ ...sub, interval: 86400 }))).toEqual({ ...sub, interval: 86400 })
    expect(specOf(formOf({ ...sub, interval: 3600 }))).toEqual(sub)
    const scripted: SourceSpec = {
      key: 'a',
      name: '网页',
      kind: 'script',
      script: 'function main() {}\n',
      variables: { username: { value: 'me', secret: false } },
    }
    expect(specOf(formOf(scripted))).toEqual(scripted)
  })

  it('has variables for as long as there is a script', () => {
    const password = { value: ' ', secret: true }
    const blank = { value: '', secret: false }
    const was = form({ kind: 'script', script: 'main', variables: { password } })
    const spec = (edit: Partial<SourceForm>) => specOf(edited(was, edit))
    expect(spec({ variables: { password, username: blank } }).variables).toEqual({ password })
    expect(spec({ variables: { password: blank } })).not.toHaveProperty('variables')
  })

  it('has what its kind has', () => {
    const all = edited(form({ name: 'A' }), {
      url: 'https://a.example/x',
      headers: 'User-Agent: x',
      script: 'main',
      proxy: ' socks5://127.0.0.1:1080 ',
      interval: '86400',
    })
    const of = (kind: SourceForm['kind']) => Object.keys(specOf({ ...all, kind })).slice(3)
    expect(of('subscription')).toEqual(['url', 'header', 'proxy', 'interval'])
    expect(of('script')).toEqual(['script', 'proxy', 'interval'])
    expect(of('nodes')).toEqual(['nodes'])
  })

  it('changes only the forced settings an edit names', () => {
    const was = form({ set: { udp: true, tfo: false } })
    expect(edited(was, { set: { tfo: undefined }, prefix: 'A ' })).toEqual({
      ...was,
      prefix: 'A ',
      set: { udp: true, tfo: undefined },
    })
  })

  it('tells whether edits leave anything different', () => {
    const nodes = 'trojan://p@a.example:443#A'
    const was = formOf({ key: 'a', name: 'A', kind: 'nodes', nodes })
    expect(alters(was, {})).toBe(false)
    expect(alters(was, { name: 'B' })).toBe(true)
    expect(alters(was, { key: 'b' })).toBe(true)
    expect(alters(was, { set: { udp: true } })).toBe(true)
    // Changed back, or put into the list again as they were.
    expect(alters(was, { name: 'A', nodes: [...was.nodes], set: { udp: undefined } })).toBe(false)
  })

  it('goes by its address or its only node until it is named', () => {
    const url = 'https://sub.example.com/x'
    expect(named(form({ url }), []).name).toBe('example')
    expect(named(form({ url }), ['example']).name).toBe('example 2')
    expect(named(form({}), []).name).toBe('')
    const script = (script: string) => named(form({ kind: 'script', script }), []).name
    expect(script(exampleFor(url))).toBe('example')
    expect(script(exampleFor(''))).toBe('脚本')
    expect(script("fetch('http://192.168.1.2/servers')")).toBe('脚本')

    const home = '- {name: 家宽, type: direct}\n'
    const nodes = (text: string, name = '') => form({ kind: 'nodes', name, nodes: text })
    expect(named(nodes(home + home.replace('家宽', '公司')), []).name).toBe('自建节点')
    expect(named(nodes(''), ['自建节点']).name).toBe('自建节点 2')
    // The node has the same name as what it is in the library.
    for (const [taken, name] of [
      [[], '家宽'],
      [['家宽'], '家宽 2'],
    ] as const) {
      const one = named(nodes(home), taken)
      expect(one.name).toBe(name)
      expect(alone(one)).toBe(true)
      expect(parse(writeNodes(one.nodes))).toEqual([{ name, type: 'direct' }])
    }

    // The two are renamed together while they are one and the same.
    expect(alone(nodes(home, '家宽'))).toBe(true)
    expect(alone(nodes(home, '家里'))).toBe(false)
    // One that is off by itself can be on again only by itself.
    expect(alone(nodes(home.replace('}', ', disabled: true}'), '家宽'))).toBe(false)
    expect(alone(form({ kind: 'nodes', name: '家宽', nodes: home, disabled: true }))).toBe(true)
    expect(alone(nodes(home + home.replace('家宽', '公司'), '家宽'))).toBe(false)
    expect(alone(edited(nodes(home, '家宽'), { prefix: 'A ' }))).toBe(false)
    expect(alone(edited(nodes(home, '家宽'), { set: { udp: true } }))).toBe(false)
  })

  it('says what is set', () => {
    const plain = form({})
    expect([namingText(plain), forcedText(plain), downloadText(plain)]).toEqual(['', '', ''])
    const full = form({
      flag: 'add',
      prefix: 'A ',
      suffix: '',
      rename: [{ pattern: 'HK', target: '香港' }],
      set: { udp: true, 'skip-cert-verify': false, 'support-x25519mlkem768': true },
      proxy: 'socks5://127.0.0.1:1080',
      header: { 'User-Agent': ['clash.meta'], Cookie: ['a=1'] },
    })
    expect(namingText(full)).toBe('添加国旗 · 前缀“A ” · 替换 1 处文本')
    expect(forcedText(full)).toBe('开启 UDP · 关闭 跳过证书验证 · 开启 REALITY 后量子密钥交换')
    expect(downloadText(full)).toBe('经 socks5://127.0.0.1:1080 · 2 个请求头')
    expect(downloadText({ ...full, kind: 'script' })).toBe('经 socks5://127.0.0.1:1080')
  })

  it('gets an ID of what it is called, where it is from or what it is', () => {
    const url = 'https://sub.example.com/x'
    expect(idFor(form({ name: 'iKuuu VPN', url }), [])).toBe('ikuuu-vpn')
    expect(idFor(form({ name: '机场', url }), [])).toBe('example')
    expect(idFor(form({ name: '机场', url }), ['example'])).toBe('example-2')
    expect(idFor(form({ name: '机场' }), [])).toBe('sub')
    expect(idFor(form({ kind: 'nodes', name: '家宽' }), [])).toBe('nodes')
    expect(idFor(form({ kind: 'script', name: '机场', script: exampleFor(url) }), [])).toBe(
      'example',
    )
    expect(idFor(form({ kind: 'script', name: '机场', script: exampleFor('') }), [])).toBe('script')
  })

  it('checks names and IDs against the library', () => {
    const others = [{ key: 'a', name: 'A' }]
    const nodes = '- {name: x, type: direct}\n'
    const wrong = (spec: Partial<SourceSpec>) =>
      validateForm(form({ kind: 'nodes', nodes, ...spec }), others)
    expect(wrong({ name: 'B', nodes: '' })).toEqual({ nodes: '至少添加一个节点' })
    expect(wrong({ name: 'A' })).toEqual({ name: '节点库中已有同名的来源' })
    expect(wrong({})).toEqual({ name: '请填写名称' })
    expect(wrong({ name: 'B', key: 'a' })).toEqual({ key: '节点库中已有相同的 ID' })
    expect(wrong({ name: 'B', key: '机场' }).key).toMatch('ID 仅支持英文字母')
    expect(wrong({ name: 'B', key: 'b' })).toEqual({})
  })

  it('says what a subscription is missing', () => {
    const typed = form(
      { name: 'example', url: 'https://sub.example.com/x', proxy: '127.0.0.1' },
      { renames: [{ pattern: '', target: '香港' }], headers: 'User-Agent' },
    )
    expect(Object.keys(validateForm(typed, []))).toEqual(['headers', 'proxy', 'renames'])
  })

  it('says what a script is missing', () => {
    const problems = (script: string) =>
      validateForm(form({ kind: 'script', name: 'A', script }, { headers: 'User-Agent' }), [])
    expect(problems(' \n').script?.error).toBe('请填写脚本')
    expect(problems(exampleFor('')).script?.error).toContain('实际网址')
    expect(problems(exampleFor('https://a.example'))).toEqual({})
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

  it('adds a source by its ID, and takes it away again', () => {
    const base = `proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT], use: [sub]}
  - {name: home, type: select, proxies: [DIRECT]}
proxy-providers:
  sub: {type: http, url: "mio://sources/aaaaaaaaaa"}
`
    let joined: string[] = []
    const add = (text: string, key: string) =>
      edit(text, (d) => {
        joined = addSource(d, source('bbbbbbbbbb', key, '家', 'nodes'))
      })!
    const out = add(base, 'mine')
    expect(joined).toEqual(['选择'])
    expect(out).toContain('mine: {type: http, url: mio://sources/bbbbbbbbbb}')
    expect(out).toContain('use: [sub, mine]')

    const back = edit(out, (d, shared) => dropSource(d, shared, 'mine'))!
    expect(parse(back)).toEqual(parse(base))
    // Neither a source nor a group has it already.
    expect(add(base, 'sub')).toContain('use: [sub, sub-2]')
    expect(add(base, 'home')).toContain('use: [sub, home-2]')
    // Nothing is left of what only held the sources.
    const none = edit(base, (d, shared) => dropSource(d, shared, 'sub'))!
    expect(none).toBe(`proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT]}
  - {name: home, type: select, proxies: [DIRECT]}
`)
    expect(add(none, 'sub')).toContain(
      'proxy-providers:\n  sub: {type: http, url: mio://sources/bbbbbbbbbb}',
    )
  })

  it('moves a source, and along with it in the groups that have no order of their own', () => {
    const text = `x-auto: &auto {type: url-test, use: [a, b, c]}
proxy-providers:
  a: {type: http}
  # 自建的
  b: {type: http}
  c: {type: http}
proxy-groups:
  - {name: 全部, type: select, use: [a, b, c]}
  - {name: 两个, type: select, use: [a, c]}
  - {name: 自己的, type: select, use: [c, a]}
  - {name: 一个, type: select, use: [b]}
  - {name: 香港, <<: *auto, filter: 港}
  - {name: 日本, <<: *auto, filter: 日}
`
    expect(edit(text, (d, shared) => moveSource(d, shared, 'c', 'a')))
      .toBe(`x-auto: &auto {type: url-test, use: [c, a, b]}
proxy-providers:
  c: {type: http}
  a: {type: http}
  # 自建的
  b: {type: http}
proxy-groups:
  - {name: 全部, type: select, use: [c, a, b]}
  - {name: 两个, type: select, use: [c, a]}
  - {name: 自己的, type: select, use: [c, a]}
  - {name: 一个, type: select, use: [b]}
  - {name: 香港, <<: *auto, filter: 港}
  - {name: 日本, <<: *auto, filter: 日}
`)
  })

  it('takes a node away with the places that name it, unless there is another of its name', () => {
    const base = `proxies:
  - {name: 甲, type: ss}
  - {name: 乙, type: ss}
  - {name: 乙, type: ss}
proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT, 甲, 乙]}
rules:
  - DOMAIN,a.com,甲
  - MATCH,选择
`
    const members = (text: string) => parse(text)['proxy-groups'][0].proxies
    const names = (text: string) => parse(text).proxies?.map((p: { name: string }) => p.name)

    const first = edit(base, (d, shared) => dropNode(d, shared, 0, '甲'))!
    expect(names(first)).toEqual(['乙', '乙'])
    expect(members(first)).toEqual(['DIRECT', '乙'])
    // Rules are for the user to change: the problems name them.
    expect(parse(first).rules[0]).toBe('DOMAIN,a.com,甲')

    const twin = edit(first, (d, shared) => dropNode(d, shared, 1, ''))!
    expect(names(twin)).toEqual(['乙'])
    expect(members(twin)).toEqual(['DIRECT', '乙'])
    const last = edit(twin, (d, shared) => dropNode(d, shared, 0, '乙'))!
    expect(parse(last)).not.toHaveProperty('proxies')
    expect(members(last)).toEqual(['DIRECT'])
  })

  it('finds nodes where they are now', () => {
    const base = 'proxies: [{name: 甲}, "ss://a#乙", {name: 乙}, {}, {name: 乙}, {name: 1}]\n'
    const before = parseDoc(base)
    expect(placesOf(before, before)).toEqual([0, 1, 2, 3, 4, 5])
    const out = edit(base, (d, shared) => dropNode(d, shared, 0, '甲'))!
    expect(placesOf(before, parseDoc(out))).toEqual([undefined, 0, 1, 2, 3, 4])
    // A link and a node of the same name are not taken for one another.
    const unlinked = edit(out, (d, shared) => dropNode(d, shared, 0, ''))!
    expect(placesOf(before, parseDoc(unlinked))).toEqual([undefined, undefined, 0, 1, 2, 3])
    expect(placesOf(before, parseDoc('{}'))).toEqual(Array(6).fill(undefined))
    expect(placesOf(parseDoc('{}'), before)).toEqual([])
  })

  it('fills a slot with a source of the library, which goes by the ID of that', () => {
    const text = `proxy-groups:
  - {name: 选择, type: select, use: [sub, other]}
  - {name: 自动, type: url-test, use: [sub]}
proxy-providers:
  sub: {type: http, url: "mio://sources/", name: 机场, dialer-proxy: 中转}
  other: {type: http, url: "mio://sources/", name: 备用}
`
    const assigned = (at: string, key: string) =>
      parse(edit(text, (d, shared) => assignSource(d, shared, at, source('bbbbbbbbbb', key)))!)
    expect(assigned('sub', 'main')).toEqual({
      'proxy-groups': [
        { name: '选择', type: 'select', use: ['main', 'other'] },
        { name: '自动', type: 'url-test', use: ['main'] },
      ],
      'proxy-providers': {
        main: { type: 'http', url: 'mio://sources/bbbbbbbbbb', 'dialer-proxy': '中转' },
        other: { type: 'http', url: 'mio://sources/', name: '备用' },
      },
    })
    // It may have been the same all along, but not that of another one.
    const keys = (at: string, key: string) => Object.keys(assigned(at, key)['proxy-providers'])
    expect(keys('sub', 'sub')).toEqual(['sub', 'other'])
    expect(keys('sub', 'other')).toEqual(['other-2', 'other'])
    expect(keys('gone', 'main')).toEqual(['sub', 'other'])
  })
})
