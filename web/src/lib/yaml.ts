import {
  Document,
  isMap,
  isScalar,
  isSeq,
  LineCounter,
  parseDocument,
  Scalar,
  visit,
  YAMLMap,
  YAMLParseError,
  YAMLSeq,
  type Node as YNode,
  type ToStringOptions,
} from 'yaml'

import { foldBack, unanchored, writeOut, type Shared } from './anchors'
import { headOf, placeComments } from './comments'
import { SCALARS } from './scalars'
import { explain } from './syntax'

/** A parsed text with its aliases and merge keys written out; see anchors.ts. */
export type Doc = Document.Parsed

function parse(text: string): { doc: Doc; lines: LineCounter } {
  const lines = new LineCounter()
  const doc = parseDocument(text, { ...SCALARS, lineCounter: lines, prettyErrors: false })
  if (doc.errors.length === 0) placeComments(doc, text)
  explain(doc, lines)
  return { doc, lines }
}

function expand(doc: Doc, lines: LineCounter): Shared {
  const shared = writeOut(doc)
  for (const { alias, reason } of shared.broken) {
    const [from, to] = alias.range ?? [0, 0]
    const error = new YAMLParseError([from, to], 'BAD_ALIAS', reason)
    error.linePos = [lines.linePos(from)]
    doc.errors.push(error)
  }
  return shared
}

export function parseDoc(text: string): Doc {
  const { doc, lines } = parse(text)
  expand(doc, lines)
  return doc
}

// Formatting is inferred from the user's text, so a structured edit does
// not reformat every untouched line. `node` was parsed from the text.
function formatOptions(text: string, node: YNode | Document): ToStringOptions {
  return {
    lineWidth: 0,
    minContentWidth: 0,
    indent: detectIndent(text),
    indentSeq: !new RegExp(`${OPENED}- `, 'm').test(text),
    flowCollectionPadding: flowPadding(node, text) ?? true,
  }
}

/** A top-level key with what it holds below it, up to the first line of that. */
const OPENED = String.raw`^[\w"'-][^\n#]*:[ \t]*\n(?:[ \t]*(?:#.*)?\n)*`

function detectIndent(text: string): number {
  // The first indented line under a top-level key, list items included.
  const m = new RegExp(`${OPENED}( +)\\S`, 'm').exec(text)
  const n = m?.[1]?.length ?? 2
  return n >= 2 && n <= 8 ? n : 2
}

/**
 * Whether the flow collections under a node are written with spaces inside
 * their brackets, { a: 1 } rather than {a: 1}, as most of them are in the
 * text it was parsed from; null when it has none.
 */
function flowPadding(node: YNode | Document, text: string): boolean | null {
  let padded = 0
  let tight = 0
  const count = (_: unknown, n: YAMLMap | YAMLSeq) => {
    const at = n.range?.[0]
    if (!n.flow || n.items.length === 0 || at === undefined) return
    if (text[at] !== '{' && text[at] !== '[') return
    if (text[at + 1] === ' ') padded++
    else tight++
  }
  visit(node, { Map: count, Seq: count })
  return padded + tight === 0 ? null : padded >= tight
}

/** The text with a document edited in place, or null when the text does not parse. */
export function edit(text: string, fn: (doc: Doc, shared: Shared) => void): string | null {
  const { doc, lines } = parse(text)
  // Read before the edit, which may take the nodes that tell.
  const options = formatOptions(text, doc)
  const shared = expand(doc, lines)
  if (doc.errors.length > 0) return null
  if (doc.contents === null || !isMap(doc.contents)) {
    if (doc.contents !== null && !(isScalar(doc.contents) && doc.contents.value === null))
      return null
    doc.contents = new YAMLMap() as unknown as typeof doc.contents
  }
  fn(doc, shared)
  foldBack(doc, shared)
  const out = doc.toString(options)
  return out === '{}\n' || out === 'null\n' ? '' : out
}

/** A mapping as a text of its own, in block style and otherwise like the text it is from. */
export function textOf(map: YAMLMap, original: string): string {
  const copy = unanchored(map)
  copy.flow = false
  copy.spaceBefore = false
  return new Document(copy, SCALARS).toString(formatOptions(original, map))
}

export function root(doc: Doc): YAMLMap {
  if (!isMap(doc.contents)) throw new Error('配置顶层必须为键值映射')
  return doc.contents as YAMLMap
}

// Top-level keys in the order people read them: plain settings (mode,
// mixed-port …), mappings of settings, then the long lists, and the parts of
// single clients.
const BLOCKS = ['dns', 'hosts', 'tun', 'sniffer', 'profile', 'geox-url', 'external-controller-cors']
/** The parts for single clients, named like the format they are for. */
export const CLIENT_SECTIONS = ['mihomo', 'sing-box', 'dae']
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

export function keyOf(key: unknown): string {
  if (isScalar(key)) return String(key.value)
  return String(key)
}

/** The value node of a top-level key. */
export function section(doc: Doc, key: string): YNode | null {
  if (!isMap(doc.contents)) return null
  const v = (doc.contents as YAMLMap).get(key, true)
  return (v as YNode | undefined) ?? null
}

/** A list or mapping for a section that has nothing but comments, which stay in it. */
function withComments<T extends YAMLSeq | YAMLMap>(v: YNode | null, made: T): T {
  if (isScalar(v) && v.value === null) made.comment = v.comment ?? null
  return made
}

