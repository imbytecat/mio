import { describe, expect, it } from 'vitest'
import type { Node as YNode, YAMLMap, YAMLSeq } from 'yaml'

import { edit } from '../config'
import { replaceValue } from './comments'
import type { Doc } from './doc'
import { random } from './random'
import { move } from './values'

/** The list of the first key. */
const listOf = (doc: Doc) => (doc.contents as YAMLMap).items[0]!.value as YAMLSeq

/** The text with the value of the first key put in the place of what is there. */
const put = (text: string, value: unknown, flow = false) =>
  edit(text, (doc) =>
    replaceValue((doc.contents as YAMLMap).items[0]!, doc.createNode(value, { flow }) as YNode),
  )

describe('what is commented out of a key without a value', () => {
  it('is parted from what is about the next one', () => {
    for (const [own, next] of [
      ['  # - x\n', ''],
      ['  # x: 1\n\n  # y: 1\n', '# b\n'],
      ['# - x\n# - y\n', '# b\n'],
      ['# - x: 1\n#   y: 1\n', '# b\n'],
      ['', '# b\n'],
      ['\n  # - x\n', '\n# b\n'],
    ]) {
      const text = `a: # behind\n${own}${next}b: 1\n`
      expect(
        edit(text, (doc) => doc.delete('a')),
        text,
      ).toBe(`${next!.trimStart()}b: 1\n`)
      expect(
        edit(text, (doc) => doc.delete('b')),
        text,
      ).toBe(`a: # behind\n${own}`)
    }
  })

  it('stays below what takes the place of nothing', () => {
    const text = 'a: # behind\n  # - x\n  # - y\nb: 1\n'
    const more = 'a: # behind\n  - z\n  # - x\n  # - y\nb: 1\n'
    expect(put(text, ['z'])).toBe(more)
    // Brackets would have no room for them.
    expect(put(text, ['z'], true)).toBe(more)
    expect(put(text, 7)).toBe(text.replace('a:', 'a: 7'))
    expect(put('a: # behind\nb: 1\n', ['z'], true)).toBe('a: [ z ] # behind\nb: 1\n')
  })

  it('stays when the last entry goes', () => {
    const pop = (text: string) => edit(text, (doc) => listOf(doc).items.pop())!
    const text = 'a: # behind\n  - x\n  # - y\nb: 1\n'
    const left = 'a: # behind\n  # - y\nb: 1\n'
    expect(pop(text)).toBe(left)
    expect(put(left, ['x'])).toBe(text)
    // An anchor or a tag needs something to name.
    for (const name of ['&x', '!!seq'])
      expect(pop(text.replace('a:', `a: ${name}`))).toBe(left.replace('a:', `a: ${name} []`))
    expect(pop('a: [x] # behind\n')).toBe('a: [] # behind\n')
    expect(pop('a: # behind\n- x\nb: 1\n')).toBe('a: [] # behind\nb: 1\n')
    expect(pop('a:\n\n  - x\n\nb: 1\n')).toBe('a: []\n\nb: 1\n')
  })
})

it('what is behind a value stays behind what takes its place', () => {
  const text = 'a: 1 # behind\nb: 1\n'
  expect(put(text, 2)).toBe('a: 2 # behind\nb: 1\n')
  expect(put(text, [1, 2], true)).toBe('a: [ 1, 2 ] # behind\nb: 1\n')
  expect(put(text, [1, 2])).toBe('a: # behind\n  - 1\n  - 2\nb: 1\n')
  expect(put('a: # behind\n  - 1\nb: 1\n', 2)).toBe('a: 2 # behind\nb: 1\n')
  expect(put('a: # behind\n  - 1\n  # - 2\nb: 1\n', [3], true)).toBe(
    'a: # behind\n  - 3\n  # - 2\nb: 1\n',
  )
})

