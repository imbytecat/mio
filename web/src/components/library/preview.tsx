import { keepPreviousData, useQuery } from '@tanstack/react-query'

import { api, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import type { SourceSpec } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { formatCount } from '@/lib/utils'

import { NodeComparison } from './node-comparison'
import { SkippedNodes } from './skipped'
import { downloadHint } from './subscription'

/**
 * What devices get from a source being edited, refreshed as the form
 * changes: kept nodes under their final names, then the ones left out and why.
 */
export function NodesPreview({
  spec,
  ready,
  waiting,
}: {
  spec: SourceSpec
  /** The form is complete enough to ask the server. */
  ready: boolean
  /** Shown while not ready. */
  waiting: string
}) {
  const json = JSON.stringify(spec)
  const settled = useDebounced(json, 400)
  const query = useQuery({
    queryKey: ['preview-source', settled],
    queryFn: ({ signal }) => api.previewSource(JSON.parse(settled) as SourceSpec, signal),
    enabled: ready,
    placeholderData: keepPreviousData,
    retry: false,
    refetchInterval: (q) => (downloading(q.state.data?.state) ? 1000 : false),
  })
  const data = ready ? query.data : undefined
  const state = data?.state
  const pending = ready && (json !== settled || query.isFetching || state?.status === 'pending')
  const issue = query.error ? errorMessage(query.error) : state?.error
  const hint = spec.kind === 'subscription' && downloadHint(issue, Boolean(spec.proxy))
  const skipped = data?.skipped ?? []
  const problem = issue ? (
    <p className={state?.status === 'stale' ? 'text-warning' : 'text-destructive'}>
      {issue} {hint}
    </p>
  ) : state?.count === 0 && !!state.total ? (
    <p className="text-destructive">筛选结果为空，请调整条件后再保存。</p>
  ) : null
  const message = !ready
    ? waiting
    : (problem || skipped.length > 0) && (
        <div className="grid grid-cols-1 gap-2">
          {problem}
          <SkippedNodes
            skipped={skipped}
            intro={`${formatCount(skipped.length)} 个节点无法使用，已跳过：`}
            limit={100}
          />
        </div>
      )
  return (
    <NodeComparison
      format={state?.format}
      nodes={data?.nodes ?? []}
      busy={pending}
      message={message}
    />
  )
}
