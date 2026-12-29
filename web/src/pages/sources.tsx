import {
  GlobeIcon,
  LibraryBigIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  ServerIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo, useState } from 'react'

import { InUse } from '@/components/library/in-use'
import { alone, formOf, type SourceForm } from '@/components/library/model'
import { typeLabel } from '@/components/library/node'
import { NodeFacts, NodeLines } from '@/components/library/node-list'
import { RefreshAll } from '@/components/library/refresh-all'
import { SourceSheet } from '@/components/library/source-sheet'
import { StatusText, Usage } from '@/components/library/source-status'
import { switchSource, useSources } from '@/components/library/use-library'
import { UsedBy } from '@/components/library/used-by'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import { Item, Items } from '@/components/ui/item'
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  MoreMenu,
  SwitchItem,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Empty, Off, SectionHeader } from '@/components/ui/misc'
import { Page, Toolbar } from '@/components/ui/page'
import { DRAGGED, Grip, SortableList, useRow } from '@/components/ui/sortable'
import { useIntentOf } from '@/lib/intent'
import { cacheOf } from '@/lib/library'
import type { Source, SourceKind } from '@/lib/types'
import { finds, formatCount } from '@/lib/utils'

/** A source as the list shows it. */
interface Entry {
  src: Source
  form: SourceForm
}

/** The places of the nodes that a search finds in a source; null when it finds neither them nor it. */
function search({ src, form }: Entry, query: string): number[] | null {
  if (finds(query, src.name, src.key)) return []
  const found = [...form.nodes.keys()].filter((i) => {
    const { name, server, type } = form.nodes[i]!.summary
    return finds(query, name, server, type, typeLabel(type))
  })
  return found.length > 0 ? found : null
}

