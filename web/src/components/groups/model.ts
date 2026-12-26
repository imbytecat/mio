import { isMap, isSeq, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { BUILTINS, edit, keyedItems, namedItems, seqOf, type Named } from '@/lib/config'
import { misfit, renameOutbound, replaceOutbound } from '@/lib/refs'
import type { GroupMembers, Inspection, Node, Setting } from '@/lib/types'
import { copyOf, type Shared } from '@/lib/yaml/anchors'
import { takeFrom } from '@/lib/yaml/comments'
import type { Doc } from '@/lib/yaml/doc'
import { bool, keyOf, move, num, put, setValue, str, strList } from '@/lib/yaml/values'
import { change } from '@/store/editor'

export const GROUP_TYPES = ['select', 'url-test', 'fallback', 'load-balance'] as const
export type GroupType = (typeof GROUP_TYPES)[number]

export const TYPE_INFO: Record<GroupType, { label: string; hint: string }> = {
  select: { label: '手动选择', hint: '在客户端手动选择成员。' },
  'url-test': { label: '自动测速', hint: '定期测速，自动选择延迟最低的成员。' },
  fallback: { label: '故障转移', hint: '按优先级选择首个可用成员。' },
  'load-balance': { label: '负载均衡', hint: '在可用成员之间分配连接。' },
}

export function isGroupType(t: string): t is GroupType {
  return (GROUP_TYPES as readonly string[]).includes(t)
}

export const STRATEGIES = [
  { value: 'consistent-hashing', label: '一致性哈希', hint: '按目标地址固定分配成员（默认）' },
  { value: 'round-robin', label: '轮询', hint: '按顺序轮流分配连接' },
  {
    value: 'sticky-sessions',
    label: '会话保持',
    hint: '同一设备访问同一目标时固定使用同一成员',
  },
]

/** Mihomo's own choice. */
const USUAL_STRATEGY = 'consistent-hashing'

/** How a group that balances load picks a member. The server reads it in any case. */
export const strategyOf = ({ strategy }: Pick<GroupView, 'strategy'>): string =>
  STRATEGIES.find((s) => s.value === strategy.toLowerCase())?.value ?? (strategy || USUAL_STRATEGY)

/** Whether a setting of a client is for groups like this one. */
export const hasSetting = (
  group: Pick<GroupView, 'type' | 'strategy'>,
  { groups }: Pick<Setting, 'groups'>,
): boolean =>
  groups.length === 0 ||
  groups.includes(group.type) ||
  (group.type === 'load-balance' && groups.includes(strategyOf(group)))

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
  /** Not shown by the panels of Mihomo. */
  hidden: boolean
  node: YAMLMap
}

export function readGroup(g: Named): GroupView {
  const n = g.node
  const numeral = (key: string) => String(num(n.get(key, true)) ?? str(n.get(key)))
  const mihomo = n.get('mihomo', true)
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
    hidden: isMap(mihomo) && bool(mihomo.get('hidden', true)),
    node: n,
  }
}

export function readGroups(doc: Doc): GroupView[] {
  return namedItems(doc, 'proxy-groups').map(readGroup)
}

/** Names nothing else can have. Mihomo has one more outbound than profiles can use. */
const RESERVED = new Set<string>([...BUILTINS, 'PASS-RULE'])

/**
 * Why a name cannot be used for a group, or null. `nodes` are the names
 * devices get the library's nodes under: a group named like one would take
 * its name, and what names it.
 */
export function nameProblem(
  doc: Doc,
  name: string,
  current: string | null,
  nodes: readonly string[] = [],
): string | null {
  const n = name.trim()
  if (!n) return '请填写名称'
  if (n === current) return null
  if (n.includes(',')) return '名称不能包含英文逗号'
  if (RESERVED.has(n.toUpperCase())) return `「${n}」为内置出口保留名称`
  if (namedItems(doc, 'proxy-groups').some((g) => g.name === n)) return '已有同名的策略组'
  if (namedItems(doc, 'proxies').some((p) => p.name === n) || nodes.includes(n))
    return '已有同名的节点'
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
export function renameGroup(doc: Doc, group: GroupRef, to: string) {
  const found = findGroup(doc, group)
  if (!found) return
  if (isSole(doc, group.name)) renameOutbound(doc, group.name, to)
  else setValue(doc, found.node, 'name', to)
}

/** Deletes a group: others drop it from their members, and `instead` takes its place elsewhere. */
export function deleteGroup(doc: Doc, group: GroupRef, instead: string) {
  const found = findGroup(doc, group)
  if (!found) return
  if (isSole(doc, group.name)) replaceOutbound(doc, group.name, instead)
  const { items } = seqOf(doc, 'proxy-groups')!
  items.splice(items.indexOf(found.node), 1)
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
      .map((p) => p.name),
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
 * The providers whose nodes a group waits for: those being downloaded, and
 * those that stay unseen here. Names missing from proxy-providers are left
 * out: they are errors, reported as such elsewhere.
 */
export function waitingFor(
  doc: Doc,
  pending: string[] = [],
  states: Inspection['providers'] = {},
): { downloading?: string[]; unseen?: string[] } {
  const there = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.name))
  return Object.groupBy(
    pending.filter((name) => there.has(name)),
    (name) => ((states[name]?.status ?? 'pending') === 'pending' ? 'downloading' : 'unseen'),
  )
}

/** Every name an outbound or provider already uses. */
export function takenNames(doc: Doc): string[] {
  return [
    ...BUILTINS,
    ...namedItems(doc, 'proxy-groups').map((g) => g.name),
    ...namedItems(doc, 'proxies').map((p) => p.name),
    ...keyedItems(doc, 'proxy-providers').map((p) => p.name),
  ]
}

/** What a member name refers to; `unknown` is what may be a node of a source that was not read. */
export type MemberKind = 'group' | 'proxy' | 'builtin' | 'provider' | 'self' | 'unknown' | 'missing'

/**
 * What member names refer to; `nodes` are the names devices get the library's
 * nodes under, of which there may be others while it is unsure.
 */
export function memberKinds(
  doc: Doc,
  nodes: Iterable<string> = [],
  unsure = false,
): (name: string, self: string) => MemberKind {
  const groups = new Set(namedItems(doc, 'proxy-groups').map((g) => g.name))
  const proxies = new Set([...namedItems(doc, 'proxies').map((p) => p.name), ...nodes])
  const providers = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.name))
  const builtins = new Set<string>(BUILTINS)
  return (name, self) => {
    if (name === self) return 'self'
    if (groups.has(name)) return 'group'
    if (builtins.has(name)) return 'builtin'
    if (proxies.has(name)) return 'proxy'
    if (providers.has(name)) return 'provider'
    return unsure ? 'unknown' : 'missing'
  }
}
