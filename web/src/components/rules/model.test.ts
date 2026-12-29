import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  allRules,
  findEntry,
  moveEntry,
  newRuleGroup,
  newRuleItem,
  ungroup,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
} from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { docOf } from '@/lib/yaml/doc'
import { useEditor } from '@/store/editor'

import type { CopiedRules } from './condition'
import {
  editRules,
  freshRules,
  groupFrom,
  insertEntries,
  landing,
  landingGroup,
  moveToEnd,
  rowsOf,
  rulesNow,
  stepping,
  subRulesOf,
  usualOutbound,
} from './model'

vi.mock('@/lib/api', () => ({ api: {}, errorMessage: String }))
vi.mock('sonner', () => ({ toast: { error: vi.fn() } }))

const text = `rules:
  - DOMAIN,a.com,P
  - name: 组
    rules:
      - DOMAIN,b.com,P
      - DOMAIN,c.com,P
  - name: 空
    rules: []
  - DOMAIN,d.com,P
  - MATCH,P
`

const outline = (entries: RuleEntry[]): string =>
  entries
    .map((e) =>
      e.kind === 'group' ? `${e.name}[${outline(e.rules)}]` : e.raw.split(',')[1]!.split('.')[0],
    )
    .join(' ')

const rule = (entries: RuleEntry[], site: string) =>
  allRules(entries).find((r) => r.raw.split(',')[1]!.split('.')[0] === site) as RuleItem

const load = (text: string) => useEditor.setState({ text, readable: null })

const now = () => outline(rulesNow())

beforeEach(() => {
  vi.useFakeTimers()
  useEditor.setState({ profileId: 'p', saved: text, past: [], future: [] })
  load(text)
})

