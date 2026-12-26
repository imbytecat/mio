import {
  isCollection,
  isMap,
  isNode,
  isPair,
  isSeq,
  type Document,
  type Node as YNode,
  type Pair,
  type YAMLMap,
  type YAMLSeq,
} from 'yaml'

// Comments here are lines of a text, each with its # and its line break, and
// with the blank lines among them. Entries take them along when an edit moves
// or removes them, so each hangs on the entry it is about:
//
//   - The commentBefore of a key or an item has the lines above it, from the
//     entry before on.
//   - The comment of a key is the one behind it, when its value starts below.
//   - The comment of a value is the one behind it, or a blank line for none,
//     and then the lines below it, or below the last of its entries.
//
// Lines go as far to the right as the entry they are about does, and those
// below a value without entries further than that.

/** The node an entry of a list or mapping has its comments on. */
export function headOf(entry: unknown): YNode | null {
  const node = isPair(entry) ? entry.key : entry
  return isNode(node) ? node : null
}

/** What stands behind a node. */
export const behind = ({ comment }: YNode): string => comment?.split('\n', 1)[0] ?? ''

/** The lines below a value. */
export const below = ({ comment }: YNode): string => comment?.replace(/^.*\n?/, '') ?? ''

/** Whether there is anything to read in some lines. */
export const isNoted = (...lines: (string | null | undefined)[]): boolean =>
  lines.some((text) => text?.includes('#'))

/** Puts lines above all that is written above an entry. */
export function addAbove(node: YNode, lines: string) {
  if (lines) node.commentBefore = lines + (node.commentBefore ?? '')
}

/** Puts lines right above an entry. */
export function addNear(node: YNode, lines: string) {
  if (lines) node.commentBefore = (node.commentBefore ?? '') + lines
}

/** Puts lines below all that is written below a value. */
export function addBelow(node: YNode, lines: string) {
  if (lines) node.comment = `${behind(node)}\n${below(node)}${lines}`
}

/** Hands what is written above an entry over to what takes its place. */
export function passOn(from: YNode, to: YNode) {
  to.commentBefore = from.commentBefore ?? null
  from.commentBefore = null
}

