import { describe, expect, it } from 'vitest'
import {
  Alias,
  Document,
  isAlias,
  isMap,
  isSeq,
  Pair,
  parseDocument,
  Scalar,
  YAMLMap,
  YAMLSeq,
} from 'yaml'

import {
  addToList,
  deleteGroup,
  duplicateGroup,
  readGroups,
  removeFromList,
} from '@/components/groups/model'

import { ensureSeq, findNamed, seqOf } from '../config'
import { removeProviderUse, referencesTo, renameOutbound } from '../refs'
import { allRules, newRuleItem, readRules, writeRules } from '../rules'
import { foldBack, writeOut } from './anchors'
import { type Doc, edit, parseDoc } from './doc'
import { change, random } from './random'
import { SCHEMA } from './schema'
import { bool, move, setValue } from './values'

const shared = `x-test: &test {url: https://www.gstatic.com/generate_204, interval: 300}
x-pick: &pick
  type: select
  # 常用出口
  proxies: [HK, DIRECT]
  hidden: true
proxy-groups:
  - {name: HK, type: url-test, <<: *test, use: &use [机场]}
  - name: 视频
    <<: *pick
    icon: v.png
  - {name: 游戏, <<: [*pick, *test], hidden: false}
  - name: 下载
    type: fallback
    <<: *test
    proxies: &all [HK, 视频, DIRECT] # 顺序有意义
  - name: 其他
    type: select
    use: *use
    proxies: *all # 同上
rules:
  - &ads DOMAIN-SUFFIX,ads.test,HK
  # 又一次
  - *ads # 重复
  - MATCH,HK
`

const group = (doc: Doc, name: string) => findNamed(doc, 'proxy-groups', name)!.node

function rules(doc: Doc) {
  return allRules(readRules(seqOf(doc, 'rules'))).map((r) => r.raw)
}

describe('reading anchors', () => {
  it('finds what entries take from them', () => {
    const groups = readGroups(parseDoc(shared))
    const hidden = (g: (typeof groups)[number]) => bool(g.node.get('hidden'))
    expect(groups.map((g) => [g.name, g.type, g.interval, g.proxies, g.use, hidden(g)])).toEqual([
      ['HK', 'url-test', '300', [], ['机场'], false],
      ['视频', 'select', '', ['HK', 'DIRECT'], [], true],
      // Its own keys win over merged ones.
      ['游戏', 'select', '300', ['HK', 'DIRECT'], [], false],
      ['下载', 'fallback', '300', ['HK', '视频', 'DIRECT'], [], false],
      ['其他', 'select', '', ['HK', '视频', 'DIRECT'], ['机场'], false],
    ])
    expect(rules(parseDoc(shared))).toEqual([
      'DOMAIN-SUFFIX,ads.test,HK',
      'DOMAIN-SUFFIX,ads.test,HK',
      'MATCH,HK',
    ])
    expect(referencesTo(parseDoc(shared), 'HK').map((r) => r.where)).toEqual([
      '策略组「视频」的成员',
      '策略组「游戏」的成员',
      '策略组「下载」的成员',
      '策略组「其他」的成员',
      '规则 #1',
      '规则 #2',
      '规则 #3',
    ])
  })

  it('takes earlier merges over later ones', () => {
    const text =
      'a: &a {x: 1, y: 1}\nb: &b {<<: *a, y: 2, z: 2}\nc: {<<: [*b, {x: 9, w: 9}], z: 3}\n'
    expect(parseDoc(text).toJSON().c).toEqual({ x: 1, y: 2, z: 3, w: 9 })
  })

  it('reports aliases that name nothing, as the server does', () => {
    const doc = parseDoc('a: 1\nb:\n  c: *gone\nd: &d [*d]\n')
    expect(doc.errors.map((e) => [e.message, e.linePos?.[0]])).toEqual([
      ['锚点「gone」未定义', { line: 3, col: 6 }],
      ['锚点「d」未定义', { line: 4, col: 8 }],
    ])
    expect(edit('a: *gone\n', (d) => d.set('b', 1))).toBeNull()
  })

  it('stops at aliases that blow up', () => {
    const lines = ['a0: &a0 [x, x, x, x, x, x, x, x, x, x]']
    for (let i = 1; i < 12; i++)
      lines.push(
        `a${i}: &a${i} [${Array(10)
          .fill(`*a${i - 1}`)
          .join(', ')}]`,
      )
    const [error] = parseDoc(lines.join('\n')).errors
    expect(error?.message).toBe('锚点（&）展开后超出大小限制')
  })
})

