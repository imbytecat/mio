import { expect, it } from 'vitest'

import { beginning, copyName, firstFew, initial, quotedFew, timeAgo } from './utils'

it('says how long ago something was in the largest unit that fits', () => {
  const now = 1_800_000_000
  const ago = (seconds: number) => timeAgo(now - seconds, now * 1000)
  expect([59, 60, 3599, 3600, 86_399, 86_400, 3 * 86_400].map(ago)).toEqual([
    '刚刚',
    '1 分钟前',
    '59 分钟前',
    '1 小时前',
    '23 小时前',
    '昨天',
    '3 天前',
  ])
  expect(timeAgo(0)).toBe('从未')
})

it('takes whole letters from a text', () => {
  expect(['home', ' 家用', '🎉 party', '🇭🇰 香港', '👨‍👩‍👧 全家', ' '].map(initial)).toEqual([
    'H',
    '家',
    '🎉',
    '🇭🇰',
    '👨‍👩‍👧',
    '',
  ])
  expect(beginning('全家共用', 3)).toBe('全家共')
  expect(beginning('全家共用', 4)).toBe('全家共用')
  // The server counts two characters in a flag.
  expect(beginning('🇭🇰🇭🇰🇭🇰', 5)).toBe('🇭🇰🇭🇰')
  expect(beginning('🎉'.repeat(30), 3)).toBe('🎉🎉🎉')
})

it('names the first few things and counts the rest', () => {
  expect(firstFew(['A', 'B', 'C'], '处')).toBe('A、B、C')
  expect(firstFew(['A', 'B', 'C', 'D'], '处')).toBe('A、B、C 等 4 处')
  expect(quotedFew(['A', 'B', 'C'], '个')).toBe('「A」「B」「C」')
  expect(quotedFew(['A', 'B', 'C', 'D'], '个')).toBe('「A」「B」「C」等 4 个')
})

it('names a copy after what it is of', () => {
  expect(copyName('全家', ['全家'])).toBe('全家 副本')
  expect(copyName('全家', ['全家', '全家 副本', '全家 副本 2'])).toBe('全家 副本 3')
  // The server takes 60 characters, of which a flag has two.
  expect(copyName('🎉'.repeat(60), [])).toBe(`${'🎉'.repeat(50)} 副本`)
  expect(copyName('🇭🇰'.repeat(29), [])).toBe(`${'🇭🇰'.repeat(25)} 副本`)
})
