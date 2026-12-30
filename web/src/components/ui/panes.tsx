import { useState, type ReactNode } from 'react'

import { cn } from '@/lib/utils'

import { tabs } from './page'

/** The width of a sheet whose Panes have a result. */
export const WIDE = 'md:max-w-[min(72rem,calc(100vw-1rem))]'

/**
 * Settings next to what they lead to, each scrolling on its own; on phones
 * one of them at a time. Without a result, the settings have all the room.
 */
export function Panes({
  labels,
  children,
  result,
  asked = 0,
}: {
  labels: { settings: string; result: string }
  children: ReactNode
  result?: ReactNode
  /** How often there was a result that someone waited for, which is shown each time. */
  asked?: number
}) {
  const [chosen, setShown] = useState<'settings' | 'result'>('settings')
  const [answered, setAnswered] = useState(asked)
  if (asked !== answered) {
    setAnswered(asked)
    setShown('result')
  }
  const shown = result ? chosen : 'settings'
  // The one that is not shown stays laid out, so that it keeps its place.
  const place = (pane: typeof shown) =>
    cn('min-w-0 max-md:col-start-1 max-md:row-start-1', shown !== pane && 'max-md:invisible')
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {result && (
        <div role="tablist" className={cn(tabs.line, 'shrink-0 px-2 md:hidden')}>
          {(['settings', 'result'] as const).map((pane) => (
            <button
              key={pane}
              type="button"
              role="tab"
              aria-selected={shown === pane}
              onClick={() => setShown(pane)}
              className={tabs.tab(shown === pane)}
            >
              {labels[pane]}
            </button>
          ))}
        </div>
      )}
      <div
        className={cn(
          'grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(0,1fr)]',
          // Of the window, so that the settings keep their width while the sheet gets wide.
          result && 'md:grid-cols-[min(33rem,46vw)_minmax(0,1fr)]',
        )}
      >
        <div className={cn('overflow-y-auto overscroll-contain p-5', place('settings'))}>
          {children}
        </div>
        {result && (
          <div className={cn('min-h-0 p-4 md:border-l md:bg-muted/25', place('result'))}>
            {result}
          </div>
        )}
      </div>
    </div>
  )
}
