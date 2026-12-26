import {
  Alias,
  isAlias,
  isCollection,
  isMap,
  isNode,
  isPair,
  isScalar,
  isSeq,
  Pair,
  Scalar,
  visit,
  YAMLMap,
  YAMLSeq,
  type Document,
  type Node as YNode,
} from 'yaml'

import { addAbove, addBelow, addNear, headOf, passOn, takeComments } from './comments'

// Entries share settings through anchors (&a, *a) and merge keys (<<). The
// panel reads and edits a document with all of them written out, as the
// server compiles it, so nothing else has to look through them. After an
// edit, what still says what its anchor says points at it again; what the
// edit made differ stays written out as the entry's own.

interface Merge {
  /** The << pair, and where in the mapping it was. */
  pair: Pair
  at: number
  /** The pairs written out from what it names. */
  given: Set<Pair>
}

/** What was written out of a document. */
export interface Shared {
  /** The copies aliases were replaced with. */
  copies: Map<unknown, Alias>
  merges: Map<YAMLMap, Merge>
  /** The node each alias stands for. */
  sources: Map<Alias, YNode>
  /** What every node written out was copied from, those inside of others included. */
  origins: Map<unknown, YNode>
  /** Aliases left as they are: no anchor before them, or no room to write them out. */
  broken: { alias: Alias; reason: string }[]
}

/** How many nodes aliases may add to a document, against alias bombs, as on the server. */
const ROOM = 1 << 18

const keyText = (key: unknown) => String(isScalar(key) ? key.value : key)

const isMerge = (pair: Pair) => isScalar(pair.key) && pair.key.value === '<<'

/** What the value of a merge key names, what wins first: mappings, or whatever is there instead. */
function merged(value: unknown, { sources }: Shared): unknown[] {
  const follow = (node: unknown) => (isAlias(node) ? sources.get(node) : node)
  const node = follow(value)
  return isSeq(node) ? node.items.map(follow) : [node]
}

/** A node's anchor, or undefined. */
export const anchorOf = (node: unknown) =>
  isScalar(node) || isCollection(node) ? node.anchor : undefined

/** A copy of a node without its anchors, which names nodes only once. */
export function unanchored<T extends YNode>(node: T): T {
  const copy = node.clone() as T
  visit(copy, {
    Value: (_, n) => {
      delete n.anchor
    },
  })
  return copy
}

/** A copy of an entry that goes on sharing what the entry shares. */
export function copyOf<T extends YNode>(node: T, shared: Shared): T {
  const share = (from: unknown, to: unknown) => {
    const source = shared.sources.get(from as Alias)
    if (source) shared.sources.set(to as Alias, source)
    const alias = shared.copies.get(from)
    if (alias) {
      const again = alias.clone() as Alias
      share(alias, again)
      shared.copies.set(to, again)
    }
    if (isPair(from) && isPair(to)) {
      share(from.key, to.key)
      share(from.value, to.value)
    }
    if (!isCollection(from) || !isCollection(to)) return
    const merge = shared.merges.get(from as YAMLMap)
    if (merge) {
      const pair = merge.pair.clone()
      share(merge.pair, pair)
      const given = (to as YAMLMap).items.filter((_, i) => merge.given.has(from.items[i] as Pair))
      shared.merges.set(to as YAMLMap, { ...merge, pair, given: new Set(given) })
    }
    from.items.forEach((item, i) => share(item, to.items[i]))
  }
  const copy = unanchored(node)
  share(node, copy)
  return copy
}

/** Moves the comments and the place in the text from one node to another. */
function dress(to: YNode, from: YNode) {
  passOn(from, to)
  to.comment = from.comment ?? null
  from.comment = null
  to.range = from.range ?? null
}

/**
 * Goes through what is in a node, with what each name stands for there. Names may be given again. One
 * stands for its node from the start of that on, which cannot be part of itself, unless something in
 * it takes the name over.
 */
