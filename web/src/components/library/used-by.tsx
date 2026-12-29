import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { navigate } from 'wouter/use-browser-location'

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/menu'
import { request } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { ProfileInfo, RuleSet, Source } from '@/lib/types'

/** The page of a profile that has the likes of an entry. */
export type UsePage = 'proxies' | 'rules'

/** The profiles that use an entry, and the way to where each of them does. */
export function useUsers({ id, users }: Source | RuleSet, page: UsePage) {
  const profiles = useQuery(queries.profiles).data ?? []
  return {
    users: profiles.filter((p) => users.includes(p.name)),
    open: (profile: ProfileInfo) => {
      navigate(`/p/${profile.id}/${page}`)
      request({ kind: 'use-of', id })
    },
  }
}

const tag =
  'h-6 max-w-32 truncate rounded-md bg-secondary px-2 text-xs text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40'

/** How many there is room for. */
const MOST = 3

/** The profiles that use an entry, as tags that lead there. */
export function UsedBy({
  entry,
  page,
  none,
}: {
  entry: Source | RuleSet
  page: UsePage
  /** What there is when nobody does. */
  none: ReactNode
}) {
  const { users, open } = useUsers(entry, page)
  if (entry.users.length === 0) return none
  // One more takes no more room than saying that there is one.
  const shown = users.slice(0, users.length > MOST ? MOST - 1 : MOST)
  const rest = users.slice(shown.length)
  return (
    <span className="flex items-center gap-1">
      {shown.map((p) => (
        <button
          key={p.id}
          type="button"
          className={tag}
          title={`在“${p.name}”中查看`}
          onClick={() => open(p)}
        >
          {p.name}
        </button>
      ))}
      {rest.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button type="button" className={tag} aria-label={`另外 ${rest.length} 个配置`}>
              +{rest.length}
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            {rest.map((p) => (
              <DropdownMenuItem key={p.id} onSelect={() => open(p)}>
                {p.name}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </span>
  )
}
