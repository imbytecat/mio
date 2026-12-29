import { isSeq, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { switchIn } from '@/components/switched'
import { BUILTINS, isOff, keyedItems, namedItems, seqOf, setOff, type Named } from '@/lib/config'
import { misfit, renameOutbound, replaceOutbound } from '@/lib/refs'
import type { GroupMembers, Inspection, Node } from '@/lib/types'
import { copyOf, type Shared } from '@/lib/yaml/anchors'
import { takeFrom } from '@/lib/yaml/comments'
import { edit } from '@/lib/yaml/doc'
import type { Doc } from '@/lib/yaml/doc'
import { bool, keyOf, move, num, put, setValue, str, strList } from '@/lib/yaml/values'
import { change, type Outbounds } from '@/store/editor'

export const GROUP_TYPES = ['select', 'url-test', 'fallback', 'load-balance'] as const
export type GroupType = (typeof GROUP_TYPES)[number]

/** How each picks one of its members. */
export const TYPE_HINT: Record<GroupType, string> = {
  select: '在客户端手动选择成员',
  'url-test': '自动选择延迟最低的成员',
  fallback: '按顺序使用首个可用成员',
  'load-balance': '将连接分配给可用成员',
}

export function isGroupType(t: string): t is GroupType {
  return (GROUP_TYPES as readonly string[]).includes(t)
}

export const STRATEGIES = [
  { value: 'consistent-hashing', hint: '同一目标固定使用同一成员' },
  { value: 'round-robin', hint: '轮流使用各成员' },
  { value: 'sticky-sessions', hint: '同一设备访问同一目标时固定使用同一成员' },
]

/** Mihomo's own choice. */
export const USUAL_STRATEGY = 'consistent-hashing'

/** How a group that balances load picks a member. The server reads it in any case. */
export const strategyOf = ({ strategy }: Pick<GroupView, 'strategy'>): string =>
  STRATEGIES.find((s) => s.value === strategy.toLowerCase())?.value ?? (strategy || USUAL_STRATEGY)

export interface GroupView {
  index: number
  name: string
  type: string
  /** The members listed by name. */
  proxies: string[]
  /** The sources it draws nodes from. */
  use: string[]
  /** Draws from every source. */
  all: boolean
  /** Which of the nodes it draws it keeps. */
  filter: string
  excludeFilter: string
  excludeType: string
  /** What stands in for members while there are none. */
  emptyFallback: string
  /** The member used until another one is chosen; '' for the first. */
  defaultSelected: string
  url: string
  /** Numbers as text, which a mistake is too. */
  interval: string
  tolerance: string
  strategy: string
  /** Not shown by clients. */
  hidden: boolean
  /** Switched off: devices do not get it. */
  off: boolean
  node: YAMLMap
}

export function readGroup(g: Named): GroupView {
  const n = g.node
  const numeral = (key: string) => String(num(n.get(key, true)) ?? str(n.get(key)))
  return {
    index: g.index,
    name: g.name,
    type: str(n.get('type')),
    proxies: strList(n.get('proxies', true)),
    use: strList(n.get('use', true)),
    all: bool(n.get('include-all')) || bool(n.get('include-all-providers')),
    filter: str(n.get('filter')),
    excludeFilter: str(n.get('exclude-filter')),
    excludeType: str(n.get('exclude-type')),
    emptyFallback: str(n.get('empty-fallback')),
    defaultSelected: str(n.get('default-selected')),
    url: str(n.get('url')),
    interval: numeral('interval'),
    tolerance: numeral('tolerance'),
    strategy: str(n.get('strategy')),
    hidden: bool(n.get('hidden')),
    off: isOff(n),
    node: n,
  }
}

export function readGroups(doc: Doc): GroupView[] {
  return namedItems(doc, 'proxy-groups').map(readGroup)
}

/** Names nothing else can have. */
const RESERVED = new Set<string>(BUILTINS)

/**
 * Why a name cannot be used for a group, or null. One that is named like a node of the library
 * would take its name, and what names it, also from one that is switched off and may come back.
 */
export function nameProblem(
  doc: Doc,
  name: string,
  current: string | null,
  nodes: Pick<Outbounds, 'proxies' | 'off'>,
): string | null {
  const n = name.trim()
  if (!n) return '请填写名称'
  if (n === current) return null
  if (n.includes(',')) return '名称不能包含英文逗号'
  if (RESERVED.has(n.toUpperCase())) return `“${n}”是内置策略的名称`
  if (namedItems(doc, 'proxy-groups').some((g) => g.name === n)) return '已有同名的策略组'
  if (nodes.proxies.includes(n) || nodes.off.has(n)) return '已有同名的节点'
  return current === null ? null : misfit(doc, current, n)
}

// ---------------------------------------------------------------------------
// Editing

type GroupRef = Pick<GroupView, 'index' | 'name'>

/** The group at its index, or the first one with its name when the list moved. */
function findGroup(doc: Doc, { index, name }: GroupRef): Named | null {
  const items = namedItems(doc, 'proxy-groups')
  return (
    items.find((g) => g.index === index && g.name === name) ??
    items.find((g) => g.name === name) ??
    null
  )
}

/**
 * Whether a name can only mean one outbound. While two have it, what names
 * them is left to the one that keeps it.
 */
export const isSole = (doc: Doc, name: string): boolean =>
  name !== '' &&
  [...namedItems(doc, 'proxies'), ...namedItems(doc, 'proxy-groups')].filter((o) => o.name === name)
    .length === 1

/** Edits one group as one undo step. */
export const editGroup = (
  group: GroupRef,
  label: string,
  fn: (doc: Doc, node: YAMLMap) => void,
): boolean =>
  change(label, (doc) => {
    const found = findGroup(doc, group)
    if (found) fn(doc, found.node)
  })

/** Switches a group off in the config, or on again. */
export const switchGroup = (group: GroupRef, off: boolean) =>
  switchIn(`策略组“${group.name}”`, off, [group.name], (doc) => {
    const found = findGroup(doc, group)
    if (found) setOff(found.node, off)
  })

/** Filters by the keys that hold them. */
export type Filters = Partial<Record<'filter' | 'exclude-filter', string>>

/** The draft with other filters in a group, or null when it cannot be edited. */
export const withFilters = (text: string, group: GroupRef, filters: Filters): string | null =>
  edit(text, (doc) => {
    const node = findGroup(doc, group)?.node
    if (node) for (const [key, filter] of Object.entries(filters)) setValue(doc, node, key, filter)
  })

/** The lists of a group that name what it takes its members from. */
type ListKey = 'proxies' | 'use'

/** Where new keys go: near the top, as people write them. */
const KEY_ORDER = ['name', 'type', 'proxies', 'use', 'include-all']

/** Moves a key that was just added behind those that people write before it. */
function settle(node: YAMLMap, key: string) {
  const before = KEY_ORDER.slice(0, KEY_ORDER.indexOf(key))
  const from = node.items.findIndex((p) => keyOf(p.key) === key)
  const to = node.items.findLastIndex((p) => before.includes(keyOf(p.key))) + 1
  if (to < from) move(node.items, from, to)
}

/** Makes a list of names, in the style of the other one or of the group. */
function setList(doc: Doc, node: YAMLMap, key: ListKey, names: string[]): YAMLSeq {
  const other = node.get(key === 'use' ? 'proxies' : 'use', true)
  const { flow } = isSeq(other) ? other : node
  const list = doc.createNode(names, { flow: Boolean(flow) }) as YAMLSeq
  const added = !node.has(key)
  put(node, key, list)
  if (added) settle(node, key)
  return list
}

/** The list under key, to edit. One name becomes a list, as which it counts. */
export function listAt(doc: Doc, node: YAMLMap, key: ListKey): YAMLSeq | null {
  const v = node.get(key, true)
  if (isSeq(v)) return v
  const names = strList(v)
  return names.length > 0 ? setList(doc, node, key, names) : null
}

/** Appends a name to a list, which may not be there yet. */
export function addToList(doc: Doc, node: YAMLMap, key: ListKey, name: string) {
  const list = listAt(doc, node, key)
  if (list) list.items.push(new Scalar(name))
  else setList(doc, node, key, [name])
}

/** Removes the entry at position i, and with the last one the key, unless others are commented out. */
export function removeFromList(doc: Doc, node: YAMLMap, key: ListKey, i: number) {
  const list = listAt(doc, node, key)
  if (!list) return
  if (takeFrom(list, (_, at) => at === i)) node.delete(key)
}

/** The sources of a config, in the order groups draw from them unless they have one of their own. */
export const sourcesOf = (doc: Doc): string[] =>
  keyedItems(doc, 'proxy-providers').map((p) => p.key)

/** Whether a group has its sources in the order of the config; those that are gone do not count. */
export const inUsualOrder = (use: string[], sources: string[]): boolean =>
  use
    .map((key) => sources.indexOf(key))
    .filter((at) => at >= 0)
    .every((at, i, places) => i === 0 || places[i - 1]! <= at)

/** Puts the sources a group lists in the order of the config, behind them those that are gone. */
export function putInUsualOrder(list: YAMLSeq, sources: string[]) {
  const place = new Map(sources.map((key, at) => [key, at]))
  const placeOf = (item: unknown) => place.get(str(item)) ?? sources.length
  list.items.sort((a, b) => placeOf(a) - placeOf(b))
}

/** Has a group draw from one more source, which goes to its place unless they have an order of their own. */
export function drawFrom(doc: Doc, node: YAMLMap, key: string) {
  const sources = sourcesOf(doc)
  const usual = inUsualOrder(strList(node.get('use', true)), sources)
  addToList(doc, node, 'use', key)
  const list = listAt(doc, node, 'use')
  if (usual && list) putInUsualOrder(list, sources)
}

/** Which sources a group draws nodes from: none, every one, or those it lists. */
export type Draw = 'none' | 'all' | 'some'

export const drawOf = ({ all, use }: GroupView): Draw =>
  all ? 'all' : use.length > 0 ? 'some' : 'none'

/** Has a group draw nodes from every source, or from those named. */
export function setSources(doc: Doc, node: YAMLMap, from: 'all' | string[]) {
  // Mihomo has it in halves too.
  for (const key of ['include-all', 'include-all-proxies', 'include-all-providers', 'use'])
    node.delete(key)
  if (from === 'all') {
    node.set('include-all', true)
    settle(node, 'include-all')
  } else if (from.length > 0) setList(doc, node, 'use', from)
}

/** Renames a group, and what names it. */
export function renameGroup(doc: Doc, shared: Shared, group: GroupRef, to: string) {
  const found = findGroup(doc, group)
  if (!found) return
  if (isSole(doc, group.name)) renameOutbound(doc, shared, group.name, to)
  else setValue(doc, found.node, 'name', to)
}

/**
 * Deletes a group: others drop it from their members, and `instead` takes its
 * place elsewhere. Returns whether it was there.
 */
export function deleteGroup(doc: Doc, shared: Shared, group: GroupRef, instead: string): boolean {
  const found = findGroup(doc, group)
  if (!found) return false
  if (isSole(doc, group.name)) replaceOutbound(doc, shared, group.name, instead)
  const { items } = seqOf(doc, 'proxy-groups')!
  items.splice(items.indexOf(found.node), 1)
  return true
}

/** Puts a copy of a group behind it, with its comments and formatting. */
export function duplicateGroup(doc: Doc, shared: Shared, group: GroupRef, name: string) {
  const found = findGroup(doc, group)
  if (!found) return
  const copy = copyOf(found.node, shared)
  setValue(doc, copy, 'name', name)
  copy.commentBefore = null
  seqOf(doc, 'proxy-groups')!.items.splice(found.index + 1, 0, copy)
}

/**
 * The nodes that connect through an outbound because the library says so, by
 * source. The library is not this config's to change: they keep to the name
 * when the outbound goes or gets another one.
 */
export function dialingThrough(
  doc: Doc,
  nodes: readonly Node[],
  name: string,
): Map<string, string[]> {
  // A config that has a source connect through something says so itself.
  const said = new Set(
    keyedItems(doc, 'proxy-providers')
      .filter((p) => str(p.node.get('dialer-proxy')))
      .map((p) => p.key),
  )
  const out = new Map<string, string[]>()
  for (const node of nodes) {
    if (!name || node.dialer !== name || said.has(node.provider)) continue
    out.set(node.provider, [...(out.get(node.provider) ?? []), node.name])
  }
  return out
}

/** How many members a group has, not counting what stands in for none. */
export const memberCount = ({ members, fallback }: GroupMembers): number =>
  fallback ? 0 : members.length

/**
 * The providers whose nodes a group waits for, by key: those being downloaded,
 * and those that stay unseen here. What is missing from proxy-providers is left
 * out: that is an error, reported as such elsewhere.
 */
export function waitingFor(
  doc: Doc,
  pending: string[] = [],
  states: Inspection['providers'] = {},
): { downloading?: string[]; unseen?: string[] } {
  const there = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.key))
  return Object.groupBy(
    pending.filter((key) => there.has(key)),
    (key) => ((states[key]?.status ?? 'pending') === 'pending' ? 'downloading' : 'unseen'),
  )
}

