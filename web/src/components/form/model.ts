import { useMemo } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { isMap, isScalar, isSeq, YAMLMap, type Scalar, type YAMLSeq } from 'yaml'

import { ensureMap, setTop } from '@/lib/config'
import DEFAULTS from '@/lib/defaults.json'
import { request } from '@/lib/intent'
import { addBelow, headOf, isNoted, takeComments, takeFrom } from '@/lib/yaml/comments'
import { lineOf, root, type Doc } from '@/lib/yaml/doc'
import { isEmpty, keyOf, put, setValue, str } from '@/lib/yaml/values'
import { change, shownText, useDoc, useEditor } from '@/store/editor'

/** A setting's place in the config, from the top. A number is a position in a list. */
export type Path = readonly (string | number)[]

/** What a mapping or a list has at one step of a path. */
function child(node: unknown, key: string | number): unknown {
  if (isMap(node)) return node.get(key, true)
  return isSeq(node) ? node.items[Number(key)] : undefined
}

/** The YAML node at a path, or undefined. */
const nodeAt = (doc: Doc, path: Path): unknown =>
  path.reduce((node: unknown, key) => child(node, key), doc.contents)

export function mapAt(doc: Doc, path: Path): YAMLMap | null {
  const node = nodeAt(doc, path)
  return isMap(node) ? node : null
}

