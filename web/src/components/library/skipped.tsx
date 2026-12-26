import { Mono } from '@/components/ui/misc'
import { useRest } from '@/components/ui/rest'
import type { Skipped } from '@/lib/types'

/** What a text or a subscription has that did not become a node, and why. */
export function SkippedNodes({
  skipped,
  intro,
  limit = 3,
}: {
  skipped: Skipped[]
  intro: string
  limit?: number
}) {
  const { shown, more } = useRest(skipped.length, limit)
  if (skipped.length === 0) return null
  return (
    <div className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
      <span>{intro}</span>
      <ul className="grid grid-cols-1 gap-0.5">
        {skipped.slice(0, shown).map((s, i) => (
          <li key={i} className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <Mono className="max-w-full truncate text-xs text-foreground" title={s.text}>
              {s.text || `第 ${s.line} 行`}
            </Mono>
            <span>{s.reason}</span>
          </li>
        ))}
      </ul>
      {more}
    </div>
  )
}
