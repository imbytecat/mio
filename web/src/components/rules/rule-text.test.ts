import { expect, it } from 'vitest'

import { splitRule } from '@/lib/rules'
import type { RuleSet } from '@/lib/types'

import { valueOf } from './rule-text'

it('says what a rule matches', () => {
  expect(valueOf(splitRule('DOMAIN-SUFFIX,a.example,DIRECT'), undefined)).toBe('a.example')
  expect(valueOf(splitRule('RULE-SET,ads,REJECT'), { name: '广告' } as RuleSet)).toBe('广告')
  expect(valueOf(splitRule('RULE-SET,ads,REJECT'), undefined)).toBe('ads')
  expect(valueOf(splitRule('MATCH,DIRECT'), undefined)).toBe('其余所有连接')
})
