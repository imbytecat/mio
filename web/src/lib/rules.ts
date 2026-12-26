import {
  isMap,
  isNode,
  isScalar,
  isSeq,
  Pair,
  Scalar,
  YAMLMap,
  YAMLSeq,
  type Node as YNode,
} from 'yaml'

import { addAbove, addBelow, addNear, below, passOn, takeComments } from './yaml/comments'
import { bool, put, setScalar, str } from './yaml/values'

// Mirrors Mihomo's rules/common.ParseRulePayload.
const WHOLE_PAYLOAD = new Set([
  'NOT',
  'OR',
  'AND',
  'SUB-RULE',
  'DOMAIN-REGEX',
  'PROCESS-NAME-REGEX',
  'PROCESS-PATH-REGEX',
])

export interface RuleParts {
  type: string
  payload: string
  outbound: string
  params: string[]
}

export function splitRule(raw: string): RuleParts {
  const items = raw.split(',').map((s) => s.trim())
  const type = (items[0] ?? '').toUpperCase()
  const parts: RuleParts = { type, payload: '', outbound: '', params: [] }
  if (items.length < 2) return parts
  if (type === 'MATCH') {
    parts.outbound = items[1]!
  } else if (WHOLE_PAYLOAD.has(type)) {
    if (items.length > 2) parts.outbound = items[items.length - 1]!
    parts.payload = items.slice(1, items.length > 2 ? -1 : undefined).join(',')
  } else {
    parts.payload = items[1]!
    if (items.length > 2) parts.outbound = items[2]!
    parts.params = items.slice(3)
  }
  return parts
}

export function joinRule(p: RuleParts): string {
  if (p.type === 'MATCH') return `MATCH,${p.outbound}`
  return [p.type, p.payload, p.outbound, ...p.params].join(',')
}

/** A rule that sends what it matches to another outbound. */
export function rerouted(raw: string, outbound: string): string {
  return joinRule({ ...splitRule(raw), outbound })
}

export type RuleCategory =
  | 'domain'
  | 'ip'
  | 'geo'
  | 'set'
  | 'logic'
  | 'port'
  | 'process'
  | 'source'
  | 'match'

export interface RuleType {
  type: string
  label: string
  category: RuleCategory
}

// Every type a rule can have, as on the server.
const RULE_TYPES: RuleType[] = [
  { type: 'RULE-SET', label: '规则集', category: 'set' },
  { type: 'GEOSITE', label: '域名分类', category: 'geo' },
  { type: 'GEOIP', label: 'IP 归属地', category: 'geo' },
  { type: 'MATCH', label: '默认规则', category: 'match' },
  { type: 'DOMAIN-SUFFIX', label: '域名后缀', category: 'domain' },
  { type: 'DOMAIN', label: '完整域名', category: 'domain' },
  { type: 'DOMAIN-KEYWORD', label: '域名关键字', category: 'domain' },
  { type: 'DOMAIN-WILDCARD', label: '域名通配', category: 'domain' },
  { type: 'DOMAIN-REGEX', label: '域名正则', category: 'domain' },
  { type: 'IP-CIDR', label: 'IP 段', category: 'ip' },
  { type: 'IP-CIDR6', label: 'IPv6 段', category: 'ip' },
  { type: 'IP-SUFFIX', label: 'IP 后缀', category: 'ip' },
  { type: 'IP-ASN', label: 'IP 所属 ASN', category: 'ip' },
  { type: 'DST-PORT', label: '目标端口', category: 'port' },
  { type: 'NETWORK', label: '网络协议', category: 'port' },
  { type: 'PROCESS-NAME', label: '进程名', category: 'process' },
  { type: 'PROCESS-PATH', label: '进程路径', category: 'process' },
  { type: 'PROCESS-NAME-WILDCARD', label: '进程名通配', category: 'process' },
  { type: 'PROCESS-NAME-REGEX', label: '进程名正则', category: 'process' },
  { type: 'PROCESS-PATH-WILDCARD', label: '进程路径通配', category: 'process' },
  { type: 'PROCESS-PATH-REGEX', label: '进程路径正则', category: 'process' },
  { type: 'UID', label: '用户 ID', category: 'process' },
  { type: 'SRC-IP-CIDR', label: '来源 IP 段', category: 'source' },
  { type: 'SRC-IP-SUFFIX', label: '来源 IP 后缀', category: 'source' },
  { type: 'SRC-IP-ASN', label: '来源 ASN', category: 'source' },
  { type: 'SRC-GEOIP', label: '来源归属地', category: 'source' },
  { type: 'SRC-PORT', label: '来源端口', category: 'source' },
  { type: 'IN-PORT', label: '入站端口', category: 'source' },
  { type: 'IN-TYPE', label: '入站类型', category: 'source' },
  { type: 'IN-USER', label: '入站用户', category: 'source' },
  { type: 'IN-NAME', label: '入站名称', category: 'source' },
  { type: 'REMATCH-NAME', label: '重匹配名称', category: 'source' },
  { type: 'DSCP', label: 'DSCP 标记', category: 'source' },
  { type: 'AND', label: '同时满足', category: 'logic' },
  { type: 'OR', label: '满足其一', category: 'logic' },
  { type: 'NOT', label: '不满足', category: 'logic' },
  { type: 'SUB-RULE', label: '子规则', category: 'logic' },
]

