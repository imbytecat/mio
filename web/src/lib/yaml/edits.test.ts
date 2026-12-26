import { describe, expect, it } from 'vitest'
import { isMap, isScalar, isSeq, YAMLSeq, type Node as YNode, type Pair, type YAMLMap } from 'yaml'

import cases from '../../../../internal/yaml/page/testdata/edits.txt?raw'
import { edit } from '../config'
import { replaceValue } from './comments'
import { parseDoc, type Doc } from './doc'
import { keyOf, setScalar } from './values'

/** Does one of the edits of a case. */
function change(doc: Doc, line: string) {
  const [kind = '', path = '', ...rest] = line.split(' ')
  /** What a path leads to. */
  const inside = (keys: string[]) =>
    keys.reduce<unknown>(
      (node, key) => (isMap(node) ? node.get(key, true) : (node as YAMLSeq).items[Number(key)]),
      doc.contents,
    ) as YAMLMap | YAMLSeq
  const keysOf = (way: string) => way.split('.').filter(Boolean)
  /** The entries that one is among, and its number there. */
  const at = (): { items: unknown[]; i: number } => {
    const keys = keysOf(path)
    const last = keys.pop()!
    const block = inside(keys)
    const i = isMap(block) ? block.items.findIndex(({ key }) => keyOf(key) === last) : Number(last)
    return { items: block.items, i }
  }
  const made = (text: string) =>
    doc.createNode(parseDoc(text).toJS(), { flow: /^[[{]/.test(text) }) as YNode

  switch (kind) {
    case 'remove': {
      const { items, i } = at()
      items.splice(i, 1)
      return
    }
    case 'move': {
      const { items, i } = at()
      const [entry] = items.splice(i, 1)
      ;(inside(keysOf(rest[1]!)).items as unknown[]).splice(Number(rest[2]), 0, entry)
      return
    }
    case 'add': {
      const block = inside(keysOf(path))
      const text = rest.slice(1).join(' ')
      const [, key = '', value = ''] = isSeq(block) ? [] : /^(\S+): (.*)$/.exec(text)!
      const entry = isSeq(block) ? made(text) : doc.createPair(key, made(value))
      ;(block.items as unknown[]).splice(Number(rest[0]), 0, entry)
      return
    }
    case 'set': {
      const { items, i } = at()
      const value = made(rest.join(' '))
      const old = isScalar(items[i]) ? items[i] : (items[i] as Pair).value
      if (isScalar(old) && isScalar(value)) setScalar(old, value.value)
      else replaceValue(items[i] as Pair, value)
      return
    }
    case 'group': {
      const { items, i } = at()
      const rules = new YAMLSeq()
      rules.items = items.slice(i, i + Number(rest[0]))
      items.splice(i, rules.items.length, doc.createNode({ name: rest[1], rules }))
      return
    }
    default:
      throw new Error(`no such edit: ${line}`)
  }
}

// The server goes by the same cases, see internal/yaml/page/edits_test.go.
describe('an edit does as on the server', () => {
  const all = cases
    .split('\n== ')
    .slice(1)
    .map((text) => {
      const [name = '', ...lines] = text.replace(/\n$/, '').split('\n')
      const first = lines.findIndex((line) => line.startsWith('-- '))
      const last = lines.findLastIndex((line) => line.startsWith('-- ')) + 1
      const before = lines.slice(0, first).map((line) => `${line}\n`)
      const after = lines.slice(last).map((line) => `${line}\n`)
      return { name, before, edits: lines.slice(first, last), after }
    })
  it.each(all)('$name', ({ before, edits, after }) => {
    const out = edit(before.join(''), (doc) =>
      edits.forEach((line) => change(doc, line.slice('-- '.length))),
    )
    expect(out).toBe(after.join(''))
  })
})
