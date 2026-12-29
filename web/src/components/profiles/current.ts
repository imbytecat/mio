import { useQuery } from '@tanstack/react-query'

import { lastProfile } from '@/lib/last-profile'
import { queries } from '@/lib/query'
import { useEditor } from '@/store/editor'

/** The profile being edited, or the one to go back to. */
export function useCurrentProfile() {
  const active = useEditor((s) => s.profileId)
  const profiles = useQuery(queries.profiles).data
  return profiles?.find((p) => p.id === active) ?? lastProfile(profiles)
}