const TYPE_INDEX = new Map(RULE_TYPES.map((t) => [t.type, t]))

export function ruleType(type: string): RuleType | undefined {
  return TYPE_INDEX.get(type.toUpperCase())
}

/** The hue of each kind of rule, as a `tone-*` class (see styles.css). */
export const CATEGORY_TONE: Record<RuleCategory, string> = {
  domain: 'tone-blue',
  geo: 'tone-violet',
  set: 'tone-indigo',
  ip: 'tone-green',
  port: 'tone-amber',
  process: 'tone-orange',
  source: 'tone-pink',
  logic: 'tone-red',
  match: 'tone-gray',
}

// ---------------------------------------------------------------------------
// The `rules` list as the panel edits it: rules, and groups of them. Both can
// have a note and be turned off, which is part of the config:
//
//   rules:
//     - DOMAIN,example.com,Proxy
//     - name: 国内
//       rules:
//         - GEOSITE,cn,DIRECT
//         - rule: GEOIP,CN,DIRECT
//           note: 暂时不用
//           disabled: true
//     - MATCH,Proxy
//
// Comments are the user's own. They mean nothing here and stay with what they
// were written above or behind.

export type Path = (string | number)[]

interface Entry {
  /** Follows from the content, so React and dragging keep track of it across edits. */
  id: string
  /** Where it is in the config, as problems name it. */
  path: Path
  note: string
  disabled: boolean
}

export interface RuleItem extends Entry {
  kind: 'rule'
  raw: string
  /** Its number among all rules, those of groups and those turned off included. */
  index: number
  /** What it was read from; null for a new one. */
  node: YNode | null
}

export interface RuleGroup extends Entry {
  kind: 'group'
  name: string
  rules: RuleItem[]
  node: YAMLMap | null
}

export type RuleEntry = RuleItem | RuleGroup

const fresh = { id: '', path: [], note: '', disabled: false, node: null }

export const newRuleItem = (raw: string): RuleItem => ({ ...fresh, kind: 'rule', raw, index: -1 })

export const newRuleGroup = (name: string, note = '', rules: RuleItem[] = []): RuleGroup => ({
  ...fresh,
  kind: 'group',
  name,
  note,
  rules,
})

const isGroup = (item: unknown): item is YAMLMap =>
  isMap(item) && !item.has('rule') && (item.has('name') || item.has('rules'))

const rulesOf = (group: YAMLMap): unknown[] => {
  const list = group.get('rules', true)
  return isSeq(list) ? list.items : []
}

/** The node with the text of a rule, which may have more to say about it. */
const textNode = (item: unknown) => (isMap(item) ? item.get('rule', true) : item)

/** The text nodes of every rule in a list, those in groups included. */
export function ruleTexts(items: readonly unknown[]): unknown[] {
  return items.flatMap((item) => (isGroup(item) ? rulesOf(item) : [item])).map(textNode)
}

function readRule(item: unknown): RuleItem {
  const said = isMap(item) ? item : null
  return {
    ...newRuleItem(str(textNode(item))),
    note: str(said?.get('note')),
    disabled: bool(said?.get('disabled')),
    node: isNode(item) ? item : null,
  }
}

