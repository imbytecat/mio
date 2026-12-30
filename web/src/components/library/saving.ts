// What came of saving a source, and why it was not.
import { Code } from '@connectrpc/connect'
import { toast } from 'sonner'

import { errorMessage, invalidRule, invalidScript, isCode } from '@/lib/api'
import { downloading, isRemote } from '@/lib/library'
import { queries } from '@/lib/query'
import type { Source, SourceSpec } from '@/lib/types'
import { formatCount } from '@/lib/utils'

import { RULE_FIELDS, type Errors, type RuleErrors } from './model'
import { takenPart } from './use-library'

/**
 * Says what adding sources did, with what the page did about it. The previews
 * get nodes the same way as the saved sources, so these are usually there
 * already, or the `failures`, which Mio is about to try again.
 */
export function announce(added: Source[], failures: string[], description: string | undefined) {
  const { name, kind, state } = added[0]!
  const [failure = state.status === 'error' && (state.error || '未知错误')] = failures
  if (added.length > 1) {
    const done = `已添加 ${added.length} 个订阅`
    if (failure) toast.warning(`${done}，其中 ${failures.length} 个获取失败`, { description })
    else toast.success(done, { description })
    return
  }
  const done = `已添加“${name}”`
  if (!isRemote(kind)) toast.success(done, { description })
  else if (failure) toast.warning(`${done}，获取节点失败：${failure}`, { description })
  else if (downloading(state)) toast.success(`${done}，正在获取节点…`, { description })
  else toast.success(`${done}，${formatCount(state.count)} 个节点`, { description })
}

/** What the server cannot read, for the field that has it; nothing when it refused something else. */
export function unreadable(err: unknown): RuleErrors {
  const key = invalidRule(err)
  return key && key in RULE_FIELDS
    ? { [RULE_FIELDS[key as keyof typeof RULE_FIELDS]]: errorMessage(err) }
    : {}
}

/** Why the server did not save a spec, for the field to put right; nothing when that is no fault of it. */
export async function refusal(
  err: unknown,
  id: string | undefined,
  spec: SourceSpec,
): Promise<Errors> {
  if (isCode(err, Code.AlreadyExists))
    return { [await takenPart(queries.sources, id, spec.key)]: errorMessage(err) }
  const line = invalidScript(err)
  if (line !== undefined) return { script: { error: errorMessage(err), line } }
  if (!isCode(err, Code.InvalidArgument) || invalidRule(err)) return unreadable(err)
  // The form checks everything else itself.
  const error = errorMessage(err)
  if (spec.kind === 'script') return { script: { error, line: 0 } }
  return { [spec.kind === 'subscription' ? 'url' : 'nodes']: error }
}
