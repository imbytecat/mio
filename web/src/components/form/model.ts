import { useMemo } from 'react'
import { toast } from 'sonner'
import { isMap, isScalar, isSeq, YAMLMap, type Pair, type Scalar, type YAMLSeq } from 'yaml'

import { keyOf, root, setValue, type Doc } from '@/lib/yaml'
import { apply, useDoc, useSyntaxError } from '@/store/editor'

/** A setting's place in the config: mapping keys from the top. */
export type Path = readonly string[]

// Top-level blocks. A new general key (mixed-port, mode …) goes in front of
// the first of these, so it stays with the other general settings.
const BLOCKS = new Set([
  'dns',
  'hosts',
  'tun',
  'sniffer',
  'profile',
  'geox-url',
  'external-controller-cors',
  'ntp',
  'experimental',
  'iptables',
  'tuic-server',
  'tls',
  'listeners',
  'tunnels',
  'clash-for-android',
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  'sub-rules',
])

// Blocks created by the panel go before these, in the order Mihomo users read them.
const PROXY_SECTIONS = new Set([
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  'sub-rules',
])

export function isEmptyValue(v: unknown): boolean {
  return v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)
}

/** The YAML node at a path, or undefined. */
export function nodeAt(doc: Doc, path: Path): unknown {
  let node: unknown = doc.contents
  for (const key of path) {
    if (!isMap(node)) return undefined
    node = node.get(key, true)
  }
  return node
}

export function mapAt(doc: Doc, path: Path): YAMLMap | null {
  const node = nodeAt(doc, path)
  return isMap(node) ? node : null
}

/** Whether the key is written in the config, even with an empty value. */
export function hasKey(doc: Doc, path: Path): boolean {
  const parent = path.length === 1 ? doc.contents : nodeAt(doc, path.slice(0, -1))
  return isMap(parent) && parent.has(path[path.length - 1])
}

/** A node as a plain value; undefined when empty. */
export function plainOf(node: unknown): unknown {
  if (node === undefined || node === null) return undefined
  if (isScalar(node)) return node.value ?? undefined
  if (isMap(node) || isSeq(node)) return node.toJSON()
  // Plain values put in during an edit.
  return node
}

/** A setting as a plain value; undefined when unset or empty. */
export function readAt(doc: Doc, path: Path): unknown {
  return plainOf(nodeAt(doc, path))
}

function pairOf(map: YAMLMap, key: string): Pair | undefined {
  return map.items.find((p) => keyOf(p.key) === key)
}

function hasComments(node: unknown): boolean {
  const n = node as { comment?: string | null; commentBefore?: string | null } | null
  return Boolean(n?.comment || n?.commentBefore)
}

/** Places a new top-level pair: general keys with the general keys, blocks before the proxy sections. */
function insertTop(map: YAMLMap, pair: Pair, key: string) {
  const stop = BLOCKS.has(key) ? PROXY_SECTIONS : BLOCKS
  const at = map.items.findIndex((p) => stop.has(keyOf(p.key)))
  map.items.splice(at < 0 ? map.items.length : at, 0, pair)
}

/** The mapping at path, created (with its parents) when missing. */
export function ensureMapAt(doc: Doc, path: Path): YAMLMap {
  let map = root(doc)
  path.forEach((key, depth) => {
    const existing = map.get(key, true)
    if (isMap(existing)) {
      // `dns: {}` reads better as a block once it has keys.
      if (existing.items.length === 0 && !map.flow) existing.flow = false
      map = existing
      return
    }
    const created = new YAMLMap()
    if (map.flow) created.flow = true
    const pair = pairOf(map, key)
    if (pair) pair.value = created
    else if (depth === 0) insertTop(map, doc.createPair(key, created), key)
    else map.set(key, created)
    map = created
  })
  return map
}

/** Removes mappings left empty by a removal, unless they carry comments. */
function prune(doc: Doc, path: Path) {
  for (let depth = path.length; depth > 0; depth--) {
    const at = path.slice(0, depth)
    const node = nodeAt(doc, at)
    if (!isMap(node) || node.items.length > 0 || hasComments(node)) return
    const parent = depth === 1 ? root(doc) : mapAt(doc, at.slice(0, -1))
    const pair = parent ? pairOf(parent, at[at.length - 1]!) : undefined
    if (!parent || !pair || hasComments(pair.key)) return
    parent.delete(at[at.length - 1])
  }
}

