import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

/** One of several things to pick, or to leave out. */
export function Chip({
  on,
  exclude = false,
  className,
  ...props
}: Omit<ComponentProps<'button'>, 'type'> & {
  on: boolean
  /** Picked means left out. */
  exclude?: boolean
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      className={cn(
        'h-7 rounded-md px-2 text-xs transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40 disabled:opacity-50',
        !on &&
          'text-muted-foreground ring-1 ring-border ring-inset hover:bg-muted hover:text-foreground',
        on && (exclude ? 'tone tone-red line-through' : 'tone tone-blue'),
        className,
      )}
      {...props}
    />
  )
}
