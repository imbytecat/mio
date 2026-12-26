import {
  isAlias,
  isCollection,
  isMap,
  isNode,
  isPair,
  isScalar,
  isSeq,
  Scalar,
  type Node as YNode,
  type YAMLMap,
  type YAMLSeq,
} from 'yaml'

// The reading of a page, which page.ts tells more about. The server reads a
// text in the same way, see internal/yaml/page/read.go.

export type Block = YAMLMap | YAMLSeq

/** A line of a text, with its line break. */
interface Line {
  text: string
  /** Where it starts in the text. */
  at: number
  /** It starts in the middle of a value. */
  inside: boolean
  /** How far values reach in it. A # after that starts a comment. */
  used: number
  /** It ends a value which blank lines below would be part of. */
  open: boolean
}

/** What a node was when it was read. An edit alters nodes in place. */
export interface Was {
  kind: string
  value: unknown
  type: string | undefined
  anchor: string | undefined
  tag: string | undefined
  flow: boolean
  above: string
  comment: string
  /** The keys and the values of a mapping, or the items of a list. */
  items: Was[]
}

/** An entry of a list or mapping with lines of its own. */
export interface Entry {
  /** Its key or item, and the value of a key. */
  head: Was
  value: Was | null
  /** The first line only has the key, and the entries of its value are below. */
  opens: boolean
  /** The lines from `from` up to `to` are its own, less an offset in the first. */
  from: number
  to: number
  offset: number
}

/** How a list or mapping is set out. */
export interface Look {
  /** Where it starts in the text. */
  at: number
  isList: boolean
  /** It is below a key, not behind the dash of an item. */
  keyed?: boolean
  /** How much further to the right its entries are than what it is in. */
  step?: number
  /** Whether there are spaces inside of its brackets. */
  spaced?: boolean
  /** Whether these are on several lines. */
  tall?: boolean
}

export interface Page {
  lines: Line[]
  /** The tree it was read for. */
  root: Was | null
  /** The entries of the text, by where their keys or their items start. */
  keys: Map<number, Entry>
  items: Map<number, Entry>
  /** How lists and mappings are set out, by where they start. */
  looks: Map<number, Look>
  /** How values are written, by what `spellingOf` tells them apart. */
  spelled: Map<string, string>
  /** The lines around the entries of the text. */
  before: string
  after: string
  /** Blank lines go without the blanks in them. */
  emptied: boolean
}

/** What may be written differently: a value, as a key or not, and in brackets or not. */
export const spellingOf = ({ value, type }: Scalar, inline: boolean, key: boolean): string =>
  [inline, key, type ?? Scalar.PLAIN, typeof value, value].join(' ')

export const linesOf = (text: string): string[] => text.match(/[^\n]*\n|[^\n]+$/g) ?? []

/** The entries of a list or mapping as single nodes: the keys and values, or the items. */
export const partsOf = (node: Block): YNode[] =>
  (node.items as unknown[]).flatMap((item) =>
    isPair(item) ? [item.key as YNode, item.value as YNode] : [item as YNode],
  )

export const kindOf = (node: YNode): string =>
  isMap(node) ? 'map' : isSeq(node) ? 'seq' : isAlias(node) ? 'alias' : 'scalar'

/** Reads the text of a tree, and gives the nodes of that their comments; see comments.ts. */
export function readPage(text: string, root: YNode | null): Page {
  const page = new Reader(text)
  if (root) page.read(root)
  else page.before = /#|^(?:---|\.\.\.|%)/m.test(text) ? text : ''
  return page
}

/** A line with nothing in it. */
const isBlank = ({ inside, text }: Line) => !inside && text.trim() === ''
/** A line with nothing but a comment. */
const isComment = ({ inside, text }: Line) => !inside && /^[ \t]*#/.test(text)
const isIdle = (line: Line) => isBlank(line) || isComment(line)
const indentOf = ({ text }: Line) => /^[ \t]*/.exec(text)![0].length

/** Where the comment in a line starts, -1 when there is none. */
function noteAt({ text, used }: Line): number {
  for (let i = text.indexOf('#', used); i >= 0; i = text.indexOf('#', i + 1))
    if (i === used || /[ \t,[\]{}]/.test(text[i - 1]!)) return i
  return -1
}

