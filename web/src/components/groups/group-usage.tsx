import { ChevronRightIcon } from 'lucide-react'
import { useMemo } from 'react'

import { goTo } from '@/components/problems'
import { useRest } from '@/components/ui/rest'
import { referencesTo, type Reference } from '@/lib/refs'
import { formatCount } from '@/lib/utils'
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
  const uses = useMemo(
    () => [
      ...referencesTo(doc, name).map((r) => ({
        key: r.path.join('/'),
        where: r.where,
        what: r.rule,
        open: () => show(r),
      })),
      ...Array.from(dialingThrough(doc, nodes ?? [], name), ([source, dialing]) => ({
        key: source,
        where: `节点库「${source}」的前置代理`,
        what: dialing.join('、'),
        open: () => goTo({ path: ['proxy-providers', source] }),
      })),
    ],
    [doc, nodes, name],
  )
  const { shown, more } = useRest(uses.length, 8, { unit: '处' })

  return (
    <Section
      title="引用关系"
      description={
        uses.length > 0 ? `${formatCount(uses.length)} 处引用，点击可定位。` : '暂无引用。'
      }
    >
      {uses.length > 0 && (
        <div className="grid gap-2">
          <ul className="overflow-hidden rounded-lg border">
            {uses.slice(0, shown).map((use) => (
              <li key={use.key} className="border-b last:border-b-0">
                <button
                  type="button"
                  onClick={use.open}
                  className="flex min-h-9 w-full items-center gap-3 px-3 py-1.5 text-left text-sm transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50"
                >
                  <span className="shrink-0">{use.where}</span>
                  <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-muted-foreground">
                    {use.what}
                  </span>
                  <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground/60" />
                </button>
              </li>
            ))}
          </ul>
          {more}
        </div>
      )}
    </Section>
  )
}
