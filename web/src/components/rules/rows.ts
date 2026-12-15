import { toast } from 'sonner'

import { readRows, splitRule, writeRows, type RuleRow } from '@/lib/rules'
import { ensureSeq, seqOf, type Doc } from '@/lib/yaml'
import { apply, docOf, useEditor } from '@/store/editor'

/** The rule rows of the draft as it is now. */
export function rowsNow(): RuleRow[] {
  return readRows(seqOf(docOf(useEditor.getState().text), 'rules'))
}

/** The final MATCH: a rule that counts and catches everything. */
export const isMatch = (r: RuleRow) =>
  r.kind === 'rule' && !r.disabled && splitRule(r.raw).type === 'MATCH'

/** Whether the last rule that counts is a MATCH. */
function matchLast(rows: RuleRow[]): boolean {
  const counted = rows.filter((r) => r.kind === 'rule' && !r.disabled)
  return counted.length > 0 && isMatch(counted[counted.length - 1]!)
}

/** Puts the MATCH back after the last rule that counts. */
export function pinMatch(rows: RuleRow[]) {
  const at = rows.findIndex(isMatch)
  if (at < 0) return
  let last = -1
  rows.forEach((r, i) => {
    if (r.kind === 'rule' && !r.disabled && i !== at) last = i
  })
  if (last < at) return
  const [match] = rows.splice(at, 1)
  rows.splice(last, 0, match!)
}

/**
 * Edits the rule rows as one undo step. fn returns the position to select
 * afterwards; the id there is returned, since ids follow content. A MATCH
 * that ended the list still does afterwards.
 */
export function mutateRows(
  label: string,
  fn: (rows: RuleRow[], doc: Doc) => number | void,
): { ok: boolean; id?: string } {
  const out: { focus: number | undefined } = { focus: undefined }
  const ok = apply((doc) => {
    const seq = ensureSeq(doc, 'rules')
    const rows = readRows(seq)
    const pinned = matchLast(rows)
    const focus = fn(rows, doc)
    const focused = focus === undefined ? undefined : rows[focus]
    if (pinned) pinMatch(rows)
    out.focus = focused ? rows.indexOf(focused) : undefined
    writeRows(seq, rows)
  }, label)
  if (!ok) {
    toast.error('YAML 有语法错误，请先在 YAML 页修复')
    return { ok }
  }
  if (out.focus === undefined) return { ok }
  const id = rowsNow()[out.focus]?.id
  return id === undefined ? { ok } : { ok, id }
}
