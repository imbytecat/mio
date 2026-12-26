import {
  Document,
  isAlias,
  isCollection,
  isMap,
  isPair,
  isScalar,
  isSeq,
  Scalar,
  YAMLSeq,
  type Node as YNode,
} from 'yaml'

import { aligned, behind, below, isNoted } from './comments'
import {
  isInColumn,
  isQuoted,
  isText,
  kindOf,
  lengthOf,
  linesOf,
  partsOf,
  spellingOf,
  type Block,
  type Entry,
  type Look,
  type Page,
  type Was,
} from './page-read'
import { SCHEMA } from './schema'

// A page is the text a tree was read from. It is there to write that tree
// after an edit: every entry that still says the same keeps its text to the
// letter, and what is new looks like the rest. The server writes a config in
// the same way, see internal/yaml/page/page.go.

/** How what is new is set out. */
interface Style {
  /** How far the entries of mappings and lists are set off from the key they are under. */
  map: number
  seq: number
  /** Whether brackets have spaces inside: those of mappings, and those of lists. */
  spaced: { map: boolean; seq: boolean }
}

/** The style of a part of a text, as far as it shows. */
function styleOf(looks: Look[], otherwise?: Style): Style {
  const steps = looks.filter((look) => look.keyed)
  const indent = steps.find(({ step = 0 }) => step >= 2 && step <= 8)?.step ?? otherwise?.map ?? 2
  const seq = steps.find((look) => look.isList)?.step ?? otherwise?.seq
  /** What most brackets of a kind have, which goes for the other kind too when that has none. */
  const most = (isList: boolean) => {
    const known = looks.filter((look) => look.isList === isList && look.spaced !== undefined)
    if (known.length === 0) return otherwise?.spaced[isList ? 'seq' : 'map']
    return known.filter((look) => look.spaced).length * 2 >= known.length
  }
  const [inMaps, inLists] = [most(false), most(true)]
  return {
    map: indent,
    seq: seq === 0 ? 0 : indent,
    spaced: { map: inMaps ?? inLists ?? true, seq: inLists ?? inMaps ?? true },
  }
}

/** Whether a node is written as it was. What is above it may not count. */
function isSame(node: YNode, was: Was, above = true): boolean {
  if (kindOf(node) !== was.kind || node.tag !== was.tag) return false
  if ((node.comment ?? '') !== was.comment) return false
  if (above && (node.commentBefore ?? '') !== was.above) return false
  if (isAlias(node)) return node.source === was.value
  if (node.anchor !== was.anchor) return false
  if (isScalar(node)) return Object.is(node.value, was.value) && node.type === was.type
  const parts = partsOf(node)
  return (
    Boolean(node.flow) === was.flow &&
    parts.length === was.items.length &&
    parts.every((part, i) => isSame(part, was.items[i]!))
  )
}

/** What the server takes for a line break, or refuses, when it is not written as an escape. */
const ESCAPED = /[\x7f-\x9f\u2028\u2029\ufeff\ufffe\uffff]/g

/**
 * The library writes values as parts of a document only. Texts that are something else in YAML 1.1
 * get quotes, as the server reads some of it.
 */
const scratch = new Document(null, { ...SCHEMA, compat: 'yaml-1.1' })

/**
 * Whether a text can have lines of its own. One that starts with a blank, or has lines of nothing
 * else, is read in more than one way.
 */
const hasLines = (text: string) =>
  text.includes('\n') && /^\n*\S/.test(text) && !/^[^\S\n]+$|\r/m.test(text)