/** The comment in a line. */
function noteIn(line: Line): string {
  const at = noteAt(line)
  return at < 0 ? '' : line.text.slice(at).replace(/\n$/, '')
}

/** How many characters a text has, whatever JavaScript needs for them. */
export const lengthOf = (text: string) => Array.from(text).length

/**
 * Whether the comment behind a line is right above or below another. Lines
 * between them that have none do not count.
 */
export function isInColumn(lines: Line[], i: number): boolean {
  const columnOf = (line: Line) => {
    const at = noteAt(line)
    return at < 0 ? at : lengthOf(line.text.slice(0, at))
  }
  const column = columnOf(lines[i]!)
  return [-1, 1].some((step) => {
    for (let j = i + step; lines[j]; j += step) {
      const at = columnOf(lines[j]!)
      if (at === column) return true
      if (at >= 0 && !isComment(lines[j]!)) return false
    }
    return false
  })
}

/** A line for a comment that stood behind something. */
const lineOf = (note: string) => (note ? `${note}\n` : '')

/** Whether a value starts below a | or >. */
export const isText = ({ type }: Scalar) =>
  type === Scalar.BLOCK_LITERAL || type === Scalar.BLOCK_FOLDED
export const isQuoted = ({ type }: Scalar) =>
  type === Scalar.QUOTE_SINGLE || type === Scalar.QUOTE_DOUBLE

/** Whether an item starts at the start of a text. */
const isDashed = (text: string) => /^-(?: |\n?$)/.test(text)

class Reader implements Page {
  lines: Line[] = []
  root: Was | null = null
  keys = new Map<number, Entry>()
  items = new Map<number, Entry>()
  looks = new Map<number, Look>()
  spelled = new Map<string, string>()
  before = ''
  after = ''
  emptied = false
  private readonly text: string
  private readonly known = new Map<YNode, Was>()

  constructor(text: string) {
    this.text = text
    let at = 0
    for (const line of linesOf(text)) {
      this.lines.push({ text: line, at, inside: false, used: 0, open: false })
      at += line.length
    }
  }

  read(root: YNode) {
    this.scan(root, false, false)
    const [from, until] = isCollection(root) ? this.bounds(root) : [0, 0]
    if (isCollection(root) && this.share(root, from, until)) {
      this.before = this.textOf(0, from)
      this.after = this.textOf(until, this.lines.length)
    } else {
      this.before = this.comments(0, this.aboveGap(this.lines.length), 0)
    }
    this.root = this.asRead(root)
  }

  /** The end of some lines, less the blank ones there. */
  private aboveGap(end: number): number {
    while (end > 0 && isBlank(this.lines[end - 1]!)) end--
    return end
  }

  private textOf(from: number, to: number): string {
    return this.lines
      .slice(from, to)
      .map((line) => line.text)
      .join('')
  }

  /** The comments in some lines, and the blank lines among them, less an indent. */
  private comments(from: number, to: number, indent: number): string {
    return this.lines
      .slice(from, to)
      .map((line) => {
        if (isBlank(line)) return line.text
        if (!isComment(line)) return lineOf(noteIn(line))
        return (
          line.text.slice(Math.min(indent, indentOf(line)), indentOf(line)) + noteIn(line) + '\n'
        )
      })
      .join('')
  }

  /** The number of the line that a place in the text is in. */
  private lineAt(at: number): number {
    let [low, high] = [0, this.lines.length - 1]
    while (low < high) {
      const middle = (low + high + 1) >> 1
      if (this.lines[middle]!.at <= at) low = middle
      else high = middle - 1
    }
    return low
  }