/** Sets a value; undefined, '' and [] remove the key. */
export function writeAt(doc: Doc, path: Path, v: unknown) {
  const key = path[path.length - 1]!
  const parentPath = path.slice(0, -1)
  if (isEmptyValue(v)) {
    const parent = parentPath.length === 0 ? root(doc) : mapAt(doc, parentPath)
    if (!parent?.has(key)) return
    parent.delete(key)
    prune(doc, parentPath)
    return
  }
  const parent = ensureMapAt(doc, parentPath)
  if (parentPath.length === 0 && !parent.has(key)) {
    insertTop(parent, doc.createPair(key, v), key)
    return
  }
  setValue(doc, parent, key, v)
}

/**
 * Rewrites a list in place. Items keep their node, and so their comments and
 * quoting, when their value survives or when they are edited where they stand.
 */
function syncSeq(doc: Doc, seq: YAMLSeq, items: unknown[]) {
  const old = seq.items
  const pool = new Map<string, Scalar[]>()
  for (const node of old) {
    if (!isScalar(node)) continue
    const k = String(node.value)
    pool.set(k, [...(pool.get(k) ?? []), node])
  }
  // New items take the quoting the list already uses throughout.
  const styles = new Set(old.filter(isScalar).map((n) => n.type))
  const style = styles.size === 1 && old.length > 0 ? [...styles][0] : undefined
  const used = new Set<unknown>()
  const kept = items.map((v) => {
    const node = pool.get(String(v))?.shift()
    if (node) used.add(node)
    return node
  })
  seq.items = kept.map((node, i) => {
    if (node) return node
    const v = items[i]
    const at = old[i]
    if (isScalar(at) && !used.has(at)) {
      used.add(at)
      at.value = v
      return at
    }
    const created = doc.createNode(v) as Scalar
    if (style && typeof v === 'string') created.type = style
    return created
  })
}

/**
 * Sets a list value; [] removes the key. New lists follow their siblings'
 * style, and short ones are written inline: `[a, b]`.
 */
export function writeListAt(doc: Doc, path: Path, items: unknown[]) {
  if (items.length === 0) {
    writeAt(doc, path, undefined)
    return
  }
  const key = path[path.length - 1]!
  const parentPath = path.slice(0, -1)
  const parent = ensureMapAt(doc, parentPath)
  const old = parent.get(key, true)
  if (isSeq(old)) {
    syncSeq(doc, old, items)
    return
  }
  const siblings = parent.items.map((p) => p.value).filter(isSeq)
  const flow =
    parent.flow ||
    (siblings.length > 0 ? siblings.every((s) => s.flow) : items.join(', ').length <= 60)
  const node = doc.createNode(items, { flow })
  if (parentPath.length === 0 && !parent.has(key)) insertTop(parent, doc.createPair(key, node), key)
  else parent.set(key, node)
}

/** Sets a map entry to one value or a list of them, keeping a list a list. */
export function writeEntry(doc: Doc, map: YAMLMap, key: string, values: string[]) {
  const old = map.get(key, true)
  if (isSeq(old)) syncSeq(doc, old, values)
  else if (values.length === 1) setValue(doc, map, key, values[0])
  else map.set(key, doc.createNode(values, { flow: true }))
}

// ---------------------------------------------------------------------------

/** Edits the draft as one undo step. False when the YAML cannot be edited. */
export function change(label: string, fn: (doc: Doc) => void): boolean {
  const ok = apply(fn, label)
  if (!ok) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  return ok
}

export function commit(path: Path, v: unknown, label: string): boolean {
  return change(label, (doc) => writeAt(doc, path, v))
}

export interface Setting {
  value: unknown
  /** The key is written in the config. */
  set: boolean
}

export function useSetting(path: Path): Setting {
  const doc = useDoc()
  // Keyed by the path's contents, so callers can pass a fresh array each render.
  const id = path.join('\u0000')
  return useMemo(() => ({ value: readAt(doc, path), set: hasKey(doc, path) }), [doc, id])
}

/** Forms are read-only while the YAML does not parse. */
export function useLocked(): boolean {
  return useSyntaxError() !== null
}

// Plain value helpers ----------------------------------------------------------

export function asString(v: unknown): string {
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return ''
}

export function asBool(v: unknown): boolean | undefined {
  if (typeof v === 'boolean') return v
  if (v === 'true') return true
  if (v === 'false') return false
  return undefined
}

export function asList(v: unknown): string[] {
  if (Array.isArray(v)) return v.map(asString).filter((s) => s !== '')
  if (typeof v === 'string' && v !== '') return [v]
  return []
}
