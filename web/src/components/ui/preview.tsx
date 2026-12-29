import type { ReactNode } from 'react'

import { Spinner } from './misc'

/** What comes of the form beside it: ways to look through it on top, then the list itself. */
export function Preview({
  title,
  format,
  busy,
  count,
  controls,
  message,
  children,
}: {
  title: string
  /** What the input was recognized as. */
  format?: string | undefined
  busy: boolean
  /** How much there is, or how much of it is shown, unless the controls say it. */
  count?: string | undefined
  controls?: ReactNode
  /** What there is to say about it. */
  message?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
      <div className="grid min-w-0 grid-cols-1 gap-3 p-3">
        <div className="flex min-w-0 items-center gap-2">
          <h3 className="shrink-0 text-sm font-semibold">{title}</h3>
          {format && (
            <span
              className="truncate text-xs text-muted-foreground"
              aria-label={`输入格式 · ${format}`}
            >
              {format}
            </span>
          )}
          {busy && <Spinner className="size-3.5 shrink-0" />}
          <span
            className="ml-auto shrink-0 text-xs text-muted-foreground tabular-nums"
            aria-live="polite"
          >
            {count}
          </span>
        </div>
        {controls}
      </div>
      {message && (
        <div className="max-h-32 shrink-0 overflow-auto border-t px-3 py-2 text-xs leading-relaxed">
          {message}
        </div>
      )}
      {children}
    </section>
  )
}

/** Where the rows of a preview would be. */
export function NothingToShow({ children }: { children: ReactNode }) {
  return (
    <div className="grid min-h-20 place-items-center p-5 text-center text-sm text-muted-foreground">
      {children}
    </div>
  )
}

/** The part of a preview that scrolls. */
export const PREVIEW_LIST = 'min-h-0 flex-1 overflow-y-auto overscroll-contain border-t'
