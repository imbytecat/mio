import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import type { Target } from '@/lib/types'

/** The formats links give, the default first; they do not change while the panel runs. */
export function useTargets() {
  return useQuery({ queryKey: ['targets'], queryFn: api.targets, staleTime: Infinity })
}

/** Opens a link in a client installed on the computer, when the format's clients have such a link. */
export function installURL(target: Target, url: string, name: string): string | undefined {
  if (!target.install) return undefined
  return target.install
    .replaceAll('{url}', encodeURIComponent(url))
    .replaceAll('{name}', encodeURIComponent(name))
}
