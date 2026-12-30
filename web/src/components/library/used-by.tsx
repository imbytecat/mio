import { useQuery } from '@tanstack/react-query'
import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { navigate } from 'wouter/use-browser-location'

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/menu'
import { request } from '@/lib/intent'
import { usersOf } from '@/lib/library'
import { queries } from '@/lib/query'
import type { RuleSet, Source } from '@/lib/types'

/** The page of a profile that has the likes of an entry. */
export type UsePage = 'proxies' | 'rules'

/** Something that uses an entry, and the way to where it does. */
export interface Use {
  id: string
  name: string
  /** What it is, unless it is a profile. */
  icon?: LucideIcon
  /** What there is to see there. */
  title: string
  open: () => void
}

/** The profiles that use an entry, before whatever else does. */
export function useUses({ id, users }: Source | RuleSet, page: UsePage, others: Use[] = []): Use[] {
  const profiles = useQuery(queries.profiles).data ?? []
  return [
    ...profiles
      .filter((p) => users.includes(p.name))
      .map((p) => ({
        id: p.id,
        name: p.name,
        title: `在“${p.name}”中查看`,
        open: () => {
          navigate(`/p/${p.id}/${page}`)
          request({ kind: 'use-of', id })
        },
      })),
    ...others,
  ]
}

const tag =
  'flex h-6 max-w-32 items-center gap-1 rounded-md bg-secondary px-2 text-xs text-muted-foreground transition-colors outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 [&_svg]:size-3 [&_svg]:shrink-0'

/** How many there is room for. */
const MOST = 3

/** What uses an entry, as tags that lead there. */
export function UsedBy({
  entry,
  page,
  others,
  none,
}: {
  entry: Source | RuleSet
  page: UsePage
  others?: Use[]
  /** What there is when nothing does. */
  none: ReactNode
}) {
  const uses = useUses(entry, page, others)
  // The entry knows before there is a way to them.
  if (usersOf(entry).length === 0) return none
  // One more takes no more room than saying that there is one.
  const shown = uses.slice(0, uses.length > MOST ? MOST - 1 : MOST)
  const rest = uses.slice(shown.length)
  return (
    <span className="flex items-center gap-1">
      {shown.map(({ id, name, icon: Icon, title, open }) => (
        <button key={id} type="button" className={tag} title={title} onClick={open}>
          {Icon && <Icon />}
          <span className="truncate">{name}</span>
        </button>
      ))}
      {rest.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button type="button" className={tag} aria-label={`另外 ${rest.length} 个使用位置`}>
              +{rest.length}
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            {rest.map(({ id, name, icon: Icon, open }) => (
              <DropdownMenuItem key={id} onSelect={open}>
                {Icon && <Icon />}
                {name}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </span>
  )
}
