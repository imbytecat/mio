import { ChevronRightIcon } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'

import { scrollTo } from '@/lib/intent'
import { cn } from '@/lib/utils'

/** Settings that few need, folded away under a line that says what they are. */
export function Fold({
  title,
  summary,
  set,
  forceOpen = false,
  asked = 0,
  children,
  className,
}: {
  title: string
  /** What there is to set in it. */
  summary: ReactNode
  /** What is set, which stands out. */
  set?: ReactNode
  /** Shows what is wrong in it. */
  forceOpen?: boolean | undefined
  /** How often someone was sent to it, which opens it each time. */
  asked?: number
  children: ReactNode
  className?: string | undefined
}) {
  const [open, setOpen] = useState(forceOpen)
  // It stays open once that is put right, for whoever is at work in it.
  if (forceOpen && !open) setOpen(true)
  const [answered, setAnswered] = useState(0)
  if (asked !== answered) {
    setAnswered(asked)
    setOpen(true)
  }
  const fold = useRef<HTMLDivElement>(null)
  const pressed = useRef(false)
  // Whoever opens it wants to see what is in it, also at the end of a page.
  useEffect(() => {
    if (open && pressed.current) scrollTo(fold.current, 'nearest')
  }, [open])
  return (
    <div ref={fold} className={cn('grid grid-cols-1 border-t pt-4', className)}>
      <button
        type="button"
        onClick={() => {
          pressed.current = true
          setOpen(!open)
        }}
        aria-expanded={open}
        className="flex min-w-0 items-center gap-1.5 rounded-sm text-left text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
      >
        <ChevronRightIcon
          className={cn(
            'size-4 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-90',
          )}
        />
        <span className="shrink-0">{title}</span>
        <span
          className={cn(
            'truncate text-xs font-normal',
            set ? 'text-brand' : 'text-muted-foreground',
          )}
        >
          {set || summary}
        </span>
      </button>
      {open && <div className="grid grid-cols-1 gap-5 pt-4">{children}</div>}
    </div>
  )
}
