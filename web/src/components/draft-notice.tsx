import { useMutation, useQuery } from '@tanstack/react-query'
import { InfoIcon, WandSparklesIcon } from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { toast } from 'sonner'

import { providersOf } from '@/components/library/model'
import { libraryChanged } from '@/components/library/use-library'
import { goTo, LevelIcon } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { idProblem } from '@/lib/ident'
import type { Page } from '@/lib/pages'
import { queries } from '@/lib/query'
import { librarySets } from '@/lib/rulesets'
import type { Adoption, Diagnostic, Moved } from '@/lib/types'
import { cn, firstFew, quotedFew } from '@/lib/utils'
import {
  refreshInspection,
  setTextFrom,
  undoable,
  useDiagnostics,
  useDoc,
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
      {error.message}。{rest}
    </Notice>
  )
}

/** What becomes of the parts of a config that are not as profiles have them. */
const MOVES = {
  proxies: '节点移到节点库',
  'proxy-providers': '节点移到节点库',
  'rule-providers': '规则集移到规则库',
  'proxy-groups': '策略组改用 include-all',
  'geox-url': '去掉 geox-url，GEO 数据库由 Mio 提供',
}

const said = (library: string, { created, reused }: Moved): string[] => {
  const names = (list: { name: string }[]) => list.map(({ name }) => name)
  return [
    ...(created.length > 0 ? [`${library}新增${quotedFew(names(created), '个')}`] : []),
    ...(reused.length > 0 ? [`使用${library}已有的${quotedFew(names(reused), '个')}`] : []),
  ]
}

/** The keys that are others now. */
const newKeys = ({ rekeyed }: Adoption): string =>
  firstFew(
    rekeyed.map(({ from, to }) => `${from} → ${to}`),
    '个',
  )

/** What was done, in detail. */
const summary = (res: Adoption): string =>
  [
    ...said('节点库', res.sources),
    ...said('规则库', res.ruleSets),
    ...(res.removed.length > 0 ? [`去掉了 ${res.removed.join('、')}`] : []),
    ...(res.rekeyed.length > 0 ? [`键名改用 ID：${newKeys(res)}`] : []),
  ].join('；')

/** Has the server tidy the draft, all of it at once, and says so. */
function useAdopt(label: string, onDone: (res: Adoption) => void) {
  return useMutation({
    mutationFn: async () => {
      const from = useEditor.getState()
      return { from, res: await api.adopt(from.text, from.name) }
    },
    onSuccess: ({ from, res }) => {
      libraryChanged('sources', 'rulesets')
      if (res.text === from.text) toast.warning('没有可以自动整理的内容，请先处理其他问题')
      else if (setTextFrom(from, res.text, label)) onDone(res)
      else toast.warning('整理期间配置有修改，请再试一次')
    },
    onError: complain,
  })
}

/**
 * Offers to move what does not belong into a profile: nodes and
 * proxy-providers into the node library, rule sets into the rule library.
 */
function Adoptable({ problems }: { problems: Diagnostic[] }) {
  const adopt = useAdopt('整理配置', (res) =>
    toast.success('已整理配置', { description: summary(res) }),
  )
  const moves = new Set(
    Object.entries(MOVES)
      .filter(([key]) => problems.some((d) => d.path[0] === key))
      .map(([, move]) => move),
  )
  return (
    <Notice
      icon={<WandSparklesIcon className="size-4 shrink-0 text-brand" />}
      className="border-brand/20 bg-brand/6"
      action={
        <Button size="xs" onClick={() => adopt.mutate()} pending={adopt.isPending}>
          整理
        </Button>
      }
    >
      发布前需要整理：{[...moves].join('，')}。
    </Notice>
  )
}

/**
 * Offers to call what the draft has from the library by its IDs, where the key
 * is still a name, as they were one and the same once.
 */
function NamesAsKeys() {
  const doc = useDoc()
  const sources = useQuery(queries.sources).data
  const sets = useQuery(queries.ruleSets).data
  const keys = useMemo(() => {
    const known = new Set([...(sources ?? []), ...(sets ?? [])].map(({ id }) => id))
    return [...providersOf(doc).map(({ key, id }) => [key, id] as const), ...librarySets(doc)]
      .filter(([key, id]) => id !== null && (!id || known.has(id)) && idProblem(key) !== null)
      .map(([key]) => key)
  }, [doc, sources, sets])
  const adopt = useAdopt('键名改用 ID', (res) =>
    toast.success('键名已改用 ID', { description: newKeys(res), ...undoable() }),
  )
  if (keys.length === 0) return null
  return (
    <Notice
      icon={<InfoIcon className="size-4 shrink-0 text-muted-foreground" />}
      className="bg-muted/50"
      action={
        <Button
          size="xs"
          variant="outline"
          onClick={() => adopt.mutate()}
          pending={adopt.isPending}
        >
          改用 ID
        </Button>
      }
    >
      {quotedFew(keys, '个')}还在用名称作键名。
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
  if (problems.length > 0) return <Adoptable problems={problems} />
  // Only there are keys to be seen.
  return page.path === 'yaml' && <NamesAsKeys />
}
