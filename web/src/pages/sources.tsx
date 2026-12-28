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
import { StatusText, UsageBlock } from '@/components/library/source-status'
import { useSources } from '@/components/library/use-library'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import { Item, Items } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Tooltip } from '@/components/ui/menu'
import { Card, Empty, SectionHeader } from '@/components/ui/misc'
import { Page, Toolbar } from '@/components/ui/page'
import { useIntentOf } from '@/lib/intent'
import type { Source, SourceKind } from '@/lib/types'
import { finds, formatCount } from '@/lib/utils'

/** A source as the list shows it. */
interface Entry {
  src: Source
  form: SourceForm
}

/** The places of the nodes that a search finds in a source; null when it finds neither them nor it. */
function search({ src, form }: Entry, query: string): number[] | null {
  if (finds(query, src.name)) return []
  const found = [...form.nodes.keys()].filter((i) => {
    const { name, server, type } = form.nodes[i]!.summary
    return finds(query, name, server, type, typeLabel(type))
  })
  return found.length > 0 ? found : null
}

function Row({
  entry: { src, form },
  found,
  busy,
  onOpen,
  onRefresh,
  onRemove,
}: {
  entry: Entry
  /** The nodes of it that a search found. */
  found: number[]
  busy: boolean
  onOpen: (node?: number) => void
  onRefresh: () => void
  onRemove: () => void
}) {
  const remote = src.kind === 'subscription'
  const only = alone(form)
  return (
    <Item
      icon={remote ? GlobeIcon : ServerIcon}
      name={src.name}
      detail={
        only ? (
          <NodeFacts {...form.nodes[0]!.summary} />
        ) : (
          <StatusText state={src.state} proxy={Boolean(src.proxy)} />
        )
      }
      aside={
        <span title={src.users.join('、')}>
          {src.users.length > 0 ? `用于 ${src.users.join('、')}` : '未使用'}
        </span>
      }
      onOpen={() => onOpen()}
      actions={
        <>
          {remote && (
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
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={onRemove}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </MoreMenu>
        </>
      }
    >
      {src.state.usage && (
        <div className="px-3 pb-3.5 sm:pr-4 sm:pl-16">
          <UsageBlock state={src.state} />
        </div>
      )}
      {!only && found.length > 0 && (
        <ul className="max-h-80 divide-y overflow-y-auto border-t bg-muted/20">
          {found.map((i) => {
            const { summary, key } = form.nodes[i]!
            return (
              <li key={key}>
                <button
                  type="button"
                  onClick={() => onOpen(i)}
                  className="grid w-full min-w-0 gap-0.5 py-2 pr-4 pl-4 text-left outline-none hover:bg-muted focus-visible:bg-muted sm:pl-16"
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
  const { library, refresh, refreshing, remove } = useSources()
  // The source being edited; null while adding one.
  const [sheet, setSheet] = useState<{ source: Source | null; node?: number | undefined } | null>(
    null,
  )
  const [inUse, setInUse] = useState<Source | null>(null)
  const [query, setQuery] = useState('')
  const list = library.data ?? []
  const entries = useMemo(
    () => (library.data ?? []).map((src): Entry => ({ src, form: formOf(src) })),
    [library.data],
  )
  const shown = entries.flatMap((entry) => {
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
            <RefreshAll entries={list.filter((s) => s.kind === 'subscription')} refresh={refresh} />
            {add}
          </Toolbar>
          {KINDS.map(({ kind, title }) => {
            const rows = shown.filter(({ entry }) => entry.src.kind === kind)
            const nodes = rows.reduce((n, { entry }) => n + entry.src.state.count, 0)
            return (
              rows.length > 0 && (
                <section key={kind} className="grid grid-cols-1 gap-3">
                  <SectionHeader title={title} count={`${formatCount(nodes)} 个节点`} />
                  <Items>
                    {rows.map(({ entry, found }) => (
                      <Row
                        key={entry.src.id}
                        entry={entry}
                        found={found}
                        busy={refreshing(entry.src)}
                        onOpen={(node) => setSheet({ source: entry.src, node })}
                        onRefresh={() => refresh.mutate([entry.src.id])}
                        onRemove={() =>
                          entry.src.users.length > 0 ? setInUse(entry.src) : void remove(entry.src)
                        }
                      />
                    ))}
                  </Items>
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