describe('editing rules', () => {
  it('goes on with the entry as it is after the edit', () => {
    const { ok, entry } = editRules('添加', (entries) =>
      insertEntries(entries, [newRuleItem('DOMAIN,b.com,P')]),
    )
    expect(ok).toBe(true)
    expect(now()).toBe('b a 组[b c] 空[] d P')
    expect(entry).toMatchObject({ id: 'r:DOMAIN,b.com,P', index: 0, path: ['rules', 0] })
    expect(findEntry(rulesNow(), entry!.id)).toMatchObject({ index: 0 })
    expect(useEditor.getState().past).toHaveLength(1)
  })

  it('keeps the MATCH last', () => {
    editRules('移动', (entries) => {
      const [a] = entries.splice(0, 1)
      entries.push(a!)
    })
    expect(now()).toBe('组[b c] 空[] d a P')
    // One that something else follows is no longer the last word.
    editRules('停用', (entries) => {
      rule(entries, 'P').disabled = true
    })
    editRules('移动', (entries) => {
      entries.push(entries.shift()!)
    })
    expect(now()).toBe('空[] d a P 组[b c]')
  })

  it('leaves broken YAML alone', () => {
    load('rules: [')
    expect(
      editRules('添加', (entries) => insertEntries(entries, [newRuleItem('MATCH,P')])),
    ).toEqual({ ok: false, entry: null })
    expect(useEditor.getState().text).toBe('rules: [')
  })

  const add = (added: RuleEntry[], group?: string) =>
    editRules('添加', (entries) => insertEntries(entries, added, group)).entry

  it('adds to a group, or on top when it is gone', () => {
    add([newRuleItem('DOMAIN,x.com,P')], 'g:组')
    add([newRuleItem('DOMAIN,y.com,P')], 'g:没有')
    expect(now()).toBe('y a 组[x b c] 空[] d P')
  })

  it('adds to a group for the outbound that most of its rules use', () => {
    const group = (...rules: string[]) => newRuleGroup('组', '', rules.map(newRuleItem))
    expect(usualOutbound(group('DOMAIN,a.com,A', 'DOMAIN,b.com,B', 'DOMAIN,c.com,B'))).toBe('B')
    expect(usualOutbound(group('GEOIP,CN,A,no-resolve', 'DOMAIN,b.com,B'))).toBe('A')
    expect(usualOutbound(group('SUB-RULE,(NETWORK,udp),列表'))).toBe('')
    expect(usualOutbound(group())).toBe('')
  })

  it('adds groups on top, and their rules to groups', () => {
    const copied = () => [
      newRuleItem('DOMAIN,x.com,P'),
      { ...newRuleGroup('新', '说明', [newRuleItem('DOMAIN,y.com,P')]), disabled: true },
      newRuleItem('DOMAIN,z.com,P'),
    ]
    expect(add(copied())).toMatchObject({ id: 'r:DOMAIN,x.com,P', path: ['rules', 0] })
    expect(now()).toBe('x 新[y] z a 组[b c] 空[] d P')
    expect(findEntry(rulesNow(), 'g:新')).toMatchObject({ disabled: true, note: '说明' })
    load(text)
    // Turned off as a whole, its rules stay so on their own.
    const [, group] = copied()
    expect(add([group!], 'g:组')).toMatchObject({ path: ['rules', 1, 'rules', 0], disabled: true })
    expect(now()).toBe('a 组[y b c] 空[] d P')
  })

  it('puts entries before the MATCH at the end', () => {
    editRules('移动', (entries) => moveToEnd(entries, rule(entries, 'b')))
    editRules('移动', (entries) => moveToEnd(entries, findEntry(entries, 'g:组')!))
    expect(now()).toBe('a 空[] d b 组[c] P')
  })

  it('keeps a group with the MATCH together, at the end', () => {
    const text =
      'rules:\n  - DOMAIN,a.com,P\n  - DOMAIN,d.com,P\n  - {name: 兜底, rules: ["DOMAIN,b.com,P", "DOMAIN,c.com,P", "MATCH,P"]}\n'
    const after = (edit: (entries: RuleEntry[]) => RuleEntry | void) => {
      load(text)
      editRules('移动', edit)
      return now()
    }
    const group = (entries: RuleEntry[]) => findEntry(entries, 'g:兜底')!
    const move = (site: string) => (entries: RuleEntry[]) => moveToEnd(entries, rule(entries, site))
    expect(after((entries) => moveToEnd(entries, group(entries)))).toBe('a d 兜底[b c P]')
    expect(useEditor.getState().text).toBe(text)
    // To the end is above it, or above the MATCH for a rule that is in there already.
    expect(after(move('a'))).toBe('d a 兜底[b c P]')
    expect(after(move('b'))).toBe('a d 兜底[c b P]')
    // What gets behind the MATCH or its group goes in front of it.
    const put = (site: string, where: 'below' | 'last') => (entries: RuleEntry[]) =>
      moveEntry(entries, rule(entries, site), where, group(entries))
    expect(after(put('a', 'last'))).toBe('d 兜底[b c a P]')
    expect(after(put('a', 'below'))).toBe('d a 兜底[b c P]')
    expect(after(put('b', 'below'))).toBe('a d b 兜底[c P]')
    expect(after((entries) => void entries.unshift(entries.pop()!))).toBe('a d 兜底[b c P]')
    // Split, the last part has it.
    expect(after((entries) => groupFrom(entries, rule(entries, 'c'), newRuleGroup('新')))).toBe(
      'a d 兜底[b] 新[c P]',
    )
    // Out of the group it stays last.
    expect(after(put('P', 'below'))).toBe('a d 兜底[b c] P')
  })

  it('makes groups of what follows a rule', () => {
    const from = (site: string) =>
      editRules('分组', (entries) => {
        const group = newRuleGroup('新')
        groupFrom(entries, rule(entries, site), group)
        return group
      })
    from('a')
    expect(now()).toBe('新[a] 组[b c] 空[] d P')
    load(text)
    from('c')
    expect(now()).toBe('a 组[b] 新[c] 空[] d P')
    load(text)
    from('d')
    expect(now()).toBe('a 组[b c] 空[] 新[d] P')
  })
})

describe('groups that are turned off', () => {
  const off = () => allRules(rulesNow()).flatMap((r) => (r.disabled ? [r.raw] : []))
  const turnOff = (entries: RuleEntry[]) => {
    const group = findEntry(entries, 'g:组') as RuleGroup
    group.disabled = true
    return group
  }

  it('leave their rules turned off when they go', () => {
    editRules('取消', (entries) => ungroup(entries, turnOff(entries)))
    expect(now()).toBe('a b c 空[] d P')
    expect(off()).toEqual(['DOMAIN,b.com,P', 'DOMAIN,c.com,P'])
    load(text)
    editRules('取消', (entries) => ungroup(entries, findEntry(entries, 'g:组') as RuleGroup))
    expect(off()).toEqual([])
  })

  it('stay so in both parts when they are split', () => {
    editRules('拆分', (entries) => {
      turnOff(entries)
      groupFrom(entries, rule(entries, 'c'), newRuleGroup('新'))
    })
    expect(now()).toBe('a 组[b] 新[c] 空[] d P')
    expect(rulesNow().filter((e) => e.disabled)).toHaveLength(2)
  })
})

