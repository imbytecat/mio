import {
  AlertCircleIcon,
  ChevronsDownUpIcon,
  ChevronsUpDownIcon,
  FolderPlusIcon,
  ScanSearchIcon,
  SearchIcon,
  XIcon,
} from 'lucide-react'
import { useCallback, useMemo, useRef, useState } from 'react'
import { Link } from 'wouter'

import { QuickAdd } from '@/components/rules/quick-add'
import { RuleList, setFolds } from '@/components/rules/rule-list'
import { RuleSets } from '@/components/rules/rule-sets'
import { SubRules } from '@/components/rules/sub-rules'
import { useTester } from '@/components/tester'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger, Tooltip } from '@/components/ui/menu'
import { request, useHotkeys, useIntentOf } from '@/lib/intent'
import { readRows, sections } from '@/lib/rules'
import { keyedItems, mapOf, seqOf } from '@/lib/yaml'
import { useDoc, useEditor, useSyntaxError } from '@/store/editor'

type Tab = 'rules' | 'sets' | 'sub'

export function RulesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const rows = useMemo(() => readRows(seqOf(doc, 'rules')), [doc])
  const setCount = keyedItems(doc, 'rule-providers').length
  const subCount = mapOf(doc, 'sub-rules')?.items.length ?? 0
  const [tab, setTab] = useState<Tab>('rules')
  const [filter, setFilter] = useState('')
  const [reveal, setReveal] = useState<number | null>(null)
  const [focusSet, setFocusSet] = useState<string | null>(null)
  const [quickNonce, setQuickNonce] = useState(0)
  const profileId = useEditor((s) => s.profileId)
  const filterRef = useRef<HTMLInputElement>(null)

  useIntentOf('rule', (i) => {
    if (i.list) {
      setTab('sub')
      return
    }
    setTab('rules')
    setFilter('')
    setReveal(i.index)
  })
  useIntentOf('rule-provider', (i) => {
    setTab('sets')
    setFocusSet(i.name)
  })
  useIntentOf('rule-sets', () => setTab('sets'))
  useIntentOf('add-rule', () => {
    setTab('rules')
    setQuickNonce((n) => n + 1)
  })
  useHotkeys([
    {
      combo: '/',
      handler: () => {
        setTab('rules')
        requestAnimationFrame(() => filterRef.current?.focus())
      },
    },
  ])

  const onRevealed = useCallback(() => setReveal(null), [])
  const onFocused = useCallback(() => setFocusSet(null), [])

  const enabled = rows.filter((r) => r.kind === 'rule' && !r.disabled).length
  const disabled = rows.filter((r) => r.kind === 'rule' && r.disabled).length
  const secs = sections(rows)

  const foldAll = (fold: boolean) => {
    if (profileId) setFolds(profileId, fold ? secs.map((s) => s.id) : [])
  }

  return (
    <Tabs value={tab} onValueChange={(v) => setTab(v as Tab)} className="flex h-full flex-col">
      <div className="shrink-0 border-b px-4 md:px-6">
        <div className="mx-auto flex max-w-6xl items-center gap-3 py-2">
          <TabsList>
            <TabsTrigger value="rules">
              规则列表 <span className="text-xs text-muted-foreground tabular">{enabled}</span>
            </TabsTrigger>
            <TabsTrigger value="sets">
              规则集合 <span className="text-xs text-muted-foreground tabular">{setCount}</span>
            </TabsTrigger>
            {(subCount > 0 || tab === 'sub') && (
              <TabsTrigger value="sub">
                子规则 <span className="text-xs text-muted-foreground tabular">{subCount}</span>
              </TabsTrigger>
            )}
          </TabsList>
          <Button
            variant="ghost"
            size="sm"
            className="ml-auto text-muted-foreground"
            onClick={() => useTester.getState().show()}
          >
            <ScanSearchIcon />
            测试域名
          </Button>
        </div>
      </div>

      <TabsContent value="rules" className="flex min-h-0 flex-1 flex-col">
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
          <QuickAdd focusNonce={quickNonce} />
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
                placeholder="筛选规则：域名、类型或出口"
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
            {!filter && rows.length > 0 && (
              <div className="ml-auto flex items-center gap-1">
                {!syntax && (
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
                {secs.length > 0 && (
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
              </div>
            )}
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
            从上到下匹配，命中第一条即停止。双击编辑，拖动或 Alt + ↑↓ 调整顺序，Delete 删除，
            {'⌘/Ctrl'} + / 停用。分组标题保存为规则之间的 YAML 注释，不影响匹配。
          </p>
        </div>
      </TabsContent>

      <TabsContent value="sets" className="min-h-0 flex-1 overflow-y-auto">
        <RuleSets
          focus={focusSet}
          onFocused={onFocused}
          onShowRules={(f) => {
            setFilter(f)
            setTab('rules')
          }}
        />
      </TabsContent>

      <TabsContent value="sub" className="min-h-0 flex-1 overflow-y-auto">
        <SubRules />
      </TabsContent>
    </Tabs>
  )
}