/** Every name an outbound or provider already uses. */
export function takenNames(doc: Doc): string[] {
  return [
    ...BUILTINS,
    ...namedItems(doc, 'proxy-groups').map((g) => g.name),
    ...namedItems(doc, 'proxies').map((p) => p.name),
    ...keyedItems(doc, 'proxy-providers').map((p) => p.key),
  ]
}

/**
 * What a member name refers to: `off` is what devices do not get, `unknown` what may be a node of a
 * source that was not read.
 */
export type MemberKind =
  | 'group'
  | 'proxy'
  | 'builtin'
  | 'provider'
  | 'self'
  | 'off'
  | 'unknown'
  | 'missing'

/** What member names refer to. */
export function memberKinds(
  doc: Doc,
  { groups, proxies, off, unsure }: Outbounds,
): (name: string, self: string) => MemberKind {
  const there = new Map<string, MemberKind>([
    ...keyedItems(doc, 'proxy-providers').map((p) => [p.key, 'provider'] as const),
    ...[...off.keys()].map((name) => [name, 'off'] as const),
    ...proxies.map((name) => [name, 'proxy'] as const),
    ...BUILTINS.map((name) => [name, 'builtin'] as const),
    ...groups.map((name) => [name, 'group'] as const),
  ])
  return (name, self) =>
    name === self ? 'self' : (there.get(name) ?? (unsure ? 'unknown' : 'missing'))
}