describe('the list on screen', () => {
  it('stays as it was while the YAML has an error', () => {
    useEditor.setState({ text: `x: "\n${text}`, readable: text })
    expect(now()).toBe('a 组[b c] 空[] d P')
  })

  const short = (folded: boolean, finds?: (e: RuleEntry) => boolean) =>
    rowsOf(rulesNow(), () => folded, finds).map((r) =>
      r.kind === 'rule'
        ? `${r.group ? '· ' : ''}${r.entry.raw.split(',')[1]}`
        : `${r.kind} ${r.entry.name}`,
    )

  it('shows groups with their rules, and where there is room for some', () => {
    expect(short(false)).toEqual([
      'a.com',
      'group 组',
      '· b.com',
      '· c.com',
      'group 空',
      'empty 空',
      'd.com',
      'P',
    ])
    expect(short(true)).toEqual(['a.com', 'group 组', 'group 空', 'd.com', 'P'])
  })

  it('shows what a filter finds under the group it is in', () => {
    expect(short(true, (e) => e.kind === 'rule' && e.raw.includes('c.com'))).toEqual([
      'group 组',
      '· c.com',
    ])
    expect(short(true, (e) => e.kind === 'group' && e.name === '组')).toEqual([
      'group 组',
      '· b.com',
      '· c.com',
    ])
  })

  it('knows where a line dropped on another one lands', () => {
    // 0 a, 1 组, 2 b, 3 c, 4 空, 5 room, 6 d, 7 MATCH
    const entries = rulesNow()
    const rows = rowsOf(entries, () => false)
    const match = rule(entries, 'P')
    const land = (from: number, to: number) => {
      const at = landing(rows, from, to, match)
      if (!at) return null
      const name = at.to.kind === 'group' ? at.to.name : at.to.raw.split(',')[1]
      return `${at.where} ${name} in ${landingGroup(entries, at)?.name ?? '-'}`
    }
    expect(land(0, 1)).toBe('first 组 in 组')
    expect(land(0, 2)).toBe('below b.com in 组')
    expect(land(0, 3)).toBe('below c.com in 组')
    expect(land(6, 5)).toBe('last 空 in 空')
    expect(land(0, 5)).toBe('last 空 in 空')
    expect(land(6, 4)).toBe('above 空 in -')
    expect(land(6, 3)).toBe('above c.com in 组')
    expect(land(3, 1)).toBe('above 组 in -')
    expect(land(3, 7)).toBe('above P in -')
    expect(land(0, 0)).toBeNull()
    expect(land(0, 9)).toBeNull()
    // Folded, a group is passed as a whole.
    const folded = rowsOf(entries, () => true)
    expect(landing(folded, 0, 1, match)).toMatchObject({ where: 'below', to: { name: '组' } })
  })

  it('takes a rule past one thing at a time: another rule, or the end of a group', () => {
    const steps = (site: string, step: 1 | -1) => {
      const entries = rulesNow()
      const seen = [outline(entries)]
      for (;;) {
        const rows = rowsOf(entries, () => false)
        const moved = rule(entries, site)
        const at = stepping(
          rows,
          rows.findIndex((r) => r.entry === moved),
          step,
          rule(entries, 'P'),
        )
        if (!at) return seen
        moveEntry(entries, moved, at.where, at.to)
        if (outline(entries) === seen.at(-1)) return seen
        seen.push(outline(entries))
      }
    }
    const ways = [
      'd a 组[b c] 空[] P',
      'a d 组[b c] 空[] P',
      'a 组[d b c] 空[] P',
      'a 组[b d c] 空[] P',
      'a 组[b c d] 空[] P',
      'a 组[b c] d 空[] P',
      'a 组[b c] 空[d] P',
      'a 组[b c] 空[] d P',
    ]
    expect(steps('d', -1)).toEqual(ways.toReversed())
    const line = '  - DOMAIN,d.com,P\n'
    load(text.replace(line, '').replace('rules:\n', `$&${line}`))
    expect(steps('d', 1)).toEqual(ways)
  })

  it('has nothing land behind a folded group with the MATCH', () => {
    load('rules:\n  - DOMAIN,a.com,P\n  - {name: 兜底, rules: ["DOMAIN,b.com,P", "MATCH,P"]}\n')
    const entries = rulesNow()
    const match = rule(entries, 'P')
    const land = (folded: boolean, to: number) =>
      landing(
        rowsOf(entries, () => folded),
        0,
        to,
        match,
      )
    expect(land(true, 1)).toMatchObject({ where: 'above', to: { name: '兜底' } })
    // Open, there is room in it, as far as the MATCH.
    expect(land(false, 1)).toMatchObject({ where: 'first', to: { name: '兜底' } })
    expect(land(false, 3)).toMatchObject({ where: 'above', to: { raw: 'MATCH,P' } })
  })
})

