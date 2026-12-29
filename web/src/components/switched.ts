// Switching sources, nodes and groups of a config off, and on again.
import { toast } from 'sonner'

import { isOff, namedItems, seqOf } from '@/lib/config'
import { activeRules, isMatch, readRules, splitRule } from '@/lib/rules'
import { formatCount } from '@/lib/utils'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { strList } from '@/lib/yaml/values'
import { change, undoable, useEditor } from '@/store/editor'

/**
 * What a config does without some outbounds, in words; '' when nothing names them. What no other
 * rule takes cannot do without one.
 */
export function without(doc: Doc, names: string[]): { said: string; stuck: boolean } {
  const gone = new Set(names)
  const rules = activeRules(readRules(seqOf(doc, 'rules'))).filter(({ raw }) => {
    const { type, outbound } = splitRule(raw)
    return type !== 'SUB-RULE' && gone.has(outbound)
  })
  if (rules.some(isMatch)) return { said: 'MATCH 以它为出口，发布前请改用其他出口', stuck: true }
  const groups = namedItems(doc, 'proxy-groups').filter(
    ({ node }) => !isOff(node) && strList(node.get('proxies', true)).some((name) => gone.has(name)),
  )
  const users = [
    rules.length > 0 && `${formatCount(rules.length)} 条规则`,
    groups.length > 0 && `${formatCount(groups.length)} 个策略组`,
  ].filter(Boolean)
  return { said: users.length > 0 ? `用到它的 ${users.join('和 ')}会跳过它` : '', stuck: false }
}

/** Switches something off in the config, or on again, and says what that does to the rest of it. */
export function switchIn(
  what: string,
  off: boolean,
  /** The outbounds that come and go with it. */
  names: string[],
  edit: (doc: Doc) => void,
  /** What else there is to say, unless something names them. */
  note = '',
) {
  const label = `${off ? '停用' : '启用'}${what}`
  if (!change(label, edit)) return
  const { said, stuck } = without(docOf(useEditor.getState().text), off ? names : [])
  const show = stuck ? toast.warning : toast.success
  show(`已${label}`, { description: said || note, ...undoable() })
}