function inside(node: YNode, anchors: Map<string, unknown>, go: () => void) {
  const anchor = anchorOf(node)
  if (anchor) anchors.delete(anchor)
  go()
  if (anchor && !anchors.has(anchor)) anchors.set(anchor, node)
}

/** Writes every alias and merge key of a document out. */
export function writeOut(doc: Document): Shared {
  const shared: Shared = {
    copies: new Map(),
    merges: new Map(),
    sources: new Map(),
    origins: new Map(),
    broken: [],
  }
  const anchors = new Map<string, YNode>()
  let room = ROOM

  const source = (alias: Alias): YNode | undefined => {
    const node = room > 0 ? anchors.get(alias.source) : undefined
    if (node) {
      shared.sources.set(alias, node)
      return node
    }
    const reason =
      room <= 0
        ? '锚点（&）展开后超出大小限制'
        : /^[\w-]+$/.test(alias.source)
          ? `锚点「${alias.source}」未定义`
          : '以 * 开头的内容请用引号包裹'
    shared.broken.push({ alias, reason })
    return undefined
  }

  // The values only: comments explain them where they are written. A thousand
  // nodes may share their settings, and clone() takes several times as long.
  const copy = <T>(node: T): T => {
    if (isPair(node)) return new Pair(copy(node.key), copy(node.value)) as T
    if (!isNode(node)) return node
    room--
    const out = isMap(node)
      ? new YAMLMap(node.schema)
      : isSeq(node)
        ? new YAMLSeq(node.schema)
        : isAlias(node)
          ? new Alias(node.source)
          : new Scalar(node.value)
    const plain = { anchor: undefined, commentBefore: null, comment: null }
    Object.assign(out, node, plain)
    if (isCollection(node)) Object.assign(out, { items: node.items.map(copy) })
    shared.origins.set(out, node)
    return out as T
  }

  /** Sees to what a merge key names, which keeps its aliases. */
  const resolve = (value: unknown) => {
    if (isAlias(value)) source(value)
    else if (isSeq(value)) inside(value, anchors, () => value.items.forEach(resolve))
    else write(value)
  }

  const inherit = (map: YAMLMap, pair: Pair, from: YAMLMap[]) => {
    // A mapping's own keys win over merged ones, and earlier merges over later ones.
    const keys = new Set(map.items.map((p) => keyText(p.key)))
    const given: Pair[] = []
    for (const p of from.flatMap((m) => m.items)) {
      const key = keyText(p.key)
      if (keys.has(key)) continue
      keys.add(key)
      given.push(copy(p))
    }
    const at = map.items.indexOf(pair)
    map.items.splice(at, 1, ...given)
    shared.merges.set(map, { pair, at, given: new Set(given) })
  }

  function write(node: unknown): unknown {
    if (isAlias(node)) {
      const from = source(node)
      if (!from) return node
      const out = copy(from)
      dress(out, node)
      shared.copies.set(out, node)
      return out
    }
    if (!isNode(node)) return node
    inside(node, anchors, () => {
      if (isSeq(node)) node.items = node.items.map(write)
      if (!isMap(node)) return
      const merge = node.items.find(isMerge)
      let from: unknown[] = []
      for (const p of node.items) {
        p.key = write(p.key)
        if (p === merge) {
          resolve(p.value)
          from = merged(p.value, shared)
        }
        if (p !== merge || !from.every(isMap)) p.value = write(p.value)
      }
      if (merge && from.every(isMap)) inherit(node, merge, from)
    })
    return node
  }

  doc.contents = write(doc.contents) as typeof doc.contents
  return shared
}

/** What a node was copied from, and that in turn. */
export function originsOf(shared: Shared, node: unknown): YNode[] {
  const from = shared.origins.get(node)
  return from ? [from, ...originsOf(shared, from)] : []
}

