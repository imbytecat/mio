import { expect, it } from 'vitest'

import { causeOf, inPlace } from './all-nodes'

it('tells why devices do without a node', () => {
  const node = { name: 'HK', type: 'ss', provider: '机场' }
  expect(causeOf(node, false)).toBeUndefined()
  // What was just done to it counts, whatever the server said before.
  expect(causeOf(node, true)).toBe('here')
  expect(causeOf({ ...node, dropped: 'disabled' }, false)).toBeUndefined()
  expect(causeOf({ ...node, dropped: 'disabled' }, true)).toBe('here')
  // It takes the library to have it back.
  expect(causeOf({ ...node, dropped: 'disabled', inLibrary: true }, true)).toBe('library')
  expect(causeOf({ ...node, dropped: 'dialer', inLibrary: true }, false)).toBe('dialer')
})

it('lists nodes that are off where they would be', () => {
  const nodes = (...of: (number | undefined)[]) =>
    of.map((index) => ({ node: index === undefined ? {} : { index } }))
  const places = (on: ReturnType<typeof nodes>, off: ReturnType<typeof nodes>) =>
    inPlace(on, off).map(({ node }) => node.index ?? 0)
  expect(places(nodes(1, 3, 4), nodes(0, 2, 5))).toEqual([0, 1, 2, 3, 4, 5])
  expect(places(nodes(), nodes(1, 2))).toEqual([1, 2])
  expect(places(nodes(2), nodes(undefined))).toEqual([0, 2])
  // Those that are on keep their order, which filters may have changed.
  expect(places(nodes(3, 1), nodes(2))).toEqual([3, 1, 2])
})
