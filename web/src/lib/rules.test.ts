import { describe, expect, it } from 'vitest'

import { ensureSeq, seqOf } from './config'
import {
  activeRules,
  allRules,
  findEntry,
  matchRule,
  moveEntry,
  newRuleGroup,
  newRuleItem,
  readRules,
  removeEntry,
  rerouted,
  ruleCategory,
  settle,
  splitRule,
  ungroup,
  writeRules,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
} from './rules'
import { edit, parseDoc } from './yaml/doc'

const text = `mode: rule
# 规则从上到下匹配
rules:
  # 公司
  - DOMAIN-SUFFIX,corp.example,DIRECT # 内网

  # 看视频
  - name: 视频
    note: 走香港
    rules:
      # 主站
      - DOMAIN-SUFFIX,youtube.com,HK
      - rule: DOMAIN-SUFFIX,ytimg.com,HK # 图片
        note: 图片
      # 以后再说
      - rule: DOMAIN,ads.example,REJECT
        disabled: true
  - name: 停用的
    disabled: true
    rules: ["GEOSITE,cn,DIRECT", "GEOIP,CN,DIRECT"]

  - MATCH,Proxy
  # 没有别的了

dns:
  enable: true
`

const read = (t: string) => readRules(seqOf(parseDoc(t), 'rules'))

function change(t: string, fn: (entries: RuleEntry[]) => void): string {
  let meant = ''
  const out = edit(t, (doc) => {
    const seq = ensureSeq(doc, 'rules')
    const entries = readRules(seq)
    fn(entries)
    writeRules(seq, entries)
    settle(entries)
    meant = say(entries)
  })!
  // What was written reads back as it was meant.
  expect(say(read(out))).toBe(meant)
  return out
}

const say = (entries: RuleEntry[]) =>
  JSON.stringify(entries, (key, value: unknown) => (key === 'node' ? undefined : value))

const rule = (entries: RuleEntry[], raw: string) =>
  allRules(entries).find((r) => r.raw === raw) as RuleItem
const group = (entries: RuleEntry[], name: string) =>
  entries.find((e) => e.kind === 'group' && e.name === name) as RuleGroup

/** The list in short: groups in brackets, "-" for what is turned off. */
const outline = (entries: RuleEntry[]): string =>
  entries
    .map((e) => {
      const off = e.disabled ? '-' : ''
      return e.kind === 'group'
        ? `${off}${e.name}[${outline(e.rules)}]`
        : `${off}${e.raw.split(',')[1]}`
    })
    .join(' ')

describe('reading rules', () => {
  it('takes groups, notes and what is turned off from fields, nothing from comments', () => {
    const entries = read(text)
    expect(outline(entries)).toBe(
      'corp.example 视频[youtube.com ytimg.com -ads.example] -停用的[cn CN] Proxy',
    )
    expect(group(entries, '视频').note).toBe('走香港')
    expect(allRules(entries).map((r) => r.note)).toEqual(['', '', '图片', '', '', '', ''])
    expect(allRules(entries).map((r) => r.index)).toEqual([0, 1, 2, 3, 4, 5, 6])
    expect(activeRules(entries).map((r) => r.index)).toEqual([0, 1, 2, 6])
    expect(matchRule(entries)?.index).toBe(6)
  })

  it('finds entries by id and by the place of a problem', () => {
    const entries = read(text)
    expect(findEntry(entries, 'g:视频')).toBe(entries[1])
    expect(findEntry(entries, ['rules', 1, 'rules', 1])).toBe(
      rule(entries, 'DOMAIN-SUFFIX,ytimg.com,HK'),
    )
    expect(findEntry(entries, ['rules', 1, 'note'])).toBe(entries[1])
    expect(findEntry(entries, ['rules', 9])).toBeUndefined()
    expect(findEntry(entries, ['rules'])).toBeUndefined()
  })

  it('counts whatever is no group as a rule', () => {
    const entries = read(`rules:
  - {rule: "DOMAIN,a.com,P", name: x}
  - [1]
  -
  - {note: x}
  - name: 组
  - name: 外
    rules:
      - {name: 里, rules: ["DOMAIN,b.com,P"]}
      - DOMAIN,c.com,P
`)
    expect(entries.map((e) => e.kind)).toEqual(['rule', 'rule', 'rule', 'rule', 'group', 'group'])
    expect(allRules(entries).map((r) => [r.index, r.raw])).toEqual([
      [0, 'DOMAIN,a.com,P'],
      [1, ''],
      [2, ''],
      [3, ''],
      [4, ''],
      [5, 'DOMAIN,c.com,P'],
    ])
  })

  it('tells the same rule in two places apart', () => {
    const entries = read(
      'rules: ["DOMAIN,a.com,P", {name: A, rules: ["DOMAIN,a.com,P"]}, {name: A, rules: []}]',
    )
    const all = entries.flatMap((e) => (e.kind === 'group' ? [e, ...e.rules] : [e]))
    expect(all.map((e) => e.id)).toEqual(['r:DOMAIN,a.com,P', 'g:A', 'r:DOMAIN,a.com,P#2', 'g:A#2'])
  })
})

