import { isMap, isSeq, Scalar, type Pair } from 'yaml'

import type { Doc } from './doc'
import { move } from './values'

// What the tests of made-up configs have in common.

/** Mulberry32, so that a failure can be repeated. */
export function random(seed: number) {
  let a = seed
  return (n: number) => {
    a = (a + 0x6d2b79f5) | 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) % n
  }
}

/** An edit of a random place, the same one every time it runs. */
export function change(seed: number): (doc: Doc) => void {
  return (doc) => {
    const roll = random(seed)
    let at: unknown = doc.contents
    for (let depth = roll(4); ; depth--) {
      if (!isMap(at) && !isSeq(at)) return
      const { items } = at as { items: unknown[] }
      if (items.length === 0) return
      const i = roll(items.length)
      const next: unknown = isMap(at) ? (items[i] as Pair).value : items[i]
      if (depth > 0 && (isMap(next) || isSeq(next)) && next.items.length > 0) {
        at = next
        continue
      }
      const [low, high] = [Math.min(i, items.length - 1), roll(items.length)]
      switch (roll(4)) {
        case 0:
          items.splice(i, 1)
          return
        case 1:
          return move(items, low, high)
        case 2:
          if (isMap(at)) at.set('new', 'value')
          else items.push(new Scalar('value'))
          return
        default:
          if (isMap(at)) (items[i] as Pair).value = new Scalar('other')
          else items[i] = new Scalar('other')
      }
    }
  }
}
