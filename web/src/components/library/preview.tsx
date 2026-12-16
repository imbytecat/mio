import { keepPreviousData, useQuery } from '@tanstack/react-query'

import { api, errorMessage } from '@/lib/api'
import type { SourceSpec } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'

import { downloadHint } from './model'
import { NodeComparison } from './node-comparison'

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
    refetchInterval: (q) => {
      const st = q.state.data?.state
      return st && (st.status === 'pending' || st.refreshing) ? 1000 : false
    },
  })
  const data = ready ? query.data : undefined
  const state = data?.state
  const pending = ready && (json !== settled || query.isFetching || state?.status === 'pending')
  const issue = query.error ? errorMessage(query.error) : state?.error
  const hint =
    spec.kind === 'subscription' && issue ? downloadHint(issue, Boolean(spec.proxy)) : null
  const message = !ready ? (
    waiting
  ) : issue ? (
    <p className={state?.status === 'stale' ? 'text-warning' : 'text-destructive'}>
      {issue} {hint}
    </p>
  ) : state?.count === 0 && !!state.total ? (
    <p className="text-destructive">筛选结果为空，请调整条件后再保存。</p>
  ) : null
  return (
    <NodeComparison
      format={state?.format}
      nodes={data?.nodes ?? []}
      busy={pending}
      message={message}
    />
  )
}
