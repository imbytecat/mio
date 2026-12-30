// What the server finds in a source that is not saved yet.
import { queryOptions, useQueries, useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { api, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import { queryClient } from '@/lib/query'
import type { PreviewNode, SourcePreview, SourceSpec } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useLast } from '@/lib/use-last'

/** What the server finds in a source. */
export interface Preview {
  data: SourcePreview | null
  error: Error | null
  /** There will be something else soon. */
  busy: boolean
}

/** Why there are no nodes, or no new ones. */
export const errorOf = ({ data, error }: Preview): string | undefined =>
  error ? errorMessage(error) : data?.state.error

const NONE: PreviewNode[] = []

/** What there is to ask about a source: what it is called changes nothing about its nodes. */
export const question = (spec: SourceSpec) => JSON.stringify({ ...spec, key: 'x', name: 'x' })

/** Where the nodes of a source come from. Whether a variable is secret is up to who sees it. */
export function originOf({ url, script, variables = {}, proxy }: SourceSpec): string {
  if (script === undefined) return url ?? ''
  const values = Object.entries(variables)
    .map(([name, { value }]) => [name, value] as const)
    .toSorted(([a], [b]) => a.localeCompare(b))
  return JSON.stringify([script, values, proxy])
}

export const answer = (id: string, question: string) =>
  queryOptions({
    queryKey: ['preview-source', id, question],
    queryFn: ({ signal }) => api.previewSource(id, JSON.parse(question) as SourceSpec, signal),
    enabled: question !== '',
    retry: false,
    refetchInterval: (q) => (downloading(q.state.data?.state) ? 500 : false),
  })

/**
 * Has the server read a source as it is being edited, once there is a `spec`
 * to ask for; `id` is '' for a new one. What it cannot read is an error, and
 * the nodes from before stay as long as they come from the same place.
 */
export function usePreview(
  id: string,
  spec: SourceSpec | null,
): Preview & { nodes: PreviewNode[] } {
  const asking = spec ? question(spec) : ''
  const settled = useDebounced(asking, 400)
  // What is known already needs no waiting for, as when a script was just run.
  const asked = queryClient.getQueryData(answer(id, asking).queryKey) ? asking : settled
  const origin = useMemo(() => asked && originOf(JSON.parse(asked) as SourceSpec), [asked])
  const query = useQuery(answer(id, asked))
  const last = useLast(query.data, origin)
  const answered = spec !== null && asked !== '' && origin === originOf(spec)
  const data = answered ? last : null
  return {
    data,
    nodes: data?.nodes ?? NONE,
    error: answered ? query.error : null,
    busy: spec !== null && (asking !== asked || query.isFetching || downloading(data?.state)),
  }
}

/** The same for several new sources. */
export function usePreviews(specs: SourceSpec[]): Preview[] {
  const asking = specs.map(question)
  const settled = useDebounced(asking.join('\n'), 400)
  const asked = settled ? settled.split('\n') : []
  const queries = useQueries({ queries: asked.map((question) => answer('', question)) })
  return asking.map((question) => {
    const query = queries[asked.indexOf(question)]
    return {
      data: query?.data ?? null,
      error: query?.error ?? null,
      busy: !query || query.isFetching || downloading(query.data?.state),
    }
  })
}
