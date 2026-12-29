import { useMemo } from 'react'
import { isMap, isSeq, type Node as YNode } from 'yaml'

import { BUILTINS, ensureSeq, mapOf, seqOf } from '@/lib/config'
import {
  activeRules,
  allRules,
  findEntry,
  groupsOf,
  groupWith,
  isMatch,
  matchRule,
  moveEntry,
  readRules,
  removeEntry,
  settle,
  splitRule,
  ungroup,
  writeRules,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
  type RuleParts,
} from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { keyOf, str } from '@/lib/yaml/values'
import { change, shownText, useDoc, useEditor, useOutboundNames } from '@/store/editor'

import {
  conditionKey,
  conditionOf,
  type Condition,
  type CopiedRules,
  type TypedCondition,
} from './condition'

/** The rules the page shows, as they are now. */
export const rulesNow = (): RuleEntry[] =>
  readRules(seqOf(docOf(shownText(useEditor.getState())), 'rules'))

/** Puts a rule behind all others, with the group it is in. */
function putLast(entries: RuleEntry[], rule: RuleItem) {
  const group = groupWith(entries, rule)
  if (group) group.rules = [...group.rules.filter((r) => r !== rule), rule]
  const last = group ?? rule
  removeEntry(entries, last)
  entries.push(last)
}

/**
 * Edits the rules as one undo step. fn returns the entry to go on with,
 * which is what this returns, as it is after the edit. A MATCH that ended
 * the list still does.
 */
export function editRules(
  label: string,
  fn: (entries: RuleEntry[], doc: Doc) => RuleEntry | null | undefined | void,
): { ok: boolean; entry: RuleEntry | null } {
  const out: { entry: RuleEntry | null } = { entry: null }
  const ok = change(label, (doc) => {
    const seq = ensureSeq(doc, 'rules')
    const entries = readRules(seq)
    const last = activeRules(entries).at(-1)
    out.entry = fn(entries, doc) ?? null
    const active = activeRules(entries)
    if (last && isMatch(last) && active.includes(last) && active.at(-1) !== last)
      putLast(entries, last)
    settle(entries)
    writeRules(seq, entries)
  })
  return { ok, entry: ok ? out.entry : null }
}

/** Said of an entry a dialog was open for, when an edit no longer finds it. */
export const GONE = '已在其他位置修改或删除，请重新打开后编辑'

/**
 * Adds entries at the top of the list, where they match first, or of a group, and returns the first
 * one. A group takes the rules of others without them.
 */
export function insertEntries(
  entries: RuleEntry[],
  added: RuleEntry[],
  group?: string,
): RuleEntry | undefined {
  const into = group === undefined ? undefined : findEntry(entries, group)
  if (into?.kind !== 'group') {
    entries.unshift(...added)
    return entries[0]
  }
  const rules = [...added]
  for (const entry of groupsOf(added)) ungroup(rules, entry)
  into.rules.unshift(...allRules(rules))
  return into.rules[0]
}

/** The outbound that most rules of a group use, '' without any. */
export function usualOutbound({ rules }: RuleGroup): string {
  const uses = new Map<string, number>()
  for (const { raw } of rules) {
    const { type, outbound } = splitRule(raw)
    if (type !== 'SUB-RULE') uses.set(outbound, (uses.get(outbound) ?? 0) + 1)
  }
  return [...uses].reduce((most, use) => (use[1] > most[1] ? use : most), ['', 0])[0]
}

/**
 * What a list does not have yet of rules that were picked, and where it has the first of the
 * others. One that is turned off does not do what a new one is to do.
 */
