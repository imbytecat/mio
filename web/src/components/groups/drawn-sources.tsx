import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { iconOf } from '@/components/library/model'
import { StatusNote } from '@/components/library/source-status'
import { useProviders } from '@/components/library/use-providers'
import { Check } from '@/components/ui/check'
import { Grip, SortableList, useRow, useRowIds } from '@/components/ui/sortable'
import { isOff } from '@/lib/config'
import { queries } from '@/lib/query'
import type { Source, SourceState } from '@/lib/types'
import { cn } from '@/lib/utils'
import { move } from '@/lib/yaml/values'
import { useEditor } from '@/store/editor'

import {
  drawFrom,
  editGroup,
  inUsualOrder,
  listAt,
  putInUsualOrder,
  removeFromList,
  sourcesOf,
  type GroupView,
} from './model'

function Row({
  id,
  name,
  there,
  source,
  state,
  off,
  on,
  sorts,
  sortable,
  onToggle,
}: {
  id: string
  name: string
  /** The config has this source. */
  there: boolean
  source: Source | undefined
  state: SourceState | undefined
  /** The source is switched off, here or in the library. */
  off: boolean
  on: boolean
  /** There is room for a grip, whether or not this one has it. */
  sorts: boolean
  sortable: boolean
  onToggle: (on: boolean) => void
}) {
  const { row, grip, dragging } = useRow(id, !sortable)
  return (
    <li
      {...row}
      className={cn(
        'flex items-center border-b bg-card last:border-b-0',
        dragging && 'relative z-10 shadow-md',
      )}
    >
      {sorts && <Grip grip={grip} label={`调整“${name}”的顺序`} className="ml-1" />}
      <Check
        icon={iconOf(source)}
        label={there ? name : <span className="text-destructive">{name}</span>}
        note={
          there ? (
            state && <StatusNote of={{ url: source?.url, state }} off={off} />
          ) : (
            <span className="text-destructive">不存在</span>
          )
        }
        on={on}
        onToggle={onToggle}
        className={cn(sorts && 'pl-2')}
      />
    </li>
  )
}

/**
 * The sources a group can draw nodes from: those it does in the order of their nodes in it, then
 * the others in that of the config.
 */
export function DrawnSources({ group, onPick }: { group: GroupView; onPick: () => void }) {
  const library = useQuery(queries.sources).data
  const states = useEditor((s) => s.inspection?.providers)
  const all = useProviders()
  const providers = useMemo(() => new Map(all.map((p) => [p.key, p])), [all])
  const { use } = group
  const keys = [...use, ...[...providers.keys()].filter((key) => !use.includes(key))]
  const ids = useRowIds(keys)

  const toggle = (i: number, on: boolean) => {
    onPick()
    const key = keys[i]!
    const name = providers.get(key)?.name ?? key
    editGroup(group, `“${group.name}”${on ? '引入' : '移除'}来源“${name}”`, (doc, node) => {
      if (on) drawFrom(doc, node, key)
      else removeFromList(doc, node, 'use', i)
    })
  }
  const restore = () =>
    editGroup(group, `恢复“${group.name}”的默认来源顺序`, (doc, node) => {
      const list = listAt(doc, node, 'use')
      if (list) putInUsualOrder(list, sourcesOf(doc))
    })
  if (keys.length === 0)
    return (
      <p className="rounded-lg border bg-card p-5 text-center text-sm text-muted-foreground">
        暂无来源，请先在“节点”页添加。
      </p>
    )
  return (
    <div className="grid grid-cols-1 gap-2">
      <SortableList
        ids={ids}
        onMove={(from, to) =>
          editGroup(group, `调整“${group.name}”的来源顺序`, (doc, node) => {
            const list = listAt(doc, node, 'use')
            if (list) move(list.items, from, to)
          })
        }
      >
        <ul className="overflow-hidden rounded-lg border">
          {keys.map((key, i) => {
            const provider = providers.get(key)
            const source = library?.find((s) => s.id === provider?.id)
            const state = states?.[key]
            const on = i < use.length
            return (
              <Row
                key={ids[i]}
                id={ids[i]!}
                name={provider?.name ?? key}
                there={provider !== undefined}
                source={source}
                state={state}
                off={Boolean(source?.disabled) || (provider !== undefined && isOff(provider.node))}
                on={on}
                sorts={keys.length > 1}
                sortable={on && use.length > 1}
                onToggle={(on) => toggle(i, on)}
              />
            )
          })}
        </ul>
      </SortableList>
      {!inUsualOrder(use, [...providers.keys()]) && (
        <button
          type="button"
          className="finger justify-self-start text-xs text-brand hover:underline"
          onClick={restore}
        >
          恢复默认顺序
        </button>
      )}
    </div>
  )
}
