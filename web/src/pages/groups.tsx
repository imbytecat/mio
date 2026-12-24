import { PlusIcon, WaypointsIcon } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { AdoptBanner } from '@/components/adopt-banner'
import { AddGroupDialog, DeleteGroupDialog } from '@/components/groups/group-dialogs'
import { GroupEditor } from '@/components/groups/group-editor'
import { GroupList } from '@/components/groups/group-list'
import { duplicateGroup, readGroups, takenNames, type GroupView } from '@/components/groups/model'
import { SyntaxBanner } from '@/components/syntax-banner'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { Empty } from '@/components/ui/misc'
import { useIntentOf } from '@/lib/intent'
import { cn } from '@/lib/utils'
import { move, namedItems, seqOf, uniqueName } from '@/lib/yaml'
import {
  change,
  diagnosticsAt,
  useDiagnostics,
  useDoc,
  useEditor,
  useSyntaxError,
} from '@/store/editor'

/** The group last open in each profile, kept while visiting other pages. */
const remembered = new Map<string, string>()

interface Selection {
  name: string | null
  /** Position in the list, to land on a neighbour when the name goes away. */
  pos: number
}

function positionOf(groups: GroupView[], name: string | null): number {
  return Math.max(
    0,
    groups.findIndex((g) => g.name === name),
  )
}

export function GroupsPage() {
  const doc = useDoc()
  const readOnly = useSyntaxError() !== null
  const profileId = useEditor((s) => s.profileId)
  const inspection = useEditor((s) => s.inspection)
  const diagnostics = useDiagnostics()
  const groups = useMemo(() => readGroups(doc), [doc])

  const [sel, setSel] = useState<Selection>(() => {
    const name = (profileId && remembered.get(profileId)) || groups[0]?.name || null
    return { name, pos: positionOf(groups, name) }
  })
  // On narrow screens the editor replaces the list.
  const [detail, setDetail] = useState(false)
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState<GroupView | null>(null)

  const current =
    groups.find((g) => g.name === sel.name) ?? groups[Math.min(sel.pos, groups.length - 1)] ?? null
  const currentPos = current ? groups.indexOf(current) : -1

  // Follow the group when it moves or its name changes underneath, e.g. on undo.
  useEffect(() => {
    if (current && (current.name !== sel.name || currentPos !== sel.pos)) {
      setSel({ name: current.name, pos: currentPos })
    }
  }, [current, currentPos, sel])

  useEffect(() => {
    if (profileId && current) remembered.set(profileId, current.name)
  }, [profileId, current])

  const select = (name: string) => {
    setSel({ name, pos: positionOf(groups, name) })
    setDetail(true)
  }

  useIntentOf('group', (intent) => {
    if (groups.some((g) => g.name === intent.name)) select(intent.name)
    else toast.error(`未找到策略组「${intent.name}」`)
  })

  const onMove = (from: number, to: number) =>
    change(`移动策略组「${groups[from]!.name}」`, (d) => {
      const items = namedItems(d, 'proxy-groups')
      // Move the YAML nodes so comments travel with their group.
      move(seqOf(d, 'proxy-groups')!.items, items[from]!.index, items[to]!.index)
    })

  const duplicate = (group: GroupView) => {
    const name = uniqueName(`${group.name} 副本`, takenNames(doc))
    if (change(`复制策略组「${group.name}」`, (d) => duplicateGroup(d, group, name))) select(name)
  }

  const notices = (
    <div className="grid shrink-0 gap-2 border-b px-4 py-2 empty:hidden md:px-6">
      <SyntaxBanner />
      <AdoptBanner scope="settings" />
    </div>
  )
  const dialogs = (
    <>
      <AddGroupDialog open={adding} onOpenChange={setAdding} onCreated={select} />
      <DeleteGroupDialog
        group={deleting}
        onClose={() => setDeleting(null)}
        onDeleted={() => setDetail(false)}
      />
    </>
  )

  if (groups.length === 0) {
    return (
      <div className="flex h-full flex-col">
        {notices}
        <div className="flex flex-1 items-center justify-center">
          <Empty
            icon={<WaypointsIcon />}
            title="暂无策略组"
            action={
              <Button onClick={() => setAdding(true)} disabled={readOnly}>
                <PlusIcon />
                新建策略组
              </Button>
            }
          >
            通过策略组管理出口选择、自动测速、故障转移和负载均衡。
          </Empty>
        </div>
        {dialogs}
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {notices}
      <div className="flex min-h-0 flex-1">
        <aside
          className={cn(
            'flex min-h-0 w-full flex-col md:w-72 md:shrink-0 md:border-r lg:w-80',
            detail && 'hidden md:flex',
          )}
        >
          <GroupList
            groups={groups}
            selected={current?.name ?? null}
            members={inspection?.groups}
            problems={(index) => diagnosticsAt(diagnostics, 'proxy-groups', index)}
            readOnly={readOnly}
            onSelect={select}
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
                    disabled={readOnly}
                    onClick={() => setAdding(true)}
                  >
                    <PlusIcon />
                  </Button>
                </Tooltip>
              </div>
            }
            footer={
              groups.length > 1 && !readOnly ? (
                <p className="shrink-0 px-5 py-3 text-xs leading-relaxed text-muted-foreground">
                  拖动可调整客户端显示顺序。
                </p>
              ) : null
            }
          />
        </aside>
        <div
          key={current?.name}
          className={cn('min-w-0 flex-1 overflow-y-auto', !detail && 'hidden md:block')}
        >
          {current && (
            <GroupEditor
              group={current}
              readOnly={readOnly}
              onBack={() => setDetail(false)}
              onRenamed={(name) => setSel((s) => ({ ...s, name }))}
              onDuplicate={() => duplicate(current)}
              onDelete={() => setDeleting(current)}
            />
          )}
        </div>
      </div>
      {dialogs}
    </div>
  )
}
