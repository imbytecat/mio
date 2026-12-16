import {
  Document,
  isMap,
  isScalar,
  isSeq,
  parseDocument,
  Scalar,
  visit,
  YAMLMap,
  YAMLSeq,
  type ErrorCode,
  type Node as YNode,
  type ToStringOptions,
  type YAMLError,
} from 'yaml'

export type Doc = Document.Parsed

export function parseDoc(text: string): Doc {
  return parseDocument(text, { prettyErrors: true, keepSourceTokens: false })
}

// Formatting is inferred from the user's text, so a structured edit does
// not reformat every untouched line. `node` was parsed from the text.
export function formatOptions(text: string, node: YNode | Document): ToStringOptions {
  return {
    lineWidth: 0,
    minContentWidth: 0,
    indent: detectIndent(text),
    indentSeq: !/^[\w"'-][^\n#]*:[ \t]*\n- /m.test(text),
    flowCollectionPadding: flowPadding(node, text) ?? true,
  }
}

function detectIndent(text: string): number {
  // The first indented line under a top-level key, list items included.
  const m = /^[\w"'-][^\n#]*:[ \t]*\n( +)\S/m.exec(text)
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
export function edit(text: string, fn: (doc: Doc) => void): string | null {
  const doc = parseDoc(text)
  if (doc.errors.length > 0) return null
  if (doc.contents === null || !isMap(doc.contents)) {
    if (doc.contents !== null && !(isScalar(doc.contents) && doc.contents.value === null))
      return null
    doc.contents = new YAMLMap() as unknown as typeof doc.contents
  }
  // Read before the edit, which may take the nodes that tell.
  const options = formatOptions(text, doc)
  fn(doc)
  const out = doc.toString(options)
  return out === '{}\n' || out === 'null\n' ? '' : out
}

export function root(doc: Doc): YAMLMap {
  if (!isMap(doc.contents)) throw new Error('配置的最外层需要是键值映射')
  return doc.contents as YAMLMap
}

// Top-level sections in the order Mihomo users expect to read them.
const SECTION_ORDER = ['proxies', 'proxy-providers', 'proxy-groups', 'rule-providers', 'rules']

function insertPosition(map: YAMLMap, key: string): number {
  const items = map.items
  const rank = SECTION_ORDER.indexOf(key)
  if (rank < 0) {
    // General settings and dns go before the proxy sections.
    const first = items.findIndex((p) => SECTION_ORDER.includes(keyOf(p.key)))
    return first < 0 ? items.length : first
  }
  for (let i = 0; i < items.length; i++) {
    const r = SECTION_ORDER.indexOf(keyOf(items[i]!.key))
    if (r > rank) return i
  }
  return items.length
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

export function seqOf(doc: Doc, key: string): YAMLSeq | null {
  const v = section(doc, key)
  return isSeq(v) ? v : null
}

export function mapOf(doc: Doc, key: string): YAMLMap | null {
  const v = section(doc, key)
  return isMap(v) ? v : null
}

function setSection(doc: Doc, key: string, value: YNode) {
  const map = root(doc)
  const existing = map.items.findIndex((p) => keyOf(p.key) === key)
  if (existing >= 0) {
    map.items[existing]!.value = value
    return
  }
  const pair = doc.createPair(key, value)
  const at = insertPosition(map, key)
  // A config that parts its sections with blank lines gets one before this too.
  const spaced = map.items.some((p, i) => i > 0 && isScalar(p.key) && p.key.spaceBefore)
  if (at > 0 && spaced && isScalar(pair.key)) pair.key.spaceBefore = true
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
  setSection(doc, key, seq)
  return seq
}

export function ensureMap(doc: Doc, key: string): YAMLMap {
  const v = section(doc, key)
  if (isMap(v)) {
    if (v.items.length === 0) v.flow = false
    return v
  }
  const map = new YAMLMap()
  setSection(doc, key, map)
  return map
}

// ---------------------------------------------------------------------------
// Plain values

export function str(v: unknown): string {
  if (v === null || v === undefined) return ''
  if (isScalar(v)) return str(v.value)
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean' || typeof v === 'bigint') return String(v)
  return ''
}

export function bool(v: unknown): boolean {
  if (isScalar(v)) return bool(v.value)
  if (typeof v === 'boolean') return v
  if (typeof v === 'string') return v === 'true'
  return false
}

export function num(v: unknown): number | null {
  if (isScalar(v)) return num(v.value)
  if (typeof v === 'number') return v
  if (typeof v === 'string' && v.trim() !== '' && !Number.isNaN(Number(v))) return Number(v)
  return null
}

export function strList(v: unknown): string[] {
  if (isSeq(v)) return v.items.map((i) => str(i))
  if (Array.isArray(v)) return v.map((i) => str(i))
  return []
}

/** Reads a key of a mapping node as a plain JS value. */
export function value(map: YAMLMap | null | undefined, key: string): unknown {
  if (!map) return undefined
  const v = map.get(key, true)
  if (v === undefined || v === null) return undefined
  if (isScalar(v)) return v.value
  return (v as { toJSON(): unknown }).toJSON()
}

/**
 * Sets key to a plain value, removing it for undefined, '' and empty lists.
 * Lists keep the flow style they had.
 */
export function setValue(doc: Doc, map: YAMLMap, key: string, v: unknown) {
  if (v === undefined || v === '' || v === null || (Array.isArray(v) && v.length === 0)) {
    map.delete(key)
    return
  }
  const old = map.get(key, true)
  if (isScalar(old) && (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean')) {
    if (old.value === v) return
    // Keep the comment, drop the quoting the old value may have needed.
    old.value = v
    old.type = Scalar.PLAIN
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
  if (isScalar(pair.key)) {
    pair.key.value = to
    pair.key.type = Scalar.PLAIN
  } else {
    pair.key = new Scalar(to)
  }
  return true
}

/** Moves an item of a sequence or mapping. */
export function move<T>(items: T[], from: number, to: number) {
  if (from === to || from < 0 || from >= items.length) return
  const [item] = items.splice(from, 1)
  items.splice(Math.max(0, Math.min(items.length, to)), 0, item as T)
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
  if (!range) return null
  let line = 1
  for (let i = 0; i < range[0] && i < text.length; i++) if (text.charCodeAt(i) === 10) line++
  return line
}

// The parser's wording, said plainly for the errors people actually hit.
const PLAIN: Partial<Record<ErrorCode, string>> = {
  DUPLICATE_KEY: '同一层里有重复的键',
  TAB_AS_INDENT: '不能用 Tab 缩进，请改用空格',
  BAD_INDENT: '缩进没有对齐',
  MISSING_CHAR: '引号或括号没有闭合',
  MULTILINE_IMPLICIT_KEY: '键不能跨行，可能少了冒号或缩进不对',
  BLOCK_AS_IMPLICIT_KEY: '键的位置不对，可能缩进有误',
  BAD_SCALAR_START: '值的开头有特殊字符，试试给它加上引号',
  UNEXPECTED_TOKEN: '这里出现了多余的内容',
}

/** A parser error or warning in plain Chinese, without the position. */
export function describeYamlError(e: YAMLError): string {
  const raw = (e.message.split('\n')[0] ?? '').replace(/ at line \d+, column \d+:?$/, '')
  return PLAIN[e.code] ?? raw
}