describe('writing rules', () => {
  it('changes nothing by itself', () => {
    expect(change(text, () => {})).toBe(text)
    const tight = 'rules:\n# a\n- DOMAIN,a.com,P\n\n# b\n- MATCH,P\n'
    expect(change(tight, () => {})).toBe(tight)
    const wide =
      'rules:\n    # a\n\n    # b\n    - name: 组\n      rules:\n          # c\n          - MATCH,P\n'
    expect(change(wide, () => {})).toBe(wide)
  })

  it('only touches the rule that changes', () => {
    const lines = (out: string) => {
      const [was, is] = [text.split('\n'), out.split('\n')]
      return [was.filter((l) => !is.includes(l)), is.filter((l) => !was.includes(l))]
    }
    expect(
      lines(
        change(
          text,
          (e) => (rule(e, 'DOMAIN-SUFFIX,youtube.com,HK').raw = 'DOMAIN-SUFFIX,youtube.com,JP'),
        ),
      ),
    ).toEqual([['      - DOMAIN-SUFFIX,youtube.com,HK'], ['      - DOMAIN-SUFFIX,youtube.com,JP']])
    expect(
      lines(change(text, (e) => (rule(e, 'DOMAIN-SUFFIX,ytimg.com,HK').note = '图片和字幕'))),
    ).toEqual([['        note: 图片'], ['        note: 图片和字幕']])
    expect(lines(change(text, (e) => (group(e, '停用的').disabled = false)))).toEqual([
      ['    disabled: true'],
      [],
    ])
  })

  it('writes a line where there is no more to say, and fields in their usual order', () => {
    const start =
      'rules:\n  # 一\n  - DOMAIN,a.com,P # 甲\n\n  # 二\n  - DOMAIN,b.com,P\n  - MATCH,P\n'
    const said = change(start, (e) => {
      Object.assign(e[0]!, { note: '说明', disabled: true })
      e[1]!.note = '含: 冒号'
    })
    expect(said).toBe(`rules:
  # 一
  - rule: DOMAIN,a.com,P # 甲
    note: 说明
    disabled: true

  # 二
  - rule: DOMAIN,b.com,P
    note: "含: 冒号"
  - MATCH,P
`)
    expect(
      change(said, (e) => e.forEach((x) => Object.assign(x, { note: '', disabled: false }))),
    ).toBe(start)
    const group = change(start, (e) => {
      const [a] = e.splice(0, 1) as RuleItem[]
      e.unshift({ ...newRuleGroup('组', '', [a!]), disabled: true })
    })
    expect(group).toBe(`rules:
  - name: 组
    disabled: true
    rules:
      # 一
      - DOMAIN,a.com,P # 甲

  # 二
  - DOMAIN,b.com,P
  - MATCH,P
`)
    expect(change(group, (e) => (e[0]!.note = '说明'))).toContain(
      '  - name: 组\n    note: 说明\n    disabled: true\n    rules:\n',
    )
  })

  it('loses no comment of what it takes away', () => {
    const off = `rules:
  # 关于这条
  - rule: DOMAIN,a.com,P # 保留
    # 为什么停用
    disabled: true # 暂时
    note: 说明 # 旁注
    # 末尾
  - MATCH,P
`
    const on = change(off, (e) => (e[0]!.disabled = false))
    expect(on).toBe(`rules:
  # 关于这条
  # 为什么停用
  # 暂时
  - rule: DOMAIN,a.com,P # 保留
    note: 说明 # 旁注
    # 末尾
  - MATCH,P
`)
    expect(change(on, (e) => (e[0]!.note = ''))).toBe(`rules:
  # 关于这条
  # 为什么停用
  # 暂时
  # 旁注
  # 末尾
  - DOMAIN,a.com,P # 保留
  - MATCH,P
`)
    // A mistake of the user's does not go with the mapping either.
    const odd = 'rules:\n  - rule: DOMAIN,a.com,P\n    disabled: true\n    extra: 1\n'
    expect(change(odd, (e) => (e[0]!.disabled = false))).toBe(
      'rules:\n  - rule: DOMAIN,a.com,P\n    extra: 1\n',
    )
  })

  it('leaves the comments of a group with its rules', () => {
    const grouped = `rules:
  - DOMAIN,z.com,P

  # 工作：改之前先问
  - name: 工作
    note: VPN # 旁注
    # 走公司
    rules:
      # 第一条
      - DOMAIN,a.com,P
      - DOMAIN,b.com,P
      # - DOMAIN,c.com,P
  # 默认
  - MATCH,P
`
    expect(change(grouped, (e) => ungroup(e, group(e, '工作')))).toBe(`rules:
  - DOMAIN,z.com,P

  # 工作：改之前先问
  # 旁注
  # 走公司
  # 第一条
  - DOMAIN,a.com,P
  - DOMAIN,b.com,P
  # - DOMAIN,c.com,P
  # 默认
  - MATCH,P
`)
  })

  it('adds rules on top without taking the comment there', () => {
    expect(change(text, (e) => e.unshift(newRuleItem('DOMAIN,new.test,P')))).toBe(
      text.replace('  # 公司\n', '  - DOMAIN,new.test,P\n  # 公司\n'),
    )
    // A paragraph of its own is about the whole list.
    const headed = 'rules:\n  # 从上到下匹配\n\n  # 默认\n  - MATCH,P\n'
    expect(change(headed, (e) => e.unshift(newRuleItem('DOMAIN,a.com,P')))).toBe(
      'rules:\n  # 从上到下匹配\n\n  - DOMAIN,a.com,P\n  # 默认\n  - MATCH,P\n',
    )
  })

  it('starts a list, and a group in one', () => {
    for (const none of ['', 'rules:\n', 'rules: []\n'])
      expect(change(none, (e) => e.push(newRuleItem('MATCH,P')))).toBe('rules:\n  - MATCH,P\n')
    const empty = change('rules:\n  - MATCH,P\n', (e) => e.unshift(newRuleGroup('组', '说明')))
    expect(empty).toBe('rules:\n  - name: 组\n    note: 说明\n    rules: []\n  - MATCH,P\n')
    expect(
      change(empty, (e) => moveEntry(e, newRuleItem('DOMAIN,a.com,P'), 'last', group(e, '组'))),
    ).toBe(
      'rules:\n  - name: 组\n    note: 说明\n    rules:\n      - DOMAIN,a.com,P\n  - MATCH,P\n',
    )
  })

  it('leaves alone what is commented out of a group', () => {
    const off = `rules:
  - name: 组
    rules:
      # - DOMAIN,old,P
  - name: 空
    rules: []
  # 甲
  - DOMAIN,a.com,P
`
    expect(change(off, () => {})).toBe(off)
    expect(change(off, (e) => removeEntry(e, group(e, '空')))).toBe(
      off.replace('  - name: 空\n    rules: []\n', ''),
    )
    const into = (name: string) =>
      change(off, (e) => moveEntry(e, rule(e, 'DOMAIN,a.com,P'), 'last', group(e, name)))
    expect(into('空')).toBe(
      off.replace(' []\n  # 甲\n  - DOMAIN,a.com,P\n', '\n      # 甲\n      - DOMAIN,a.com,P\n'),
    )
    expect(into('组')).toBe(`rules:
  - name: 组
    rules:
      # 甲
      - DOMAIN,a.com,P
      # - DOMAIN,old,P
  - name: 空
    rules: []
`)
    const bare = 'rules:\n  - name: 组\n    rules:\n  - name: 空\n  - MATCH,P\n'
    expect(change(bare, () => {})).toBe(bare)
  })

  it('keeps what it cannot read until it is replaced', () => {
    const odd =
      'rules:\n  - {rule: "DOMAIN,a.com,P", foo: 1}\n  - [1]\n  - {note: x}\n  - MATCH,P\n'
    const out = change(odd, (e) => {
      const [first] = e.splice(0, 1)
      e.splice(2, 0, first!)
    })
    expect(out).toBe(
      'rules:\n  - [1]\n  - {note: x}\n  - {rule: "DOMAIN,a.com,P", foo: 1}\n  - MATCH,P\n',
    )
    expect(
      change(odd, (e) => {
        ;(e[1] as RuleItem).raw = 'DOMAIN,b.com,P'
        ;(e[2] as RuleItem).raw = 'DOMAIN,c.com,P'
      }),
    ).toBe(
      'rules:\n  - {rule: "DOMAIN,a.com,P", foo: 1}\n  - DOMAIN,b.com,P\n  - {rule: "DOMAIN,c.com,P", note: x}\n  - MATCH,P\n',
    )
  })
})

