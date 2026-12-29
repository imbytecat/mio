import { isMap, isSeq, YAMLMap, YAMLSeq, type Node as YNode } from 'yaml'

import type { OffNode } from './types'
import { headOf, isApart } from './yaml/comments'
import { root, type Doc } from './yaml/doc'
import { bool, keyOf, move, put, str } from './yaml/values'

// Top-level keys in the order people read them: plain settings (mode,
// mixed-port …), mappings of settings and lists of ways in, then the long
// lists.
const BLOCKS = [
  'dns',
  'hosts',
  'tun',
  'sniffer',
  'ntp',
  'profile',
  'external-controller-cors',
  'tls',
  'listeners',
  'tunnels',
  'experimental',
]
const SECTIONS = [
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  'sub-rules',
]

/** 0 for a plain setting, 1 for a mapping of them, and more for each section. */
function rankOf(key: string): number {
  return SECTIONS.includes(key) ? SECTIONS.indexOf(key) + 2 : Number(BLOCKS.includes(key))
}

/** Whether a top-level key is a mapping or a list there is a use for, unlike one that holds anchors. */
export const isSection = (key: string): boolean => rankOf(key) > 0

function insertPosition(map: YAMLMap, key: string): number {
  const rank = rankOf(key)
  const ranks = map.items.map((p) => rankOf(keyOf(p.key)))
  // Behind the sections it follows, wherever these are.
  const behind = ranks.findLastIndex((r) => r > 1 && r < rank)
  if (behind >= 0) return behind + 1
  const before = ranks.findIndex((r) => r > rank)
  return before < 0 ? ranks.length : before
}

/** A key as Mihomo reads it in nodes, groups, providers and listeners: in any case, with _ or -. */
export const plainKey = (key: unknown) => keyOf(key).toLowerCase().replaceAll('_', '-')

/** The value node of a top-level key. */
export function section(doc: Doc, key: string): YNode | null {
  if (!isMap(doc.contents)) return null
  const v = (doc.contents as YAMLMap).get(key, true)
  return (v as YNode | undefined) ?? null
}

export function seqOf(doc: Doc, key: string): YAMLSeq | null {
  const v = section(doc, key)
  return isSeq(v) ? v : null
}

export function mapOf(doc: Doc, key: string): YAMLMap | null {
  const v = section(doc, key)
  return isMap(v) ? v : null
}

/** Sets a top-level key, a new one where people look for it. */
export function setTop(doc: Doc, key: string, value: unknown) {
  const map = root(doc)
  const pair = doc.createPair(key, value)
  if (map.has(key)) return put(map, key, pair.value as YNode)
  const at = insertPosition(map, key)
  // A config that parts its sections with blank lines gets one before this too.
  const parted = map.items.some((p, i) => i > 0 && isApart(headOf(p)?.commentBefore))
  const head = headOf(pair)
  if (head && at > 0 && rankOf(key) > 0 && parted) head.commentBefore = '\n'
  map.items.splice(at, 0, pair)
}

export function ensureSeq(doc: Doc, key: string): YAMLSeq {
  const v = section(doc, key)
  if (isSeq(v)) {
    // `rules: []` reads better as a block once it has items.
    if (v.items.length === 0) v.flow = false
    return v
  }
  const seq = new YAMLSeq()
  setTop(doc, key, seq)
  return seq
}

export function ensureMap(doc: Doc, key: string): YAMLMap {
  const v = section(doc, key)
  if (isMap(v)) {
    if (v.items.length === 0) v.flow = false
    return v
  }
  const map = new YAMLMap()
  setTop(doc, key, map)
  return map
}

// ---------------------------------------------------------------------------
// Named entries: proxies and proxy-groups are lists of mappings with a name,
// providers are mappings keyed by name.

export interface Named {
  index: number
  name: string
  node: YAMLMap
}

export function namedItems(doc: Doc, key: 'proxies' | 'proxy-groups'): Named[] {
  const seq = seqOf(doc, key)
  if (!seq) return []
  const out: Named[] = []
  seq.items.forEach((item, index) => {
    if (isMap(item)) out.push({ index, name: str(item.get('name')), node: item })
  })
  return out
}

export function findNamed(doc: Doc, key: 'proxies' | 'proxy-groups', name: string): Named | null {
  return namedItems(doc, key).find((n) => n.name === name) ?? null
}

export function keyedItems(doc: Doc, key: 'proxy-providers' | 'rule-providers'): Named[] {
  const map = mapOf(doc, key)
  if (!map) return []
  const out: Named[] = []
  map.items.forEach((pair, index) => {
    if (isMap(pair.value)) out.push({ index, name: keyOf(pair.key), node: pair.value })
  })
  return out
}

export function findKeyed(
  doc: Doc,
  key: 'proxy-providers' | 'rule-providers',
  name: string,
): Named | null {
  return keyedItems(doc, key).find((n) => n.name === name) ?? null
}

// ---------------------------------------------------------------------------
// Sources, groups and nodes that are switched off stay in the config, and out of
// what devices get.

const OFF = 'disabled'

export const isOff = (node: YAMLMap): boolean => bool(node.get(OFF))

/** What an entry begins with, which says what it is. */
const FIRST = new Set(['name', 'type', 'url'])

/** Switches an entry off, which it says near its beginning, or on again. */
export function setOff(node: YAMLMap, off: boolean) {
  if (!off) return void node.delete(OFF)
  const added = !node.has(OFF)
  node.set(OFF, true)
  if (added)
    move(
      node.items,
      node.items.length - 1,
      node.items.findIndex((p) => !FIRST.has(keyOf(p.key))),
    )
}

/** The nodes that are switched off, or their source is, without those that filters leave out. */
export const switchedOff = (off: OffNode[]): OffNode[] =>
  off.filter(({ dropped }) => !dropped || dropped === 'disabled' || dropped === 'dialer')

/** Every name a rule or group can point at, apart from those of what is switched off. */
export function outboundNames(doc: Doc): Record<'groups' | 'proxies' | 'off', string[]> {
  const [groups, proxies] = (['proxy-groups', 'proxies'] as const).map((key) =>
    Object.groupBy(namedItems(doc, key), ({ node }) => (isOff(node) ? 'off' : 'on')),
  )
  const names = (list: Named[] = []) => list.map(({ name }) => name)
  return {
    groups: names(groups?.on),
    proxies: names(proxies?.on),
    off: [...names(groups?.off), ...names(proxies?.off)],
  }
}

/** The outbounds Mihomo has itself. */
export const BUILTINS = [
  'DIRECT',
  'REJECT',
  'REJECT-DROP',
  'PASS',
  'PASS-RULE',
  'COMPATIBLE',
] as const
