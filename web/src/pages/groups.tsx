import { PlusIcon, WaypointsIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { toast } from 'sonner'

import { AddGroupDialog, DeleteGroupDialog } from '@/components/groups/group-dialogs'
import { GroupEditor } from '@/components/groups/group-editor'
import { GroupList } from '@/components/groups/group-list'
import { duplicateGroup, readGroups, takenNames, type GroupView } from '@/components/groups/model'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { Empty } from '@/components/ui/misc'
import { namedItems, seqOf } from '@/lib/config'
import { request, useIntentOf } from '@/lib/intent'
import { useMedia } from '@/lib/use-media'
import { cn, copyName } from '@/lib/utils'
import { move } from '@/lib/yaml/values'
import { change, diagnosticsAt, useDiagnostics, useDoc, useEditor, useLocked } from '@/store/editor'

/** The group last open in each profile, kept while visiting other pages. */
const remembered = new Map<string, string>()

interface Selection {
  name: string | null
  /** Position in the list: which one, if two have the name, and where to land when it goes away. */
  pos: number
  /** Another number for another group, which a new name does not make it. */
  visit: number
  /** How often the focus went along to one. */
  entered: number
}

function positionOf(groups: GroupView[], name: string | null): number {
  return Math.max(
    0,
    groups.findIndex((g) => g.name === name),
  )
}

export function GroupsPage() {
  const doc = useDoc()
  const locked = useLocked()
  const profileId = useEditor((s) => s.profileId)
  const inspection = useEditor((s) => s.inspection)
  const diagnostics = useDiagnostics()
  const groups = useMemo(() => readGroups(doc), [doc])

  const [sel, setSel] = useState<Selection>(() => {
    const name = (profileId && remembered.get(profileId)) || groups[0]?.name || null
    return { name, pos: positionOf(groups, name), visit: 0, entered: 0 }
  })
  // Where there is no room for both, the editor replaces the list.
  const [detail, setDetail] = useState(false)
  const both = useMedia('(min-width: 1024px)')
  const list = useRef<HTMLElement>(null)
  const pane = useRef<HTMLDivElement>(null)
  // It opens at its top, also when it was scrolled before.
  useEffect(() => {
    if (detail) pane.current?.scrollTo(0, 0)
  }, [detail])
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState<GroupView | null>(null)

  const near = groups[Math.min(sel.pos, groups.length - 1)] ?? null
  const current = near?.name === sel.name ? near : (groups.find((g) => g.name === sel.name) ?? near)
  const currentPos = current ? groups.indexOf(current) : -1

  /** Opens a group, and has the focus go there, or stay where one can go on to the next. */
  const select = (name: string, pos = positionOf(groups, name), enter = true) => {
    setSel((s) => ({
      name,
      pos,
      visit: s.visit + Number(name !== s.name || pos !== s.pos),
      entered: s.entered + Number(enter),
    }))
    setDetail(true)
  }
  useEffect(() => {
    if (sel.entered > 0) pane.current?.focus({ preventScroll: true })
  }, [sel.entered])
  const backToList = () => {
    flushSync(() => setDetail(false))
    list.current?.querySelector<HTMLElement>('[aria-current]')?.focus()
  }

  // Follow the group when it moves or its name changes underneath, e.g. on undo.
  useEffect(() => {
    if (current && (current.name !== sel.name || currentPos !== sel.pos))
      setSel({
        ...sel,
        name: current.name,
        pos: currentPos,
        visit: sel.visit + Number(current.name !== sel.name),
      })
  }, [current, currentPos, sel])

  useEffect(() => {
    if (profileId && current) remembered.set(profileId, current.name)
  }, [profileId, current])

  useIntentOf('group', ({ name, path = [], line }) => {
    const pos = groups.findIndex((g) =>
      path[1] === undefined ? g.name === name : g.index === path[1],
    )
    if (pos < 0) {
      toast.error(`未找到策略组「${name}」`)
      return
    }
    // To the setting that is meant, which may be far down its page.
    const setting = path.length > 2
    select(name, pos, !setting)
    if (setting) request({ kind: 'setting', path, line })
  })

  const onMove = (from: number, to: number) =>
    change(`移动策略组「${groups[from]!.name}」`, (d) => {
      const items = namedItems(d, 'proxy-groups')
      // Move the YAML nodes so comments travel with their group.
      move(seqOf(d, 'proxy-groups')!.items, items[from]!.index, items[to]!.index)
    })

  const duplicate = (group: GroupView) => {
    const name = copyName(group.name, takenNames(doc))
    if (
      change(`复制策略组「${group.name}」`, (d, shared) => duplicateGroup(d, shared, group, name))
    )
      select(name)
  }

  const dialogs = (
    <>
      <AddGroupDialog open={adding} onOpenChange={setAdding} onCreated={select} />
      <DeleteGroupDialog
        group={deleting}
        onClose={() => setDeleting(null)}
        onDeleted={backToList}
      />
    </>
  )

  if (groups.length === 0) {
    return (
      <div className="flex h-full items-center justify-center">
        <Empty
          icon={<WaypointsIcon />}
          title="暂无策略组"
          action={
            <Button onClick={() => setAdding(true)} disabled={locked}>
              <PlusIcon />
              新建策略组
            </Button>
          }
        >
          通过策略组管理出口选择、自动测速、故障转移和负载均衡。
        </Empty>
        {dialogs}
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0">
      <aside
        ref={list}
        aria-label="策略组"
        className={cn(
          'flex min-h-0 w-full flex-col lg:w-72 lg:shrink-0 lg:border-r xl:w-80',
          detail && 'hidden lg:flex',
        )}
      >
        <GroupList
          groups={groups}
          selected={currentPos}
          members={inspection?.groups}
          problems={(index) => diagnosticsAt(diagnostics, 'proxy-groups', index)}
          readOnly={locked}
          onSelect={(pos) => select(groups[pos]!.name, pos, !both)}
          onMove={onMove}
          header={
            <div className="flex shrink-0 items-center justify-between gap-2 py-2 pr-3 pl-5">
              <span className="text-xs text-muted-foreground tabular-nums">
                {groups.length} 个策略组
              </span>
              <Tooltip content="新建策略组">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label="新建策略组"
                  disabled={locked}
                  onClick={() => setAdding(true)}
                >
                  <PlusIcon />
                </Button>
              </Tooltip>
            </div>
          }
          footer={
            groups.length > 1 && !locked ? (
              <p className="shrink-0 px-5 py-3 text-xs leading-relaxed text-muted-foreground">
                拖动可调整客户端显示顺序。
              </p>
            ) : null
          }
        />
      </aside>
      <div
        key={sel.visit}
        ref={pane}
        role="region"
        aria-label={`策略组「${current?.name}」`}
        tabIndex={-1}
        className={cn('min-w-0 flex-1 overflow-y-auto outline-none', !detail && 'hidden lg:block')}
      >
        {current && (
          <GroupEditor
            group={current}
            readOnly={locked}
            onBack={backToList}
            onRenamed={(name) => setSel((s) => ({ ...s, name }))}
            onDuplicate={() => duplicate(current)}
            onDelete={() => setDeleting(current)}
          />
        )}
      </div>
      {dialogs}
    </div>
  )
}
