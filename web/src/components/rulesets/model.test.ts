import { describe, expect, it } from 'vitest'

import type { RuleSet } from '@/lib/types'

import {
  entryFor,
  findsSet,
  formOf,
  idFor,
  intervalLabel,
  nameFromURL,
  ruleLines,
  skippedLines,
  specOf,
  validateForm,
} from './model'

const set: RuleSet = {
  id: 'r1',
  key: 'reject',
  name: '广告',
  note: '拦截广告',
  kind: 'remote',
  url: 'https://example.com/rules/ads.list',
  interval: 43200,
  rev: 1,
  created: 0,
  updated: 0,
  state: { status: 'ok', count: 3 },
  resolves: false,
  users: ['家里'],
}

describe('the form', () => {
  it('reads a set and writes the spec back', () => {
    const form = formOf(set)
    expect(form).toMatchObject({ key: 'reject', name: '广告', kind: 'remote', interval: '43200' })
    expect(specOf(form)).toEqual({
      key: 'reject',
      name: '广告',
      kind: 'remote',
      note: '拦截广告',
      url: 'https://example.com/rules/ads.list',
      interval: 43200,
    })
  })

  it('leaves out what the other kind uses, and the daily default', () => {
    const daily = formOf({ ...set, interval: 86400 })
    expect(daily.interval).toBe('')
    expect(specOf(daily)).not.toHaveProperty('interval')
    const manual = { ...formOf(null, { kind: 'manual' }), name: ' 公司 ', text: '+.corp.example' }
    expect(specOf({ ...manual, url: 'https://ignored.example' })).toEqual({
      key: '',
      name: '公司',
      kind: 'manual',
      text: '+.corp.example',
    })
  })

  it('says what keeps it from being saved', () => {
    const form = formOf(null, { name: '广告', url: 'ftp://x' })
    expect(validateForm(form, [{ key: 'ads', name: '广告' }])).toEqual({
      name: '规则库中已有同名的规则集',
      url: '请填写 http:// 或 https:// 开头的地址',
    })
    const key = (key: string) => validateForm({ ...form, key }, [{ key: 'ads', name: 'x' }]).key
    expect(key('ads')).toBe('规则库中已有相同的 ID')
    expect(key('a,b')).toMatch('ID 只能使用英文字母')
    expect(key('')).toBeUndefined()
    // It is nothing that rules go by.
    expect(validateForm({ ...form, name: 'a,b' }, []).name).toBeUndefined()
    expect(validateForm({ ...form, name: '好'.repeat(65) }, []).name).toBe('名称不能超过 64 个字符')
    const manual = formOf(null, { kind: 'manual', name: 'x', text: '# 只有注释\n\n' })
    expect(validateForm(manual, [])).toEqual({ text: '至少添加一条规则' })
    expect(validateForm({ ...manual, text: '+.a.com' }, [])).toEqual({})
  })
})

describe('helpers', () => {
  it('read the lines that are rules', () => {
    expect(ruleLines('  +.a.com \n\n# 注释\n\tDOMAIN,b.com\n  ')).toEqual([
      '+.a.com',
      'DOMAIN,b.com',
    ])
  })

  it('name a list after its file', () => {
    expect(nameFromURL('https://example.com/rules/Netflix.list')).toBe('Netflix')
    expect(nameFromURL('https://example.com/a%20b.yaml?x=1')).toBe('a b')
    expect(nameFromURL('https://example.com/')).toBe('')
    expect(nameFromURL('not a url')).toBe('')
  })

  it('have an ID for it: of its name, its file or neither', () => {
    const url = 'https://example.com/rules/Netflix.list'
    const id = (name: string, url: string, ...taken: string[]) =>
      idFor(formOf(null, { name, url }), taken)
    expect(id('Apple 服务', url)).toBe('apple')
    expect(id('流媒体', url)).toBe('netflix')
    expect(id('流媒体', url, 'netflix')).toBe('netflix-2')
    expect(id('流媒体', '')).toBe('rules')
  })

  it('find sets by name, ID, note or address', () => {
    expect(findsSet(set, '')).toBe(true)
    expect(findsSet(set, 'Reject')).toBe(true)
    expect(findsSet(set, '拦截')).toBe(true)
    expect(findsSet(set, 'ADS.LIST')).toBe(true)
    expect(findsSet(set, 'netflix')).toBe(false)
  })

  it('label intervals', () => {
    expect(intervalLabel(undefined)).toBe('每天')
    expect(intervalLabel(86400)).toBe('每天')
    expect(intervalLabel(3600)).toBe('每小时')
    expect(intervalLabel(120)).toBe('每 120 秒')
  })

  it('turn what was tested into a line of a hand-written set', () => {
    expect(entryFor('www.Example.com')).toBe('+.example.com')
    expect(entryFor('1.2.3.4')).toBe('1.2.3.4/32')
    expect(entryFor('[2001:db8::1]')).toBe('2001:db8::1/128')
    expect(entryFor('localhost')).toBeNull()
    expect(entryFor('a b')).toBeNull()
  })

  it('sum skipped lines', () => {
    const group = (count: number) => ({ kind: 'invalid' as const, reason: 'x', count, lines: [] })
    expect(skippedLines({ skipped: [group(2), group(3)] })).toBe(5)
    expect(skippedLines({ skipped: [] })).toBe(0)
  })
})
