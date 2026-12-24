import {
  isCollection,
  isNode,
  isPair,
  isSeq,
  type Document,
  type Node as YNode,
  type Pair,
  type Range,
  type YAMLMap,
  type YAMLSeq,
} from 'yaml'

// Edits move and remove entries together with what is written above them, and
// leave everything else as it is. For that a comment has to hang on the entry
// it is about. The parser gives a list or mapping what stands above its first
// entry, behind its key, and all that follows its last one, even what stands
// further left and is about the next entry of what the list is in.

type Block = YAMLMap | YAMLSeq

/** A line between entries: a comment, or null for a blank one. */
interface Line {
  column: number
  comment: string | null
}

/** The node an entry of a list or mapping has its comments on. */
export function headOf(entry: unknown): YNode | null {
  const node = isPair(entry) ? entry.key : entry
  return isNode(node) ? node : null
}

const isBlock = (node: unknown): node is Block => isCollection(node) && !node.flow

const textOf = (lines: Line[]) => lines.map((l) => l.comment ?? '').join('\n') || null

/** Puts a comment above what is written above a node already. */
export function addAbove(node: YNode, comment: string | null | undefined) {
  if (comment) node.commentBefore = [comment, node.commentBefore].filter(Boolean).join('\n')
}

/** What is written above, behind and in the parts of a mapping that go, but not in `except`. */
export function commentsOn(pairs: readonly Pair[], except?: unknown): string | null {
  const out: (string | null | undefined)[] = []
  const add = (node: unknown) => {
    if (!isNode(node) || node === except) return
    out.push(node.commentBefore)
    if (isCollection(node)) {
      for (const item of node.items) {
        if (isPair(item)) [item.key, item.value].forEach(add)
        else add(item)
      }
    }
    out.push(node.comment)
  }
  for (const { key, value } of pairs) [key, value].forEach(add)
  return out.filter(Boolean).join('\n') || null
}

/** Hangs every comment of a document on the entry it is about. */
export function placeComments(doc: Document.Parsed, text: string) {
  const column = (at: number) => at - (text.lastIndexOf('\n', at - 1) + 1)

  const linesIn = (from: number, to: number): Line[] =>
    text
      .slice(from, to)
      .split('\n')
      .slice(0, -1)
      .map((line) => {
        const at = line.indexOf('#')
        return { column: at, comment: at < 0 ? null : line.slice(at + 1).trimEnd() || ' ' }
      })

  /** Hands what is above the first entry of a value over to that entry, or to its key. */
  const placeAbove = (key: unknown, value: Block) => {
    const lines = value.commentBefore?.split('\n') ?? []
    const end = isNode(key) ? key.range?.[1] : undefined
    const behind = end !== undefined && / #/.test(text.slice(end, text.indexOf('\n', end)))
    if (behind && isNode(key) && !value.anchor) key.comment = lines.shift() ?? null
    // A blank line parts what is about all of them from what is about the first.
    const own = lines.splice(lines.lastIndexOf('') + 1)
    const first = headOf(value.items[0])
    if (first) addAbove(first, own.join('\n'))
    value.commentBefore = lines.join('\n') || null
  }

  /** Places what is in a block. Returns the lines below it that stand further left. */
  const placeIn = (block: Block): Line[] => {
    let below: Line[] = []
    block.items.forEach((entry, i) => {
      const value: unknown = isPair(entry) ? entry.value : entry
      if (!isBlock(value)) return
      if (isPair(entry)) placeAbove(entry.key, value)
      const lines = placeIn(value)
      const next = headOf(block.items[i + 1])
      if (!next) {
        below = lines
      } else if (lines.length > 0) {
        const at = lines.findIndex((l) => l.comment !== null)
        next.spaceBefore = at !== 0
        if (at >= 0) addAbove(next, textOf(lines.slice(at)))
      }
    })
    const [start, end, after] = block.range as Range
    const lines = [...below, ...linesIn(end, after)]
    let stay = lines.findIndex((l) => l.comment !== null && l.column < column(start))
    if (stay < 0) stay = lines.length
    // A blank line parts this from what comes next, and goes with that.
    while (stay > 0 && lines[stay - 1]!.comment === null) stay--
    if (below.length > 0 || stay < lines.length) block.comment = textOf(lines.slice(0, stay))
    return lines.slice(stay)
  }

  const top = doc.contents
  if (!isBlock(top)) return
  if (isSeq(top)) placeAbove(null, top)
  const left = textOf(placeIn(top))
  if (left) doc.comment = [left, doc.comment].filter(Boolean).join('\n')
  // What is below everything is written with a blank line above it, but not when it is part of the top level.
  if (doc.comment && /^[ \t]*#/.test(text.slice((top.range as Range)[2]))) {
    top.comment = [top.comment, doc.comment].filter(Boolean).join('\n')
    doc.comment = null
  }
}
