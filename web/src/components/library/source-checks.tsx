import { StatusNote } from '@/components/library/source-status'
import { Check } from '@/components/ui/check'
import type { Source } from '@/lib/types'

import { iconOf } from './model'

/** Sources of the library to tick. */
export function SourceChecks({
  sources,
  selected,
  onChange,
  empty,
}: {
  sources: Source[]
  /** Their ids. */
  selected: string[]
  onChange: (ids: string[]) => void
  /** Said when there is nothing to tick. */
  empty?: string
}) {
  return (
    <div className="grid max-h-[45dvh] divide-y overflow-auto rounded-lg border bg-card">
      {sources.map((source) => (
        <Check
          key={source.id}
          icon={iconOf(source)}
          label={source.name}
          note={<StatusNote of={source} state={source.state} />}
          on={selected.includes(source.id)}
          onToggle={(on) =>
            onChange(on ? [...selected, source.id] : selected.filter((id) => id !== source.id))
          }
        />
      ))}
      {sources.length === 0 && (
        <p className="p-5 text-center text-sm text-muted-foreground">{empty}</p>
      )}
    </div>
  )
}
