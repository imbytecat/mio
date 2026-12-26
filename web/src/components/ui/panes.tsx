import { useState, type ReactNode } from 'react'

import { cn } from '@/lib/utils'

import { tabs } from './page'

/** The width of a sheet that has Panes. */
export const WIDE = 'md:max-w-[min(72rem,calc(100vw-1rem))]'

/**
 * Settings next to what they lead to, each scrolling on its own; on phones
 * one of them at a time.
 */
export function Panes({
  labels,
  children,
  result,
}: {
  labels: { settings: string; result: string }
  children: ReactNode
  result: ReactNode
}) {
  const [shown, setShown] = useState<'settings' | 'result'>('settings')
  // The one that is not shown stays laid out, so that it keeps its place.
  const place = (pane: typeof shown) =>
    cn('min-w-0 max-md:col-start-1 max-md:row-start-1', shown !== pane && 'max-md:invisible')
  return (
    <div className="flex min-h-0 flex-1 flex-col">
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
      <div className="grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(0,1fr)] md:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]">
        <div className={cn('overflow-y-auto overscroll-contain p-5', place('settings'))}>
          {children}
        </div>
        <div className={cn('min-h-0 p-4 md:border-l md:bg-muted/25', place('result'))}>
          {result}
        </div>
      </div>
    </div>
  )
}
