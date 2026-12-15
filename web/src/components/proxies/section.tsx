import { AlertCircleIcon, AlertTriangleIcon } from 'lucide-react'
import type { ReactNode } from 'react'

import type { Diagnostic } from '@/lib/types'
import { cn } from '@/lib/utils'

/** Title, count, a line of explanation and actions above a section. */
export function SectionHeader({
  title,
  count,
  description,
  actions,
  className,
}: {
  title: ReactNode
  count?: ReactNode
  description?: ReactNode
  actions?: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-wrap items-end justify-between gap-x-4 gap-y-2', className)}>
      <div className="min-w-0">
        <h2 className="flex items-baseline gap-2 text-[15px] font-semibold tracking-tight">
          {title}
          {count !== undefined && (
            <span className="text-sm font-normal text-muted-foreground tabular">{count}</span>
          )}
        </h2>
        {description && (
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">{description}</p>
        )}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

/** Checker findings for one entry. */
export function Problems({ items, className }: { items: Diagnostic[]; className?: string }) {
  if (items.length === 0) return null
  return (
    <ul className={cn('grid gap-1', className)}>
      {items.map((d, i) => (
        <li key={i} className="flex items-start gap-1.5 text-xs leading-relaxed">
          {d.level === 'error' ? (
            <AlertCircleIcon className="mt-0.5 size-3.5 shrink-0 text-destructive" />
          ) : (
            <AlertTriangleIcon className="mt-0.5 size-3.5 shrink-0 text-warning" />
          )}
          <span className={d.level === 'error' ? 'text-destructive' : 'text-muted-foreground'}>
            {d.message}
          </span>
        </li>
      ))}
    </ul>
  )
}
