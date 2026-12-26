import { isMap, isSeq, visit, YAMLMap, YAMLSeq, type Node as YNode } from 'yaml'

import { headOf, isApart } from './yaml/comments'
import { root, write, type Doc, type Edit } from './yaml/doc'
import { keyOf, put, str } from './yaml/values'

// Top-level keys in the order people read them: plain settings (mode,
// mixed-port …), mappings of settings, then the long lists, and the parts of
// single clients.
const BLOCKS = ['dns', 'hosts', 'tun', 'sniffer', 'profile', 'external-controller-cors']

/** A client that has a part of its own, named after it. */
interface Client {
  id: string
  name: string
  /**
   * The lists of outbounds in it, and what names one there. A client without any has its own names
   * for them. The server knows the same, see internal/profile/sections.go.
   */
  lists: string[]
  by: string
  /** The settings in it that are the user's alone, with what they hold. */
  secrets: ReadonlyMap<string, string>
}

export const CLIENTS: Client[] = [
  {
    id: 'mihomo',
    name: 'Mihomo',
    lists: ['proxies', 'proxy-groups'],
    by: 'name',
    secrets: new Map([
      ['secret', '控制接口密码'],
      ['authentication', '代理的用户名和密码'],
      ['tls', '证书和私钥'],
      ['listeners', '入站配置及密码'],
      ['ss-config', '入站密码'],
      ['vmess-config', '入站密码'],
      ['tuic-server', '入站密码'],
    ]),
  },
  {
    id: 'sing-box',
    name: 'sing-box',
    lists: ['outbounds', 'endpoints'],
    by: 'tag',
    secrets: new Map(),
  },
  {
    id: 'dae',
    name: 'dae',
    lists: [],
    by: '',
    secrets: new Map([
      ['node', '节点链接'],
      ['subscription', '订阅地址'],
    ]),
  },
]

export const CLIENT_SECTIONS = CLIENTS.map((client) => client.id)

const SECTIONS = [
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  ...CLIENT_SECTIONS,
]

/** 0 for a plain setting, 1 for a mapping of them, and more for each section. */
function rankOf(key: string): number {
  return SECTIONS.includes(key) ? SECTIONS.indexOf(key) + 2 : Number(BLOCKS.includes(key))
}

function insertPosition(map: YAMLMap, key: string): number {
  const rank = rankOf(key)
  const ranks = map.items.map((p) => rankOf(keyOf(p.key)))
  // Behind the sections it follows, wherever these are.
  const behind = ranks.findLastIndex((r) => r > 1 && r < rank)
  if (behind >= 0) return behind + 1
  const before = ranks.findIndex((r) => r > rank)
  return before < 0 ? ranks.length : before
}

/** A key as Mihomo writes it: the others use _, and + and ! say how to merge a value. */
export const plainKey = (key: unknown) =>
  keyOf(key)
    .toLowerCase()
    .replaceAll('_', '-')
    .replace(/^\+(?=[a-z])|[+!]$/g, '')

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

/**
 * The text of a config edited in place. What the edit does not touch stays as it is written. Null
 * when the text does not parse, or there is no way to write what became of it.
 */
export const edit = (draft: string, fn: Edit): string | null =>
  write(draft, fn, { keep: true, finish: spellOut })

/** Like edit, but nothing stays as it is written. */
export const rewrite = (draft: string, fn: Edit): string | null =>
  write(draft, fn, { keep: false, finish: spellOut })

/** To the section of a client, nothing is something else than an empty list. */
function spellOut(doc: Doc) {
  for (const client of CLIENT_SECTIONS)
    visit(section(doc, client), {
      Collection: (_, node) => {
        if (node.items.length === 0) node.flow = true
      },
    })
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

/** Every name a rule or group can point at. */
export function outboundNames(doc: Doc): { groups: string[]; proxies: string[] } {
  return {
    groups: namedItems(doc, 'proxy-groups').map((g) => g.name),
    proxies: namedItems(doc, 'proxies').map((p) => p.name),
  }
}

export const BUILTINS = ['DIRECT', 'REJECT', 'REJECT-DROP', 'PASS', 'COMPATIBLE'] as const