describe('what stands on its own', () => {
  const rules = `rules:
  # ---- 广告 ----

  # 常见的
  - a
  - b

  # ---- 国内 ----
  - c
`

  it('stays where it is when entries go elsewhere', () => {
    const to = (from: number, at: number) => edit(rules, (doc) => move(listOf(doc).items, from, at))
    expect(to(0, 2)).toBe(`rules:
  # ---- 广告 ----

  - b

  # ---- 国内 ----
  - c
  # 常见的
  - a
`)
    const without = (at: number) => edit(rules, (doc) => listOf(doc).items.splice(at, 1))
    expect(without(0)).toBe(rules.replace('  # 常见的\n  - a\n', ''))
    expect(without(1)).toBe(rules.replace('  - b\n', ''))
    // Without a blank line below, it is about the entry.
    expect(without(2)).toBe(rules.replace(/\n {2}# -+ 国内[^]*/, ''))
  })

  it('does so in the list it is in when an entry goes to another one', () => {
    const text = `a:
  - w

  # 1

  # 2
  - x
  - y
b:
  - z
`
    const out = edit(text, (doc) => {
      const [from, to] = (doc.contents as YAMLMap).items.map(({ value }) => value as YAMLSeq)
      to!.items.push(...from!.items.splice(1, 1))
    })
    expect(out).toBe(`a:
  - w

  # 1

  - y
b:
  - z
  # 2
  - x
`)
  })

  it('goes along between entries that go elsewhere together', () => {
    const text = `rules:
  - a

  # ---- 国内 ----

  # 常见的
  - b

  - c
  - d
`
    const grouped = edit(text, (doc) => {
      const { items } = listOf(doc)
      items.splice(1, 2, doc.createNode({ name: 'G', rules: items.slice(1, 3) }))
    })!
    expect(grouped).toBe(`rules:
  - a

  # ---- 国内 ----

  - name: G
    rules:
      # 常见的
      - b

      - c
  - d
`)
    const back = edit(grouped, (doc) => {
      const { items } = listOf(doc)
      items.splice(1, 1, ...((items[1] as YAMLMap).get('rules') as YAMLSeq).items)
    })
    expect(back).toBe(text)
  })

  it('stays above what takes the place of an entry', () => {
    const put = (at: number) => edit(rules, (doc) => listOf(doc).items.splice(at, 1, 'new'))
    expect(put(0)).toBe(rules.replace('  # 常见的\n  - a\n', '  - new\n'))
    expect(put(2)).toBe(rules.replace(/ {2}# -+ 国内[^]*/, '  - new\n'))
  })

  it('may be about the whole text at its start', () => {
    const text = '# 家里用的\nmode: rule\n# 端口\nport: 1\n'
    expect(edit(text, (doc) => doc.delete('mode'))).toBe('# 家里用的\n\n# 端口\nport: 1\n')
    expect(edit(text, (doc) => doc.delete('port'))).toBe('# 家里用的\nmode: rule\n')
    const all = edit(text, (doc) => ['mode', 'port'].forEach((key) => doc.delete(key)))
    expect(all).toBe('# 家里用的\n')
  })

  it('parts new entries where it does so with all of them', () => {
    const add = (text: string) => edit(text, (doc) => listOf(doc).add('new'))
    expect(add('a:\n  - x\n\n  - y\n')).toBe('a:\n  - x\n\n  - y\n\n  - new\n')
    expect(add('a:\n  - x\n\n  - y\n  - z\n')).toBe('a:\n  - x\n\n  - y\n  - z\n  - new\n')
    expect(add('a:\n  - x\n')).toBe('a:\n  - x\n  - new\n')
  })

  it('does all of this in made-up lists', () => {
    interface Entry {
      /** What stands on its own above it. */
      gap: string
      /** The entry, with what is about it. */
      lines: string
    }
    const withoutGap = (lines: string) => lines.replace(/^\n+/, '')
    const joined = (above: string, lines: string) =>
      above + (/(^|\n)\n$/.test(above) ? withoutGap(lines) : lines)

    /** The list without an entry, or with that at another place. */
    function moved(was: Entry[], tail: string, from: number, to: number | null): string {
      const parted = was.slice(1).every(({ gap }) => gap.startsWith('\n'))
      // Of two that change places, it is the one that goes down.
      if (from - 1 === to) [from, to] = [to, from]
      const out = was.map((entry) => ({ ...entry }))
      const [entry] = out.splice(from, 1)
      const next = out[from]
      if (from > 0 && next) next.gap = joined(entry!.gap, next.gap)
      else if (next) next.gap = joined(entry!.gap, withoutGap(next.gap))
      else tail = joined(entry!.gap, tail)
      if (to !== null) out.splice(to, 0, { ...entry!, gap: to === 0 ? was[0]!.gap : '' })
      if (to === 0) out[1]!.gap = ''
      out.forEach((e, i) => {
        if (i > 0 && parted && !e.gap.startsWith('\n')) e.gap = `\n${e.gap}`
      })
      return out.map((e) => e.gap + e.lines).join('') + tail.replace(/(^|\n)\n+$/, '$1')
    }

    for (let seed = 0; seed < 3000; seed++) {
      const roll = random(seed)
      let n = 0
      const note = () => `  # ${++n}\n`
      const between = roll(4) ? ['', '', '\n', '\n'] : ['\n', '\n\n']
      const was = Array.from({ length: 2 + roll(4) }, (_, i): Entry => {
        const gap = i > 0 ? between[roll(between.length)]! : ['', '\n'][roll(2)]!
        return {
          gap: roll(3) ? gap : `${gap}${note()}\n`,
          lines: `${roll(3) ? '' : note()}  - v${++n}${roll(4) ? '' : ` # ${++n}`}\n`,
        }
      })
      const tail = [``, `\n${note()}`, note()][roll(3)]!
      const text = (list: string) => `a:\n${list}\nb: 1\n`
      const from = roll(was.length)
      const to = roll(3) ? roll(was.length) : null
      if (to === from) continue
      const before = text(was.map((e) => e.gap + e.lines).join('') + tail)
      const out = edit(before, (doc) => {
        const { items } = listOf(doc)
        if (to === null) items.splice(from, 1)
        else move(items, from, to)
      })
      expect(out, `seed ${seed}, ${from} to ${to} in\n${before}`).toBe(
        text(moved(was, tail, from, to)),
      )
    }
  })
})
