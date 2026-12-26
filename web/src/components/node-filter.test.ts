import { expect, it } from 'vitest'

import type { Diagnostic } from '@/lib/types'

import { ruleError } from './node-filter'

it('says at a field what is wrong with its filter', () => {
  const problem = (message: string, ...path: (string | number)[]): Diagnostic => ({
    level: 'error',
    path,
    message,
  })
  const problems = [
    problem('策略组 目的地 没有成员', 'proxy-groups', 0),
    problem(
      '策略组 目的地 的 filter 的正则表达式「香港(」有误：括号未闭合',
      'proxy-groups',
      0,
      'filter',
    ),
  ]
  expect(ruleError(problems, 'filter')).toBe('正则表达式「香港(」有误：括号未闭合')
  expect(ruleError(problems, 'exclude-filter')).toBeUndefined()
})
