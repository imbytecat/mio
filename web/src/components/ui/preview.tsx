import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'

import { Spinner } from './misc'

/** What there is around a list that is made from a form. */
export interface PreviewFrame {
  /** What the input was recognized as. */
  format?: string | undefined
  /** What there is to say about it. */
  message?: ReactNode
  /** Something else about the same, to look at instead. */
  other?:
    | {
        title: string
        shown: boolean
        onShow: (shown: boolean) => void
        /** What can be done with it. */
        aside?: ReactNode
        body: ReactNode
      }
    | undefined
  /** What goes with either of them. */
  below?: ReactNode
}

/** What comes of the form beside it: ways to look through it on top, then the list itself. */
export function Preview({
  title,
  format,
  busy,
  count,
  controls,
  message,
  other,
  below,
  children,
}: PreviewFrame & {
  title: string
  busy: boolean
  /** How much there is, or how much of it is shown, unless the controls say it. */
  count?: string | undefined
  controls?: ReactNode
  children: ReactNode
}) {
  const covered = other?.shown ?? false
  // The one that is not shown stays laid out, so that it keeps its place.
  const place = (shown: boolean) =>
    cn('col-start-1 row-start-1 flex min-h-0 min-w-0 flex-col', !shown && 'invisible')
  return (
    <section className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
      <div className="flex h-11 min-w-0 shrink-0 items-center gap-2 px-3">
        {other ? (
          <div role="tablist" className="flex shrink-0 gap-3.5">
            {[false, true].map((it) => (
              <button
                key={String(it)}
                type="button"
                role="tab"
                aria-selected={covered === it}
                onClick={() => other.onShow(it)}
                className="finger rounded-sm text-sm font-semibold text-muted-foreground/75 transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 aria-selected:text-foreground"
              >
                {it ? other.title : title}
              </button>
            ))}
          </div>
        ) : (
          <h3 className="shrink-0 text-sm font-semibold">{title}</h3>
        )}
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
          {!covered && count}
        </span>
        {covered && other?.aside}
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(0,1fr)]">
        <div className={place(!covered)}>
          {controls && <div className="grid min-w-0 grid-cols-1 gap-3 px-3 pb-3">{controls}</div>}
          {message && (
            <div className="max-h-32 shrink-0 overflow-auto border-t px-3 py-2 text-xs leading-relaxed">
              {message}
            </div>
          )}
          {children}
        </div>
        {other && <div className={place(covered)}>{other.body}</div>}
      </div>
      {below}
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
