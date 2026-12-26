// What the server finds in a config before it is saved: the draft with what
// is being filled in.
import { keepPreviousData, useQuery } from '@tanstack/react-query'

import { downloading } from '@/lib/library'
import { queries } from '@/lib/query'
import { useDebounced } from '@/lib/use-debounced'
import { useLast } from '@/lib/use-last'

import { shownText, useEditor, type Found } from './editor'

/**
 * What the server finds in a text, and what comes of the nodes of one of its
 * sources. Until it answers, `data` is what it found before; without a text
 * nothing is asked.
 */
export function usePreview(text: string | null, provider = '') {
  const asked = useDebounced(text, 220)
  const { data, error, isFetching } = useQuery({
    ...queries.inspection(asked ?? '', { previewProvider: provider }),
    enabled: asked !== null,
    placeholderData: keepPreviousData,
    gcTime: 0,
    retry: false,
    refetchInterval: (q) => (downloading(q.state.data?.providers[provider]) ? 1800 : false),
  })
  return { data, error, settled: text === asked && !isFetching }
}

/**
 * What the server finds in the text the pages show, or in one that differs
 * from it by what is being typed. Until it answers it is what was known last.
 */
export function useFound(text: string | null): Found | null {
  // The editor asks about that one itself.
  const mine = useEditor((s) => text === null || text === shownText(s))
  const known = useEditor((s) => (text === null || text === s.inspected ? s.inspection : null))
  const { data, settled } = usePreview(mine ? null : text)
  return useLast(mine ? known : settled && !data?.error ? data : null)
}