  /** Finds out how far the values in a tree reach, and how they are written. */
  private scan(node: YNode, inline: boolean, key: boolean) {
    node.commentBefore = null
    node.comment = null
    node.spaceBefore = false
    if (isScalar(node)) this.value(node, inline, key)
    if (!isCollection(node)) return
    if (node.flow && node.items.length > 0 && node.range) {
      const [at, end] = node.range
      const next = this.text[at + 1]
      const spaced = next === '\n' ? {} : { spaced: next === ' ' }
      const tall = this.lineAt(at) !== this.lineAt(end)
      this.looks.set(at, { at, isList: isSeq(node), tall, ...spaced })
    }
    for (const item of node.items) {
      // A missing value in brackets is no node.
      if (isPair(item) && !isNode(item.value)) item.value = new Scalar(null)
      const parts = isPair(item) ? [item.key, item.value] : [item]
      for (const part of parts)
        if (isNode(part))
          this.scan(part, inline || Boolean(node.flow), isPair(item) && part === item.key)
    }
  }

  private value(node: Scalar, inline: boolean, key: boolean) {
    const [start, end] = node.range ?? [0, 0]
    if (start === end) return
    const [from, to] = [this.lineAt(start), this.lineAt(end - 1)]
    const first = this.lines[from]!
    const last = this.lines[to]!
    for (let i = from; i < to; i++) {
      this.lines[i]!.used = this.lines[i]!.text.length
      this.lines[i + 1]!.inside = true
    }
    last.used = Math.max(last.used, end - last.at)
    if (isText(node)) {
      const [head] = /^[|>][-+\d]*/.exec(first.text.slice(start - first.at))!
      first.used = start - first.at + head.length
      last.open = head.includes('+')
    } else if (from === to && !node.tag) {
      const written = this.text.slice(start, end)
      const anywhere = isQuoted(node) || !/[,[\]{}?:#]/.test(written)
      for (const inBrackets of [inline, !inline]) {
        const spelling = spellingOf(node, inBrackets, key)
        // One without quotes may need some in brackets.
        if ((inline || !inBrackets || anywhere) && !this.spelled.has(spelling))
          this.spelled.set(spelling, written)
      }
    }
  }

  /** The line that the entries of a list or mapping start on. */
  private first(node: Block): number {
    return this.lineAt(node.range?.[0] ?? 0)
  }

  /** The lines the entries of the root are in: a document may have marks of where it starts and ends. */
  private bounds(root: Block): [from: number, until: number] {
    const first = this.first(root)
    const from = this.lines.slice(0, first).findLastIndex((line) => !isIdle(line)) + 1
    const until = this.lines.findIndex(
      ({ inside, text }, i) => i >= first && !inside && /^(?:---|\.\.\.)\s/.test(`${text}\n`),
    )
    return [from, this.aboveGap(until < 0 ? this.lines.length : until)]
  }

  /**
   * Gives the entries of a list or mapping their lines, which are among those from `from` up to
   * `until`. `above` goes above the first. Says whether each of them has lines of its own.
   */
  private share(node: Block, from: number, until: number, above = ''): boolean {
    const { starts, offset } = this.starts(node, until)
    if (starts.length === 0) return false
    starts.forEach((start, i) => {
      const item: unknown = node.items[i]
      const [head, value] = isPair(item)
        ? [item.key as YNode, item.value as YNode]
        : [item as YNode, null]
      const to = this.end(value, start, starts[i + 1] ?? until, offset)
      head.commentBefore = above + this.comments(from, start, offset)
      const opens = this.fill(head, value, start, to, offset)
      const entries = value ? this.keys : this.items
      const at = head.range?.[0]
      if (at !== undefined)
        entries.set(at, {
          head: this.asRead(head),
          value: value && this.asRead(value),
          opens,
          from: start,
          to,
          offset,
        })
      above = ''
      from = to
    })
    const rest = this.comments(from, until, offset)
    node.comment = rest && `\n${rest}`
    return true
  }

  /**
   * The lines the entries of a list or mapping start on, and where in these. There are none for one
   * in brackets, or written in a way nobody does.
   */
  private starts(node: Block, until: number): { starts: number[]; offset: number } {
    const none = { starts: [], offset: 0 }
    if (node.flow || node.items.length === 0 || !node.range) return none
    const first = this.lineAt(node.range[0])
    const offset = node.range[0] - this.lines[first]!.at
    if (isMap(node)) {
      const starts: number[] = []
      for (const { key } of node.items) {
        const at = isNode(key) ? key.range?.[0] : undefined
        if (at === undefined) return none
        const line = this.lineAt(at)
        const indent = this.lines[line]!.text.slice(0, at - this.lines[line]!.at)
        // The first may be behind the dash of an item.
        const rest = starts.length === 0 ? indent.replaceAll('-', ' ') : indent
        if (indent.length !== offset || rest.trim() !== '') return none
        starts.push(line)
      }
      return { starts, offset }
    }
    const starts = [first]
    for (let i = first + 1; i < until; i++) {
      const { inside, text } = this.lines[i]!
      if (!inside && text.slice(0, offset).trim() === '' && isDashed(text.slice(offset)))
        starts.push(i)
    }
    return starts.length === node.items.length ? { starts, offset } : none
  }

  /**
   * The end of an entry in the lines up to the next one. Comments below its last value belong to it
   * when they are further to the right. So do items that someone turned off right below its list, or
   * where one could be, wherever they are.
   */
  private end(value: YNode | null, from: number, next: number, offset: number): number {
    let to = next
    while (to > from + 1 && isIdle(this.lines[to - 1]!)) to--
    let below = isSeq(value)
      ? !value.flow
      : isScalar(value) && value.range?.[0] === value.range?.[1]
    // Where the dash of such an item is, whose other lines are further to the right, and -1 after
    // something else.
    let off = -1
    let left = false
    for (let i = to; i < next; i++) {
      const line = this.lines[i]!
      if (isBlank(line)) {
        if (left) break
        below = false
        continue
      }
      let its = indentOf(line) > offset
      if (!its && below) {
        const text = noteIn(line).replace(/^#+/, '')
        const at = text.search(/[^ ]|$/)
        if (isDashed(text.slice(at))) off = at
        else if (at <= off) off = -1
        its = off >= 0
      }
      if (!its && !below) break
      left = !its
      if (its) to = i + 1
    }
    return to
  }

  /**
   * Gives what is in an entry its comments. Says whether its first line has nothing but a key, and
   * the entries of that are below.
   */
  private fill(
    head: YNode,
    value: YNode | null,
    from: number,
    to: number,
    offset: number,
  ): boolean {
    const note = noteIn(this.lines[from]!)
    const node = value ?? head
    if (isCollection(node) && !node.flow) {
      const first = this.first(node)
      // An item has nothing its comment could stand behind but the dash.
      const above = first !== from && !value ? lineOf(note) : ''
      if (this.share(node, from + 1, to, above)) {
        if (value && first !== from) head.comment = lineOf(note)
        const at = node.range![0]
        const step = at - this.lines[first]!.at - offset
        if (value || first === from)
          this.looks.set(at, { at, isList: isSeq(node), keyed: value !== null, step })
        return value !== null && this.lines.slice(from + 1, first).every(isIdle)
      }
    }
    let last = to - 1
    while (last > from && isIdle(this.lines[last]!)) last--
    const start = this.lineAt(node.range?.[0] ?? 0)
    if (isScalar(node) && isText(node)) last = start
    const inner: string[] = []
    let behind = noteIn(this.lines[last]!)
    if (last !== from) {
      if (start === from) inner.push(note)
      else if (value) head.comment = lineOf(note)
      else behind = [note, behind].filter(Boolean).join(' ')
    }
    for (let i = from + 1; i < last; i++) inner.push(noteIn(this.lines[i]!))
    const below = inner.map(lineOf).join('') + this.comments(last + 1, to, offset)
    node.comment = behind || below ? `${behind}\n${below}` : null
    return false
  }

  private asRead(node: YNode): Was {
    let was = this.known.get(node)
    if (!was) {
      was = {
        kind: kindOf(node),
        value: isScalar(node) ? node.value : isAlias(node) ? node.source : undefined,
        type: isScalar(node) ? node.type : undefined,
        anchor: isAlias(node) ? undefined : node.anchor,
        tag: node.tag,
        flow: isCollection(node) && Boolean(node.flow),
        above: node.commentBefore ?? '',
        comment: node.comment ?? '',
        items: isCollection(node) ? partsOf(node).map((part) => this.asRead(part)) : [],
      }
      this.known.set(node, was)
    }
    return was
  }
}
