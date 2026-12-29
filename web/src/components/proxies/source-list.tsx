import {
  ChevronDownIcon,
  CircleDashedIcon,
  LibraryBigIcon,
  ListTreeIcon,
  PencilIcon,
  PlusIcon,
  PowerIcon,
  RefreshCwIcon,
  SlidersHorizontalIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo, type ReactNode } from 'react'

import { ProblemNotice } from '@/components/form/fields'
import { showInYaml } from '@/components/form/model'
import { readGroups, type GroupView } from '@/components/groups/model'
import { iconOf, providersOf, type Provider } from '@/components/library/model'
import { nodeCount, offMark, StatusText } from '@/components/library/source-status'
import { switchSource, useSources } from '@/components/library/use-library'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Facts, Item, Items } from '@/components/ui/item'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  MoreMenu,
  SwitchItem,
} from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { DRAGGED, Grip, SortableList, useRow } from '@/components/ui/sortable'
import { isOff, mapOf } from '@/lib/config'
import { cacheOf, isAbsence, isRead, OUTDATED, unavailable } from '@/lib/library'
import type { Source, SourceState } from '@/lib/types'
import { keyOf, move } from '@/lib/yaml/values'
import { change, diagnosticsAt, useDiagnostics, useDoc, useEditor, useLocked } from '@/store/editor'

import { refinement, settingsText } from './refinement'
import { assign, drop, nodesOf, switchUse } from './use-source'

/** The groups that the nodes of a source end up in. */
function useGroupsOf(name: string, groups: GroupView[]): string[] {
  const inspection = useEditor((s) => s.inspection)
  return useMemo(() => {
    const own = new Set(nodesOf(name))
    return groups
      .filter((g) => {
        // Until its nodes are known, the groups that draw on it; then where
        // they are, past filters and the groups they connect through.
        const members = own.size > 0 && inspection?.groups[g.name]?.members
        return members ? members.some((m) => own.has(m)) : g.all || g.use.includes(name)
      })
      .map((g) => g.name)
  }, [inspection, name, groups])
}

function Detail({
  provider,
  source,
  state,
  busy,
  off,
  groups,
}: {
  provider: Provider
  source: Source
  state: SourceState
  busy: boolean
  /** It is switched off, here or in the library. */
  off: boolean
  groups: GroupView[]
}) {
  const users = useGroupsOf(provider.name, groups)
  const { status, error } = state
  if (!isRead(state)) return <StatusText state={state} proxy={Boolean(source.proxy)} busy={busy} />
  return (
    <Facts
      of={[
        source.name !== provider.name && `来自“${source.name}”`,
        nodeCount(state),
        !off &&
          (users.length > 0 ? (
            <span title={users.join('、')}>用于 {users.length} 个策略组</span>
          ) : (
            <span className="text-warning">没有策略组使用</span>
          )),
        busy
          ? '正在更新…'
          : error && (
              <span className="text-warning">
                {status === 'stale' && `${OUTDATED}：`}
                {error}
              </span>
            ),
      ]}
    />
  )
}

