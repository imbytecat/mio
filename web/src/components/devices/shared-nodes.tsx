// The nodes others get: what of the library is shared, source by source, down
// to single nodes.
import { useQuery } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { alone, formOf, iconOf, specOf } from '@/components/library/model'
import { typeLabel } from '@/components/library/node'
import { StatusNote } from '@/components/library/source-status'
import { errorOf, usePreview } from '@/components/library/use-preview'
import { Button } from '@/components/ui/button'
import { Check } from '@/components/ui/check'
import { SearchInput } from '@/components/ui/input'
import { queries } from '@/lib/query'
import type { SharedSource, Source } from '@/lib/types'
import { cn, finds } from '@/lib/utils'

/** So many nodes are found at a glance. */
const FEW = 12

/** What is said of nodes that are of no use to anyone else, or not for them. */
const NOT_SHARED = '不支持分享'

/** The nodes of a source, each to be shared or not. */
function Nodes({
  source,
  without,
  onChange,
}: {
  source: Source
  /** The names of those that are not shared; null for none that is. */
  without: string[] | null
  onChange: (without: string[] | null) => void
}) {
  const spec = useMemo(() => specOf(formOf(source)), [source])
  const preview = usePreview(source.id, spec)
  const personal = useQuery(queries.regions).data?.personal
  const [search, setSearch] = useState('')
  const nodes = useMemo(() => {
    const kept = preview.nodes.filter((n) => !n.dropped)
    // Those of the same name go together.
    return [...new Map(kept.map((n) => [n.original ?? n.name, n])).entries()].map(
      ([original, { name, type }]) => ({
        original,
        name,
        type,
        own: personal?.includes(type) ?? false,
      }),
    )
  }, [preview.nodes, personal])
  const all = nodes.filter((n) => !n.own).map((n) => n.original)
  const isOn = (name: string) => without !== null && !without.includes(name)
  const every = all.length > 0 && all.every(isOn)
  const set = (off: string[]) => onChange(all.every((name) => off.includes(name)) ? null : off)
  // What the source does not have at the moment stays as it is.
  const gone = (without ?? []).filter((name) => !all.includes(name))
  const toggle = (name: string, on: boolean) =>
    set([...gone, ...all.filter((other) => (other === name ? !on : !isOn(other)))])

  if (nodes.length === 0)
    return (
      <p className="border-t bg-muted/20 px-4 py-4 text-center text-xs text-muted-foreground">
        {preview.busy ? '正在读取节点…' : errorOf(preview) || '暂无节点'}
      </p>
    )
  const shown = nodes.filter((n) => finds(search, n.name, n.original, n.type, typeLabel(n.type)))
  return (
    <div className="grid grid-cols-1 border-t bg-muted/20">
      <div className="flex items-center gap-2 py-1.5 pr-2 pl-10">
        {nodes.length > FEW ? (
          <SearchInput
            aria-label={`搜索“${source.name}”的节点`}
            placeholder="搜索节点"
            className="min-w-0 flex-1"
            value={search}
            onChange={setSearch}
          />
        ) : (
          <span className="flex-1" />
        )}
        <Button
          size="xs"
          variant="ghost"
          disabled={all.length === 0}
          onClick={() => onChange(every ? null : gone)}
        >
          {every ? '全不选' : '全选'}
        </Button>
      </div>
      <div className="pb-1">
        {shown.map(({ original, name, type, own }) => (
          <Check
            key={original}
            className="py-1.5 pl-10 text-[13px]"
            label={name}
            note={own ? NOT_SHARED : typeLabel(type)}
            on={!own && isOn(original)}
            disabled={own}
            onToggle={(on) => toggle(original, on)}
          />
        ))}
        {shown.length === 0 && (
          <p className="p-3 text-center text-xs text-muted-foreground">没有匹配的节点</p>
        )}
      </div>
    </div>
  )
}

function Row({
  source,
  shared,
  onChange,
}: {
  source: Source
  shared: SharedSource | undefined
  onChange: (shared: SharedSource | undefined) => void
}) {
  const [open, setOpen] = useState(false)
  const personal = useQuery(queries.regions).data?.personal
  const { id, name } = source
  const form = useMemo(() => formOf(source), [source])
  // All others can get new nodes at any time.
  const own =
    form.kind === 'nodes' && form.nodes.every(({ summary }) => personal?.includes(summary.type))
  // Ticked again, it is as it was.
  const [before, setBefore] = useState(shared)
  const change = (without: string[] | null) => {
    if (shared) setBefore(shared)
    onChange(without ? { id, without } : undefined)
  }
  const without = shared?.without ?? []
  // There is nothing to choose from when it is a node on its own.
  const node = without.length === 0 && alone(form) ? form.nodes[0]!.summary : undefined
  return (
    <div>
      {/* It stays in sight above its nodes, of which there may be hundreds. */}
      <div className="sticky top-0 z-10 flex items-center gap-1 bg-card pr-1.5">
        <Check
          icon={iconOf(source)}
          label={name}
          note={
            own ? (
              NOT_SHARED
            ) : without.length > 0 ? (
              `已排除 ${without.length} 个`
            ) : node && !source.disabled ? (
              typeLabel(node.type)
            ) : (
              <StatusNote of={source} state={source.state} />
            )
          }
          on={shared !== undefined}
          some={without.length > 0}
          disabled={own && !shared}
          onToggle={(on) => change(on ? (before?.without ?? []) : null)}
        />
        <Button
          size="icon-xs"
          variant="ghost"
          className={cn('text-muted-foreground', node && 'invisible')}
          aria-expanded={open}
          aria-label={`选择“${name}”的节点`}
          onClick={() => setOpen(!open)}
        >
          <ChevronDownIcon className={cn('transition-transform', open && 'rotate-180')} />
        </Button>
      </div>
      {open && !node && (
        <Nodes source={source} without={shared ? without : null} onChange={change} />
      )}
    </div>
  )
}

/** The sources of the library, to share with all of their nodes or some. */
export function SharedNodes({
  library,
  shared,
  onChange,
}: {
  library: Source[]
  shared: SharedSource[]
  /** They come in the order of the library. */
  onChange: (shared: SharedSource[]) => void
}) {
  const of = (id: string) => shared.find((s) => s.id === id)
  return (
    <div className="grid max-h-[50dvh] grid-cols-1 divide-y overflow-auto overscroll-contain rounded-lg border bg-card">
      {library.map((source) => (
        <Row
          key={source.id}
          source={source}
          shared={of(source.id)}
          onChange={(next) =>
            onChange(library.flatMap(({ id }) => (id === source.id ? next : of(id)) ?? []))
          }
        />
      ))}
    </div>
  )
}
