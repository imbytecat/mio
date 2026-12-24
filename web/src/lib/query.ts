import { ConnectError, Code } from '@connectrpc/connect'
import { focusManager, QueryClient, queryOptions } from '@tanstack/react-query'

import { api } from './api'

/** What several parts of the panel ask for. */
export const queries = {
  session: queryOptions({ queryKey: ['session'], queryFn: () => api.session() }),
  profiles: queryOptions({ queryKey: ['profiles'], queryFn: () => api.profiles() }),
  sources: queryOptions({ queryKey: ['sources'], queryFn: () => api.sources() }),
  ruleSets: queryOptions({ queryKey: ['rulesets'], queryFn: () => api.ruleSets() }),
  links: (profileId: string) =>
    queryOptions({ queryKey: ['links', profileId], queryFn: () => api.links(profileId) }),
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (count, err) =>
        count < 2 &&
        (!(err instanceof ConnectError) ||
          [Code.Unavailable, Code.DeadlineExceeded, Code.Internal, Code.Unknown].includes(
            err.code,
          )),
      refetchOnWindowFocus: false,
      staleTime: 10_000,
    },
  },
})

/** Shows the login page. */
export async function signedOut() {
  await queryClient.cancelQueries(queries.session)
  queryClient.setQueryData(queries.session.queryKey, { setupRequired: false, authenticated: false })
}

// A window next to another one, such as an agent's terminal, stays visible
// while it is not in use, so coming back to it counts as well as showing it.
focusManager.setEventListener((onFocus) => {
  if (typeof window === 'undefined') return
  const listener = () => onFocus()
  window.addEventListener('visibilitychange', listener)
  window.addEventListener('focus', listener)
  return () => {
    window.removeEventListener('visibilitychange', listener)
    window.removeEventListener('focus', listener)
  }
})
