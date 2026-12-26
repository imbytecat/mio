import type { ComponentProps } from 'react'
import { Link } from 'wouter'

import { cn } from '@/lib/utils'

/** The column that everything on a page is in, unless the page fills the window. */
export function Page({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      className={cn(
        'mx-auto grid w-full max-w-4xl grid-cols-1 content-start gap-6 px-4 py-6 md:px-6',
        className,
      )}
      {...props}
    />
  )
}

/** One line above a list: its search first, then what can be done with all of it. */
export function Toolbar({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex flex-wrap items-center gap-2', className)} {...props} />
}

/** A line of tabs, and one of them: what is shown is not a choice that a form keeps. */
export const tabs = {
  line: 'flex min-w-0 gap-1 overflow-x-auto border-b',
  tab: (active: boolean) =>
    cn(
      '-mb-px shrink-0 border-b-2 px-3 py-2 text-sm transition-colors outline-none focus-visible:text-foreground',
      active
        ? 'border-foreground font-medium'
        : 'border-transparent text-muted-foreground hover:text-foreground',
    ),
}

/** The parts of a page that have an address each. */
export function Tabs({
  label,
  parts,
  active,
}: {
  label: string
  parts: { href: string; label: string }[]
  /** The address of the one shown. */
  active: string
}) {
  return (
    <nav aria-label={label} className={tabs.line}>
      {parts.map(({ href, label }) => (
        <Link
          key={href}
          href={href}
          aria-current={href === active ? 'page' : undefined}
          className={tabs.tab(href === active)}
        >
          {label}
        </Link>
      ))}
    </nav>
  )
}
