import { useMutation } from '@tanstack/react-query'
import { WandSparklesIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { toast } from 'sonner'

import { libraryChanged } from '@/components/library/use-library'
import { goTo, LevelIcon } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import type { Page } from '@/lib/pages'
import type { Adoption, Diagnostic, Moved } from '@/lib/types'
import { cn, quotedFew } from '@/lib/utils'
import {
  refreshInspection,
  setTextFrom,
  useDiagnostics,
  useEditor,
  useNothingReadable,
  useSyntaxError,
} from '@/store/editor'

function Notice({
  icon,
  className,
  children,
  action,
}: {
  icon: ReactNode
  className: string
  children: ReactNode
  action: ReactNode
}) {
  return (
    <div
      className={cn('flex shrink-0 items-center gap-2.5 border-b px-4 py-2 text-sm', className)}
      role="status"
    >
      {icon}
      <p className="min-w-0 flex-1 wrap-anywhere">{children}</p>
      {action}
    </div>
  )
}

/** Why nothing is known about the draft yet. */
function Unchecked({ reason }: { reason: string }) {
  return (
    <Notice
      icon={<LevelIcon level="error" />}
      className="border-destructive/20 bg-destructive/6"
      action={
        <Button size="xs" variant="outline" onClick={() => void refreshInspection()}>
          重试
        </Button>
      }
    >
      无法检查配置：{reason}
    </Notice>
  )
}

function Unreadable({ error }: { error: Diagnostic }) {
  const nothing = useNothingReadable()
  const { text, readable, published } = useEditor()
  const rest = nothing
    ? '修复后才能查看和修改。'
    : readable === text
      ? '修复前只能查看。'
      : `以下是${readable === published ? '已发布' : '出错前'}的内容，修复后才能修改。`
  return (
    <Notice
      icon={<LevelIcon level="error" />}
      className="border-destructive/20 bg-destructive/6"
      action={
        <Button size="xs" variant="outline" onClick={() => goTo(error)}>
          修复
        </Button>
      }
    >
      {error.message}
      {error.line ? `（第 ${error.line} 行）` : ''}。{rest}
    </Notice>
  )
}

/** Where the parts of a config go that are not at their place. */
const MOVES = {
  nodes: '节点放入节点库',
  rules: '规则集放入规则库',
  settings: '只属于 Mihomo 的设置移到「客户端设置」',
  geo: '去掉 geox-url，GEO 数据库由 Mio 提供',
}

function kindOf({ path: [key] }: Diagnostic): keyof typeof MOVES {
  if (key === 'geox-url') return 'geo'
  if (key === 'proxies' || key === 'proxy-providers') return 'nodes'
  return key === 'rules' || key === 'rule-providers' ? 'rules' : 'settings'
}

const said = (library: string, { created, reused }: Moved): string[] => [
  ...(created.length > 0 ? [`${library}新增${quotedFew(created, '个')}`] : []),
  ...(reused.length > 0 ? [`使用${library}已有的${quotedFew(reused, '个')}`] : []),
]

/** What was done, in detail. */
const summary = ({ sources, ruleSets, settings, removed }: Adoption): string =>
  [
    ...said('节点库', sources),
    ...said('规则库', ruleSets),
    ...(settings.length > 0 ? [`移动了 ${settings.join('、')}`] : []),
    ...(removed.length > 0 ? [`去掉了 ${removed.join('、')}`] : []),
  ].join('；')

/**
 * Offers to move what does not belong into the common part of a config:
 * nodes and proxy-providers into the node library, rule sets into the rule
 * library, and settings only Mihomo has into its section. The server does
 * all of it at once.
 */
function Adoptable({ problems }: { problems: Diagnostic[] }) {
  const adopt = useMutation({
    mutationFn: async () => {
      const from = useEditor.getState()
      return { from, res: await api.adopt(from.text, from.name) }
    },
    onSuccess: ({ from, res }) => {
      libraryChanged('sources', 'rulesets')
      if (res.text === from.text) toast.warning('没有可以自动整理的内容，请先处理其他问题')
      else if (setTextFrom(from, res.text, '整理配置'))
        toast.success('已整理配置', { description: summary(res) })
      else
        toast.warning('整理期间配置有修改，未更新草稿', {
          description: '请再试一次，已入库的内容会直接使用。',
        })
    },
    onError: complain,
  })
  const moves = (['nodes', 'rules', 'settings', 'geo'] as const)
    .filter((kind) => problems.some((d) => kindOf(d) === kind))
    .map((kind) => MOVES[kind])
  return (
    <Notice
      icon={<WandSparklesIcon className="size-4 shrink-0 text-brand" />}
      className="border-brand/20 bg-brand/6"
      action={
        <Button size="xs" onClick={() => adopt.mutate()} pending={adopt.isPending}>
          一键整理
        </Button>
      }
    >
      发布前需要整理：{moves.join('，')}。
    </Notice>
  )
}

/**
 * What keeps a draft from being edited or published as it is, with the way
 * out of it, on top of the pages about the draft.
 */
export function DraftNotice({ page }: { page: Page }) {
  const syntax = useSyntaxError()
  const problems = useDiagnostics().filter((d) => d.fix === 'adopt')
  const unchecked = useEditor((s) => (s.inspection ? null : s.unchecked))
  if (syntax) return page.form ? <Unreadable error={syntax} /> : null
  if (page.apart) return null
  if (unchecked) return <Unchecked reason={unchecked} />
  return problems.length > 0 && <Adoptable problems={problems} />
}
