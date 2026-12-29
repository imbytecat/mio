import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { api, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import type { PreviewNode, SourceSpec } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useLast } from '@/lib/use-last'
import { formatCount } from '@/lib/utils'

import { NodeComparison, type Switches } from './node-comparison'
import { SkippedNodes } from './skipped'
import { StatusText } from './source-status'
import { downloadHint } from './subscription'

const NONE: PreviewNode[] = []

/**
 * Has the server read a source as it is being edited, once that is `ready`
 * for it; `id` is '' for a new one. What it cannot read is an error, and the
 * nodes from before stay as long as they are from the same address.
 */
export function usePreview(id: string, spec: SourceSpec, ready: boolean) {
  // What it is called changes nothing about the nodes.
  const json = ready ? JSON.stringify({ ...spec, key: 'x', name: 'x' }) : ''
  const settled = useDebounced(json, 400)
  const asked = useMemo(() => (settled ? (JSON.parse(settled) as SourceSpec) : null), [settled])
  const query = useQuery({
    queryKey: ['preview-source', id, settled],
    queryFn: ({ signal }) => api.previewSource(id, asked!, signal),
    enabled: asked !== null,
    retry: false,
    refetchInterval: (q) => (downloading(q.state.data?.state) ? 1000 : false),
  })
  const last = useLast(query.data, asked?.url)
  const answered = ready && asked !== null && asked.url === spec.url
  const data = answered ? last : null
  return {
    data,
    nodes: data?.nodes ?? NONE,
    error: answered ? query.error : null,
    busy: ready && (json !== settled || query.isFetching || downloading(data?.state)),
  }
}

interface Props {
  spec: SourceSpec
  preview: ReturnType<typeof usePreview>
}

/** Why there are no nodes, or no new ones. What is wrong with a script is told where it is written. */
function issueOf({ data, error }: Props['preview']): string | undefined {
  if (error) return errorMessage(error)
  if (data?.state.status === 'error' && data.script?.error) return '解析脚本有误'
  return data?.state.error
}

/** How many nodes a source being edited has, or why there are none, in a line. */
export function PreviewLine({ spec, preview }: Props) {
  const { data, error } = preview
  if (error || data?.script?.error)
    return <span className="text-destructive">{issueOf(preview)}</span>
  if (!data) return '正在下载…'
  return <StatusText state={data.state} proxy={Boolean(spec.proxy)} saved={false} />
}

/**
 * What devices get from a source being edited, refreshed as the form
 * changes: kept nodes under their final names, then the ones left out and why.
 */
export function NodesPreview({
  spec,
  ready,
  switches,
  preview,
}: Props & {
  /** The form is complete enough to ask the server. */
  ready: boolean
  switches: Switches | undefined
}) {
  const { data, nodes, busy } = preview
  const state = data?.state
  const issue = issueOf(preview)
  const old = state?.status === 'stale'
  const hint =
    spec.kind === 'subscription' && downloadHint(issue, { proxy: Boolean(spec.proxy), saved: old })
  const skipped = data?.skipped ?? []
  const problem = issue ? (
    <p className={old ? 'text-warning' : 'text-destructive'}>
      {old && '更新失败，以下是上次获取的节点。'}
      {issue}
      {hint && `。${hint}`}
    </p>
  ) : null
  const message = ready && (problem || skipped.length > 0) && (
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
      nodes={nodes}
      busy={busy}
      switches={switches}
      message={message}
      none={!ready ? '填写后显示其中的节点' : problem ? '' : undefined}
    />
  )
}
