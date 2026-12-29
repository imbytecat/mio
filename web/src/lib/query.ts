import { ConnectError, Code } from '@connectrpc/connect'
import { focusManager, QueryClient, queryOptions } from '@tanstack/react-query'

import { api } from './api'

/** Mio may be on this very machine, where a browser without a network still gets to it. */
const ASK_ANYWAY = 'always'

/** For what a text says, which stays the same. */
const ONCE = { retry: false, staleTime: Infinity, gcTime: 60_000 }

/** What several parts of the panel ask for. */
export const queries = {
  session: queryOptions({ queryKey: ['session'], queryFn: () => api.session() }),
  /** Agents and other windows may change them at any time, and be watched doing it. */
  profiles: queryOptions({
    queryKey: ['profiles'],
    queryFn: () => api.profiles(),
    refetchInterval: 5000,
  }),
  /** What is wrong with the versions devices get, which may be anything at any time, as when a subscription expires. */
  problems: queryOptions({
    queryKey: ['profiles', 'problems'],
    queryFn: () => api.problems(),
    refetchInterval: 30_000,
  }),
  sources: queryOptions({ queryKey: ['sources'], queryFn: () => api.sources() }),
  ruleSets: queryOptions({ queryKey: ['rulesets'], queryFn: () => api.ruleSets() }),
  /** They do not change while the panel runs. */
  regions: queryOptions({
    queryKey: ['regions'],
    queryFn: () => api.regions(),
    staleTime: Infinity,
  }),
  devices: (profileId: string) =>
    queryOptions({ queryKey: ['devices', profileId], queryFn: () => api.devices(profileId) }),
  /** What the server finds in a config, see api.inspect. */
  inspection: (text: string, ask: Parameters<typeof api.inspect>[1] = {}) =>
    queryOptions({
      queryKey: ['inspect', text, ask],
      queryFn: ({ signal }) => api.inspect(text, ask, signal),
    }),
  /** The nodes in a text someone pasted. */
  convertedNodes: (text: string) =>
    queryOptions({
      queryKey: ['convert-nodes', text],
      queryFn: ({ signal }) => api.convertNodes(text, signal),
      ...ONCE,
    }),
  /** The rules in one. */
  convertedRules: (text: string) =>
    queryOptions({
      queryKey: ['convert-rules', text],
      queryFn: ({ signal }) => api.convertRules(text, signal),
      ...ONCE,
    }),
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
      staleTime: 10_000,
      networkMode: ASK_ANYWAY,
      refetchOnReconnect: true,
    },
    mutations: { networkMode: ASK_ANYWAY },
  },
})

/** Whether someone is signed in has changed. */
export async function setAuthenticated(authenticated: boolean) {
  await queryClient.cancelQueries(queries.session)
  queryClient.setQueryData(
    queries.session.queryKey,
    (session) => session && { ...session, setupRequired: false, authenticated },
  )
}

/** The session, which the panel shows nothing without. */
export const knownSession = () => queryClient.getQueryData(queries.session.queryKey)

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
