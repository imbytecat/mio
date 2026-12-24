import { describe, expect, it } from 'vitest'

import type { RuleSet } from '@/lib/types'

import {
  betterBehavior,
  entryFor,
  findsSet,
  formOf,
  intervalLabel,
  nameFromURL,
  ruleLines,
  skippedLines,
  specOf,
  urlLabel,
  validateForm,
} from './model'

const set: RuleSet = {
  id: 'r1',
  name: '广告',
  note: '拦截广告',
  kind: 'remote',
  behavior: 'domain',
  url: 'https://example.com/rules/ads.list',
  interval: 43200,
  created: 0,
  updated: 0,
  state: { status: 'ok', count: 3 },
  resolves: false,
  users: ['家里'],
}

describe('the form', () => {
  it('reads a set and writes the spec back', () => {
    const form = formOf(set)
    expect(form).toMatchObject({ name: '广告', kind: 'remote', interval: '43200' })
    expect(specOf(form)).toEqual({
      name: '广告',
      kind: 'remote',
      behavior: 'domain',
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
      name: '公司',
      kind: 'manual',
      behavior: 'domain',
      text: '+.corp.example',
    })
  })

  it('says what keeps it from being saved', () => {
    const form = formOf(null, { name: '广告', url: 'ftp://x' })
    expect(validateForm(form, ['广告'])).toEqual({
      name: '规则库中已存在同名规则集',
      url: '请输入有效的 HTTP 或 HTTPS 地址',
    })
    expect(validateForm({ ...form, name: 'a,b' }, []).name).toBe('名称不能包含英文逗号')
    expect(validateForm({ ...form, name: '好'.repeat(65) }, []).name).toBe('名称不能超过 64 个字符')
    const manual = formOf(null, { kind: 'manual', name: 'x', text: '# 只有注释\n\n' })
    expect(validateForm(manual, [])).toEqual({ text: '请至少添加一条规则' })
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

  it('say where a list comes from', () => {
    expect(urlLabel('https://example.com/rules/Netflix.list')).toBe('example.com · Netflix.list')
    expect(urlLabel('https://example.com/')).toBe('example.com')
    expect(urlLabel('not a url')).toBe('not a url')
  })

  it('find sets by name, note or address', () => {
    expect(findsSet(set, '')).toBe(true)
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
    expect(entryFor('www.Example.com')).toEqual({ behavior: 'domain', entry: '+.example.com' })
    expect(entryFor('1.2.3.4')).toEqual({ behavior: 'ipcidr', entry: '1.2.3.4/32' })
    expect(entryFor('[2001:db8::1]')).toEqual({ behavior: 'ipcidr', entry: '2001:db8::1/128' })
    expect(entryFor('localhost')).toBeNull()
    expect(entryFor('a b')).toBeNull()
  })

  it('suggest the behavior that uses more lines', () => {
    const view = { fit: 'classical' as const, keeps: { domain: 33, ipcidr: 1119, classical: 1157 } }
    expect(betterBehavior(view, 'domain')).toEqual({ behavior: 'classical', gain: 1124 })
    expect(betterBehavior(view, 'classical')).toBeNull()
    expect(
      betterBehavior({ fit: 'domain', keeps: { domain: 5, classical: 5 } }, 'classical'),
    ).toBeNull()
    expect(betterBehavior({ keeps: {} }, 'domain')).toBeNull()
  })

  it('sum skipped lines', () => {
    const group = (count: number) => ({ kind: 'invalid' as const, reason: 'x', count, lines: [] })
    expect(skippedLines({ skipped: [group(2), group(3)] })).toBe(5)
    expect(skippedLines({ skipped: [] })).toBe(0)
  })
})
