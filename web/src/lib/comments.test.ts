import { describe, expect, it } from 'vitest'
import type { YAMLMap, YAMLSeq } from 'yaml'

import { edit, move, settleFirst } from './yaml'

/** Mulberry32, so that a failure can be repeated. */
function random(seed: number) {
  let a = seed
  return (n: number) => {
    a = (a + 0x6d2b79f5) | 0
    let t = Math.imul(a ^ (a >>> 15), 1 | a)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) % n
  }
}

interface Entry {
  above: string
  /** With a blank line above that. */
  blank: boolean
  /** The first line, or all of it when there is nothing inside. */
  line: string
  inside: Block | null
}

/** A list or mapping: its entries, and what is written around them. */
interface Block {
  /** Above the first entry, with a blank line below. */
  intro: string
  entries: Entry[]
  /** Below the last entry, as far left as the entries. */
  tail: string
}

const write = ({ intro, entries, tail }: Block): string =>
  intro +
  entries
    .map((e) => (e.blank ? '\n' : '') + e.above + e.line + (e.inside ? write(e.inside) : ''))
    .join('') +
  tail

/** Makes up a config, written as the panel does, with comments wherever people put them. */
function make(roll: (n: number) => number): Block {
  let n = 0
  const comments = (pad: string) =>
    Array.from({ length: 1 + roll(2) }, () => `${pad}#${roll(5) ? ' ' : ''}c${++n}\n`).join('')

  const block = (pad: string, depth: number, list: boolean): Block => ({
    intro: roll(8) ? '' : `${comments(pad)}\n`,
    entries: Array.from({ length: 1 + roll(3) }, (_, i) => {
      const inside = depth > 0 && roll(3) ? block(`${pad}  `, depth - 1, !list && !roll(2)) : null
      const behind = roll(4) ? '' : ` # b${++n}`
      const value = ['{a: 1}', '[x, y]', '"q: r"', '12', `v${n}`][roll(5)]!
      const entry: Entry = {
        above: roll(2) ? '' : comments(pad),
        blank: i > 0 && !roll(4),
        line: `${pad}${list ? '-' : `k${++n}:`}${inside ? '' : ` ${value}`}${behind}\n`,
        inside,
      }
      if (list && inside) {
        // The first key of a mapping is on the line of the dash.
        const first = inside.entries[0]!
        Object.assign(inside, { intro: '' })
        Object.assign(first, { above: '' })
        entry.line = `${pad}- `
        first.line = first.line.trimStart()
      }
      return entry
    }),
    tail: roll(4) ? '' : comments(pad),
  })
  return block('', 3, false)
}

describe('comments', () => {
  it('stay where they are when something else is edited', () => {
    for (let seed = 0; seed < 2000; seed++) {
      const text = write(make(random(seed)))
      expect(
        edit(text, () => {}),
        `seed ${seed}`,
      ).toBe(text)
    }
  })

  it('go where the entry below them goes', () => {
    let tried = 0
    for (let seed = 0; seed < 4000; seed++) {
      const roll = random(seed)
      const made = make(roll)
      const text = write(made)
      const at = roll(made.entries.length)
      const entries = made.entries[at]!.inside?.entries ?? []
      if (entries.length < 2) continue
      tried++
      const [from, to] = [roll(entries.length), roll(entries.length)]
      const remove = roll(2) > 0
      const out = edit(text, (doc) => {
        const { items } = (doc.contents as YAMLMap).items[at]!.value as YAMLSeq
        if (remove) settleFirst(items, items.splice(from, 1)[0])
        else move<unknown>(items, from, to)
      })
      const first = entries[0]!
      const [entry] = entries.splice(from, 1)
      if (!remove) entries.splice(to, 0, entry!)
      // The blank line above a new first entry goes to the one that was first.
      if (entries[0]!.blank) Object.assign(first, { blank: true })
      entries[0]!.blank = false
      expect(out, `seed ${seed}, ${remove ? 'without' : `to ${to}`} ${from} of ${text}`).toBe(
        write(made),
      )
    }
    expect(tried).toBeGreaterThan(1000)
  })
})
