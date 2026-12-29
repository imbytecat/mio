import {
  ArrowLeftIcon,
  CopyIcon,
  EyeOffIcon,
  PencilIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { Notice } from '@/components/form/fields'
import { showInYaml } from '@/components/form/model'
import { ProblemLinks, useShownSetting } from '@/components/form/page'
import { ruleError } from '@/components/node-filter'
import { onItsPage } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { CommitInput } from '@/components/ui/commit-input'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, SwitchItem } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { useLast } from '@/lib/use-last'
import { quotedFew } from '@/lib/utils'
import {
  change,
  diagnosticsAt,
  shownText,
  undoable,
  useDiagnostics,
  useDoc,
  useEditor,
  useOutboundNames,
} from '@/store/editor'
import { useFound } from '@/store/inspect'

import { shows } from './fields'
import { MembersSections } from './group-members'
import { AdvancedSettings, TypeChoice } from './group-settings'
import { UsageSection } from './group-usage'
import {
  dialingThrough,
  isSole,
  nameProblem,
  renameGroup,
  switchGroup,
  withFilters,
  type Filters,
  type GroupView,
} from './model'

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
  const outbounds = useOutboundNames()
  const text = useEditor(shownText)
  const nodes = useEditor((s) => s.inspection?.nodes)
  const diagnostics = useDiagnostics()
  const nameField = useRef<HTMLInputElement>(null)
  useShownSetting()

  // What comes of a filter shows as it is typed.
  const [typed, setTyped] = useState<Filters>({})
  const next = useMemo(
    () => (Object.keys(typed).length > 0 ? withFilters(text, group, typed) : text),
    [text, group, typed],
  )
  const found = useFound(next)
  const said = diagnosticsAt(found?.diagnostics ?? [], 'proxy-groups', group.index)
  const errors = {
    filter: ruleError(said, 'filter'),
    'exclude-filter': ruleError(said, 'exclude-filter'),
  }
  const broken = Object.values(errors).some((error) => error !== undefined)
  // Nothing is drawn with a filter that cannot be read: the members from before stay.
  const list = useLast(broken ? null : found?.groups[group.name])
  const empty = (name: string) => {
    const other = found?.groups[name]
    return other !== undefined && other.members.length + (other.pending?.length ?? 0) === 0
  }

  // What is to be moved is up to the page.
  const problems = onItsPage(
    doc,
    diagnosticsAt(diagnostics, 'proxy-groups', group.index).filter((d) => d.fix !== 'adopt'),
  )

  const rename = (name: string) => {
    const dialing = isSole(doc, group.name)
      ? [...dialingThrough(doc, nodes ?? [], group.name).values()].flat()
      : []
    const renamed = change(`策略组“${group.name}”重命名为“${name}”`, (d, shared) =>
      renameGroup(d, shared, group, name),
    )
    if (!renamed) return
    onRenamed(name)
    if (dialing.length > 0)
      toast.warning(`节点库中的${quotedFew(dialing, '个节点')}仍以“${group.name}”为前置代理`, {
        description: '发布前请在节点库中修改',
        ...undoable(),
      })
  }

  return (
    <div className="mx-auto w-full max-w-3xl px-4 pt-4 pb-16 md:px-8 md:pt-6">
      <header className="mb-4 flex items-center gap-1">
        <Button
          variant="ghost"
          size="icon-sm"
          className="-ml-2 shrink-0 lg:hidden"
          aria-label="返回列表"
          onClick={onBack}
        >
          <ArrowLeftIcon />
        </Button>
        <div {...shows(group, 'name')} className="min-w-0 flex-1 rounded-md lg:-ml-2">
          <CommitInput
            ref={nameField}
            value={group.name}
            disabled={readOnly}
            aria-label="策略组名称"
            placeholder="策略组名称"
            validate={(v) => nameProblem(doc, v, group.name, outbounds)}
            onCommit={rename}
            className="h-9 border-transparent bg-transparent px-2 text-lg font-semibold tracking-tight shadow-none hover:border-input disabled:opacity-100"
          />
        </div>
        {group.hidden && (
          <Badge variant="outline">
            <EyeOffIcon />
            已隐藏
          </Badge>
        )}
        <MoreMenu>
          <DropdownMenuItem
            disabled={readOnly}
            onSelect={() => {
              nameField.current?.focus()
              nameField.current?.select()
            }}
          >
            <PencilIcon />
            重命名
          </DropdownMenuItem>
          <DropdownMenuItem disabled={readOnly} onSelect={onDuplicate}>
            <CopyIcon />
            创建副本
          </DropdownMenuItem>
          <SwitchItem
            off={group.off}
            disabled={readOnly}
            onSwitch={(off) => switchGroup(group, off)}
          />
          <DropdownMenuItem onSelect={() => showInYaml(group.node)}>
            <SquareCodeIcon />在 YAML 中查看
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive disabled={readOnly} onSelect={onDelete}>
            <Trash2Icon />
            删除
          </DropdownMenuItem>
        </MoreMenu>
      </header>

      {group.off && (
        <div className="mb-5">
          <Notice tone="info">
            已停用。使用此策略组的规则暂不生效，其他策略组将跳过此策略组。
            {!readOnly && (
              <button
                type="button"
                className="text-brand hover:underline"
                onClick={() => switchGroup(group, false)}
              >
                重新启用
              </button>
            )}
          </Notice>
        </div>
      )}
      {problems.length > 0 && (
        <div className="mb-5">
          <ProblemLinks problems={problems} />
        </div>
      )}
      <fieldset disabled={readOnly} className="min-w-0">
        <div className="pb-6">
          <TypeChoice group={group} />
        </div>
        <MembersSections
          group={group}
          empty={empty}
          list={list}
          errors={errors}
          broken={broken}
          onDraft={(key, text) =>
            setTyped(({ ...filters }) => {
              if (text === null) delete filters[key]
              else filters[key] = text
              return filters
            })
          }
        />
      </fieldset>
      <AdvancedSettings group={group} list={list} problems={problems} />
      <UsageSection name={group.name} />
    </div>
  )
}
