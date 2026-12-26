import { Mono } from '@/components/ui/misc'
import { useRest } from '@/components/ui/rest'
import { formatCount } from '@/lib/utils'

/** Lines left out for the same reason. The server sends the first of them. */
export function LinesLeftOut({
  lines,
  count,
  hint = '',
}: {
  lines: string[]
  /** How many there are of them. */
  count: number
  /** Where those are that the server did not send. */
  hint?: string
}) {
  const { shown, more } = useRest(lines.length, 3, { unit: '行' })
  return (
    <>
      <div className="grid grid-cols-1 gap-0.5">
        {lines.slice(0, shown).map((line, i) => (
          <Mono key={i} className="truncate text-xs text-muted-foreground" title={line}>
            {line}
          </Mono>
        ))}
      </div>
      {more}
      {shown === lines.length && count > lines.length && (
        <span className="text-xs text-muted-foreground">
          另有 {formatCount(count - lines.length)} 行{hint}
        </span>
      )}
    </>
  )
}
