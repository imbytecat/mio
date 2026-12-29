import { useQuery } from '@tanstack/react-query'
import { SquareCodeIcon } from 'lucide-react'
import { useEffect, useMemo } from 'react'

import { showInYaml } from '@/components/form/model'
import { ProblemMark } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Badge, Card, Off } from '@/components/ui/misc'
import { useRest } from '@/components/ui/rest'
import { reveal, shownAs } from '@/lib/intent'
import { queries } from '@/lib/query'
import { allRules, groupWith, matchRule, splitRule } from '@/lib/rules'
import { setsByName, setsIn } from '@/lib/rulesets'
import { cn, formatCount } from '@/lib/utils'
import { diagnosticsAt, useDiagnostics, useDoc, useEditor } from '@/store/editor'

import { useOutboundKind, type SubRules } from './model'
import { Note, outboundLook, outboundTitle, RuleBody } from './rule-row'

/**
 * The lists of `sub-rules`. Few configs have any, so they are here to read,
 * with a way into the YAML.
 */
export function SubRulesSheet({
  lists,
  name,
}: {
  lists: SubRules[]
  /** The one that was asked for; '' for none in particular. */
  name: string
}) {
  useEffect(() => {
    // Once the sheet has the focus.
    const frame = requestAnimationFrame(() => name && reveal(shownAs('data-list', name)))
    return () => cancelAnimationFrame(frame)
  }, [name])
  return (
    <SheetContent className="max-w-2xl">
      <SheetLayout
        title="子规则"
        description="符合条件的连接先匹配子规则，都不匹配时继续匹配后面的规则"
        bodyClassName="grid grid-cols-1 content-start gap-4"
      >
        {lists.map((list) => (
          <List key={list.name} list={list} />
        ))}
      </SheetLayout>
    </SheetContent>
  )
}

function List({ list: { name, entries, users, node } }: { list: SubRules }) {
  const doc = useDoc()
  const diagnostics = useDiagnostics()
  const ruleSets = useEditor((s) => s.inspection?.ruleSets)
  const library = useQuery(queries.ruleSets)
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])
  const kindOf = useOutboundKind()
  const rules = allRules(entries)
  const match = matchRule(entries)
  const { shown, more } = useRest(rules.length, 100, { unit: '条' })
  return (
    <Card data-list={name} className="overflow-hidden outline-none">
      <div className="flex min-h-10 items-center gap-2 border-b bg-muted/50 py-1 pr-2 pl-3 text-xs">
        <h3 className="min-w-0 truncate text-sm font-semibold">{name}</h3>
        <span className="shrink-0 text-muted-foreground tabular-nums">
          {formatCount(rules.length)} 条
        </span>
        {users === 0 && <Badge variant="warning">未使用</Badge>}
        {/* What is about the list, not one of its rules. */}
        <ProblemMark
          problems={diagnosticsAt(diagnostics, 'sub-rules', name).filter((d) => d.path.length < 3)}
        />
        <Button variant="ghost" size="xs" className="ml-auto" onClick={() => showInYaml(node)}>
          <SquareCodeIcon />
          在 YAML 中编辑
        </Button>
      </div>
      {rules.length === 0 ? (
        <p className="px-3 py-3 text-sm text-muted-foreground">还没有规则</p>
      ) : (
        <ol>
          {rules.slice(0, shown).map((rule) => {
            const group = groupWith(entries, rule)
            const parts = splitRule(rule.raw)
            const kind = kindOf(parts)
            const off = rule.disabled || Boolean(group?.disabled)
            return (
              <li key={rule.id} className="border-b border-border/50 last:border-b-0">
                {group?.rules[0] === rule && (
                  <div className="flex min-h-8 items-center gap-2 border-b border-border/50 bg-muted/30 px-3 text-[13px] font-semibold">
                    <span className="min-w-0 truncate">{group.name}</span>
                    <Note>{group.note}</Note>
                    {group.disabled && <Off />}
                  </div>
                )}
                <div
                  className={cn('flex min-h-9 items-center gap-2 px-3 text-sm', group && 'pl-6')}
                >
                  <RuleBody
                    rule={rule}
                    off={off}
                    unreachable={match !== undefined && rule.index > match.index}
                    set={parts.type === 'RULE-SET' ? sets.get(parts.payload) : undefined}
                    state={parts.type === 'RULE-SET' ? ruleSets?.[parts.payload] : undefined}
                  />
                  <ProblemMark
                    problems={[
                      ...diagnosticsAt(diagnostics, ...rule.path),
                      ...(off ? [] : setsIn(rule.raw)).flatMap((set) =>
                        diagnosticsAt(diagnostics, 'rule-providers', set),
                      ),
                    ]}
                  />
                  <span
                    className={outboundLook(kind, off)}
                    title={outboundTitle(kind, parts.outbound)}
                  >
                    {parts.outbound || '未设置'}
                  </span>
                </div>
              </li>
            )
          })}
        </ol>
      )}
      {more && <div className="border-t px-2 py-1">{more}</div>}
    </Card>
  )
}
