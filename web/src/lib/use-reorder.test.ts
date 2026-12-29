import { expect, it } from 'vitest'

import { sorted } from './use-reorder'

it('puts what is named in front, in that order', () => {
  const things = ['a', 'b', 'c', 'd'].map((id) => ({ id }))
  const order = (...ids: string[]) => sorted(things, ids).map(({ id }) => id)
  expect(order('d', 'b')).toEqual(['d', 'b', 'a', 'c'])
  expect(order('gone', 'c')).toEqual(['c', 'a', 'b', 'd'])
  expect(order()).toEqual(['a', 'b', 'c', 'd'])
})