/**
 * Reads the list, or one at another place. Whatever is no group counts as a rule, as it does on
 * the server.
 */
export function readRules(seq: YAMLSeq | null, at: Path = ['rules']): RuleEntry[] {
  const entries = (seq?.items ?? []).map((item): RuleEntry => {
    if (!isGroup(item)) return readRule(item)
    return {
      ...newRuleGroup(str(item.get('name')), str(item.get('note')), rulesOf(item).map(readRule)),
      disabled: bool(item.get('disabled')),
      node: item,
    }
  })
  settle(entries, at)
  return entries
}

/** Works out ids, numbers and places, which edits change. */
export function settle(entries: RuleEntry[], at: Path = ['rules']) {
  const seen = new Map<string, number>()
  const name = (key: string) => {
    const n = (seen.get(key) ?? 0) + 1
    seen.set(key, n)
    return n === 1 ? key : `${key}#${n}`
  }
  let index = 0
  const rule = (r: RuleItem, path: Path) => {
    Object.assign(r, { id: name(`r:${r.raw}`), index: index++, path })
  }
  entries.forEach((entry, i) => {
    const path = [...at, i]
    if (entry.kind === 'rule') return rule(entry, path)
    Object.assign(entry, { id: name(`g:${entry.name}`), path })
    entry.rules.forEach((r, j) => rule(r, [...path, 'rules', j]))
  })
}

/** Every rule in the order they apply. */
export const allRules = (entries: RuleEntry[]): RuleItem[] =>
  entries.flatMap((e) => (e.kind === 'group' ? e.rules : [e]))

/** The rules that count: neither turned off themselves nor with their group. */
export const activeRules = (entries: RuleEntry[]): RuleItem[] =>
  allRules(entries.filter((e) => !e.disabled)).filter((r) => !r.disabled)

export const groupsOf = (entries: RuleEntry[]): RuleGroup[] =>
  entries.filter((e) => e.kind === 'group')

export const isMatch = (rule: RuleItem) => splitRule(rule.raw).type === 'MATCH'

/** Outbounds that are none for a MATCH: with PASS it would leave connections to rules below it. */
export const NOT_FOR_MATCH = ['PASS']

/** The first rule that counts and catches everything. */
export const matchRule = (entries: RuleEntry[]): RuleItem | undefined =>
  activeRules(entries).find(isMatch)

/** The entry with an id, or at a place in the config or in something of it. */
export function findEntry(entries: RuleEntry[], at: string | Path): RuleEntry | undefined {
  if (typeof at === 'string')
    return entries
      .flatMap((e) => (e.kind === 'group' ? [e, ...e.rules] : [e]))
      .find((e) => e.id === at)
  const [section, i, , j] = at
  const entry = section === 'rules' ? entries[Number(i)] : undefined
  return (entry?.kind === 'group' ? entry.rules[Number(j)] : undefined) ?? entry
}

/** The group a rule is in, or null. */
export const groupWith = (entries: RuleEntry[], entry: RuleEntry): RuleGroup | null =>
  groupsOf(entries).find((g) => g.rules.some((r) => r === entry)) ?? null

const listWith = (entries: RuleEntry[], entry: RuleEntry): RuleEntry[] =>
  groupWith(entries, entry)?.rules ?? entries

export function removeEntry(entries: RuleEntry[], entry: RuleEntry) {
  const list = listWith(entries, entry)
  list.splice(list.indexOf(entry), 1)
}

/**
 * Moves an entry, or adds a new one: above or below another entry, in the
 * group that one is in, or into a group as its first or last rule. Groups
 * are not put into groups, but beside them, and stay where they are when it
 * is one of their own rules.
 */
export function moveEntry(
  entries: RuleEntry[],
  entry: RuleEntry,
  where: 'above' | 'below' | 'first' | 'last',
  to: RuleEntry,
) {
  if (entry === to || groupWith(entries, to) === entry) return
  if (listWith(entries, entry).includes(entry)) removeEntry(entries, entry)
  if (entry.kind === 'rule' && to.kind === 'group' && (where === 'first' || where === 'last')) {
    to.rules.splice(where === 'first' ? 0 : to.rules.length, 0, entry)
    return
  }
  const beside = (entry.kind === 'group' && groupWith(entries, to)) || to
  const list = listWith(entries, beside)
  list.splice(list.indexOf(beside) + (where === 'above' || where === 'first' ? 0 : 1), 0, entry)
}