/** The list of a section, also when all of it is commented out. */
export function seqOf(doc: Doc, key: string): YAMLSeq | null {
  const v = section(doc, key)
  if (isSeq(v)) return v
  const empty = withComments(v, new YAMLSeq())
  return empty.comment ? empty : null
}

export function mapOf(doc: Doc, key: string): YAMLMap | null {
  const v = section(doc, key)
  return isMap(v) ? v : null
}

/** Sets a top-level key, a new one where people look for it. */
export function setTop(doc: Doc, key: string, value: unknown) {
  const map = root(doc)
  const existing = map.items.find((p) => keyOf(p.key) === key)
  if (existing) {
    existing.value = value
    return
  }
  const pair = doc.createPair(key, value)
  const at = insertPosition(map, key)
  // A config that parts its sections with blank lines gets one before this too.
  const spaced = map.items.some((p, i) => i > 0 && isScalar(p.key) && p.key.spaceBefore)
  if (at > 0 && rankOf(key) > 0 && spaced && isScalar(pair.key)) pair.key.spaceBefore = true
  map.items.splice(at, 0, pair)
}

export function ensureSeq(doc: Doc, key: string): YAMLSeq {
  const v = section(doc, key)
  if (isSeq(v)) {
    // `rules: []` reads better as a block once it has items.
    if (v.items.length === 0) v.flow = false
    return v
  }
  const seq = withComments(v, new YAMLSeq())
  setTop(doc, key, seq)
  return seq
}

export function ensureMap(doc: Doc, key: string): YAMLMap {
  const v = section(doc, key)
  if (isMap(v)) {
    if (v.items.length === 0) v.flow = false
    return v
  }
  const map = withComments(v, new YAMLMap())
  setTop(doc, key, map)
  return map
}

// ---------------------------------------------------------------------------
// Plain values

export function str(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (isScalar(v)) return str(v.value)
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return ''
}

/** What a switch is set to; undefined for anything else. */
export function asBool(v: unknown): boolean | undefined {
  const said = str(v)
  return said === 'true' ? true : said === 'false' ? false : undefined
}

export const bool = (v: unknown): boolean => asBool(v) ?? false

export function num(v: unknown): number | null {
  if (isScalar(v)) return num(v.value)
  if (typeof v === 'number') return v
  if (typeof v === 'string' && v.trim() !== '' && !Number.isNaN(Number(v))) return Number(v)
  return null
}

export function strList(v: unknown): string[] {
  return isSeq(v) ? v.items.map(str) : []
}

/** What a setting is taken out for. */
export const isEmpty = (v: unknown): boolean =>
  v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)

/** Puts a value in the place of another: its comment stays, the quotes it may have needed go. */
export function setScalar(node: Scalar, v: unknown) {
  node.value = v
  node.type = Scalar.PLAIN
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
  if (isScalar(old) && (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean')) {
    if (old.value !== v) setScalar(old, v)
    return
  }
  const flow = isSeq(old) || isMap(old) ? old.flow : isMap(map) && map.flow
  const node = doc.createNode(v, { flow: Boolean(flow) }) as YNode
  if ((isSeq(old) || isMap(old)) && old.comment) (node as YAMLSeq).comment = old.comment
  map.set(key, node)
}

/** Creates a mapping for a list item, flow style when the list uses it. */
export function newItem(doc: Doc, seq: YAMLSeq, v: Record<string, unknown>): YAMLMap {
  const flow = seq.items.length > 0 ? seq.items.every((i) => isMap(i) && i.flow) : false
  return doc.createNode(v, { flow }) as YAMLMap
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

/** Renames a key of a mapping in place, keeping its position and comments. */
export function renameKey(map: YAMLMap, from: string, to: string): boolean {
  const pair = map.items.find((p) => keyOf(p.key) === from)
  if (!pair) return false
  if (isScalar(pair.key)) setScalar(pair.key, to)
  else pair.key = new Scalar(to)
  return true
}

/** Moves an item of a sequence or mapping. */
export function move<T>(items: T[], from: number, to: number) {
  if (from === to || from < 0 || from >= items.length) return
  const was = items[0]
  const [item] = items.splice(from, 1)
  items.splice(Math.max(0, Math.min(items.length, to)), 0, item as T)
  settleFirst(items, was)
}

/** Hands the blank line above what is now the first item on to the one that was. */
export function settleFirst(items: readonly unknown[], was: unknown) {
  const now = headOf(items[0])
  const before = headOf(was)
  if (!now || now === before) return
  if (now.spaceBefore && before && items.includes(was)) before.spaceBefore = true
  now.spaceBefore = false
}

/** A name not used yet: "name", "name 2", "name 3" … */
export function uniqueName(base: string, taken: Iterable<string>): string {
  const set = new Set(taken)
  if (!set.has(base)) return base
  for (let i = 2; ; i++) {
    const candidate = `${base} ${i}`
    if (!set.has(candidate)) return candidate
  }
}

/** Every name a rule or group can point at. */
export function outboundNames(doc: Doc): { groups: string[]; proxies: string[] } {
  return {
    groups: namedItems(doc, 'proxy-groups').map((g) => g.name),
    proxies: namedItems(doc, 'proxies').map((p) => p.name),
  }
}

export const BUILTINS = ['DIRECT', 'REJECT', 'REJECT-DROP', 'PASS', 'COMPATIBLE'] as const

/** 1-based line where a parsed node starts in the text it came from. */
export function lineOf(text: string, node: unknown): number | null {
  const range = (node as { range?: [number, number, number] | null } | null)?.range
  return range ? text.slice(0, range[0]).split('\n').length : null
}
