import { describe, expect, it } from 'vitest'

import {
  addToList,
  deleteGroup,
  duplicateGroup,
  readGroups,
  removeFromList,
  setFlag,
} from '@/components/groups/model'

import { removeProviderUse, referencesTo, renameOutbound } from './refs'
import { allRules, newRuleItem, readRules, writeRules } from './rules'
import { bool, edit, ensureSeq, findNamed, move, parseDoc, seqOf, setValue, type Doc } from './yaml'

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
      ['HK', 'url-test', 300, [], ['机场'], false],
      ['视频', 'select', null, ['HK', 'DIRECT'], [], true],
      // Its own keys win over merged ones.
      ['游戏', 'select', 300, ['HK', 'DIRECT'], [], false],
      ['下载', 'fallback', 300, ['HK', '视频', 'DIRECT'], [], false],
      ['其他', 'select', null, ['HK', '视频', 'DIRECT'], ['机场'], false],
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
    const drop = edit(shared, (d) => removeFromList(group(d, '视频'), 'proxies', 0))!
    expect(drop).toContain(
      '  - name: 视频\n    <<: *pick\n    proxies: [DIRECT]\n    icon: v.png\n',
    )
    expect(drop).toContain('  proxies: [HK, DIRECT]\n  hidden: true\n')
    expect(drop).toContain('  - {name: 游戏, <<: [*pick, *test], hidden: false}\n')

    // Merging would bring a removed setting back.
    const show = edit(shared, (d) => setFlag(d, group(d, '视频'), 'hidden', false))!
    expect(show).toContain(
      '  - name: 视频\n    type: select\n    proxies: [HK, DIRECT]\n    icon: v.png\n',
    )
  })

  it('does not carry a change of the anchored entry over to the others', () => {
    const out = edit(shared, (d) => removeFromList(group(d, '下载'), 'proxies', 1))!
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
    const gone = edit(shared, (d) => deleteGroup(d, { index: 3, name: '下载' }, ''))!
    expect(gone).toContain('    use: *use\n    proxies: [HK, 视频, DIRECT] # 同上\n')
    for (const out of [moved, gone]) expect(parseDoc(out).errors).toEqual([])
  })

  it('renames and removes in the anchors too', () => {
    const renamed = edit(shared, (d) => renameOutbound(d, 'HK', '香港'))!
    expect(renamed).toBe(
      shared
        .replaceAll('[HK,', '[香港,')
        .replaceAll('name: HK', 'name: 香港')
        .replaceAll(',HK\n', ',香港\n'),
    )
    const removed = edit(shared, (d) => deleteGroup(d, { index: 0, name: 'HK' }, 'DIRECT'))!
    expect(removed).toContain('  proxies: [DIRECT]\n  hidden: true\n')
    expect(removed).toContain('  - name: 视频\n    <<: *pick\n    icon: v.png\n')
    expect(removed).toContain('  - *ads # 重复\n')
    expect(readGroups(parseDoc(removed)).flatMap((g) => g.proxies)).not.toContain('HK')

    const uses =
      'x-use: &use {use: &list [a]}\nproxy-groups:\n  - {name: A, type: select, <<: *use}\n  - {name: B, type: select, use: *list}\n'
    const unused = edit(uses, (d) => removeProviderUse(d, 'a'))!
    expect(readGroups(parseDoc(unused)).map((g) => g.use)).toEqual([[], []])
    expect(unused).toContain('  - {name: A, type: select, <<: *use}\n')
  })

  it('names a copied node once', () => {
    const out = edit(shared, (d) => duplicateGroup(d, { index: 3, name: '下载' }, '下载 2'))!
    expect(out.match(/&all/g)).toHaveLength(1)
    expect(out).toContain('    proxies: *all # 同上\n')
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
