import { Checks } from '@/components/ui/checks'
import { expired, unavailable } from '@/lib/library'
import type { Source } from '@/lib/types'
import { formatCount } from '@/lib/utils'

function noteOf({ kind, state }: Source) {
  const nodes = `${formatCount(state.count)} 个节点`
  if (kind === 'nodes') return `自建 · ${nodes}`
  if (unavailable(state)) return <span className="text-destructive">订阅 · 下载失败</span>
  if (expired(state)) return <span className="text-warning">订阅 · 已到期</span>
  return `订阅 · ${state.status === 'pending' ? '正在下载…' : nodes}`
}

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
  empty?: string
}) {
  return (
    <Checks
      className="max-h-[45dvh]"
      items={sources.map((s) => ({
        value: s.id,
        label: s.name,
        note: noteOf(s),
      }))}
      selected={selected}
      onToggle={(id, on) => onChange(on ? [...selected, id] : selected.filter((s) => s !== id))}
      {...(empty && { empty })}
    />
  )
}
