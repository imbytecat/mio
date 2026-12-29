import {
  isCollection,
  isMap,
  isNode,
  isScalar,
  isSeq,
  LineCounter,
  parseDocument,
  YAMLMap,
  YAMLParseError,
  type Document,
  type Node as YNode,
} from 'yaml'

import { foldBack, unanchored, writeOut, type Shared } from './anchors'
import { orderOf, settle } from './comments'
import { anew, bare, isWritten, writePage, writeTexts } from './page'
import { readPage, type Block, type Page } from './page-read'
import { SCHEMA } from './schema'
import { explain } from './syntax'

/** A parsed text with its aliases and merge keys written out; see anchors.ts. */
export type Doc = Document.Parsed

function parse(text: string): { doc: Doc; lines: LineCounter } {
  const lines = new LineCounter()
  const doc = parseDocument(text, { ...SCHEMA, lineCounter: lines, prettyErrors: false })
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

/** A text to go through and change, which is not written again; see edit() for that. */
export function parseShared(text: string): { doc: Doc; shared: Shared } {
  const { doc, lines } = parse(text)
  return { doc, shared: expand(doc, lines) }
}

export const parseDoc = (text: string): Doc => parseShared(text).doc

const lastRead = new Map<string, Doc>()

/** A parsed text to read from. The last ones are shared, so none of them may be changed. */
export function docOf(text: string): Doc {
  const doc = lastRead.get(text) ?? parseDoc(text)
  lastRead.delete(text)
  lastRead.set(text, doc)
  if (lastRead.size > 3) lastRead.delete(lastRead.keys().next().value!)
  return doc
}

/** A text with the one way to end a line that everything here goes by. */
export const unix = (text: string) => text.replace(/^\ufeff/, '').replaceAll(/\r\n?/g, '\n')

/** A parsed text to change, with its comments, and the page to write it on. */
function open(text: string): { doc: Doc; page: Page; shared: Shared } | null {
  const { doc, lines } = parse(text)
  if (doc.errors.length > 0) return null
  const page = readPage(text, doc.contents)
  const shared = expand(doc, lines)
  return doc.errors.length > 0 ? null : { doc, page, shared }
}

/** Whether two values are the same, when having nothing in it is as good as being nothing. */
function alike(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true
  const [x, y] = [a ?? {}, b ?? {}]
  if (typeof x !== 'object' || typeof y !== 'object') return false
  const has = new Map(Object.entries(y))
  const entries = Object.entries(x)
  return (
    entries.length === has.size && entries.every(([k, v]) => has.has(k) && alike(v, has.get(k)))
  )
}

/** Whether a text has these values. */
function says(text: string, values: unknown): boolean {
  const read = docOf(text)
  return read.errors.length === 0 && alike(read.toJS(), values)
}

export type Edit = (doc: Doc, shared: Shared) => void

/** What a config becomes by an edit, and the page of its text. Null when that does not parse. */
export function edited(draft: string, fn: Edit, share: boolean) {
  const text = unix(draft).replace(/[^\n]$/, '$&\n')
  const opened = open(text)
  if (!opened) return null
  const { doc, page, shared } = opened
  if (doc.contents === null || (isScalar(doc.contents) && doc.contents.value === null))
    doc.contents = new YAMLMap() as unknown as typeof doc.contents
  if (!isMap(doc.contents)) return null

  const order = orderOf(doc.contents)
  fn(doc, shared)
  allNodes(doc, doc.contents)
  settle(doc, order)
  const values = doc.toJS() as unknown
  foldBack(doc, shared, share)
  return { text, page, top: root(doc), values }
}

/**
 * The text of a config edited in place, its entries sharing what they can. What the edit does not
 * touch stays as it is written. Null when the text does not parse, or there is no way to write what
 * became of it.
 */
export function edit(draft: string, fn: Edit): string | null {
  // Where it cannot be written with what is shared, nothing is.
  for (const share of [true, false]) {
    const now = edited(draft, fn, share)
    if (!now) return null
    const { text, page, top, values } = now
    if (isWritten(page, top) || (!page.root && top.items.length === 0)) return text
    // The sections of a config in brackets get lines of their own.
    if (top.flow)
      for (const node of [top, ...top.items.map((pair) => pair.value)])
        if (isCollection(node)) node.flow = false
    // How a text looks is worth less than what it says.
    for (const to of [page, bare(page), anew(bare(page))]) {
      const out = writePage(to, top)
      if (says(out, values)) return out
    }
  }
  return null
}

/** Has plain values an edit put into a document as nodes. */
function allNodes(doc: Doc, block: Block) {
  const asNode = (value: unknown): YNode => {
    const node = isNode(value) ? value : (doc.createNode(value ?? null) as YNode)
    if (isCollection(node)) allNodes(doc, node as Block)
    return node
  }
  if (isSeq(block)) block.items = block.items.map(asNode)
  else
    for (const pair of block.items) {
      pair.key = asNode(pair.key)
      pair.value = asNode(pair.value)
    }
}

/**
 * Mappings of a text as texts of their own, in block style and with the comments that are about
 * them. Nothing is shared among them any more.
 */
export function textsOf(text: string, pick: (doc: Doc) => YAMLMap[]): string[] {
  const opened = open(unix(text))
  return opened ? writeTexts(opened.page, pick(opened.doc).map(unanchored)) : []
}

export function root(doc: Doc): YAMLMap {
  if (!isMap(doc.contents)) throw new Error('配置顶层应为键值映射')
  return doc.contents as YAMLMap
}

/** 1-based line where a parsed node starts in the text it came from. */
export function lineOf(text: string, node: unknown): number | null {
  const range = (node as { range?: [number, number, number] | null } | null)?.range
  return range ? text.slice(0, range[0]).split('\n').length : null
}
