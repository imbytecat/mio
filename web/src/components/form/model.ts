import { useMemo } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { isMap, isScalar, isSeq, YAMLMap, type Scalar, type YAMLSeq } from 'yaml'

import { addAbove, headOf } from '@/lib/comments'
import { request } from '@/lib/intent'
import type { Setting } from '@/lib/types'
import {
  asBool,
  ensureMap,
  isEmpty,
  keyOf,
  lineOf,
  newItem,
  root,
  setTop,
  settleFirst,
  setValue,
  str,
  type Doc,
} from '@/lib/yaml'
import { change, useDoc, useEditor, useSyntaxError } from '@/store/editor'

/**
 * A setting's place in the config, from the top. In a list, a number is a
 * position, and a key the tag or name of an entry: in the section of a
 * client, "inbounds: {tun-in: …}" and "inbounds: [{tag: tun-in, …}]" are the
 * same place.
 */
export type Path = readonly (string | number)[]

/** What the entries of a list are named by, if all of them have a name. */
function nameKey(list: YAMLSeq): 'tag' | 'name' | undefined {
  if (list.items.length === 0) return undefined
  return (['tag', 'name'] as const).find((key) =>
    list.items.every((item) => isMap(item) && isScalar(item.get(key, true))),
  )
}

/** What a mapping or a list has at one step of a path. */
function child(node: unknown, key: string | number): unknown {
  if (isMap(node)) return node.get(key, true)
  if (!isSeq(node)) return undefined
  if (typeof key === 'number') return node.items[key]
  const by = nameKey(node)
  return by && node.items.find((item) => isMap(item) && str(item.get(by)) === key)
}

/** The YAML node at a path, or undefined. */
function nodeAt(doc: Doc, path: Path): unknown {
  let node: unknown = doc.contents
  for (const key of path) node = child(node, key)
  return node
}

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

function hasComments(node: unknown): boolean {
  const n = node as { comment?: string | null; commentBefore?: string | null } | null
  return Boolean(n?.comment || n?.commentBefore)
}

/** The mapping at path, created (with its parents) when missing. */
export function ensureMapAt(doc: Doc, path: Path): YAMLMap {
  let at: YAMLMap | YAMLSeq = root(doc)
  for (const [depth, key] of path.entries()) {
    const existing = child(at, key)
    const next = path[depth + 1]
    const entries = isSeq(existing) && (typeof next === 'number' || (next && nameKey(existing)))
    if (isMap(existing) || entries) {
      // `dns: {}` reads better as a block once it has keys.
      if (existing.items.length === 0 && !at.flow) existing.flow = false
      at = existing
    } else if (depth === 0) {
      at = ensureMap(doc, String(key))
    } else if (isSeq(at)) {
      const entry: YAMLMap = newItem(doc, at, { [nameKey(at) ?? 'name']: key })
      at.items.push(entry)
      at = entry
    } else {
      const created = new YAMLMap()
      if (at.flow) created.flow = true
      at.set(key, created)
      at = created
    }
  }
  return at as YAMLMap
}

/** Removes what a removal leaves empty, unless it carries comments. */
function prune(doc: Doc, path: Path) {
  for (let depth = path.length; depth > 0; depth--) {
    const key = path[depth - 1]!
    const node = nodeAt(doc, path.slice(0, depth))
    const parent = nodeAt(doc, path.slice(0, depth - 1))
    if (!(isMap(node) || isSeq(node)) || hasComments(node)) return
    if (isMap(parent)) {
      const head = headOf(parent.items.find((p) => keyOf(p.key) === key))
      if (node.items.length > 0) return
      if (head && hasComments(head)) {
        // What stands above all there is may as well be about what it is in.
        if (parent.items.length > 1) return
        addAbove(parent, head.comment)
        addAbove(parent, head.commentBefore)
      }
      parent.delete(key)
    } else {
      // An entry of a section with nothing left but its name.
      if (!isSeq(parent) || typeof key === 'number' || node.items.length > 1) return
      parent.items.splice(parent.items.indexOf(node), 1)
    }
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
  settleFirst(seq.items, old[0])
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
 * Sets a list value; [] removes the key. New lists follow their siblings'
 * style, and short ones are written inline: `[a, b]`.
 */
export function writeListAt(doc: Doc, path: Path, items: unknown[]) {
  if (items.length === 0) {
    writeAt(doc, path, undefined)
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
  const node = doc.createNode(items, { flow })
  if (parentPath.length === 0) setTop(doc, key, node)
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
 * What the section of a client, at `base`, says about one of its settings:
 * nothing, a value for the form, or something only YAML can say, such as a
 * value of another kind or how to go over what Mio generates.
 */
export function ownSetting(
  doc: Doc,
  base: Path,
  { path, kind }: Pick<Setting, 'path' | 'kind'>,
): { state: 'unset' | 'set' | 'other'; node?: unknown } {
  let node = nodeAt(doc, base)
  // An empty section says nothing. An empty value in it takes something away.
  if (plainOf(node) === undefined) return { state: 'unset' }
  for (const [i, key] of path.entries()) {
    if (isMap(node)) {
      const signs = i < path.length - 1 ? [`${key}!`] : [`${key}!`, `+${key}`, `${key}+`]
      const signed = signs.map((k) => child(node, k)).find((v) => v !== undefined)
      if (signed) return { state: 'other', node: signed }
    } else if (!isSeq(node) || !nameKey(node)) {
      return { state: 'other', node }
    }
    node = child(node, key)
    if (node === undefined) return { state: 'unset' }
  }
  const values = kind === 'list' && isSeq(node) ? node.items : [node]
  const fits = values.every((v) => {
    const value = isScalar(v) ? plainOf(v) : undefined
    return kind === 'switch' ? asBool(value) !== undefined : value !== undefined
  })
  return { state: fits ? 'set' : 'other', node }
}

/** Opens the YAML page at a node of the current draft. */
export function showInYaml(node: unknown) {
  const { text, profileId } = useEditor.getState()
  const line = lineOf(text, node)
  navigate(`/p/${profileId}/yaml`)
  if (line) request({ kind: 'line', line })
}

/** Forms are read-only while the YAML does not parse. */
export function useLocked(): boolean {
  return useSyntaxError() !== null
}

/** The texts of a list, each with its place there. One text is a list too. */
export function itemsOf(v: unknown): { text: string; at: number }[] {
  return (Array.isArray(v) ? v : [v])
    .map((item, at) => ({ text: str(item), at }))
    .filter(({ text }) => text !== '')
}

export const asList = (v: unknown): string[] => itemsOf(v).map(({ text }) => text)
