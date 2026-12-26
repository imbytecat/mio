import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** Things to tick any number of. */
export function Checks({
  items,
  selected,
  onToggle,
  empty,
  className,
}: {
  items: { value: string; label: ReactNode; note?: ReactNode }[]
  selected: readonly string[]
  onToggle: (value: string, on: boolean) => void
  /** Said when there is nothing to tick. */
  empty?: string
  className?: string
}) {
  return (
    <div className={cn('divide-y overflow-auto rounded-lg border bg-card', className)}>
      {items.map(({ value, label, note }) => (
        <label
          key={value}
          className="flex cursor-pointer items-center gap-3 px-3 py-2.5 text-sm hover:bg-muted/60"
        >
          <input
            type="checkbox"
            className="size-4 shrink-0 accent-brand"
            checked={selected.includes(value)}
            onChange={(e) => onToggle(value, e.target.checked)}
          />
          <span className="min-w-0 flex-1 truncate">{label}</span>
          {note && <span className="shrink-0 text-xs text-muted-foreground">{note}</span>}
        </label>
      ))}
      {items.length === 0 && (
        <p className="p-5 text-center text-sm text-muted-foreground">{empty}</p>
      )}
    </div>
  )
}
