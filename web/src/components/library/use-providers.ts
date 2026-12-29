import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { queries, queryClient } from '@/lib/query'
import { docOf } from '@/lib/yaml/doc'
import { useDoc, useEditor } from '@/store/editor'

import { namesOf, providersOf, type Provider } from './model'

/** The sources of the config being edited, called as the library calls them. */
export function useProviders(): Provider[] {
  const doc = useDoc()
  const library = useQuery(queries.sources).data
  return useMemo(() => providersOf(doc, library), [doc, library])
}

/** What people call these, by the keys the config has them under. */
export function useProviderNames(): (key: string) => string {
  const providers = useProviders()
  return useMemo(() => namesOf(providers), [providers])
}

/** The same at this moment, for what someone does. */
export const providersNow = (): Provider[] =>
  providersOf(docOf(useEditor.getState().text), queryClient.getQueryData(queries.sources.queryKey))
