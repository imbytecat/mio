import { Command as C, useCommandState } from 'cmdk'
import { SearchIcon } from 'lucide-react'
import type { ComponentProps } from 'react'

import { cn, finds } from '@/lib/utils'

/**
 * How well an item fits a search: not at all unless every word is there, and best when a text begins
 * with it. One with keywords is found by those, as what tells it from the others is not on the screen.
 */
export function fits(value: string, search: string, keywords: string[] = []): number {
  const texts = keywords.length > 0 ? keywords : [value]
  if (!finds(search, ...texts)) return 0
  const start = search.trim().toLowerCase()
  return texts.some((text) => text.toLowerCase().startsWith(start)) ? 1 : 0.5
}

/** What is typed, for something in the Command around it. */
export const useSearch = () => useCommandState((s) => s.search)

export function Command({ className, ...props }: ComponentProps<typeof C>) {
  return (
    <C
      filter={fits}
      className={cn(
        'flex h-full w-full flex-col overflow-hidden rounded-lg bg-popover text-popover-foreground',
        className,
      )}
      {...props}
    />
  )
}

export function CommandInput({ className, ...props }: ComponentProps<typeof C.Input>) {
  return (
    <div className="flex items-center gap-2 border-b px-3">
      <SearchIcon className="size-4 shrink-0 text-muted-foreground" />
      <C.Input
        className={cn(
          'flex h-10 w-full bg-transparent py-3 text-sm outline-none placeholder:text-muted-foreground disabled:opacity-50',
          className,
        )}
        {...props}
      />
    </div>
  )
}

/**
 * For the list of a popover, which stays as long as when it opened: over its button, the popover
 * would jump about while someone types what to find.
 */
export const keepHeight = (list: HTMLElement | null) => {
  if (list) list.style.minHeight = `${list.offsetHeight}px`
}

export function CommandList({ className, ...props }: ComponentProps<typeof C.List>) {
  return (
    <C.List
      label="选项"
      className={cn('max-h-80 scroll-py-1 overflow-x-hidden overflow-y-auto', className)}
      {...props}
    />
  )
}

export function CommandEmpty(props: ComponentProps<typeof C.Empty>) {
  return <C.Empty className="py-6 text-center text-sm text-muted-foreground" {...props} />
}

export function CommandGroup({ className, ...props }: ComponentProps<typeof C.Group>) {
  return (
    <C.Group
      className={cn(
        'overflow-hidden p-1 text-foreground [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-xs [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-muted-foreground',
        className,
      )}
      {...props}
    />
  )
}

export function CommandItem({ className, ...props }: ComponentProps<typeof C.Item>) {
  return (
    <C.Item
      className={cn(
        'relative flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-sm outline-none select-none data-[disabled=true]:pointer-events-none data-[disabled=true]:opacity-50 data-[selected=true]:bg-accent data-[selected=true]:text-accent-foreground [&>svg]:size-4 [&>svg]:shrink-0 [&>svg]:text-muted-foreground',
        className,
      )}
      {...props}
    />
  )
}
