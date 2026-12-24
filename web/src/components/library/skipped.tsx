import { Mono } from '@/components/ui/misc'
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
  if (skipped.length === 0) return null
  return (
    <div className="grid grid-cols-1 gap-1 text-xs text-muted-foreground">
      <span>{intro}</span>
      <ul className="grid grid-cols-1 gap-0.5">
        {skipped.slice(0, limit).map((s, i) => (
          <li key={i} className="flex min-w-0 items-baseline gap-2">
            <Mono className="min-w-0 truncate text-xs text-foreground" title={s.text}>
              {s.text || `第 ${s.line} 行`}
            </Mono>
            <span className="shrink-0">{s.reason}</span>
          </li>
        ))}
        {skipped.length > limit && <li>另有 {skipped.length - limit} 项</li>}
      </ul>
    </div>
  )
}