/** Lines as far to the left as they go together. */
export function aligned(lines: string): string {
  const indents = lines.match(/^[ \t]*(?=#)/gm) ?? []
  const least = Math.min(...indents.map((indent) => indent.length))
  return least > 0 ? lines.replaceAll(new RegExp(`^[ \\t]{${least}}(?=[ \\t]*#)`, 'gm'), '') : lines
}

/** Puts a value in the place of another, with what is written behind and below that. */
export function replaceValue(pair: Pair, value: YNode) {
  const old = pair.value
  pair.value = value
  if (!isNode(old) || old === value) return
  // Brackets have no room for entries that are commented out.
  if (below(old) && isCollection(value)) value.flow = false
  const lines = isCollection(value) ? aligned(below(old)) : below(old)
  value.comment = old.comment ? `${behind(old)}\n${lines}` : null
}

/** Takes every comment off parts of a mapping that go, but not off what is in `except`. */
export function takeComments(pairs: readonly Pair[], except?: unknown): string {
  let out = ''
  const take = (node: unknown) => {
    if (!isNode(node) || node === except) return
    out += node.commentBefore ?? ''
    if (isCollection(node)) for (const item of node.items) takeOff(item)
    out += node.comment ? `${node.comment}\n` : ''
    node.commentBefore = null
    node.comment = null
  }
  const takeOff = (entry: unknown) => {
    if (isPair(entry)) [entry.key, entry.value].forEach(take)
    else take(entry)
  }
  pairs.forEach(takeOff)
  return out.replaceAll(/^\s+/gm, '')
}

// ---------------------------------------------------------------------------
// What stands on its own above an entry, parted from it by a blank line, is
// about a place in the list. It stays there when the entry goes elsewhere.
// Edits have to think neither of that nor of the blank lines between entries:
// this sets right what they did.

type Block = YAMLMap | YAMLSeq

/** The entries of every list and mapping of a document, in their order. */
export type Order = Map<Block, (YNode | null)[]>

export function orderOf(within: unknown): Order {
  const out: Order = new Map()
  const walk = (node: unknown) => {
    if (!isMap(node) && !isSeq(node)) return
    out.set(node, node.items.map(headOf))
    for (const item of node.items) walk(isPair(item) ? item.value : item)
  }
  walk(within)
  return out
}

/** The lines above an entry in two: those that stand on their own, and those right above it. */
function apart(node: YNode): [alone: string, own: string] {
  const above = node.commentBefore ?? ''
  const alone = /^(?:.*\n)*[ \t]*\n/.exec(above)?.[0] ?? ''
  return [alone, above.slice(alone.length)]
}

/**
 * Takes entries out of a list or mapping. Says whether nothing is left in it, not even lines that
 * stay without them.
 */
export function takeFrom<T>(
  block: Block & { items: T[] },
  goes: (entry: T, at: number) => boolean,
): boolean {
  const { items }: { items: T[] } = block
  const left = items.filter((entry, at) => !goes(entry, at))
  block.items = left as typeof block.items
  return left.length === 0 && !below(block) && !items.some(hasAlone)
}

function hasAlone(entry: unknown): boolean {
  const head = headOf(entry)
  return head !== null && isNoted(apart(head)[0])
}

/** Whether lines start with a blank one. */
export const isApart = (lines: string | null | undefined): boolean => /^[ \t]*\n/.test(lines ?? '')

const withoutGap = (lines: string) => lines.replace(/^(?:[ \t]*\n)+/, '')

/** Lines above others. Blank ones that meet are one. */
const joined = (above: string, lines: string) =>
  above + (/(?:^|\n)[ \t]*\n$/.test(above) ? withoutGap(lines) : lines)

/**
 * As many of some numbers as there can be that are in order. Of two that have changed places, it is
 * the higher one.
 */
function inOrder(numbers: number[]): Set<number> {
  /** The first number of a row of every length, the highest there can be. */
  const starts: number[] = []
  /** The number behind each one in its row. */
  const behindOf = new Map<number, number | undefined>()
  for (const n of numbers.toReversed()) {
    const at = starts.findLastIndex((start) => start > n) + 1
    behindOf.set(n, starts[at - 1])
    starts[at] = n
  }
  const out = new Set<number>()
  for (let n = starts.at(-1); n !== undefined; n = behindOf.get(n)) out.add(n)
  return out
}

/** Sets the lines above entries right after an edit, going by the order they had before. */
export function settle(doc: Document, before: Order) {
  const after = orderOf(doc.contents)
  const changed = [...before].flatMap(([block, was]) => {
    const now = after.get(block)
    const same = now?.length === was.length && now.every((head, i) => head === was[i])
    return !now || same ? [] : [{ block, was, now }]
  })
  if (changed.length === 0) return
  /** What every entry comes behind now. */
  const behindOf = new Map(
    [...after.values()].flatMap((heads) => heads.map((head, i) => [head, heads[i - 1] ?? null])),
  )

  // First what stays goes off everything that leaves its place, which may be for another list.
  const left = changed.map(({ block, was, now }) => {
    const places = new Map(was.map((head, i) => [head, i]))
    const stay = inOrder(now.flatMap((head) => places.get(head) ?? []))
    // Where blank lines part all of the entries, they still do afterwards.
    const parted = was.length > 1 && was.slice(1).every((head) => isApart(head?.commentBefore))
    const alone = was.map((head, i) => {
      if (!head || (i === 0 ? now[0] === head : stay.has(i))) return ''
      // What goes elsewhere together keeps what is between it.
      if (i > 0 && behindOf.get(head) === was[i - 1]) return ''
      const [lines, own] = apart(head)
      head.commentBefore = own
      // A comment that the text starts with may be about all of it.
      const isTitle = i === 0 && block === doc.contents && !lines && own && !behindOf.has(head)
      return isTitle ? `${own}\n` : lines
    })
    return { block, now, places, stay, parted, alone }
  })

  for (const { block, now, places, stay, parted, alone } of left) {
    let next = 0
    /** Takes what stayed above the places up to one. */
    const upTo = (place: number): string => {
      let lines = ''
      for (; next < place; next++) lines = joined(lines, alone[next] ?? '')
      return lines
    }
    /** Which places have their lines above every entry, or an earlier one. */
    const until: number[] = []
    for (let i = now.length - 1, first = alone.length; i >= 0; i--) {
      const item: unknown = block.items[i]
      let place = places.get(now[i]!)
      if (place === undefined) {
        // What is new may have entries of the list in it, and is where these were.
        const inside = [...orderOf(isPair(item) ? item.value : item).values()].flat()
        place = places.get(inside.find((head) => places.has(head)) ?? null)
      } else if (!stay.has(place)) {
        place = undefined
      }
      until[i] = place === undefined ? first : place + 1
      first = place ?? first
    }
    now.forEach((head, i) => {
      if (!head) return
      const place = places.get(head)
      let above = head.commentBefore ?? ''
      // Nothing gets above the first lines of a list.
      const top = i === 0 ? upTo(1) : ''
      // What is new to the list takes the place of what went from there.
      const lines = place === undefined || stay.has(place) ? upTo(until[i]!) : ''
      if (i === 0) above = joined(joined(top, withoutGap(lines)), place ? withoutGap(above) : above)
      else above = joined(lines, above)
      if (i > 0 && parted && !isApart(above)) above = `\n${above}`
      head.commentBefore = above
    })
    const rest = joined(upTo(alone.length), below(block)).replace(/(?<=^|\n)\s+$/, '')
    block.comment = isNoted(rest, behind(block)) ? `${behind(block)}\n${rest}` : null
  }
}