/** Picks a source of the library for a place that has none. */
function AssignSource({
  choices,
  onPick,
  onAdd,
}: {
  choices: Source[]
  onPick: (source: Source) => void
  onAdd: () => void
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm">
          选择来源
          <ChevronDownIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="max-h-80 overflow-y-auto">
        {choices.length > 0 && (
          <>
            <DropdownMenuLabel>节点库</DropdownMenuLabel>
            {choices.map((s) => {
              const Icon = iconOf(s)
              return (
                <DropdownMenuItem key={s.id} onSelect={() => onPick(s)}>
                  <Icon />
                  <span className="truncate">{s.name}</span>
                </DropdownMenuItem>
              )
            })}
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={onAdd}>
          <PlusIcon />
          新的订阅或节点
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Row({
  provider,
  source,
  groups,
  choices,
  sortable,
  locked,
  busy,
  onRefresh,
  onOpen,
  onShowNodes,
  onEditSource,
  onAdd,
}: {
  provider: Provider
  /** The source of the library it stands for; undefined when it waits for one. */
  source: Source | undefined
  groups: GroupView[]
  choices: Source[]
  sortable: boolean
  /** The config cannot be edited. */
  locked: boolean
  /** The source is being downloaded. */
  busy: boolean
  onRefresh: () => void
  /** Opens what is set here, or the name it has here. */
  onOpen: (naming?: boolean) => void
  onShowNodes: () => void
  onEditSource: (source: Source) => void
  onAdd: () => void
}) {
  const { name, node } = provider
  const { row, grip, dragging } = useRow(name, !sortable)
  const state = useEditor((s) => s.inspection?.providers[name]) ?? source?.state
  // What is said in the row itself needs no notice, unless that can be put right with it.
  const problems = diagnosticsAt(useDiagnostics(), 'proxy-providers', name).filter(
    (d) =>
      d.code === 'switched-off' ||
      (d.fix !== 'adopt' && d.code !== 'unused-source' && !isAbsence(d)),
  )
  const remote = source?.kind === 'subscription'
  const offHere = isOff(node)
  const offThere = Boolean(source?.disabled)
  const off = offHere || offThere
  const failing = remote && !off && unavailable(state)
  const own = settingsText(refinement(provider))
  const inline = provider.id === null
  const menu = (items?: ReactNode, inLibrary?: ReactNode) => (
    <MoreMenu label={`管理“${name}”`}>
      {items}
      <SwitchItem
        off={offHere}
        disabled={locked}
        onSwitch={(off) => switchUse(name, off, source)}
      />
      <DropdownMenuSeparator />
      {inLibrary}
      <DropdownMenuItem onSelect={() => showInYaml(node)}>
        <SquareCodeIcon />在 YAML 中查看
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem destructive disabled={locked} onSelect={() => void drop(name)}>
        <Trash2Icon />
        从配置中移除
      </DropdownMenuItem>
    </MoreMenu>
  )
  return (
    <Item
      {...row}
      data-provider={name}
      className={dragging ? DRAGGED : ''}
      lead={sortable && <Grip grip={grip} label={`调整“${name}”的顺序`} />}
      stacked={failing}
      icon={source ? iconOf(source) : CircleDashedIcon}
      dot={source && state && cacheOf({ url: source.url, state }, busy)}
      name={name}
      off={offMark(offHere, source)}
      // Nodes that are not as in the library have to be told from those that are.
      marks={
        own && (
          <Badge title={`单独设置：${own}`}>
            <span>
              单独设置<span className="max-sm:hidden">：{own}</span>
            </span>
          </Badge>
        )
      }
      detail={
        source && state ? (
          <Detail
            provider={provider}
            source={source}
            state={state}
            busy={busy}
            off={off}
            groups={groups}
          />
        ) : (
          <span className={off ? '' : 'text-warning'}>
            {inline
              ? '直接写在配置里，请移到节点库'
              : provider.id === ''
                ? '还没有选择订阅或节点'
                : '来源已不在节点库中，请重新选择'}
          </span>
        )
      }
      onOpen={source && !locked ? () => onOpen() : undefined}
      actions={
        source ? (
          <>
            {failing && (
              <div className="flex flex-1 gap-2 pr-1">
                <Button variant="outline" size="sm" disabled={busy} onClick={onRefresh}>
                  <RefreshCwIcon className={busy ? 'animate-spin' : ''} />
                  重试
                </Button>
                <Button variant="outline" size="sm" onClick={() => onEditSource(source)}>
                  修改链接
                </Button>
              </div>
            )}
            {menu(
              <>
                <DropdownMenuItem disabled={locked} onSelect={() => onOpen()}>
                  <SlidersHorizontalIcon />
                  单独设置
                </DropdownMenuItem>
                <DropdownMenuItem disabled={locked} onSelect={() => onOpen(true)}>
                  <PencilIcon />
                  重命名
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onShowNodes}>
                  <ListTreeIcon />
                  查看节点
                </DropdownMenuItem>
              </>,
              <>
                {offThere ? (
                  <DropdownMenuItem onSelect={() => void switchSource(source, false)}>
                    <PowerIcon />
                    在节点库中启用
                  </DropdownMenuItem>
                ) : (
                  remote && (
                    <DropdownMenuItem disabled={busy} onSelect={onRefresh}>
                      <RefreshCwIcon />
                      立即更新
                    </DropdownMenuItem>
                  )
                )}
                <DropdownMenuItem onSelect={() => onEditSource(source)}>
                  <LibraryBigIcon />
                  在节点库中编辑
                </DropdownMenuItem>
              </>,
            )}
          </>
        ) : (
          <>
            {!inline && !locked && (
              <AssignSource choices={choices} onPick={(src) => assign(name, src)} onAdd={onAdd} />
            )}
            {menu()}
          </>
        )
      }
    >
      {problems.length > 0 && (
        <div className="px-3 pb-3 sm:px-4">
          <ProblemNotice problems={problems} />
        </div>
      )}
    </Item>
  )
}

/** The sources a profile takes its nodes from, in the order its groups list them. */
export function SourceList({
  choices,
  onOpen,
  onShowNodes,
  onEditSource,
  onAssignNew,
}: {
  /** Sources of the library that the profile does not use yet. */
  choices: Source[]
  onOpen: (provider: string, naming?: boolean) => void
  onShowNodes: (provider: string) => void
  onEditSource: (source: Source) => void
  /** Adds a source for a place that waits for one. */
  onAssignNew: (provider: string) => void
}) {
  const doc = useDoc()
  const locked = useLocked()
  const { library, refresh, refreshing } = useSources()
  const groups = useMemo(() => readGroups(doc), [doc])
  const shown = useMemo(() => providersOf(doc), [doc])

  if (!library.data) return <Awaiting of={library} />
  return (
    <SortableList
      ids={shown.map((p) => p.name)}
      onMove={(from, to) =>
        change(`移动“${shown[from]!.name}”`, (d) => {
          const items = mapOf(d, 'proxy-providers')?.items ?? []
          const place = (at: number) => items.findIndex((p) => keyOf(p.key) === shown[at]!.name)
          move(items, place(from), place(to))
        })
      }
    >
      <Items>
        {shown.map((p) => {
          const source = library.data.find((s) => s.id === p.id)
          return (
            <Row
              key={p.name}
              provider={p}
              source={source}
              groups={groups}
              choices={choices}
              sortable={shown.length > 1 && !locked}
              locked={locked}
              busy={source !== undefined && refreshing(source)}
              onRefresh={() => source && refresh.mutate([source.id])}
              onOpen={(naming) => onOpen(p.name, naming)}
              onShowNodes={() => onShowNodes(p.name)}
              onEditSource={onEditSource}
              onAdd={() => onAssignNew(p.name)}
            />
          )
        })}
      </Items>
    </SortableList>
  )
}
