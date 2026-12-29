import { Mono } from '@/components/ui/misc'
import { splitRule, type RuleParts } from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { cn } from '@/lib/utils'

/** What a rule matches, with a set of the library by its name there. */
export const valueOf = ({ type, payload }: RuleParts, set: RuleSet | undefined): string =>
  type === 'MATCH' ? '其余所有连接' : (set?.name ?? payload)

/** A rule the way the rules list reads it. */
export function RuleText({
  rule,
  sets,
  whole = false,
  className,
}: {
  rule: string
  sets: Map<string, RuleSet>
  /** Says where it goes too, for rules without the chain below them. */
  whole?: boolean
  className?: string
}) {
  const parts = splitRule(rule)
  const { type, payload, outbound, params } = parts
  return (
    <span title={rule} className={cn('flex min-w-0 items-baseline gap-2 text-sm', className)}>
      <span className="shrink-0 text-xs text-muted-foreground">{type}</span>
      <span className="min-w-0 wrap-anywhere">
        {valueOf(parts, type === 'RULE-SET' ? sets.get(payload) : undefined)}
      </span>
      {params.length > 0 && (
        <Mono className="shrink-0 text-xs text-muted-foreground">{params.join(',')}</Mono>
      )}
      {whole && (
        <span className="shrink-0">
          <span className="text-muted-foreground">→ </span>
          {outbound}
        </span>
      )}
    </span>
  )
}
