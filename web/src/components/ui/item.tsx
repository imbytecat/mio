import { ChevronRightIcon, type LucideIcon } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** A card of Items. */
export function Items({ className, ...props }: ComponentProps<'ul'>) {
  return (
    <ul
      className={cn(
        'min-w-0 divide-y overflow-hidden rounded-xl border bg-card shadow-xs',
        className,
      )}
      {...props}
    />
  )
}

/**
 * What there is to know about something, in lines that break between two facts
 * only. Each has its dot before it, which is out of sight where a line starts.
 */
export function Facts({ of }: { of: ReactNode[] }) {
  return (
    <span className="block overflow-hidden">
      <span className="-ml-[0.85em] flex flex-wrap items-baseline">
        {of.filter(Boolean).map((fact, i) => (
          <span
            key={i}
            className="flex max-w-full before:w-[0.85em] before:shrink-0 before:text-center before:content-['·']"
          >
            <span className="min-w-0">{fact}</span>
          </span>
        ))}
      </span>
    </span>
  )
}

/**
 * One thing of a list, whatever the list is of: what it is on the left, what
 * can be done with it on the right.
 */
export function Item({
  icon: Icon,
  name,
  marks,
  detail,
  aside,
  actions,
  lead,
  stacked = false,
  onOpen,
  open,
  children,
  className,
  ...props
}: Omit<ComponentProps<'li'>, 'onToggle'> & {
  icon?: LucideIcon
  name: ReactNode
  /** Badges and notes behind the name. */
  marks?: ReactNode
  detail?: ReactNode
  /** Said on wide screens only. */
  aside?: ReactNode
  /** Buttons, and a menu for the rest. */
  actions?: ReactNode
  /** Actions as wide as these go below the text on phones. */
  stacked?: boolean
  /** Before everything else, such as a grip. */
  lead?: ReactNode
  /** A click on what it is. */
  onOpen?: (() => void) | undefined
  /** Whether what is below it is shown, for one that has something there. */
  open?: boolean | undefined
}) {
  const about = (
    <>
      {Icon && (
        <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground">
          <Icon className="size-4.5" />
        </span>
      )}
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="min-w-0 truncate text-sm font-medium">{name}</span>
          {marks}
          {open !== undefined && (
            <ChevronRightIcon
              className={cn(
                'size-3.5 shrink-0 text-muted-foreground transition-transform',
                open && 'rotate-90',
              )}
            />
          )}
        </span>
        {detail && (
          <span className="min-w-0 text-xs leading-relaxed text-muted-foreground wrap-anywhere">
            {detail}
          </span>
        )}
      </span>
    </>
  )
  const look = 'flex min-w-0 flex-1 items-center gap-3 text-left'
  return (
    <li className={cn('min-w-0', className)} {...props}>
      <div
        className={cn(
          'flex min-w-0 items-center gap-2 px-3 py-3 sm:gap-3 sm:px-4',
          stacked && 'max-sm:flex-wrap',
        )}
      >
        {lead && <span className="-ml-2 flex shrink-0 sm:-mr-1.5">{lead}</span>}
        {onOpen ? (
          <button
            type="button"
            aria-expanded={open}
            onClick={onOpen}
            className={cn(
              look,
              'rounded-md outline-none focus-visible:ring-[3px] focus-visible:ring-ring/30',
            )}
          >
            {about}
          </button>
        ) : (
          <div className={look}>{about}</div>
        )}
        {aside && (
          <span className="hidden max-w-64 shrink-0 truncate text-xs text-muted-foreground sm:block">
            {aside}
          </span>
        )}
        {actions && (
          <div
            className={cn(
              '-mr-1 flex shrink-0 items-center gap-0.5',
              stacked && ['max-sm:mr-0 max-sm:w-full', lead ? 'max-sm:pl-17' : 'max-sm:pl-12'],
            )}
          >
            {actions}
          </div>
        )}
      </div>
      {children}
    </li>
  )
}
