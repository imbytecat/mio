import { useMutation, useQuery } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  ChevronsDownUpIcon,
  ChevronsUpDownIcon,
  FolderPlusIcon,
  BookMarkedIcon,
  ScanSearchIcon,
  SearchIcon,
  XIcon,
} from 'lucide-react'
import { useCallback, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Link } from 'wouter'

import { AddRule } from '@/components/rules/add-rule'
import { RuleList, setFolds } from '@/components/rules/rule-list'
import { ruleSetsChanged } from '@/components/rulesets/sheet'
import { useTester } from '@/components/tester'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/input'
import { Tooltip } from '@/components/ui/menu'
import { api, errorMessage } from '@/lib/api'
import { request, useHotkeys, useIntentOf } from '@/lib/intent'
import { readRows, sections } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { Adoption } from '@/lib/types'
import { seqOf } from '@/lib/yaml'
import { docOf, setText, useDiagnostics, useDoc, useEditor, useSyntaxError } from '@/store/editor'

function adopted(res: Adoption): string {
  const made = res.created.length
  const kept = res.reused.length
  if (made && kept) return `新建了 ${made} 个规则集合，复用了规则库里的 ${kept} 个`
  if (made) return `新建了 ${made} 个规则集合`
  return `复用了规则库里的 ${kept} 个规则集合`
}

/** Offers to move what the config writes itself into the rule library. */
function AdoptBanner() {
  const diagnostics = useDiagnostics()
  const count = diagnostics.filter((d) => d.fix === 'adopt').length
  const adopt = useMutation({
    mutationFn: () => api.adoptRules(useEditor.getState().text),
    onSuccess: (res) => {
      setText(res.text, '移入规则库')
      ruleSetsChanged()
      toast.success(`已移入规则库：${adopted(res)}`, {
        description: [...res.created, ...res.reused].join('、'),
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  if (count === 0) return null
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-brand/25 bg-brand/5 px-3 py-2 text-sm">
      <BookMarkedIcon className="size-4 shrink-0 text-brand" />
      <span className="min-w-0 flex-1">
        有 {count} 处规则直接写在配置里，移入规则库后才能使用。Mio
        会把它们整理成规则集合，规则库里已有相同内容的直接复用。
      </span>
      <Button size="xs" onClick={() => adopt.mutate()} disabled={adopt.isPending}>
        移入规则库
      </Button>
    </div>
  )
}

export function RulesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const rows = useMemo(() => readRows(seqOf(doc, 'rules')), [doc])
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const [filter, setFilter] = useState('')
  const [reveal, setReveal] = useState<number | null>(null)
  const [addNonce, setAddNonce] = useState(0)
  const profileId = useEditor((s) => s.profileId)
  const filterRef = useRef<HTMLInputElement>(null)

  useIntentOf('rule', (i) => {
    setFilter('')
    setReveal(i.index)
  })
  useIntentOf('rule-provider', (i) => {
    // The rules that use the set, by the name the library gives it.
    const set = setsByName(docOf(useEditor.getState().text), library.data).get(i.name)
    setFilter(set?.name ?? i.name)
  })
  useIntentOf('add-rule', () => setAddNonce((n) => n + 1))
  useHotkeys([
    {
      combo: '/',
      handler: () => requestAnimationFrame(() => filterRef.current?.focus()),
    },
  ])

  const onRevealed = useCallback(() => setReveal(null), [])

  const enabled = rows.filter((r) => r.kind === 'rule' && !r.disabled).length
  const disabled = rows.filter((r) => r.kind === 'rule' && r.disabled).length
  const secs = sections(rows)

  const foldAll = (fold: boolean) => {
    if (profileId) setFolds(profileId, fold ? secs.map((s) => s.id) : [])
  }

  return (
    <div className="flex h-full flex-col">
      <div className="mx-auto grid w-full max-w-6xl shrink-0 grid-cols-[minmax(0,1fr)] gap-3 px-4 pt-4 pb-3 md:px-6">
        {syntax && (
          <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm">
            <AlertCircleIcon className="size-4 shrink-0 text-destructive" />
            <span className="min-w-0 flex-1 truncate">
              YAML 有语法错误，规则暂时不能在这里修改：{syntax}
            </span>
            <Button asChild size="xs" variant="outline">
              <Link href="/yaml">去修复</Link>
            </Button>
          </div>
        )}
        {!syntax && <AdoptBanner />}
        {!syntax && <AddRule openNonce={addNonce} />}
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-0 flex-1 sm:max-w-xs">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <input
              ref={filterRef}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') {
                  setFilter('')
                  e.currentTarget.blur()
                }
              }}
              placeholder="筛选规则：集合、分类或出口"
              spellCheck={false}
              className="h-8 w-full rounded-md border border-input bg-card pr-8 pl-8 text-sm shadow-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
            />
            {filter ? (
              <button
                type="button"
                onClick={() => setFilter('')}
                className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:bg-accent"
                aria-label="清除筛选"
              >
                <XIcon className="size-3.5" />
              </button>
            ) : (
              <Kbd className="absolute top-1/2 right-2 -translate-y-1/2">/</Kbd>
            )}
          </div>
          <span className="text-xs text-muted-foreground max-sm:order-last max-sm:w-full">
            {enabled} 条规则{disabled > 0 ? `，${disabled} 条已停用` : ''}
            {secs.length > 0 ? `，${secs.length} 个分组` : ''}
          </span>
          <div className="ml-auto flex items-center gap-1">
            {!filter && rows.length > 0 && !syntax && (
              <Button
                variant="ghost"
                size="sm"
                className="text-muted-foreground"
                onClick={() => request({ kind: 'new-section' })}
              >
                <FolderPlusIcon />
                新建分组
              </Button>
            )}
            {!filter && secs.length > 0 && (
              <>
                <Tooltip content="全部展开">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => foldAll(false)}
                    aria-label="全部展开"
                  >
                    <ChevronsUpDownIcon />
                  </Button>
                </Tooltip>
                <Tooltip content="全部收起">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => foldAll(true)}
                    aria-label="全部收起"
                  >
                    <ChevronsDownUpIcon />
                  </Button>
                </Tooltip>
              </>
            )}
            <Button
              variant="ghost"
              size="sm"
              className="text-muted-foreground"
              onClick={() => useTester.getState().show()}
            >
              <ScanSearchIcon />
              测试域名
            </Button>
          </div>
        </div>
      </div>
      <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col px-4 pb-4 md:px-6">
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border bg-card shadow-xs">
          <RuleList
            rows={rows}
            filter={filter.trim()}
            reveal={reveal}
            onRevealed={onRevealed}
            readOnly={Boolean(syntax)}
          />
        </div>
        <p className="mt-2 hidden text-xs text-muted-foreground md:block">
          从上到下匹配，命中第一条即停止。规则集合在
          <Link
            href="~/rulesets"
            className="mx-0.5 underline underline-offset-2 hover:text-foreground"
          >
            规则库
          </Link>
          里编辑，所有配置共用。双击编辑，拖动或 Alt + ↑↓ 调整顺序，Delete 删除，{'⌘/Ctrl'} + /
          停用。
        </p>
      </div>
    </div>
  )
}