export function freshRules(
  entries: RuleEntry[],
  parts: CopiedRules[],
  sets: Map<string, RuleSet>,
  outboundOf: (rule: TypedCondition) => string,
): { fresh: CopiedRules[]; there: number | undefined } {
  const keyOf = (c: Condition, outbound: string) => `${conditionKey(c)}\n${outbound}`
  const placesOf = (rules: RuleItem[]) => {
    const places = new Map<string, number>()
    for (const { raw, index } of rules) {
      const said = splitRule(raw)
      const condition = conditionOf(said, sets)
      const key = condition && keyOf(condition, said.outbound)
      if (key && !places.has(key)) places.set(key, index)
    }
    return places
  }
  const all = placesOf(allRules(entries))
  const active = placesOf(activeRules(entries))
  let there: number | undefined
  const isFresh = (rule: TypedCondition, isOff: boolean) => {
    const key = keyOf(rule, outboundOf(rule))
    const place = (isOff ? all : active).get(key)
    if (place !== undefined) {
      there ??= place
      return false
    }
    // The next one like it is there already.
    all.set(key, -1)
    if (!isOff) active.set(key, -1)
    return true
  }
  const fresh = parts.map(({ rules, ...part }) => ({
    ...part,
    rules: rules.filter((rule) => isFresh(rule, !!(rule.disabled || part.group?.disabled))),
  }))
  return { fresh: fresh.filter(({ rules }) => rules.length > 0), there }
}

/** Puts an entry last, before the MATCH if there is one, or the group that one is in. */
export function moveToEnd(entries: RuleEntry[], entry: RuleEntry) {
  const match = matchRule(entries)
  if (match) {
    const group = groupWith(entries, match)
    const isInside = group === null || group === groupWith(entries, entry)
    return moveEntry(entries, entry, 'above', isInside ? match : group)
  }
  removeEntry(entries, entry)
  entries.push(entry)
}

/**
 * A rule and those after it, which a new group from there has: as far as the
 * next group or the MATCH, or to the end of the group they are in.
 */
export function rulesFrom(entries: RuleEntry[], rule: RuleItem): RuleItem[] {
  const from = groupWith(entries, rule)
  if (from) return from.rules.slice(from.rules.indexOf(rule))
  const rest = entries.slice(entries.indexOf(rule))
  const match = matchRule(entries)
  const stop = rest.findIndex((e, i) => i > 0 && (e.kind === 'group' || e === match))
  return rest.slice(0, stop < 0 ? rest.length : stop).filter((e) => e.kind === 'rule')
}

/** Puts these into a new group. The one they were in is split. */
export function groupFrom(entries: RuleEntry[], rule: RuleItem, group: RuleGroup) {
  const from = groupWith(entries, rule)
  group.rules = rulesFrom(entries, rule)
  if (from) {
    group.disabled = from.disabled
    from.rules.splice(from.rules.indexOf(rule))
    moveEntry(entries, group, 'below', from)
  } else entries.splice(entries.indexOf(rule), group.rules.length, group)
}

// ---------------------------------------------------------------------------
// Sub-rules

/** A list of `sub-rules`, which rules of the type SUB-RULE hand connections to. */
export interface SubRules {
  name: string
  entries: RuleEntry[]
  /** How many rules, listeners and nodes name it. */
  users: number
  node: YNode
}

/** Every list of `sub-rules`. */
export function subRulesOf(doc: Doc): SubRules[] {
  const lists = (mapOf(doc, 'sub-rules')?.items ?? []).map(({ key, value }) => {
    const name = keyOf(key)
    const entries = readRules(isSeq(value) ? value : null, ['sub-rules', name])
    return { name, entries, node: key as YNode }
  })
  if (lists.length === 0) return []
  const named = (section: string, key: string) =>
    (seqOf(doc, section)?.items ?? []).map((item) => (isMap(item) ? str(item.get(key)) : ''))
  const names = [
    ...[readRules(seqOf(doc, 'rules')), ...lists.map((list) => list.entries)]
      .flatMap(activeRules)
      .map(({ raw }) => splitRule(raw))
      .flatMap(({ type, outbound }) => (type === 'SUB-RULE' ? [outbound] : [])),
    ...named('listeners', 'rule'),
    ...named('proxies', 'target-sub-rule'),
  ]
  return lists.map((list) => ({ ...list, users: names.filter((n) => n === list.name).length }))
}

// ---------------------------------------------------------------------------
// The list on screen

/** What a rule leads to: an outbound, or a list of `sub-rules`. One that is `off` is in no file for devices. */
export type OutboundKind =
  | 'group'
  | 'proxy'
  | 'direct'
  | 'reject'
  | 'pass'
  | 'list'
  | 'off'
  | 'missing'

