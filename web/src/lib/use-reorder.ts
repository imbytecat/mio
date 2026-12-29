import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'

import { complain } from './complain'
import { queryClient } from './query'

/** Some things with those named in front, in that order. */
export function sorted<T extends { id: string }>(things: T[], ids: string[]): T[] {
  const place = new Map(ids.map((id, at) => [id, at]))
  return things.toSorted(
    (a, b) => (place.get(a.id) ?? ids.length) - (place.get(b.id) ?? ids.length),
  )
}

/**
 * Puts a list of the server in another order. Until it comes that way, `inOrder` has what there is
 * of it as it was asked for.
 */
export function useReorder(queryKey: readonly string[], save: (ids: string[]) => Promise<unknown>) {
  // The state of a request comes too late: the row that was dropped would be seen to jump back.
  const [asked, setAsked] = useState<string[] | null>(null)
  const { mutate } = useMutation({
    mutationFn: save,
    // One after the other, so that the last one counts.
    scope: { id: ['reorder', ...queryKey].join(' ') },
    onError: complain,
    onSettled: async (_done, _error, ids) => {
      await queryClient.invalidateQueries({ queryKey, exact: true })
      setAsked((now) => (now === ids ? null : now))
    },
  })
  return {
    reorder: (ids: string[]) => {
      setAsked(ids)
      mutate(ids)
    },
    inOrder: <T extends { id: string }>(list: T[]): T[] => (asked ? sorted(list, asked) : list),
  }
}