/** The nodes a node was copied from or merges in, and those they do in turn. */
export function sourcesOf(shared: Shared, node: unknown, out = new Set<YNode>()): Set<YNode> {
  const merge = shared.merges.get(node as YAMLMap)
  const from = merge ? merged(merge.pair.value, shared) : []
  for (const source of [shared.origins.get(node), ...from]) {
    if (!isNode(source) || out.has(source)) continue
    out.add(source)
    sourcesOf(shared, source, out)
  }
  return out
}

/** Leaves what is said about a merge that goes with the first entry it gave. */
function handOn(map: YAMLMap, { pair, at, given }: Merge) {
  const to = headOf(map.items.find((p) => given.has(p)) ?? map.items[at])
  const head = headOf(pair)
  if (to && head) {
    addNear(head, takeComments([pair], head))
    addAbove(to, head.commentBefore ?? '')
  } else {
    addBelow(map, takeComments([pair]))
  }
}

/** Points what an edit left as its anchor says back at it, or nothing unless share says so. */
export function foldBack(doc: Document, shared: Shared, share: boolean) {
  if (shared.copies.size === 0 && shared.merges.size === 0) return

  // Told apart by value, before folding changes any.
  const values = new Map<unknown, string>()
  const value = (node: unknown): string => {
    let v = values.get(node)
    if (v === undefined) {
      v = JSON.stringify(isCollection(node) ? node.toJSON() : isScalar(node) ? node.value : node)
      values.set(node, v ?? '')
    }
    return v ?? ''
  }
  const same = new Set<unknown>()
  for (const [node, alias] of shared.copies) {
    if (share && value(node) === value(shared.sources.get(alias))) same.add(node)
  }
  /** What each merging mapping has beside, or other than, what it merges in. */
  const own = new Map<YAMLMap, Pair[]>()
  for (const [map, m] of shared.merges) {
    const from = merged(m.pair.value, shared)
    if (!share || !from.every(isMap)) continue
    const theirs = new Map<string, string>()
    for (const p of from.flatMap((one) => one.items)) {
      const key = keyText(p.key)
      if (!theirs.has(key)) theirs.set(key, value(p.value))
    }
    const keys = new Set(map.items.map((p) => keyText(p.key)))
    // Merging would bring a removed key back.
    if ([...theirs.keys()].some((key) => !keys.has(key))) continue
    own.set(
      map,
      map.items.filter((p) => !m.given.has(p) || theirs.get(keyText(p.key)) !== value(p.value)),
    )
  }

  // Aliases only stand for a node before them, which an edit may have moved or removed.
  const anchors = new Map<string, unknown>()
  const reaches = (node: unknown): boolean => {
    if (isAlias(node)) return anchors.get(node.source) === shared.sources.get(node)
    return !isSeq(node) || node.items.every(reaches)
  }
  const fold = (node: unknown): unknown => {
    const alias = shared.copies.get(node)
    if (alias && same.has(node) && reaches(alias)) {
      dress(alias, node as YNode)
      return alias
    }
    if (isNode(node))
      inside(node, anchors, () => {
        if (isMap(node)) foldEntries(node)
        else if (isSeq(node)) node.items = node.items.map(fold)
      })
    return node
  }
  const foldEntries = (map: YAMLMap) => {
    const each = (pairs: Pair[]) => {
      for (const p of pairs) {
        p.key = fold(p.key)
        p.value = fold(p.value)
      }
    }
    const m = shared.merges.get(map)
    if (!m) return each(map.items)
    const first = map.items.findIndex((p) => m.given.has(p))
    const at = first < 0 ? m.at : first
    // What stands before a merge key may take the name it uses over.
    each(map.items.slice(0, at))
    const rest = own.get(map)
    if (rest && reaches(m.pair.value)) {
      const head = headOf(m.pair)
      if (head) addAbove(head, takeComments(map.items.filter((p) => !rest.includes(p))))
      map.items = rest
      map.items.splice(at, 0, m.pair)
    } else {
      handOn(map, m)
    }
    each(map.items.slice(at))
  }
  doc.contents = fold(doc.contents) as typeof doc.contents
}
