import { useQuery } from '@tanstack/react-query'
import {
  ChevronsDownUpIcon,
  ChevronsUpDownIcon,
  FolderPlusIcon,
  ScanSearchIcon,
} from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { AdoptBanner } from '@/components/adopt-banner'
import { AddRule } from '@/components/rules/add-rule'
import { RuleList, setFolds } from '@/components/rules/rule-list'
import { SyntaxBanner } from '@/components/syntax-banner'
import { useTester } from '@/components/tester'
import { Button } from '@/components/ui/button'
import { Kbd, SearchInput } from '@/components/ui/input'
import { Tooltip } from '@/components/ui/menu'
import { request, useHotkeys, useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import { activeRules, allRules, groupsOf, readRules } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import { isMac } from '@/lib/utils'
import { seqOf } from '@/lib/yaml'
import { docOf, useDoc, useEditor, useSyntaxError } from '@/store/editor'

export function RulesPage() {
  const doc = useDoc()
  const broken = useSyntaxError() !== null
  const entries = useMemo(() => readRules(seqOf(doc, 'rules')), [doc])
  const library = useQuery(queries.ruleSets)
  const [filter, setFilter] = useState('')
  const filterRef = useRef<HTMLInputElement>(null)

  useIntentOf('rule-provider', (i) => {
    // The rules that use the set, by the name the library gives it.
    const set = setsByName(docOf(useEditor.getState().text), library.data).get(i.name)
    setFilter(set?.name ?? i.name)
  })
  useHotkeys([
    {
      combo: '/',
      handler: () => requestAnimationFrame(() => filterRef.current?.focus()),
    },
  ])

  const enabled = activeRules(entries).length
  const disabled = allRules(entries).length - enabled
  const groups = groupsOf(entries)

  return (
    <div className="flex h-full flex-col">
      <div className="mx-auto grid w-full max-w-6xl shrink-0 grid-cols-[minmax(0,1fr)] gap-3 px-4 pt-4 pb-3 md:px-6">
        <SyntaxBanner />
        {!broken && <AdoptBanner scope="rules" />}
        {!broken && <AddRule />}
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput
            ref={filterRef}
            value={filter}
            onChange={setFilter}
            placeholder="搜索分流规则"
            aria-label="搜索分流规则"
            className="min-w-36 flex-1 sm:max-w-xs"
            aside={<Kbd className="absolute top-1/2 right-2 -translate-y-1/2 max-sm:hidden">/</Kbd>}
          />
          <span className="text-xs text-muted-foreground max-sm:hidden">
            {enabled} 条规则{disabled > 0 ? `，${disabled} 条已停用` : ''}
            {groups.length > 0 ? `，${groups.length} 个分组` : ''}
          </span>
          <div className="ml-auto flex items-center gap-1">
            {!filter && !broken && (
              <Button
                variant="ghost"
                size="sm"
                className="text-muted-foreground max-sm:px-1"
                aria-label="新建分组"
                onClick={() => request({ kind: 'new-rule-group' })}
              >
                <FolderPlusIcon />
                <span className="max-sm:hidden">新建分组</span>
              </Button>
            )}
            {!filter && groups.length > 0 && (
              <>
                <Tooltip content="全部展开">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setFolds(() => [])}
                    aria-label="全部展开"
                  >
                    <ChevronsUpDownIcon />
                  </Button>
                </Tooltip>
                <Tooltip content="全部收起">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => setFolds(() => groups.map((g) => g.id))}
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
              className="text-muted-foreground max-sm:hidden"
              onClick={() => useTester.getState().show()}
            >
              <ScanSearchIcon />
              测试分流
            </Button>
          </div>
        </div>
      </div>
      <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col px-4 pb-4 md:px-6">
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border bg-card shadow-xs">
          <RuleList
            entries={entries}
            filter={filter.trim()}
            clearFilter={() => setFilter('')}
            readOnly={broken}
          />
        </div>
        <p className="mt-2 hidden text-xs text-muted-foreground md:block">
          从上到下匹配 · 双击编辑 · 拖动或按 {isMac ? '⌥' : 'Alt'} + ↑↓ 排序
        </p>
      </div>
    </div>
  )
}
