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

// Entries share settings through anchors (&a, *a) and merge keys (<<). The
// panel reads and edits a document with all of them written out, as the
// server compiles it, so nothing else has to look through them. After an
// edit, what still says what its anchor says points at it again; what the
// edit made differ stays written out as the entry's own.

interface Merge {
  /** The << pair, and where in the mapping it was. */
  pair: Pair
  at: number
  /** The mappings merged in, those that win first. */
  from: YAMLMap[]
  /** The pairs written out from them. */
  given: Set<Pair>
}

/** What was written out of a document. */
export interface Shared {
  /** The copies aliases were replaced with. */
  copies: Map<unknown, Alias>
  merges: Map<YAMLMap, Merge>
  /** The node each alias stands for. */
  sources: Map<Alias, YNode>
  /** Aliases left as they are: no anchor before them, or no room to write them out. */
  broken: { alias: Alias; reason: string }[]
}

/** How many nodes aliases may add to a document, against alias bombs, as on the server. */
const ROOM = 1 << 18

const keyText = (key: unknown) => String(isScalar(key) ? key.value : key)

const isMerge = (pair: Pair) => isScalar(pair.key) && pair.key.value === '<<'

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

/** Moves the comments and the place in the text from one node to another. */
function dress(to: YNode, from: YNode) {
  to.commentBefore = from.commentBefore ?? null
  to.comment = from.comment ?? null
  to.spaceBefore = from.spaceBefore ?? false
  to.range = from.range ?? null
}

/** Writes every alias and merge key of a document out. */
export function writeOut(doc: Document): Shared {
  const shared: Shared = { copies: new Map(), merges: new Map(), sources: new Map(), broken: [] }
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
    const plain = { anchor: undefined, commentBefore: null, comment: null, spaceBefore: false }
    Object.assign(out, node, plain)
    if (isCollection(node)) Object.assign(out, { items: node.items.map(copy) })
    return out as T
  }

  /** The mappings a merge key names, or null when it names anything else. */
  const merged = (value: unknown): YAMLMap[] | null => {
    if (isSeq(value)) {
      if (value.anchor) anchors.set(value.anchor, value)
      const all = value.items.map(merged)
      return all.every((m) => m !== null) ? all.flat() : null
    }
    const node = isAlias(value) ? source(value) : write(value)
    return isMap(node) ? [node] : null
  }

  const inherit = (map: YAMLMap) => {
    const at = map.items.findIndex(isMerge)
    if (at < 0) return
    const pair = map.items[at]!
    const from = merged(pair.value)
    if (!from) return
    // A mapping's own keys win over merged ones, and earlier merges over later ones.
    const keys = new Set(map.items.map((p) => keyText(p.key)))
    const given: Pair[] = []
    for (const p of from.flatMap((m) => m.items)) {
      const key = keyText(p.key)
      if (keys.has(key)) continue
      keys.add(key)
      given.push(copy(p))
    }
    map.items.splice(at, 1, ...given)
    shared.merges.set(map, { pair, at, from, given: new Set(given) })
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
    if (isMap(node)) {
      for (const p of node.items) {
        p.key = write(p.key)
        if (!isMerge(p)) p.value = write(p.value)
      }
      inherit(node)
    } else if (isSeq(node)) {
      node.items = node.items.map(write)
    }
    // Only now: a node cannot be part of itself.
    const anchor = anchorOf(node)
    if (anchor) anchors.set(anchor, node as YNode)
    return node
  }

  doc.contents = write(doc.contents) as typeof doc.contents
  return shared
}

/** The anchored nodes a node is a copy of or merges in, and those they do in turn. */
export function sourcesOf(shared: Shared, node: unknown, out = new Set<YNode>()): Set<YNode> {
  const alias = shared.copies.get(node)
  const from = alias
    ? [shared.sources.get(alias)!]
    : (shared.merges.get(node as YAMLMap)?.from ?? [])
  for (const source of from) {
    if (out.has(source)) continue
    out.add(source)
    sourcesOf(shared, source, out)
  }
  return out
}

/** Points what an edit left as its anchor says back at it. */
export function foldBack(doc: Document, shared: Shared) {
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
    if (value(node) === value(shared.sources.get(alias))) same.add(node)
  }
  /** What each merging mapping has beside, or other than, what it merges in. */
  const own = new Map<YAMLMap, Pair[]>()
  for (const [map, m] of shared.merges) {
    const theirs = new Map<string, string>()
    for (const p of m.from.flatMap((from) => from.items)) {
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
    if (isMap(node)) {
      const rest = own.get(node)
      const m = shared.merges.get(node)
      if (rest && m && reaches(m.pair.value)) {
        const first = node.items.findIndex((p) => m.given.has(p))
        const before = first < 0 ? m.at : first
        node.items = rest
        node.items.splice(before, 0, m.pair)
      }
      for (const p of node.items) {
        p.key = fold(p.key)
        p.value = fold(p.value)
      }
    } else if (isSeq(node)) {
      node.items = node.items.map(fold)
    }
    const anchor = anchorOf(node)
    if (anchor) anchors.set(anchor, node)
    return node
  }
  doc.contents = fold(doc.contents) as typeof doc.contents
}