/** Tells what rules lead to. */
export function useOutboundKind(): (rule: RuleParts) => OutboundKind {
  const doc = useDoc()
  const outbounds = useOutboundNames()
  return useMemo(() => {
    const groups = new Set(outbounds.groups)
    const proxies = new Set(outbounds.proxies)
    const lists = new Set(mapOf(doc, 'sub-rules')?.items.map(({ key }) => keyOf(key)))
    return ({ type, outbound: name }) => {
      if (type === 'SUB-RULE') return lists.has(name) ? 'list' : 'missing'
      if (name === 'DIRECT') return 'direct'
      if (name === 'REJECT' || name === 'REJECT-DROP') return 'reject'
      if ((BUILTINS as readonly string[]).includes(name)) return 'pass'
      if (groups.has(name)) return 'group'
      if (outbounds.off.has(name)) return 'off'
      if (proxies.has(name) || outbounds.unsure) return 'proxy'
      return 'missing'
    }
  }, [doc, outbounds])
}

/** A line of the list: an entry, or the room for rules in a group without any. */
export type Row =
  | { kind: 'group'; id: string; entry: RuleGroup; group: RuleGroup }
  | { kind: 'rule'; id: string; entry: RuleItem; group: RuleGroup | null }
  | { kind: 'empty'; id: string; entry: RuleGroup; group: RuleGroup }

/**
 * The lines to show: the rules of folded groups are left out, or, when a
 * filter is given, whatever it does not find. A group it finds shows all
 * of its rules.
 */
export function rowsOf(
  entries: RuleEntry[],
  folded: (group: RuleGroup) => boolean,
  finds?: (entry: RuleEntry) => boolean,
): Row[] {
  const rule = (entry: RuleItem, group: RuleGroup | null): Row => ({
    kind: 'rule',
    id: entry.id,
    entry,
    group,
  })
  return entries.flatMap((entry): Row[] => {
    const found = !finds || finds(entry)
    if (entry.kind === 'rule') return found ? [rule(entry, null)] : []
    const head: Row = { kind: 'group', id: entry.id, entry, group: entry }
    const rules = found ? entry.rules : entry.rules.filter(finds)
    if (!found && rules.length === 0) return []
    if (!finds && folded(entry)) return [head]
    if (rules.length === 0) return [head, { ...head, kind: 'empty', id: `empty:${entry.id}` }]
    return [head, ...rules.map((r) => rule(r, entry))]
  })
}

interface Landing {
  where: 'above' | 'below' | 'first' | 'last'
  to: RuleEntry
}

/**
 * Where a line comes to when it is moved to the place of another: into the
 * group that one is in. Below the head of an open group is in it, above it
 * is not, and nothing goes below the MATCH, or a folded group that has it.
 */
export function landing(
  rows: Row[],
  from: number,
  to: number,
  match: RuleItem | undefined,
): Landing | null {
  const over = rows[to]
  if (!over || !rows[from] || from === to) return null
  if (over.kind === 'empty') return { where: 'last', to: over.entry }
  const open = over.kind === 'group' && rows[to + 1]?.group === over.entry
  const isEnd = !open && match !== undefined && allRules([over.entry]).includes(match)
  if (to < from || isEnd) return { where: 'above', to: over.entry }
  return { where: open ? 'first' : 'below', to: over.entry }
}

/**
 * Where a line comes to one step up or down. Nothing shows where a group ends,
 * so going into it or out of it there is a step of its own, and passes no rule.
 */
export function stepping(
  rows: Row[],
  from: number,
  step: 1 | -1,
  match: RuleItem | undefined,
): Landing | null {
  const [row, next] = [rows[from], rows[from + step]]
  if (row?.kind === 'rule') {
    if (step > 0 && row.group && next?.group !== row.group) return { where: 'below', to: row.group }
    if (step < 0 && next?.kind === 'rule' && next.group && !row.group)
      return { where: 'last', to: next.group }
  }
  return landing(rows, from, from + step, match)
}

/** The group a line is in once it has landed. */
export const landingGroup = (entries: RuleEntry[], { where, to }: Landing): RuleGroup | null =>
  to.kind === 'group' ? (where === 'first' || where === 'last' ? to : null) : groupWith(entries, to)
