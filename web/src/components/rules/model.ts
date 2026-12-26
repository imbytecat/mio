import { ensureSeq, seqOf } from '@/lib/config'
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
} from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { change, useEditor } from '@/store/editor'

import {
  conditionKey,
  conditionOf,
  type Condition,
  type CopiedRules,
  type TypedCondition,
} from './condition'

/** The rules of the draft as it is now. */
export const rulesNow = (): RuleEntry[] =>
  readRules(seqOf(docOf(useEditor.getState().text), 'rules'))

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
export const GONE = '已在其他地方修改或删除，请重新打开后编辑'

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
 * Puts a rule and those after it into a new group: as far as the next group or
 * the MATCH, or to the end of the group they were in, which is split.
 */
export function groupFrom(entries: RuleEntry[], rule: RuleItem, group: RuleGroup) {
  const from = groupWith(entries, rule)
  const list: RuleEntry[] = from?.rules ?? entries
  const start = list.indexOf(rule)
  const match = matchRule(entries)
  const stop = list.findIndex(
    (e, i) => i > start && (e.kind === 'group' || (from === null && e === match)),
  )
  const taken = list.splice(start, (stop < 0 ? list.length : stop) - start)
  group.rules = taken.filter((e) => e.kind === 'rule')
  group.disabled = from?.disabled ?? false
  if (from) moveEntry(entries, group, 'below', from)
  else entries.splice(start, 0, group)
}

// ---------------------------------------------------------------------------
// The list on screen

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
): { where: 'above' | 'below' | 'first' | 'last'; to: RuleEntry } | null {
  const over = rows[to]
  if (!over || !rows[from] || from === to) return null
  if (over.kind === 'empty') return { where: 'last', to: over.entry }
  const open = over.kind === 'group' && rows[to + 1]?.group === over.entry
  const isEnd = !open && match !== undefined && allRules([over.entry]).includes(match)
  if (to < from || isEnd) return { where: 'above', to: over.entry }
  return { where: open ? 'first' : 'below', to: over.entry }
}

/** The group a line is in once it has landed. */
export const landingGroup = (
  entries: RuleEntry[],
  { where, to }: NonNullable<ReturnType<typeof landing>>,
): RuleGroup | null =>
  to.kind === 'group' ? (where === 'first' || where === 'last' ? to : null) : groupWith(entries, to)
