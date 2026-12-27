import { expect, it } from 'vitest'

import { idsAfter } from './sortable'

/** For each row of a changed list, the one it was; -1 for a new one. */
function after(before: string, now: string): number[] {
  const texts = before.split('')
  const ids = idsAfter({ texts: [], ids: [] }, texts)
  expect(new Set(ids).size).toBe(ids.length)
  return idsAfter({ texts, ids }, now.split('')).map((id) => ids.indexOf(id))
}

it('keeps the ids of rows that go elsewhere', () => {
  expect(after('abc', 'abc')).toEqual([0, 1, 2])
  expect(after('abc', 'cab')).toEqual([2, 0, 1])
  expect(after('abc', 'bc')).toEqual([1, 2])
  expect(after('bc', 'abc')).toEqual([-1, 0, 1])
  expect(after('aab', 'aba')).toEqual([0, 2, 1])
})

it('keeps the id of a row that says something else', () => {
  expect(after('abc', 'axc')).toEqual([0, 1, 2])
  expect(after('aa', 'xa')).toEqual([0, 1])
  // Typed as two, the first of them takes its place.
  expect(after('ab', 'xyb')).toEqual([0, -1, 1])
})
