import { CheckIcon, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** The mark of what is ticked in a list, which is ticked itself instead of a box. */
export function Tick({ on }: { on: boolean }) {
  return (
    <span
      className={cn(
        'grid size-4 shrink-0 place-items-center rounded border',
        on && 'border-brand bg-brand text-brand-foreground',
      )}
    >
      {on && <CheckIcon className="size-3" />}
    </span>
  )
}

/** One of several things to tick: what it is, and a note about it. */
export function Check({
  icon: Icon,
  label,
  note,
  on,
  some = false,
  disabled = false,
  onToggle,
  className,
}: {
  icon?: LucideIcon | undefined
  label: ReactNode
  note?: ReactNode
  on: boolean
  /** It is of several things, and not all of them are. */
  some?: boolean
  disabled?: boolean
  onToggle: (on: boolean) => void
  className?: string
}) {
  return (
    <label
      className={cn(
        'flex min-w-0 flex-1 items-center gap-3 px-3 py-2.5 text-sm',
        disabled ? 'text-muted-foreground' : 'cursor-pointer hover:bg-muted/60',
        className,
      )}
    >
      <input
        type="checkbox"
        className="size-4 shrink-0 accent-brand"
        ref={(box) => {
          // There is no attribute for that.
          if (box) box.indeterminate = on && some
        }}
        checked={on}
        disabled={disabled}
        onChange={(e) => onToggle(e.target.checked)}
      />
      <span className="flex min-w-0 flex-1 items-center gap-2">
        {Icon && <Icon className="size-4 shrink-0 text-muted-foreground" />}
        <span className="truncate">{label}</span>
      </span>
      {note && <span className="shrink-0 text-xs text-muted-foreground">{note}</span>}
    </label>
  )
}
