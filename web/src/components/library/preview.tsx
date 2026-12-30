import type { ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import type { PreviewFrame } from '@/components/ui/preview'
import { errorMessage } from '@/lib/api'
import type { SourceSpec } from '@/lib/types'
import { formatCount } from '@/lib/utils'

import { NodeComparison, type Switches } from './node-comparison'
import { SkippedNodes } from './skipped'
import { StatusText } from './source-status'
import { downloadHint, isForeign } from './subscription'
import { errorOf, type Preview } from './use-preview'

/** How many nodes a subscription being added has, or why there are none, in a line. */
export function PreviewLine({
  spec,
  preview: { data, error },
}: {
  spec: SourceSpec
  preview: Preview
}) {
  if (error) return <span className="text-destructive">{errorMessage(error)}</span>
  if (!data) return '正在获取节点…'
  return <StatusText of={spec} state={data.state} saved={false} />
}

/**
 * What devices get from a source being edited, refreshed as the form
 * changes: kept nodes under their final names, then the ones left out and why.
 */
export function NodesPreview({
  spec,
  preview,
  issue = errorOf(preview),
  note,
  none = spec ? undefined : '填写后显示其中的节点',
  doing,
  onScript,
  ...frame
}: Omit<PreviewFrame, 'message'> & {
  /** What the server was asked for; null while there is too little for that. */
  spec: SourceSpec | null
  preview: Preview & { nodes: Parameters<typeof NodeComparison>[0]['nodes'] }
  /** Why there are no nodes, or no new ones; null when that goes without saying. */
  issue?: string | null | undefined
  /** What else there is to know about them. */
  note?: ReactNode
  /** What to say while there are none, unless something is wrong. */
  none?: string | undefined
  /** What to say while there will be some soon. */
  doing?: string
  switches: Switches | undefined
  /** Has a script look for the nodes in what is no subscription. */
  onScript?: (() => void) | undefined
}) {
  const { data, nodes, busy } = preview
  const old = data?.state.status === 'stale'
  const hint = issue && spec && downloadHint(issue, spec, old)
  const skipped = data?.skipped ?? []
  const message = (note || issue || skipped.length > 0) && (
    <div className="grid grid-cols-1 gap-2">
      {note && <p className="text-muted-foreground">{note}</p>}
      {issue && (
        <p className={old ? 'text-warning' : 'text-destructive'}>
          {old && '更新失败，以下是上次获取的节点。'}
          {issue}
          {hint && `。${hint}`}
          {onScript && isForeign(issue) && (
            <Button size="xs" className="mt-2 flex" onClick={onScript}>
              使用脚本提取节点
            </Button>
          )}
        </p>
      )}
      <SkippedNodes
        skipped={skipped}
        intro={`${formatCount(skipped.length)} 个节点无法使用，已跳过：`}
        limit={100}
      />
    </div>
  )
  return (
    <NodeComparison
      {...frame}
      nodes={nodes}
      busy={busy}
      none={issue ? '' : none}
      doing={doing}
      message={message}
    />
  )
}
