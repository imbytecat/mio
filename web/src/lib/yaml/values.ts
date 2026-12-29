import {
  isCollection,
  isMap,
  isScalar,
  isSeq,
  Scalar,
  YAMLMap,
  YAMLSeq,
  type Node as YNode,
} from 'yaml'

import { replaceValue } from './comments'
import type { Doc } from './doc'

export function keyOf(key: unknown): string {
  if (isScalar(key)) return String(key.value)
  return String(key)
}

export function str(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (isScalar(v)) return str(v.value)
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return ''
}

/** What a switch is set to, in every way the server knows; undefined for anything else. */
export function asBool(v: unknown): boolean | undefined {
  const value: unknown = isScalar(v) ? v.value : v
  if (typeof value === 'number') return value !== 0
  const said = str(value).trim()
  if (/^(true|yes|y|on|1)$/i.test(said)) return true
  return /^(false|no|n|off|0)$/i.test(said) ? false : undefined
}

export const bool = (v: unknown): boolean => asBool(v) ?? false

export function num(v: unknown): number | null {
  if (isScalar(v)) {
    // Go reads 010 as octal and 1_000 as a thousand, unless they are in quotes.
    const text = v.type === Scalar.PLAIN ? str(v).replaceAll('_', '') : ''
    return /^[-+]?0[0-7]+$/.test(text) ? parseInt(text, 8) : num(text || v.value)
  }
  if (typeof v === 'number') return v
  if (typeof v === 'string' && v.trim() !== '' && !Number.isNaN(Number(v))) return Number(v)
  return null
}

/** The texts of a list. As on the server, one text is a list too. */
export function strList(v: unknown): string[] {
  if (isSeq(v)) return v.items.map(str)
  return str(v) === '' ? [] : [str(v)]
}

/** What a setting is taken out for. */
export const isEmpty = (v: unknown): boolean =>
  v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)

/** Puts a value in the place of another: its comment stays, the quotes it may have needed go. */
export function setScalar(node: Scalar, v: unknown) {
  node.value = v
  node.type = Scalar.PLAIN
  delete node.source
}

/**
 * Sets key to a plain value, removing it for undefined, '' and empty lists.
 * Lists keep the flow style they had.
 */
export function setValue(doc: Doc, map: YAMLMap, key: string, v: unknown) {
  if (isEmpty(v)) {
    map.delete(key)
    return
  }
  const old = map.get(key, true)
  const plain = typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean'
  if (isScalar(old) && old.value !== null && plain) {
    if (old.value !== v) setScalar(old, v)
    return
  }
  const { flow } = isCollection(old) ? old : map
  put(map, key, doc.createNode(v, { flow: Boolean(flow) }) as YNode)
}

/** Creates a mapping for a list item, flow style when the list uses it. */
export function newItem(doc: Doc, seq: YAMLSeq, v: Record<string, unknown>): YAMLMap {
  const flow = seq.items.length > 0 ? seq.items.every((i) => isMap(i) && i.flow) : false
  return doc.createNode(v, { flow }) as YAMLMap
}

/** Sets a key of a mapping; see replaceValue. */
export function put(map: YAMLMap, key: string, value: YNode) {
  const pair = map.items.find((p) => keyOf(p.key) === key)
  if (pair) replaceValue(pair, value)
  else map.set(key, value)
}

/** Gives entries of a mapping other keys by those they have, where they stand and with their comments. */
export function renameKeys(map: YAMLMap | null, keys: Map<string, string>) {
  for (const pair of map?.items ?? []) {
    const key = keys.get(keyOf(pair.key))
    if (key === undefined) continue
    if (isScalar(pair.key)) setScalar(pair.key, key)
    else pair.key = new Scalar(key)
  }
}

/** Moves an item of a sequence or mapping. */
export function move<T>(items: T[], from: number, to: number) {
  if (from === to || from < 0 || from >= items.length) return
  const [item] = items.splice(from, 1)
  items.splice(Math.max(0, Math.min(items.length, to)), 0, item as T)
}