describe('moving entries', () => {
  const small = `rules:
  - DOMAIN,a.com,P
  - name: 组
    rules:
      # 二
      - DOMAIN,b.com,P # 乙
      - DOMAIN,c.com,P
  - name: 空
    rules: []
  - DOMAIN,d.com,P
  - MATCH,P
`
  const moved = (fn: (entries: RuleEntry[]) => void) => outline(read(change(small, fn)))
  const at = (entries: RuleEntry[], site: string) => rule(entries, `DOMAIN,${site}.com,P`)

  it('takes a rule out of its group and into others, comments and all', () => {
    const out = change(small, (e) => moveEntry(e, at(e, 'b'), 'above', at(e, 'd')))
    expect(outline(read(out))).toBe('a.com 组[c.com] 空[] b.com d.com P')
    expect(out).toContain('    rules: []\n  # 二\n  - DOMAIN,b.com,P # 乙\n  - DOMAIN,d.com,P\n')
    expect(moved((e) => moveEntry(e, at(e, 'a'), 'first', group(e, '组')))).toBe(
      '组[a.com b.com c.com] 空[] d.com P',
    )
    expect(moved((e) => moveEntry(e, at(e, 'a'), 'last', group(e, '空')))).toBe(
      '组[b.com c.com] 空[a.com] d.com P',
    )
    // Not beside one of its own rules.
    expect(moved((e) => moveEntry(e, group(e, '组'), 'above', at(e, 'c')))).toBe(moved(() => {}))
    expect(moved((e) => moveEntry(e, at(e, 'd'), 'below', at(e, 'b')))).toBe(
      'a.com 组[b.com d.com c.com] 空[] P',
    )
    expect(moved((e) => moveEntry(e, at(e, 'c'), 'above', group(e, '组')))).toBe(
      'a.com c.com 组[b.com] 空[] d.com P',
    )
    expect(moved((e) => moveEntry(e, at(e, 'b'), 'below', group(e, '组')))).toBe(
      'a.com 组[c.com] b.com 空[] d.com P',
    )
    expect(moved((e) => moveEntry(e, at(e, 'b'), 'last', at(e, 'c')))).toBe(
      'a.com 组[c.com b.com] 空[] d.com P',
    )
    expect(moved((e) => moveEntry(e, at(e, 'b'), 'below', at(e, 'b')))).toBe(outline(read(small)))
  })

  it('moves groups past each other, never into one', () => {
    expect(moved((e) => moveEntry(e, group(e, '空'), 'above', group(e, '组')))).toBe(
      'a.com 空[] 组[b.com c.com] d.com P',
    )
    expect(moved((e) => moveEntry(e, group(e, '空'), 'first', group(e, '组')))).toBe(
      'a.com 空[] 组[b.com c.com] d.com P',
    )
    expect(moved((e) => moveEntry(e, group(e, '空'), 'above', at(e, 'c')))).toBe(
      'a.com 空[] 组[b.com c.com] d.com P',
    )
  })

  it('moves a group without the comment of what comes after it', () => {
    const text = `rules:
  - name: 组
    rules:
      - DOMAIN,a.com,P
      # - DOMAIN,x.com,P
  # 第二
  - DOMAIN,b.com,P
  - MATCH,P
`
    expect(change(text, (e) => moveEntry(e, group(e, '组'), 'below', at(e, 'b')))).toBe(`rules:
  # 第二
  - DOMAIN,b.com,P
  - name: 组
    rules:
      - DOMAIN,a.com,P
      # - DOMAIN,x.com,P
  - MATCH,P
`)
  })

  it('removes rules and groups', () => {
    expect(moved((e) => removeEntry(e, at(e, 'b')))).toBe('a.com 组[c.com] 空[] d.com P')
    expect(moved((e) => removeEntry(e, group(e, '组')))).toBe('a.com 空[] d.com P')
  })
})

