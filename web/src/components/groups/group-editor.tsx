import { ArrowLeftIcon, CopyIcon, EyeOffIcon, SquareCodeIcon, Trash2Icon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { ProblemNotice } from '@/components/form/fields'
import { showInYaml } from '@/components/form/model'
import { Button } from '@/components/ui/button'
import { CommitInput } from '@/components/ui/commit-input'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Segmented } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { renameOutbound } from '@/lib/refs'
import { setValue } from '@/lib/yaml'
import {
  change,
  diagnosticsAt,
  useDiagnostics,
  useDoc,
  useEditor,
  useOutboundNames,
} from '@/store/editor'

import { Section } from './fields'
import { typeLabel } from './group-list'
import { MembersSection, type FilterDrafts } from './group-members'
import {
  ClientSections,
  DefaultSection,
  FallbackSection,
  Strategy,
  TestSection,
  testsMembers,
} from './group-settings'
import { UsageSection } from './group-usage'
import { members, poolOf } from './members'
import {
  editGroup,
  GROUP_TYPES,
  isGroupType,
  localMessage,
  nameProblem,
  TYPE_INFO,
  type GroupType,
  type GroupView,
} from './model'

/** The parts of a group that show what is wrong with them themselves. */
const shownElsewhere = new Set<unknown>(['proxies', 'use', 'default-selected'])

export function GroupEditor({
  group,
  readOnly,
  onBack,
  onRenamed,
  onDuplicate,
  onDelete,
}: {
  group: GroupView
  readOnly: boolean
  onBack: () => void
  onRenamed: (name: string) => void
  onDuplicate: () => void
  onDelete: () => void
}) {
  const doc = useDoc()
  const { proxies: known } = useOutboundNames()
  const text = useEditor((s) => s.text)
  const saved = useEditor((s) => s.saved)
  const inspection = useEditor((s) => s.inspection)
  const diagnostics = useDiagnostics()
  const [drafts, setDrafts] = useState<FilterDrafts>({})

  const pool = useMemo(() => poolOf(doc, inspection), [doc, inspection])
  const typing = drafts.filter != null || drafts.excludeFilter != null
  const result = useMemo(
    () =>
      members(
        {
          ...group,
          filter: drafts.filter ?? group.filter,
          excludeFilter: drafts.excludeFilter ?? group.excludeFilter,
        },
        pool,
      ),
    [group, drafts, pool],
  )
  const error = 'error' in result ? result.error : null
  const stale = typing || text !== saved
  const server = inspection?.groups[group.name]
  // What the server says once it knows the draft, and what the browser works out until then.
  const list = 'error' in result ? (server ?? null) : stale ? result : (server ?? result)

  // Members and subscriptions show their own problems, and the page what to move.
  const problems = diagnosticsAt(diagnostics, 'proxy-groups', group.index)
    .filter((d) => !shownElsewhere.has(d.path[2]) && d.fix !== 'adopt')
    .map((d) => ({ ...d, message: localMessage(d.message, group.name) }))

  const rename = (name: string) => {
    const renamed = change(`策略组「${group.name}」重命名为「${name}」`, (d) =>
      renameOutbound(d, group.name, name),
    )
    if (renamed) onRenamed(name)
  }

  const setType = (t: GroupType) =>
    editGroup(group, `将策略组「${group.name}」的类型更改为${TYPE_INFO[t].label}`, (d, node) =>
      setValue(d, node, 'type', t),
    )

  const typeHint = isGroupType(group.type)
    ? TYPE_INFO[group.type].hint
    : group.type
      ? `不支持策略类型「${group.type}」，请选择其他类型。`
      : '请选择策略类型。'

  return (
    <div className="mx-auto w-full max-w-3xl px-4 pt-4 pb-16 md:px-8 md:pt-6">
      <header className="mb-6 grid gap-1">
        <div className="flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            className="-ml-2 shrink-0 md:hidden"
            aria-label="返回列表"
            onClick={onBack}
          >
            <ArrowLeftIcon />
          </Button>
          <div className="min-w-0 flex-1 md:-ml-2">
            <CommitInput
              value={group.name}
              disabled={readOnly}
              aria-label="策略组名称"
              validate={(v) => nameProblem(doc, v, group.name, known)}
              onCommit={rename}
              className="h-9 border-transparent bg-transparent px-2 text-lg font-semibold tracking-tight shadow-none hover:border-input disabled:opacity-100"
            />
          </div>
          <MoreMenu>
            <DropdownMenuItem disabled={readOnly} onSelect={onDuplicate}>
              <CopyIcon />
              复制
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => showInYaml(group.node)}>
              <SquareCodeIcon />在 YAML 中查看
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive disabled={readOnly} onSelect={onDelete}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </MoreMenu>
        </div>
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
          <span>{typeLabel(group.type)}</span>
          {group.hidden && (
            <Badge variant="outline">
              <EyeOffIcon />
              已隐藏
            </Badge>
          )}
        </div>
      </header>

      <fieldset disabled={readOnly} className="min-w-0">
        {problems.length > 0 && (
          <div className="mb-6">
            <ProblemNotice problems={problems} />
          </div>
        )}
        <MembersSection
          group={group}
          list={list}
          error={error}
          stale={stale}
          typing={typing}
          onDraft={(d) => setDrafts((prev) => ({ ...prev, ...d }))}
        />
        <Section title="策略类型">
          <div className="grid gap-2">
            <Segmented<GroupType>
              value={group.type}
              onChange={setType}
              options={GROUP_TYPES.map((t) => ({ value: t, label: TYPE_INFO[t].label }))}
              className="justify-self-start"
            />
            <p className="text-[13px] leading-relaxed text-muted-foreground">{typeHint}</p>
          </div>
          {group.type === 'load-balance' && <Strategy group={group} />}
        </Section>
        {group.type === 'select' && <DefaultSection group={group} list={list} />}
        {testsMembers(group) && <TestSection group={group} />}
        <FallbackSection group={group} />
      </fieldset>
      {/* Outside the fieldset: unfolding and following references works even when editing does not. */}
      <ClientSections group={group} />
      <UsageSection name={group.name} />
    </div>
  )
}