/** A value the way the library writes it. */
function encode(node: Scalar, inline: boolean, key: boolean): string {
  const { value } = node
  // With quotes, a merge key would be one like any other.
  if (key && value === '<<' && node.type === Scalar.PLAIN) return value
  const copy = Object.assign(new Scalar(value), node, { comment: null, commentBefore: null })
  if (value === null && (inline || key)) copy.source ||= 'null'
  if (typeof value === 'string') {
    const inLines = !inline && !key && !isQuoted(node) && hasLines(value)
    if (value.includes('\n')) copy.type = inLines ? Scalar.BLOCK_LITERAL : Scalar.QUOTE_DOUBLE
    else if (key && isText(node)) delete copy.type
    // In brackets, the server ends a value without quotes at a question mark, and takes a colon at
    // its start for the end of a key.
    if (value.search(ESCAPED) >= 0 || (inline && /^:|\?/.test(value)))
      copy.type = Scalar.QUOTE_DOUBLE
  }
  const list = new YAMLSeq()
  list.flow = inline
  list.items = [copy]
  scratch.contents = list as unknown as typeof scratch.contents
  const text = scratch
    .toString({ lineWidth: 0, doubleQuotedAsJSON: true, flowCollectionPadding: false })
    .replaceAll(ESCAPED, (c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}`)
    .replaceAll(/^ +$/gm, '')
  // Without its brackets, or its dash.
  return inline ? text.slice(1, -2) : text.slice(2, -1)
}

/** Parts of a line, those that are there. */
const together = (...parts: string[]) => parts.filter(Boolean).join(' ')

/** The anchor and the tag that go ahead of a list or mapping. */
const propsOf = ({ anchor, tag }: Block) =>
  together(anchor ? `&${anchor}` : '', tag ? scratch.directives!.tagString(tag) : '')

/**
 * Whether a list or mapping has nothing left but entries that are commented out. It is written as
 * nothing, for new ones to go above these.
 */
const isLeft = (node: Block): boolean =>
  !node.flow && node.items.length === 0 && below(node) !== '' && propsOf(node) === ''

class Writer {
  text = ''
  private readonly page: Page
  /** How its lists and mappings are set out, in their order. */
  private readonly looks: Look[]
  private readonly common: Style
  private style: Style
  private readonly encoded = new Map<string, string>()
  /** Blank lines would be part of the last value. */
  private open = false
  /** So would a comment that is further to the right. */
  private inside = false

  constructor(page: Page) {
    this.page = page
    this.looks = [...page.looks.values()].sort((a, b) => a.at - b.at)
    this.common = styleOf(this.looks)
    this.style = this.common
  }

  /** Lines at an indent. */
  lines(text: string, indent: number) {
    const pad = ' '.repeat(indent)
    for (const line of linesOf(text)) {
      if (line.trim()) {
        this.text += pad + (this.inside ? line.trimStart() : line)
        this.open = false
        this.inside = false
      } else if (!this.open) {
        this.text += this.page.emptied ? '\n' : line
      }
    }
  }

  /**
   * The entries of a list or mapping at an indent. The first goes on the line that `start` has
   * begun, if there is one, and what is above it has been written.
   */
  entries(node: Block, indent: number, start = '', isRoot = false) {
    ;(node.items as unknown[]).forEach((item, i) => {
      const inLine = i === 0 && start !== ''
      const lead = inLine ? start : ' '.repeat(indent)
      if (isPair(item)) {
        const [key, value] = [item.key as YNode, item.value as YNode]
        if (!inLine) this.lines(key.commentBefore ?? '', indent)
        this.pair(key, value, indent, lead, isRoot)
      } else {
        if (!inLine) this.lines(this.above(item as YNode), indent)
        this.item(item as YNode, indent, lead)
      }
    })
    this.lines(below(node), indent)
  }

  /** The lines above an item, and those of what starts behind its dash, where there is no place for them. */
  private above(item: YNode): string {
    let out = item.commentBefore ?? ''
    let node = item
    while (isCollection(node) && !this.isFlat(node) && !this.kept(node)) {
      if (behind(node)) out += `${behind(node)}\n`
      if (propsOf(node)) break
      const first: unknown = node.items[0]
      const head = (isPair(first) ? first.key : first) as YNode
      // Only below the dash they were further to the right.
      out += (head.commentBefore ?? '').replaceAll(/^[ \t]+/gm, '')
      if (isMap(node)) break
      node = head
    }
    return out
  }

  private item(node: YNode, indent: number, lead: string) {
    const entry = this.kept(node)
    if (entry) return this.copy(entry, indent, lead)
    if (!isCollection(node) || this.isFlat(node))
      return this.leaf(node, '', indent, `${lead}-`, this.entryOf(this.page.items, node))
    const props = propsOf(node)
    const look = this.lookOf(node)
    const step = look && !look.keyed ? (look.step ?? 2) : 2
    if (!props) return this.entries(node, indent + step, `${lead}-${' '.repeat(step - 1)}`)
    this.line(`${lead}- ${props}`)
    this.entries(node, indent + 2)
  }

  private pair(key: YNode, value: YNode, indent: number, lead: string, isSection: boolean) {
    const entry = this.kept(key, value)
    if (entry) return this.copy(entry, indent, lead)
    if (isSection) this.style = this.styleFor(key)
    const start = lead + this.name(key, false)
    if (!isCollection(value) || (this.isFlat(value) && !isLeft(value)))
      return this.leaf(value, behind(key), indent, start, this.entryOf(this.page.keys, key))
    this.line(
      this.opening(key, value, lead) ?? together(start, propsOf(value), behind(key), behind(value)),
    )
    const look = this.lookOf(value)
    const step = look?.keyed ? look.step : undefined
    this.entries(value, indent + (step ?? this.style[isSeq(value) ? 'seq' : 'map']))
  }

  /** The line of a key as it was, when only something in its value has changed. */
  private opening(key: YNode, value: Block, lead: string): string | null {
    const entry = this.entryOf(this.page.keys, key)
    if (!entry?.value || !entry.opens || !isSame(key, entry.head, false)) return null
    const { anchor, tag } = entry.value
    if (value.anchor !== anchor || value.tag !== tag || behind(value)) return null
    return lead + this.page.lines[entry.from]!.text.slice(entry.offset, -1)
  }

  /** The style of a section, which may be another one than that of the rest. */
  private styleFor(key: YNode): Style {
    const entry = this.entryOf(this.page.keys, key)
    if (!entry) return this.common
    const { lines } = this.page
    const [from, to] = [lines[entry.from]!.at, lines[entry.to]?.at ?? Infinity]
    return styleOf(
      this.looks.filter(({ at }) => at >= from && at < to),
      this.common,
    )
  }

  /** How a list or mapping was set out that was there already. */
  private lookOf(node: Block): Look | undefined {
    return this.page.looks.get(node.range?.[0] ?? -1)
  }

  /**
   * Whether a node goes on one line: it has no entries, or has them in brackets that are on one
   * line already, without comments and texts that take more. What is in brackets is so itself.
   */
  private isFlat(node: YNode, inline = false): boolean {
    if (!isCollection(node) || node.items.length === 0) return true
    if (!(inline || node.flow) || this.lookOf(node)?.tall) return false
    return partsOf(node).every(
      (part) =>
        this.isFlat(part, true) &&
        !isNoted(part.commentBefore, part.comment) &&
        !(
          isScalar(part) &&
          (part.type === Scalar.BLOCK_LITERAL || part.type === Scalar.BLOCK_FOLDED)
        ),
    )
  }

  private line(text: string) {
    this.text += `${text}\n`
    this.open = false
    this.inside = false
  }

  /** A value without entries on lines of their own, behind `lead`. */
  private leaf(node: YNode, comment: string, indent: number, lead: string, was?: Entry) {
    const text = isScalar(node) ? this.spelling(node, false, false) : this.inline(node)
    const [first = '', ...more] = text.split('\n')
    this.line(this.noted(together(lead, first), together(comment, behind(node)), indent, was))
    const rest = below(node)
    if (more.length > 0) {
      this.lines(`${more.join('\n')}\n`, indent)
      this.open = first.includes('+')
      this.inside = true
      this.lines(aligned(rest), indent + 1)
    } else {
      this.lines(rest, indent + (/^#/m.test(rest) ? this.style.map : 0))
    }
  }

  /**
   * A line with a comment behind it. One that stood apart stays in the column
   * it shares with others, or else as far apart as it was.
   */
  private noted(text: string, note: string, indent: number, was?: Entry): string {
    if (!note || !was) return together(text, note)
    const line = this.page.lines[was.from]!.text.slice(was.offset, -1)
    if (!line.endsWith(`  ${note}`)) return `${text} ${note}`
    const before = line.slice(0, -note.length)
    const gap = isInColumn(this.page.lines, was.from)
      ? Math.max(1, indent + lengthOf(before) - lengthOf(text))
      : before.length - before.replace(/ +$/, '').length
    return `${text}${' '.repeat(gap)}${note}`
  }

  /** The entry that starts with a node in the text. */
  private entryOf(entries: Map<number, Entry>, head: YNode): Entry | undefined {
    return entries.get(head.range?.[0] ?? -1)
  }

  /** The entry a page has already and that still says the same. What is above it does not count. */
  private kept(head: YNode, value: YNode | null = null): Entry | null {
    const entry = this.entryOf(value ? this.page.keys : this.page.items, head)
    if (!entry || !isSame(head, entry.head, false)) return null
    return !value || (entry.value && isSame(value, entry.value)) ? entry : null
  }

  /** An entry as it was, at another indent. */
  private copy({ from, to, offset }: Entry, indent: number, lead: string) {
    const { lines } = this.page
    this.text += lead + lines[from]!.text.slice(offset)
    const more = ' '.repeat(Math.max(0, indent - offset))
    const less = new RegExp(`^ {0,${Math.max(0, offset - indent)}}`)
    for (const { text } of lines.slice(from + 1, to))
      this.text += text === '\n' ? text : more + text.replace(less, '')
    this.open = lines[to - 1]!.open
    this.inside = lines[to - 1]!.inside
  }

  /** A key with its colon. */
  private name(key: YNode, inline: boolean): string {
    // The colon could be part of the name of an alias.
    if (isAlias(key)) return `*${key.source} :`
    return `${isScalar(key) ? this.spelling(key, inline, true) : this.inline(key)}:`
  }

  /** A node on one line. */
  private inline(node: YNode): string {
    if (isAlias(node)) return `*${node.source}`
    if (isScalar(node)) return this.spelling(node, true, false)
    const parts = (node.items as unknown[]).map((item) =>
      isPair(item)
        ? `${this.name(item.key as YNode, true)} ${this.inline(item.value as YNode)}`
        : this.inline(item as YNode),
    )
    const spaced = this.lookOf(node)?.spaced ?? this.style.spaced[isSeq(node) ? 'seq' : 'map']
    const pad = spaced && parts.length > 0 ? ' ' : ''
    const [open, shut] = isSeq(node) ? '[]' : '{}'
    return together(propsOf(node), open + pad + parts.join(', ') + pad + shut)
  }

  /** A value as the text has it, or else as the library writes it. */
  private spelling(node: Scalar, inline: boolean, key: boolean): string {
    if (node.anchor || node.tag) return encode(node, inline, key)
    const id = spellingOf(node, inline, key)
    const written = this.page.spelled.get(id) ?? this.encoded.get(id)
    if (written !== undefined) return written
    const text = encode(node, inline, key)
    this.encoded.set(id, text)
    return text
  }

  /** The text of a list or mapping on its own, below what is written above it and behind it. */
  alone(node: Block): string {
    this.text = ''
    this.open = false
    this.inside = false
    const note = behind(node)
    this.lines((node.commentBefore ?? '') + (note && `${note}\n`), 0)
    this.entries(node, 0)
    return this.text
  }

  /** Whether blank lines may follow. */
  get isClosed(): boolean {
    return !this.open
  }
}

/** Whether a tree still is what a page was read for. */
export const isWritten = (page: Page, root: Block): boolean =>
  page.root !== null && isSame(root, page.root)

/** A page that is set out the same, but has nothing in it yet. */
export const anew = (page: Page): Page => ({
  ...page,
  keys: new Map(),
  items: new Map(),
  spelled: new Map(),
})

/**
 * A page with its entries, but with nothing but comments around them: next to others, a line of
 * blanks may be part of a text above it, and what a document starts with may be about something
 * else.
 */
export const bare = (page: Page): Page => ({
  ...page,
  before: page.before.replaceAll(/^[^#\n]+/gm, ''),
  after: page.after.replaceAll(/^[^#\n]+/gm, ''),
  emptied: true,
})

/** The text of a page with a tree as it is now. */
export function writePage(page: Page, root: Block): string {
  const writer = new Writer(page)
  writer.entries(root, 0, '', true)
  const text = page.before + writer.text
  return text + (text && writer.isClosed ? page.after : page.after.replace(/^\s+/, ''))
}

/** Lists or mappings of a page as texts of their own, with the comments on each. */
export function writeTexts(page: Page, nodes: Block[]): string[] {
  const writer = new Writer(page)
  return nodes.map((node) => writer.alone(node))
}