describe('types of rules', () => {
  it('go by what they match, as Surge and Mihomo call them', () => {
    expect(ruleCategory('DOMAIN-SUFFIX')).toBe('domain')
    expect(ruleCategory('GEOIP')).toBe('geo')
    expect(ruleCategory('SRC-GEOIP')).toBe('source')
    expect(ruleCategory('SUB-RULE')).toBe('logic')
    expect(ruleCategory('NOPE')).toBeUndefined()
  })
})

describe('splitRule', () => {
  it('follows Mihomo', () => {
    expect(splitRule('DOMAIN-SUFFIX, a.com ,Proxy,no-resolve')).toEqual({
      type: 'DOMAIN-SUFFIX',
      payload: 'a.com',
      outbound: 'Proxy',
      params: ['no-resolve'],
    })
    expect(splitRule('AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT')).toMatchObject({
      payload: '((DOMAIN,a.com),(NETWORK,udp))',
      outbound: 'REJECT',
    })
    expect(splitRule('match,Proxy')).toMatchObject({ type: 'MATCH', outbound: 'Proxy' })
    expect(rerouted('IP-CIDR,1.1.1.0/24,A,no-resolve', 'B')).toBe('IP-CIDR,1.1.1.0/24,B,no-resolve')
    expect(rerouted('OR,((DOMAIN,a),(DOMAIN,b)),A', 'B')).toBe('OR,((DOMAIN,a),(DOMAIN,b)),B')
  })
})