describe('editing around anchors', () => {
  it('leaves them as they are when the edit is elsewhere', () => {
    expect(edit(shared, () => {})).toBe(shared)
    expect(
      edit(shared, (d) => writeRules(ensureSeq(d, 'rules'), readRules(seqOf(d, 'rules')))),
    ).toBe(shared)
    const out = edit(shared, (d) => d.set('mode', 'rule'))!
    expect(out.replace('mode: rule\n', '')).toBe(shared)
  })

  it('makes a change in one entry the entry’s own', () => {
    const add = edit(shared, (d) => addToList(d, group(d, '其他'), 'proxies', '新'))!
    expect(add).toContain('    proxies: [HK, 视频, DIRECT, 新] # 同上\n')
    expect(add).toContain('    proxies: &all [HK, 视频, DIRECT] # 顺序有意义\n')
    expect(add).toContain('    use: *use\n')

    // The other settings of the anchor go on coming from it.
    const drop = edit(shared, (d) => removeFromList(d, group(d, '视频'), 'proxies', 0))!
    expect(drop).toContain(
      '  - name: 视频\n    <<: *pick\n    proxies: [DIRECT]\n    icon: v.png\n',
    )
    expect(drop).toContain('  proxies: [HK, DIRECT]\n  hidden: true\n')
    expect(drop).toContain('  - {name: 游戏, <<: [*pick, *test], hidden: false}\n')

    // Merging would bring a removed setting back.
    const show = edit(shared, (d) => setValue(d, group(d, '视频'), 'hidden', undefined))!
    expect(show).toContain(
      '  - name: 视频\n    type: select\n    proxies: [HK, DIRECT]\n    icon: v.png\n',
    )
  })

  it('keeps what is said about a merge that it writes out', () => {
    const said = `x-pick: &pick {type: select, proxies: [A], hidden: true}
proxy-groups:
  - name: 视频

    # 共用
    <<: *pick # 常用
    icon: v.png
  - name: 空
    <<: *pick # 全部
`
    const hide = (name: string, keys: string[]) =>
      edit(said, (d) => keys.forEach((key) => group(d, name).delete(key)))!
    expect(hide('视频', ['hidden'])).toContain(
      '  - name: 视频\n\n    # 共用\n    # 常用\n    type: select\n    proxies: [A]\n    icon: v.png\n',
    )
    expect(hide('视频', ['type', 'proxies', 'hidden'])).toContain(
      '  - name: 视频\n\n    # 共用\n    # 常用\n    icon: v.png\n',
    )
    expect(hide('空', ['type', 'proxies', 'hidden'])).toContain('  - name: 空\n    # 全部\n')
  })

  it('does not carry a change of the anchored entry over to the others', () => {
    const out = edit(shared, (d) => removeFromList(d, group(d, '下载'), 'proxies', 1))!
    expect(out).toContain('    proxies: &all [HK, DIRECT] # 顺序有意义\n')
    expect(out).toContain('    proxies: [HK, 视频, DIRECT] # 同上\n')

    const interval = edit(shared, (d) =>
      setValue(d, d.get('x-test', true) as never, 'interval', 60),
    )!
    expect(parseDoc(interval).toJSON()['proxy-groups'][0]).toMatchObject({ interval: 300 })
  })

  it('writes out what loses its anchor or comes before it', () => {
    const moved = edit(shared, (d) => move(seqOf(d, 'proxy-groups')!.items, 4, 0))!
    expect(moved).toContain(
      'proxy-groups:\n  - name: 其他\n    type: select\n    use: [机场]\n    proxies: [HK, 视频, DIRECT] # 同上\n',
    )
    const gone = edit(shared, (d, s) => deleteGroup(d, s, { index: 3, name: '下载' }, ''))!
    expect(gone).toContain('    use: *use\n    proxies: [HK, 视频, DIRECT] # 同上\n')
    for (const out of [moved, gone]) expect(parseDoc(out).errors).toEqual([])
  })

  it('merges no list that has something else than mappings', () => {
    const list = 'a: &a [{x: 1}]\nb:\n  <<: *a\n  y: 2\n'
    const out = edit(list, (d) => seqOf(d, 'a')!.items.push(new Scalar(5)))
    expect(out).toBe('a: &a [{x: 1}, 5]\nb:\n  x: 1\n  y: 2\n')
  })

  it('renames and removes in the anchors too', () => {
    const renamed = edit(shared, (d, s) => renameOutbound(d, s, 'HK', '香港'))!
    expect(renamed).toBe(
      shared
        .replaceAll('[HK,', '[香港,')
        .replaceAll('name: HK', 'name: 香港')
        .replaceAll(',HK\n', ',香港\n'),
    )
    const removed = edit(shared, (d, s) => deleteGroup(d, s, { index: 0, name: 'HK' }, 'DIRECT'))!
    expect(removed).toContain('  proxies: [DIRECT]\n  hidden: true\n')
    expect(removed).toContain('  - name: 视频\n    <<: *pick\n    icon: v.png\n')
    expect(removed).toContain('  - *ads # 重复\n')
    expect(readGroups(parseDoc(removed)).flatMap((g) => g.proxies)).not.toContain('HK')

    const uses =
      'x-use: &use {use: &list [a]}\nproxy-groups:\n  - {name: A, type: select, <<: *use}\n  - {name: B, type: select, use: *list}\n'
    const unused = edit(uses, (d, s) => removeProviderUse(d, s, 'a'))!
    expect(unused).toBe('proxy-groups:\n  - {name: A, type: select}\n  - {name: B, type: select}\n')
  })

  it('has a copy share what the entry shares, and names nodes once', () => {
    const copied = (index: number, name: string) =>
      edit(shared, (d, s) => duplicateGroup(d, s, { index, name }, `${name} 2`))!
    expect(copied(1, '视频')).toBe(
      shared.replace(/ {2}- name: 视频\n(.*\n){2}/, (own) => own + own.replace('视频', '视频 2')),
    )
    expect(copied(2, '游戏')).toContain(
      '{name: 游戏, <<: [*pick, *test], hidden: false}\n  - {name: 游戏 2, <<: [*pick, *test], hidden: false}\n',
    )
    expect(copied(3, '下载')).toContain(
      '  - name: 下载 2\n    type: fallback\n    <<: *test\n    proxies: [HK, 视频, DIRECT] # 顺序有意义\n',
    )
    expect(copied(4, '其他').match(/use: \*use\n {4}proxies: \*all # 同上\n/g)).toHaveLength(2)
  })

  it('keeps an alias rule until it changes', () => {
    const insert = edit(shared, (d) => {
      const seq = ensureSeq(d, 'rules')
      writeRules(seq, [newRuleItem('DOMAIN,new.test,HK'), ...readRules(seq)])
    })!
    expect(insert).toContain(
      'rules:\n  - DOMAIN,new.test,HK\n  - &ads DOMAIN-SUFFIX,ads.test,HK\n  # 又一次\n  - *ads # 重复\n',
    )
    const retarget = edit(shared, (d) => {
      const seq = ensureSeq(d, 'rules')
      const rules = readRules(seq)
      allRules(rules)[1]!.raw = 'DOMAIN-SUFFIX,ads.test,REJECT'
      writeRules(seq, rules)
    })!
    expect(retarget).toContain('  # 又一次\n  - DOMAIN-SUFFIX,ads.test,REJECT # 重复\n')
  })
})

/** Makes up a config whose entries share a lot. Names are given again and again, also inside of what has them. */
function sharing(roll: (n: number) => number): string {
  const names = new Map<string, unknown>()
  const stands = new Map<Alias, unknown>()
  const follow = (node: unknown) => (isAlias(node) ? stands.get(node) : node)
  const alias = (fits: (name: string, node: unknown) => boolean) => {
    const fitting = [...names].filter(([name, node]) => fits(name, node))
    if (fitting.length === 0) return null
    const [name, node] = fitting[roll(fitting.length)]!
    const out = new Alias(name)
    stands.set(out, node)
    return out
  }
  const named = <T extends Scalar | YAMLMap | YAMLSeq>(make: () => T): T => {
    if (roll(2)) return make()
    const name = 'abcd'[roll(4)]!
    names.delete(name)
    const node = make()
    node.anchor = name
    if (!names.has(name)) names.set(name, node)
    return node
  }
  const list = (items: unknown[], flow: boolean) =>
    Object.assign(new YAMLSeq(), { items, flow: flow || roll(4) === 0 })
  const some = (depth: number): Alias | Scalar | YAMLMap | YAMLSeq => {
    const again = roll(3) ? null : alias(() => true)
    if (again) return again
    return named(() => {
      if (depth <= 0 || roll(3) === 0) return new Scalar(`v${roll(20)}`)
      if (roll(2)) return mapping(depth)
      return list(
        Array.from({ length: 1 + roll(3) }, () => some(depth - 1)),
        false,
      )
    })
  }
  const mapping = (depth: number): YAMLMap => {
    const before = new Map(names)
    const [first, count] = [roll(5), 1 + roll(4)]
    const merge = roll(2 * count)
    const items: Pair[] = []
    for (let i = 0; i < count; i++) {
      if (i === merge) items.push(new Pair(new Scalar('<<'), merged(depth, before)))
      items.push(new Pair(new Scalar(`k${(first + i) % 5}`), some(depth - 1)))
    }
    return Object.assign(new YAMLMap(), { items, flow: roll(4) === 0 })
  }
  /** The value of a merge key: what had its name before the mapping started, one of its own, or both. */
  const merged = (depth: number, before: Map<string, unknown>) => {
    const mappings = (node: unknown) =>
      isMap(node) || (isSeq(node) && node.items.every((item) => isMap(follow(item))))
    const there = alias((name, node) => before.get(name) === node && mappings(node))
    const own = () => named(() => mapping(Math.max(depth - 1, 0)))
    if (!there) return own()
    return roll(3) === 0 && isMap(follow(there)) ? list([there, own()], true) : there
  }
  const doc = new Document(new YAMLMap())
  for (let i = 0; i < 4; i++) doc.set(`s${i}`, some(3))
  return String(doc)
}

it('goes on sharing what can be shared in made-up configs', () => {
  for (let seed = 0; seed < 1500; seed++) {
    const text = sharing(random(seed))
    const why = `seed ${seed} of\n${text}`
    expect(
      edit(text, () => {}),
      why,
    ).toBe(text)
    expect(
      edit(text, (doc) => doc.set('new', 'value')),
      why,
    ).toBe(`${text}new: value\n`)
    // Whatever changes, what points at a name says what it did.
    const doc = parseDocument(text, SCHEMA) as Doc
    const shared = writeOut(doc)
    change(seed)(doc)
    const values = doc.toJS() as unknown
    foldBack(doc, shared, true)
    const again = parseDoc(String(doc))
    expect(again.errors, why).toEqual([])
    expect(again.toJS(), why).toEqual(values)
  }
})