function Row({
  entry: { src, form },
  found,
  sortable,
  busy,
  onOpen,
  onRefresh,
  onRemove,
}: {
  entry: Entry
  /** The nodes of it that a search found. */
  found: number[]
  sortable: boolean
  busy: boolean
  onOpen: (node?: number) => void
  onRefresh: () => void
  onRemove: () => void
}) {
  const remote = src.kind === 'subscription'
  const off = Boolean(src.disabled)
  const only = alone(form)
  const { row, grip, dragging } = useRow(src.id, !sortable)
  return (
    <Item
      {...row}
      className={dragging ? DRAGGED : ''}
      lead={sortable && <Grip grip={grip} label={`调整“${src.name}”的顺序`} />}
      icon={remote ? GlobeIcon : ServerIcon}
      dot={cacheOf(src, busy)}
      name={src.name}
      off={off && <Off />}
      detail={
        only ? (
          <NodeFacts {...form.nodes[0]!.summary} />
        ) : (
          <StatusText state={src.state} proxy={Boolean(src.proxy)} busy={busy} />
        )
      }
      aside={<UsedBy entry={src} page="proxies" none="未使用" />}
      onOpen={() => onOpen()}
      actions={
        <>
          {remote && !off && (
            <Tooltip content="立即更新">
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={onRefresh}
                disabled={busy}
                aria-label={`更新“${src.name}”`}
              >
                <RefreshCwIcon className={busy ? 'animate-spin' : ''} />
              </Button>
            </Tooltip>
          )}
          <MoreMenu label={`管理“${src.name}”`}>
            <DropdownMenuItem onSelect={() => onOpen()}>
              <PencilIcon />
              编辑
            </DropdownMenuItem>
            <SwitchItem off={off} onSwitch={(off) => void switchSource(src, off)} />
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={onRemove}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </MoreMenu>
        </>
      }
    >
      <Usage state={src.state} className={off ? 'opacity-50' : ''} />
      {!only && found.length > 0 && (
        <ul className="max-h-80 divide-y overflow-y-auto border-t bg-muted/20">
          {found.map((i) => {
            const { summary, key } = form.nodes[i]!
            return (
              <li key={key}>
                <button
                  type="button"
                  onClick={() => onOpen(i)}
                  className="grid w-full min-w-0 gap-0.5 py-2 pr-4 pl-4 text-left outline-none hover:bg-muted focus-visible:bg-muted sm:pl-(--inset)"
                >
                  <NodeLines summary={summary} />
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </Item>
  )
}

const KINDS: { kind: SourceKind; title: string }[] = [
  { kind: 'subscription', title: '订阅' },
  { kind: 'nodes', title: '自建节点' },
]

/** The node library: every subscription and set of nodes, whichever profiles use them. */
export function SourcesPage() {
  const { library, list, sorting, refresh, refreshing, remove } = useSources()
  // The source being edited; null while adding one.
  const [sheet, setSheet] = useState<{ source: Source | null; node?: number | undefined } | null>(
    null,
  )
  const [inUse, setInUse] = useState<Source | null>(null)
  const [query, setQuery] = useState('')
  const forms = useMemo(
    () => new Map(library.data?.map((src) => [src, formOf(src)])),
    [library.data],
  )
  const shown = list.flatMap((src) => {
    const entry: Entry = { src, form: forms.get(src)! }
    const found = search(entry, query)
    return found ? [{ entry, found }] : []
  })

  useIntentOf('add-nodes', () => setSheet({ source: null }))

  const add = (
    <Button size="sm" onClick={() => setSheet({ source: null })}>
      <PlusIcon />
      添加节点
    </Button>
  )
  return (
    <Page>
      {!library.data ? (
        <Awaiting of={library} className="py-16" />
      ) : list.length === 0 ? (
        <Card>
          <Empty icon={<LibraryBigIcon />} title="还没有节点" action={add}>
            订阅和自己的节点都放在这里，所有配置都可以使用。
          </Empty>
        </Card>
      ) : (
        <>
          <Toolbar>
            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder="搜索名称或服务器"
              aria-label="搜索节点库"
              className="mr-auto min-w-40 flex-1 sm:max-w-xs"
            />
            <RefreshAll
              entries={list.filter((s) => s.kind === 'subscription' && !s.disabled)}
              refresh={refresh}
            />
            {add}
          </Toolbar>
          {KINDS.map(({ kind, title }) => {
            const rows = shown.filter(({ entry }) => entry.src.kind === kind)
            const nodes = rows
              .filter(({ entry }) => !entry.src.disabled)
              .reduce((n, { entry }) => n + entry.src.state.count, 0)
            return (
              rows.length > 0 && (
                <section key={kind} className="grid grid-cols-1 gap-3">
                  <SectionHeader title={title} count={`${formatCount(nodes)} 个节点`} />
                  <SortableList {...sorting(rows.map(({ entry }) => entry.src))}>
                    <Items>
                      {rows.map(({ entry, found }) => (
                        <Row
                          key={entry.src.id}
                          entry={entry}
                          found={found}
                          sortable={rows.length > 1 && !query.trim()}
                          busy={refreshing(entry.src)}
                          onOpen={(node) => setSheet({ source: entry.src, node })}
                          onRefresh={() => refresh.mutate([entry.src.id])}
                          onRemove={() =>
                            entry.src.users.length > 0
                              ? setInUse(entry.src)
                              : void remove(entry.src)
                          }
                        />
                      ))}
                    </Items>
                  </SortableList>
                </section>
              )
            )
          })}
          {shown.length === 0 && (
            <p className="py-6 text-center text-sm text-muted-foreground">没有匹配的来源或节点</p>
          )}
        </>
      )}
      <DialogFor value={sheet} onClose={() => setSheet(null)}>
        {({ source, node }) => (
          <SourceSheet source={source} node={node} onDone={() => setSheet(null)} />
        )}
      </DialogFor>
      <DialogFor value={inUse} onClose={() => setInUse(null)}>
        {(src) => <InUse entry={src} page="proxies" />}
      </DialogFor>
    </Page>
  )
}