/** Whether the key is written in the config, even with an empty value. */
export function hasKey(doc: Doc, path: Path): boolean {
  return mapAt(doc, path.slice(0, -1))?.has(path.at(-1)) ?? false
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

/** The mapping at path, created (with its parents) when missing. */
export function ensureMapAt(doc: Doc, path: Path): YAMLMap {
  let at: YAMLMap = root(doc)
  for (const [depth, key] of path.entries()) {
    const existing = child(at, key)
    if (isMap(existing) || isSeq(existing)) {
      // `dns: {}` reads better as a block once it has keys.
      if (existing.items.length === 0 && !at.flow) existing.flow = false
      // One of a list is there: it is what someone edits.
      at = existing as YAMLMap
    } else if (depth === 0) {
      at = ensureMap(doc, String(key))
    } else {
      const created = new YAMLMap()
      if (at.flow) created.flow = true
      put(at, String(key), created)
      at = created
    }
  }
  return at
}

/** Removes the mappings that a removal leaves empty, unless there are comments about them. */
function prune(doc: Doc, path: Path) {
  for (let depth = path.length; depth > 0; depth--) {
    const key = path[depth - 1]!
    const node = nodeAt(doc, path.slice(0, depth))
    const parent = nodeAt(doc, path.slice(0, depth - 1))
    if (!isMap(node) || !isMap(parent) || node.items.length > 0 || isNoted(node.comment)) return
    const pair = parent.items.find((p) => keyOf(p.key) === key)
    const head = headOf(pair)
    if (pair && isNoted(head?.commentBefore, head?.comment)) {
      // What is about all there is may as well be about what that is in.
      if (parent.items.length > 1) return
      addBelow(parent, takeComments([pair]))
    }
    parent.delete(key)
  }
}

/** Sets a value; undefined, '' and [] remove the key. */
export function writeAt(doc: Doc, path: Path, v: unknown) {
  const key = String(path.at(-1))
  const parentPath = path.slice(0, -1)
  if (isEmpty(v)) {
    const parent = mapAt(doc, parentPath)
    if (!parent?.has(key)) return
    parent.delete(key)
    prune(doc, parentPath)
    return
  }
  const parent = ensureMapAt(doc, parentPath)
  if (parentPath.length === 0 && !parent.has(key)) setTop(doc, key, v)
  else setValue(doc, parent, key, v)
}

/**
 * Rewrites a list in place. Items keep their node, and so their comments and
 * quoting, when they are still there or edited where they stand. `says` tells
 * them apart, and nothing for a node that is no such item; `write` makes one,
 * out of the node that stood in its place if there is one.
 */
export function syncItems<T, N>(
  seq: YAMLSeq,
  items: T[],
  is: (node: unknown) => node is N,
  says: (item: T | N) => string,
  write: (item: T, over?: N) => unknown,
) {
  const old = seq.items
  const pool = Map.groupBy(old.filter(is), says)
  const kept = items.map((item) => pool.get(says(item))?.shift())
  const used = new Set<unknown>(kept)
  seq.items = kept.map((node, i) => {
    if (node) return node
    const at = old[i]
    return is(at) && !used.has(at) ? write(items[i]!, at) : write(items[i]!)
  })
}

function syncSeq(doc: Doc, seq: YAMLSeq, items: unknown[]) {
  // New items take the quoting the list already uses throughout.
  const styles = new Set(seq.items.filter(isScalar).map((n) => n.type))
  const style = styles.size === 1 ? [...styles][0] : undefined
  const says = (item: unknown) => String(isScalar(item) ? item.value : item)
  syncItems(seq, items, isScalar, says, (v, over) => {
    const node = over ?? (doc.createNode(v) as Scalar)
    if (over) node.value = v
    else if (style && typeof v === 'string') node.type = style
    return node
  })
}

/**
 * Sets a list value; [] removes the key, unless there are entries commented
 * out. New lists follow their siblings' style, and short ones are written
 * inline: `[a, b]`.
 */
export function writeListAt(doc: Doc, path: Path, items: unknown[]) {
  const now = nodeAt(doc, path)
  if (items.length === 0) {
    if (!isSeq(now) || takeFrom(now, () => true)) writeAt(doc, path, undefined)
    return
  }
  const key = String(path.at(-1))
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
  const node = doc.createNode(items, { flow }) as YAMLSeq
  if (parentPath.length === 0) setTop(doc, key, node)
  else put(parent, key, node)
}

/** Sets a map entry to one value or a list of them, keeping a list a list. */
export function writeEntry(doc: Doc, map: YAMLMap, key: string, values: string[]) {
  const old = map.get(key, true)
  if (isSeq(old)) syncSeq(doc, old, values)
  else if (values.length === 1) setValue(doc, map, key, values[0])
  else put(map, key, doc.createNode(values, { flow: true }) as YAMLSeq)
}

// ---------------------------------------------------------------------------

export const commit = (path: Path, v: unknown, label: string): boolean =>
  change(label, (doc) => writeAt(doc, path, v))

/** A setting as a form shows it; `set` when its key is written in the config. */
export function useSetting(path: Path): { value: unknown; set: boolean } {
  const doc = useDoc()
  // Keyed by the path's contents, so callers can pass a fresh array each render.
  const id = path.join('\u0000')
  return useMemo(() => ({ value: readAt(doc, path), set: hasKey(doc, path) }), [doc, id])
}

/**
 * What Mihomo goes by while a setting is not in the config; undefined where there is nothing to
 * say. A test of the server compares these with its source.
 */
export const defaultOf = (path: Path): unknown =>
  path.reduce<unknown>(
    (at, key) =>
      typeof at === 'object' && at !== null && Object.hasOwn(at, key)
        ? (at as Record<string, unknown>)[key]
        : undefined,
    DEFAULTS,
  )

/** The option a word stands for, in any case, as Mihomo reads them. */
export const optionOf = <O extends { value: string }>(options: O[], word: string): O | undefined =>
  options.find((o) => o.value.toLowerCase() === word.toLowerCase())

/** Opens the YAML page at a node of the current draft. */
export function showInYaml(node: unknown) {
  const state = useEditor.getState()
  const line = lineOf(shownText(state), node)
  navigate(`/p/${state.profileId}/yaml`)
  if (line) request({ kind: 'line', line })
}

/**
 * An entry of several sets, as in "rule-set:a,b", or any text up to a comma. The outbound a DNS
 * server has behind "#" may have a Chinese one in its name: that only parts it from an address.
 */
const ENTRY =
  /\s*(?:rule-set|geosite):[^\s,，]+(?:,[^\s,，]+)*|[^,，#]*#(?:[^,，]|，(?!\s*[\w.:/[\]-]+\s*(?:[#,，]|$)))*|[^,，]+/gi

/** The entries in a text someone typed or pasted: one per line, or also between commas. */
export const splitItems = (text: string, commas: boolean): string[] =>
  text
    .split('\n')
    .flatMap((line) => (commas ? (line.trim().match(ENTRY) ?? []) : [line]))
    .map((item) => item.trim())
    .filter(Boolean)

/** The texts of a list, each with its place there. One text is a list too. */
export function itemsOf(v: unknown): { text: string; at: number }[] {
  return (Array.isArray(v) ? v : [v])
    .map((item, at) => ({ text: str(item), at }))
    .filter(({ text }) => text !== '')
}

export const asList = (v: unknown): string[] => itemsOf(v).map(({ text }) => text)
