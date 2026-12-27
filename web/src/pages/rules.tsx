import { useQuery } from '@tanstack/react-query'
import { ChevronsDownUpIcon, ChevronsUpDownIcon, FolderPlusIcon, WorkflowIcon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { AddRule } from '@/components/rules/add-rule'
import { subRulesOf } from '@/components/rules/model'
import { RuleList, setFolds } from '@/components/rules/rule-list'
import { SubRulesSheet } from '@/components/rules/sub-rules'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { Kbd, SearchInput } from '@/components/ui/input'
import { Tooltip } from '@/components/ui/menu'
import { Toolbar } from '@/components/ui/page'
import { seqOf } from '@/lib/config'
import { request, useIntentOf } from '@/lib/intent'
import { useHotkeys } from '@/lib/keys'
import { queries } from '@/lib/query'
import { activeRules, allRules, groupsOf, readRules } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import { altKey, formatCount } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { useDoc, useEditor, useLocked } from '@/store/editor'

export function RulesPage() {
  const doc = useDoc()
  const locked = useLocked()
  const entries = useMemo(() => readRules(seqOf(doc, 'rules')), [doc])
  const lists = useMemo(() => subRulesOf(doc), [doc])
  /** The list of sub-rules to show first; null while they are not shown. */
  const [list, openList] = useState<string | null>(null)
  const library = useQuery(queries.ruleSets)
  const [filter, setFilter] = useState('')
  const filterRef = useRef<HTMLInputElement>(null)

  useIntentOf('rule-provider', (i) => {
    // The rules that use the set, by the name the library gives it.
    const set = setsByName(docOf(useEditor.getState().text), library.data).get(i.name)
    setFilter(set?.name ?? i.name)
  })
  // There is nothing to type a rule in then, and it would come as a surprise later.
  useIntentOf('add-rule', () => undefined, locked)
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
        {!locked && <AddRule />}
        <Toolbar>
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
            {formatCount(enabled)} 条规则
            {disabled > 0 ? `，${formatCount(disabled)} 条已停用` : ''}
            {groups.length > 0 ? `，${groups.length} 个分组` : ''}
          </span>
          <div className="ml-auto flex items-center gap-1">
            {lists.length > 0 && (
              <Button
                variant="ghost"
                size="sm"
                className="text-muted-foreground max-sm:px-1"
                onClick={() => openList('')}
              >
                <WorkflowIcon />
                子规则
                <span className="tabular-nums">{formatCount(lists.length)}</span>
              </Button>
            )}
            {!filter && !locked && (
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
          </div>
        </Toolbar>
      </div>
      <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col px-4 pb-4 md:px-6">
        <div className="flex min-h-0 flex-col overflow-hidden rounded-xl border bg-card shadow-xs">
          <RuleList
            entries={entries}
            filter={filter.trim()}
            clearFilter={() => setFilter('')}
            openList={openList}
            readOnly={locked}
          />
        </div>
        <p className="mt-2 hidden shrink-0 text-xs text-muted-foreground md:not-pointer-coarse:block">
          从上到下匹配
          {!locked && ' · 双击编辑'}
          {!locked && (filter ? ' · 清空搜索后可以排序' : ` · 拖动或按 ${altKey} + ↑↓ 排序`)}
        </p>
      </div>
      <DialogFor value={list} onClose={() => openList(null)}>
        {(name) => <SubRulesSheet lists={lists} name={name} />}
      </DialogFor>
    </div>
  )
}