describe('rules that were picked', () => {
  const lan: RuleSet = {
    id: 'a',
    key: 'lan',
    name: '内网',
    kind: 'manual',
    rev: 1,
    created: 0,
    updated: 0,
    state: { status: 'local', count: 1 },
    resolves: true,
    users: [],
  }
  const list = `rules:
  - RULE-SET,home,DIRECT
  - rule: DOMAIN,off.com,P
    disabled: true
  - DOMAIN,a.com,P
`
  const fresh = (parts: CopiedRules[]) => {
    load(list)
    const found = freshRules(rulesNow(), parts, new Map([['home', lan]]), (c) => c.outbound ?? 'P')
    return {
      ...found,
      fresh: found.fresh.map(({ group, rules }) => [
        group?.name ?? '',
        ...rules.map((c) => ('set' in c ? c.set.name : c.code)),
      ]),
    }
  }
  const site = (code: string, more = {}) => ({ type: 'DOMAIN', code, ...more })

  it('are new unless the list sends the same to the same outbound', () => {
    expect(
      fresh([
        {
          rules: [
            site('A.com'),
            site('a.com', { outbound: 'DIRECT' }),
            { type: 'RULE-SET', set: lan, outbound: 'DIRECT' },
            { type: 'RULE-SET', set: lan },
            site('b.com'),
            site('B.com'),
          ],
        },
      ]),
    ).toEqual({ fresh: [['', 'a.com', '内网', 'b.com']], there: 2 })
  })

  it('are new when the one that is there is turned off, unless they are too', () => {
    expect(fresh([{ rules: [site('off.com')] }]).fresh).toEqual([['', 'off.com']])
    expect(fresh([{ rules: [site('off.com', { disabled: true })] }])).toEqual({
      fresh: [],
      there: 1,
    })
    const group = { name: '组', note: '', disabled: true }
    expect(fresh([{ group, rules: [site('off.com'), site('x.com')] }]).fresh).toEqual([
      ['组', 'x.com'],
    ])
    // One that is on is there for a group that is off as well.
    expect(fresh([{ group, rules: [site('a.com')] }, { rules: [site('c.com')] }])).toEqual({
      fresh: [['', 'c.com']],
      there: 2,
    })
  })
})

describe('sub-rules', () => {
  const config = `listeners:
  - { name: in, type: mixed, port: 7891, rule: 监听 }
rules:
  - SUB-RULE,(OR,((NETWORK,udp),(DOMAIN,a.com))),办公
  - { rule: "SUB-RULE,(NETWORK,tcp),停用", disabled: true }
  - MATCH,DIRECT
sub-rules:
  办公:
    - name: 组
      rules:
        - SUB-RULE,(DOMAIN,b.com),内层
    - DOMAIN,c.com,P
  内层: []
  停用: [ "MATCH,P" ]
  监听: [ "MATCH,P" ]
`

  it('are read with their places, and how many name each list', () => {
    const lists = subRulesOf(docOf(config))
    expect(lists.map(({ name, users }) => [name, users])).toEqual([
      ['办公', 1],
      ['内层', 1],
      ['停用', 0],
      ['监听', 1],
    ])
    expect(allRules(lists[0]!.entries).map(({ path, index }) => [path, index])).toEqual([
      [['sub-rules', '办公', 0, 'rules', 0], 0],
      [['sub-rules', '办公', 1], 1],
    ])
    expect(subRulesOf(docOf(text))).toEqual([])
  })
})
