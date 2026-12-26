import { Code } from '@connectrpc/connect'
import { queryOptions, useQuery } from '@tanstack/react-query'

import { api, isCode } from '@/lib/api'

/** The clients Mio writes configs for, the default first; they do not change while the panel runs. */
export function useTargets() {
  return useQuery({ queryKey: ['targets'], queryFn: api.targets, staleTime: Infinity })
}

/** The file devices get for a config in one client, and what is different in it. */
export const outputOf = (target: string | undefined, text: string, enabled = true) =>
  queryOptions({
    queryKey: ['compiled', target, text],
    queryFn: ({ signal }) => api.compile(text, target!, signal),
    enabled: enabled && target !== undefined,
    // These are large, and out of date with the next edit.
    gcTime: 0,
    // Some files need a database that may still be downloading.
    retry: (failed, err) => failed < 5 && isCode(err, Code.Unavailable),
  })
