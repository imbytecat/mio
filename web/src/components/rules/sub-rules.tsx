import { SquareCodeIcon, WorkflowIcon } from 'lucide-react'
import { useMemo } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { isSeq } from 'yaml'

import { Button } from '@/components/ui/button'
import { Badge, Card, Empty, Mono } from '@/components/ui/misc'
import { request } from '@/lib/intent'
import { splitRule } from '@/lib/rules'
import { keyOf, lineOf, mapOf, seqOf, str } from '@/lib/yaml'
import { useDoc, useEditor } from '@/store/editor'

import { RuleKind } from './rule-row'

/**
 * Sub-rules are named rule lists that a SUB-RULE rule hands a connection to.
 * Rarely used, so they are shown read-only with a way into the YAML.
 */
export function SubRules() {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId)
  const lists = useMemo(() => {
    const map = mapOf(doc, 'sub-rules')
    const callers = new Map<string, number>()
    for (const item of seqOf(doc, 'rules')?.items ?? []) {
      const parts = splitRule(str(item))
      if (parts.type === 'SUB-RULE') callers.set(parts.target, (callers.get(parts.target) ?? 0) + 1)
    }
    return (map?.items ?? []).map((pair) => {
      const name = keyOf(pair.key)
      return {
        name,
        node: pair.value,
        rules: isSeq(pair.value) ? pair.value.items.map((i) => str(i)) : [],
        callers: callers.get(name) ?? 0,
      }
    })
  }, [doc])

  const open = (node: unknown) => {
    const line = lineOf(useEditor.getState().text, node)
    navigate(`/p/${profileId}/yaml`)
    if (line) request({ kind: 'line', line })
  }

  if (lists.length === 0) {
    return (
      <div className="mx-auto max-w-5xl px-4 py-4 md:px-6">
        <Card>
          <Empty icon={<WorkflowIcon />} title="没有子规则">
            子规则是一组单独的规则，由 <Mono>SUB-RULE,(条件),名称</Mono>{' '}
            在条件满足时调用。大多数配置用不到，需要时可以在 YAML 页添加
            <Mono>sub-rules</Mono>。
          </Empty>
        </Card>
      </div>
    )
  }

  return (
    <div className="mx-auto grid max-w-5xl gap-4 px-4 py-4 md:px-6">
      <p className="text-sm text-muted-foreground">
        子规则由 <Mono>SUB-RULE,(条件),名称</Mono> 在条件满足时调用，按顺序匹配。这里只读，编辑请到
        YAML 页。
      </p>
      {lists.map((l) => (
        <Card key={l.name} className="overflow-hidden">
          <div className="flex items-center gap-2 border-b bg-muted/50 px-4 py-2.5">
            <span className="font-medium">{l.name}</span>
            <span className="text-xs text-muted-foreground">{l.rules.length} 条</span>
            {l.callers === 0 ? (
              <Badge variant="warning">没有 SUB-RULE 调用它</Badge>
            ) : (
              <span className="text-xs text-muted-foreground">被 {l.callers} 条规则调用</span>
            )}
            <Button variant="ghost" size="xs" className="ml-auto" onClick={() => open(l.node)}>
              <SquareCodeIcon />
              在 YAML 中编辑
            </Button>
          </div>
          <ol className="divide-y divide-border/60">
            {l.rules.map((raw, i) => {
              const parts = splitRule(raw)
              return (
                <li key={i} className="flex h-9 items-center gap-2 px-3 text-sm">
                  <span className="w-6 text-right text-xs text-muted-foreground/70 tabular">
                    {i + 1}
                  </span>
                  <RuleKind type={parts.type} className="w-[5.5rem]" />
                  <Mono className="min-w-0 flex-1 truncate">
                    {parts.type === 'MATCH' ? '其余所有连接' : parts.payload}
                  </Mono>
                  <span className="shrink-0 rounded-md bg-secondary px-2 py-0.5 text-xs font-medium text-secondary-foreground ring-1 ring-border/70 ring-inset">
                    {parts.target}
                  </span>
                </li>
              )
            })}
          </ol>
        </Card>
      ))}
    </div>
  )
}
