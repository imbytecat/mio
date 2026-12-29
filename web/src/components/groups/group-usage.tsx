import { useQuery } from '@tanstack/react-query'
import { ChevronRightIcon } from 'lucide-react'
import { useMemo } from 'react'

import { useProviderNames } from '@/components/library/use-providers'
import { goTo } from '@/components/problems'
import { RuleText } from '@/components/rules/rule-text'
import { useRest } from '@/components/ui/rest'
import { queries } from '@/lib/query'
import { referencesTo, type Reference } from '@/lib/refs'
import { setsByKey } from '@/lib/rulesets'
import { lineOf } from '@/lib/yaml/doc'
import { shownText, useDoc, useEditor } from '@/store/editor'

import { Section } from './fields'
import { dialingThrough } from './model'

const show = ({ path, node }: Reference) =>
  goTo({ path, line: lineOf(shownText(useEditor.getState()), node) ?? 0 })

/** What sends traffic to a group. */
export function UsageSection({ name }: { name: string }) {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  const library = useQuery(queries.ruleSets).data
  const sets = useMemo(() => setsByKey(doc, library), [doc, library])
  const nameOf = useProviderNames()
  const uses = useMemo(
    () => [
      ...referencesTo(doc, name, nameOf).map((r) => ({
        key: r.path.join('/'),
        what: r.rule === undefined ? r.where : <RuleText rule={r.rule} sets={sets} />,
        note: r.rule !== undefined && r.where,
        open: () => show(r),
      })),
      ...Array.from(dialingThrough(doc, nodes ?? [], name), ([source, dialing]) => ({
        key: source,
        what: `节点库“${nameOf(source)}”的前置代理`,
        note: dialing.join('、'),
        open: () => goTo({ path: ['proxy-providers', source] }),
      })),
    ],
    [doc, nodes, name, nameOf, sets],
  )
  const { shown, more } = useRest(uses.length, 8, { unit: '处' })

  if (uses.length === 0) return null
  return (
    <Section title="使用位置" count={uses.length}>
      <div className="grid gap-2">
        <ul className="overflow-hidden rounded-lg border">
          {uses.slice(0, shown).map((use) => (
            <li key={use.key} className="border-b last:border-b-0">
              <button
                type="button"
                onClick={use.open}
                className="flex min-h-9 w-full items-center gap-3 px-3 py-1.5 text-left text-sm transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50"
              >
                <span className="min-w-0 flex-1 truncate">{use.what}</span>
                {use.note && (
                  <span className="max-w-1/2 shrink-0 truncate text-xs text-muted-foreground">
                    {use.note}
                  </span>
                )}
                <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground/60" />
              </button>
            </li>
          ))}
        </ul>
        {more}
      </div>
    </Section>
  )
}
