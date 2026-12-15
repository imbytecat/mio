import { AlertCircleIcon, PlusIcon, WaypointsIcon } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { Link } from 'wouter'

import { AddGroupDialog, DeleteGroupDialog } from '@/components/groups/group-dialogs'
import { GroupEditor } from '@/components/groups/group-editor'
import { GroupList } from '@/components/groups/group-list'
import {
  cloneGroup,
  findGroup,
  readGroups,
  takenNames,
  type GroupView,
} from '@/components/groups/model'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { Empty } from '@/components/ui/misc'
import { useIntentOf } from '@/lib/intent'
import { cn } from '@/lib/utils'
import { move, namedItems, seqOf, uniqueName } from '@/lib/yaml'
import {
  apply,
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

function SyntaxBanner({ message }: { message: string }) {
  return (
    <div className="shrink-0 border-b px-4 py-2 md:px-6">
      <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm">
        <AlertCircleIcon className="size-4 shrink-0 text-destructive" />
        <span className="min-w-0 flex-1 truncate">
          YAML 有语法错误，策略组暂时不能在这里修改：{message}
        </span>
        <Button asChild size="xs" variant="outline">
          <Link href="/yaml">去修复</Link>
        </Button>
      </div>
    </div>
  )
}

export function GroupsPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const profileId = useEditor((s) => s.profileId)
  const inspection = useEditor((s) => s.inspection)
  const diagnostics = useDiagnostics()
  const groups = useMemo(() => readGroups(doc), [doc])
  const readOnly = syntax !== null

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
    else toast.error(`没有找到策略组「${intent.name}」`)
  })

  const onMove = (from: number, to: number) => {
    const name = groups[from]?.name ?? ''
    apply((d) => {
      const seq = seqOf(d, 'proxy-groups')
      const items = namedItems(d, 'proxy-groups')
      const a = items[from]
      const b = items[to]
      // Move the YAML nodes so comments travel with their group.
      if (seq && a && b) move(seq.items, a.index, b.index)
    }, `移动策略组「${name}」`)
  }

  const duplicate = (g: GroupView) => {
    const name = uniqueName(`${g.name} 副本`, takenNames(doc))
    const ok = apply((d) => {
      const src = findGroup(d, g.index, g.name)
      const seq = seqOf(d, 'proxy-groups')
      if (src && seq) seq.items.splice(src.index + 1, 0, cloneGroup(src.node, name))
    }, `复制策略组「${g.name}」`)
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    select(name)
  }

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
        {syntax && <SyntaxBanner message={syntax} />}
        <div className="flex flex-1 items-center justify-center">
          <Empty
            icon={<WaypointsIcon />}
            title="还没有策略组"
            action={
              <Button onClick={() => setAdding(true)} disabled={readOnly}>
                <PlusIcon />
                新建策略组
              </Button>
            }
          >
            策略组决定流量走哪个节点：手动挑选、自动选最快的，或者出问题时自动切换。规则再把流量交给策略组。
          </Empty>
        </div>
        {dialogs}
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {syntax && <SyntaxBanner message={syntax} />}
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
                <span className="text-xs text-muted-foreground tabular">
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
                  拖动调整顺序，客户端按这个顺序显示。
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
              onSelectGroup={select}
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
