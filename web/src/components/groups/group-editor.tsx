import {
  AlertCircleIcon,
  AlertTriangleIcon,
  ArrowLeftIcon,
  CopyIcon,
  EyeOffIcon,
  MoreHorizontalIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import { Field } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Segmented,
  Select,
} from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { request } from '@/lib/intent'
import { renameOutbound } from '@/lib/refs'
import type { Diagnostic } from '@/lib/types'
import { cn } from '@/lib/utils'
import { lineOf, setValue } from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  useDiagnostics,
  useDoc,
  useEditor,
  useOutboundNames,
} from '@/store/editor'

import { CommitInput, Section } from './fields'
import { typeLabel } from './group-list'
import { MembersSection, shownMembers, type FilterDrafts } from './group-members'
import { AdvancedSection, showsTestSettings, TestSection } from './group-settings'
import { UsageSection } from './group-usage'
import { members, poolOf } from './members'
import {
  editGroup,
  GROUP_TYPES,
  isGroupType,
  localMessage,
  nameProblem,
  renameDefaultSelected,
  TYPE_INFO,
  type GroupType,
  type GroupView,
} from './model'

/** Opens the YAML page at a node of the current draft. */
function revealInYaml(node: unknown) {
  const { text, profileId } = useEditor.getState()
  const line = lineOf(text, node)
  navigate(`/p/${profileId}/yaml`)
  if (line) request({ kind: 'line', line })
}

function Problems({ list, name }: { list: Diagnostic[]; name: string }) {
  if (list.length === 0) return null
  const errors = list.some((d) => d.level === 'error')
  const messages = [...new Set(list.map((d) => localMessage(d.message, name)))]
  return (
    <div
      className={cn(
        'grid gap-1.5 rounded-lg px-3.5 py-2.5 text-[13px]',
        errors ? 'bg-destructive/8' : 'bg-warning/10',
      )}
    >
      {messages.map((m) => (
        <div key={m} className="flex items-start gap-2">
          {errors ? (
            <AlertCircleIcon className="mt-0.5 size-4 shrink-0 text-destructive" />
          ) : (
            <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-warning" />
          )}
          <span className="leading-relaxed">{m}</span>
        </div>
      ))}
    </div>
  )
}

const FIRST = '__first_member__'

export function GroupEditor({
  group,
  readOnly,
  onBack,
  onSelectGroup,
  onRenamed,
  onDuplicate,
  onDelete,
}: {
  group: GroupView
  readOnly: boolean
  onBack: () => void
  onSelectGroup: (name: string) => void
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
  const ref = { index: group.index, name: group.name }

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
  const server = inspection?.groups[group.name]
  const preferLocal = typing || text !== saved
  const list = shownMembers(result, server, preferLocal)

  // Members and subscriptions show their own problems.
  const problems = diagnosticsAt(diagnostics, 'proxy-groups', group.index).filter(
    (d) => d.path[2] !== 'proxies' && d.path[2] !== 'use',
  )

  const rename = (to: string) => {
    const name = to.trim()
    if (!name || name === group.name) return
    const from = group.name
    const ok = apply((d) => {
      renameOutbound(d, from, name)
      renameDefaultSelected(d, from, name)
    }, `策略组「${from}」重命名为「${name}」`)
    if (!ok) {
      toast.error('YAML 语法错误，请先在 YAML 页修复')
      return
    }
    onRenamed(name)
  }

  const setType = (t: GroupType) =>
    editGroup(ref, `将策略组「${group.name}」的类型更改为${TYPE_INFO[t].label}`, (d, node) =>
      setValue(d, node, 'type', t),
    )

  const memberOptions = useMemo(() => {
    const names = [...new Set(list?.members ?? [])]
    const options = [
      { value: FIRST, label: '首个成员', hint: names[0] ?? undefined },
      ...names.map((n) => ({ value: n, label: n })),
    ]
    if (group.defaultSelected && !names.includes(group.defaultSelected)) {
      options.push({
        value: group.defaultSelected,
        label: `${group.defaultSelected}（非当前成员）`,
      })
    }
    return options
  }, [list, group.defaultSelected])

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
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label="更多操作" className="shrink-0">
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem disabled={readOnly} onSelect={onDuplicate}>
                <CopyIcon />
                复制
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => revealInYaml(group.node)}>
                <SquareCodeIcon />在 YAML 中查看
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem destructive disabled={readOnly} onSelect={onDelete}>
                <Trash2Icon />
                删除
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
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
            <Problems list={problems} name={group.name} />
          </div>
        )}
        <MembersSection
          group={group}
          result={result}
          server={server}
          preferLocal={preferLocal}
          typing={typing}
          onDraft={(d) => setDrafts((prev) => ({ ...prev, ...d }))}
        />
        <Section title="策略类型">
          <div className="grid gap-2">
            <Segmented<GroupType>
              value={group.type as GroupType}
              onChange={setType}
              options={GROUP_TYPES.map((t) => ({ value: t, label: TYPE_INFO[t].label }))}
              className="justify-self-start"
            />
            <p className="text-[13px] leading-relaxed text-muted-foreground">{typeHint}</p>
          </div>
          {group.type === 'select' && (
            <Field label="默认选中" htmlFor="group-default">
              <Select
                id="group-default"
                value={group.defaultSelected || FIRST}
                options={memberOptions}
                onChange={(v) =>
                  editGroup(ref, `修改「${group.name}」的默认选中`, (d, node) =>
                    setValue(d, node, 'default-selected', v === FIRST ? undefined : v),
                  )
                }
              />
            </Field>
          )}
        </Section>
        {showsTestSettings(group) && (
          <details className="border-t py-4">
            <summary className="cursor-pointer text-sm font-medium">测速设置</summary>
            <TestSection group={group} />
          </details>
        )}
        <AdvancedSection group={group} onReveal={() => revealInYaml(group.node)} />
      </fieldset>
      {/* Outside the fieldset: following a reference works even when editing does not. */}
      <UsageSection name={group.name} onSelectGroup={onSelectGroup} />
    </div>
  )
}