// Writing. What an edit left alone keeps its node, and with it its comments
// and the way it was written.

const FIELDS = ['rule', 'name', 'note', 'disabled', 'rules']

/**
 * Sets a field of a rule or group in its usual place, or removes it for ''
 * and false. What was written about it stays, above all of them.
 */
function setField(map: YAMLMap, key: string, value: string | boolean) {
  const old = map.get(key, true)
  if (value === (typeof value === 'string' ? str(old) : bool(old))) return
  if (!value) {
    const gone = map.items.filter((p) => str(p.key) === key)
    map.items = map.items.filter((p) => !gone.includes(p))
    addNear(map, takeComments(gone))
  } else if (isScalar(old)) {
    setScalar(old, value)
  } else {
    map.delete(key)
    insertField(map, key, new Scalar(value))
  }
}

function insertField(map: YAMLMap, key: string, value: YNode) {
  const before = (p: Pair) => FIELDS.indexOf(str(p.key)) < FIELDS.indexOf(key)
  map.items.splice(map.items.findLastIndex(before) + 1, 0, new Pair(new Scalar(key), value))
}

/** A line, or a mapping when there is more to say. */
function ruleNode(rule: RuleItem): YNode {
  const { node, raw, note, disabled } = rule
  if (node) {
    const was = readRule(node)
    if (was.raw === raw && was.note === note && was.disabled === disabled) return node
  }
  const old = textNode(node)
  const text = isScalar(old) ? old : new Scalar(raw)
  if (str(text) !== raw) setScalar(text, raw)
  const map = isMap(node) ? node : new YAMLMap()
  if (map !== node) passOn(text, map)
  if (map.get('rule', true) !== text) {
    map.delete('rule')
    insertField(map, 'rule', text)
  }
  setField(map, 'note', note)
  setField(map, 'disabled', disabled)
  // Whatever else is there is a mistake, and not for this edit to hide.
  if (map.items.length > 1) return map
  addNear(map, takeComments(map.items, text) + below(map))
  passOn(map, text)
  return text
}

function groupNode(group: RuleGroup): YNode {
  const map = group.node ?? new YAMLMap()
  setField(map, 'name', group.name)
  setField(map, 'note', group.note)
  setField(map, 'disabled', group.disabled)
  const old = map.get('rules', true)
  if (isSeq(old)) {
    fill(old, group.rules, ruleNode)
  } else if (group.rules.length > 0 || !group.node) {
    const list = new YAMLSeq()
    if (map.has('rules')) put(map, 'rules', list)
    else insertField(map, 'rules', list)
    fill(list, group.rules, ruleNode)
  }
  return map
}

/** Leaves the rules of a group without it, turned off if it was. Comments stay where they were. */
export function ungroup(entries: RuleEntry[], group: RuleGroup) {
  const at = entries.indexOf(group)
  const next = entries[at + 1]?.node
  entries.splice(at, 1, ...group.rules)
  if (group.disabled) for (const rule of group.rules) rule.disabled = true

  const { node } = group
  const first = group.rules[0]?.node
  const last = group.rules.at(-1)?.node
  if (!node || !first || !last) return
  const list = node.get('rules', true)
  // Below the rules there may be some that are commented out.
  const rest = (isSeq(list) ? below(list) : '') + below(node)
  if (next) addAbove(next, rest)
  else addBelow(last, rest)
  addNear(node, takeComments(node.items, list))
  addAbove(first, node.commentBefore ?? '')
  node.commentBefore = null
}

/** Rewrites the list from what was read from it, as edited. */
export function writeRules(seq: YAMLSeq, entries: RuleEntry[]) {
  fill(seq, entries, (e) => (e.kind === 'group' ? groupNode(e) : ruleNode(e)))
}

function fill<T>(seq: YAMLSeq, entries: T[], write: (entry: T) => YNode) {
  const items = entries.map(write)
  // What comes into "[]" goes below each other.
  if (seq.items.length === 0 && items.length > 0) seq.flow = false
  seq.items = items
}
