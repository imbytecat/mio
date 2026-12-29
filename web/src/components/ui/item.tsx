import type { LucideIcon } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'

import { cn } from '@/lib/utils'

import { Dot } from './misc'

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
 * One that has `data-wide` is left out on phones.
 */
export function Facts({ of }: { of: ReactNode[] }) {
  return (
    <span className="block overflow-hidden">
      <span className="-ml-[0.85em] flex flex-wrap items-baseline">
        {of.filter(Boolean).map((fact, i) => (
          <span
            key={i}
            className="flex max-w-full before:w-[0.85em] before:shrink-0 before:text-center before:content-['·'] max-sm:has-data-wide:hidden"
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
 * can be done with it on the right. What is below it can begin where its text
 * does, at `--inset`.
 */
export function Item({
  icon: Icon,
  tile,
  dot,
  name,
  off,
  marks,
  note,
  detail,
  aside,
  actions,
  lead,
  stacked = false,
  onOpen,
  children,
  className,
  ...props
}: Omit<ComponentProps<'li'>, 'onToggle'> & {
  icon?: LucideIcon
  /** What it has for one, such as an initial. */
  tile?: ReactNode
  /** How it is, at a glance. */
  dot?: Omit<ComponentProps<typeof Dot>, 'className'> | undefined
  name: ReactNode
  /** The mark that says so when it is switched off. */
  off?: ReactNode
  /** Badges behind the name. */
  marks?: ReactNode
  /** What it is for, behind the name or below it, as there is room. */
  note?: ReactNode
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
}) {
  const look = Icon ? (
    <span className="grid size-9 place-items-center rounded-lg bg-muted text-muted-foreground">
      <Icon className={cn('size-4.5', off && 'opacity-50')} />
    </span>
  ) : (
    tile
  )
  const about = (
    <>
      {look && (
        <span className="relative shrink-0">
          {look}
          {dot && (
            <Dot
              {...(off ? { tone: 'gray' } : dot)}
              className="absolute -right-0.5 -bottom-0.5 size-2.5 ring-2 ring-card"
            />
          )}
        </span>
      )}
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <span className="flex max-w-full min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
            <span
              className={cn('min-w-0 truncate text-sm font-medium', off && 'text-muted-foreground')}
            >
              {name}
            </span>
            {off}
            {marks}
          </span>
          {note && (
            <span className="line-clamp-2 min-w-0 text-xs leading-relaxed text-muted-foreground">
              {note}
            </span>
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
  const row = 'flex min-w-0 flex-1 items-center gap-3 text-left'
  return (
    <li
      className={cn('min-w-0', lead ? '[--inset:5.125rem]' : '[--inset:4rem]', className)}
      {...props}
    >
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
            onClick={onOpen}
            className={cn(
              row,
              'rounded-md outline-none focus-visible:ring-[3px] focus-visible:ring-ring/30',
            )}
          >
            {about}
          </button>
        ) : (
          <div className={row}>{about}</div>
        )}
        {aside && (
          <span className="hidden shrink-0 text-xs text-muted-foreground sm:block">{aside}</span>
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
