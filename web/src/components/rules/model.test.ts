import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  allRules,
  findEntry,
  newRuleGroup,
  ungroup,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
} from '@/lib/rules'
import { useEditor } from '@/store/editor'

import {
  editRules,
  groupFrom,
  insertRule,
  landing,
  landingGroup,
  moveToEnd,
  rowsOf,
  rulesNow,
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

const now = () => outline(rulesNow())

beforeEach(() => {
  vi.useFakeTimers()
  useEditor.setState({ profileId: 'p', text, saved: text, past: [], future: [] })
})

describe('editing rules', () => {
  it('goes on with the entry as it is after the edit', () => {
    const { ok, entry } = editRules('添加', (entries) => insertRule(entries, 'DOMAIN,b.com,P'))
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
    useEditor.setState({ text: 'rules: [' })
    expect(editRules('添加', (entries) => insertRule(entries, 'MATCH,P'))).toEqual({
      ok: false,
      entry: null,
    })
    expect(useEditor.getState().text).toBe('rules: [')
  })

  it('adds to a group, or on top when it is gone', () => {
    editRules('添加', (entries) => insertRule(entries, 'DOMAIN,x.com,P', 'g:组'))
    editRules('添加', (entries) => insertRule(entries, 'DOMAIN,y.com,P', 'g:没有'))
    expect(now()).toBe('y a 组[x b c] 空[] d P')
  })

  it('puts entries before the MATCH at the end', () => {
    editRules('移动', (entries) => moveToEnd(entries, rule(entries, 'b')))
    editRules('移动', (entries) => moveToEnd(entries, findEntry(entries, 'g:组')!))
    expect(now()).toBe('a 空[] d b 组[c] P')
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
    useEditor.setState({ text })
    from('c')
    expect(now()).toBe('a 组[b] 新[c] 空[] d P')
    useEditor.setState({ text })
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
    useEditor.setState({ text })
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
})
