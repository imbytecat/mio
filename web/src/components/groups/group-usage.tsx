import { ChevronRightIcon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { goTo } from '@/components/problems'
import { referencesTo } from '@/lib/refs'
import { useDoc } from '@/store/editor'

import { Section } from './fields'

const SHOWN = 8

/** What sends traffic to a group. */
export function UsageSection({ name }: { name: string }) {
  const doc = useDoc()
  const refs = useMemo(() => referencesTo(doc, name), [doc, name])
  const [all, setAll] = useState(false)
  const shown = all ? refs : refs.slice(0, SHOWN)

  return (
    <Section
      title="引用关系"
      description={
        refs.length > 0 ? `${refs.length} 处引用，点击可定位。` : '暂无规则或策略组引用。'
      }
    >
      {refs.length > 0 && (
        <div className="grid gap-2">
          <ul className="overflow-hidden rounded-lg border">
            {shown.map((r) => (
              <li key={r.path.join('/') + r.where} className="border-b last:border-b-0">
                <button
                  type="button"
                  onClick={() => goTo(r)}
                  className="flex min-h-9 w-full items-center gap-3 px-3 py-1.5 text-left text-sm transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50"
                >
                  <span className="shrink-0">{r.where}</span>
                  <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-muted-foreground">
                    {r.rule}
                  </span>
                  <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground/60" />
                </button>
              </li>
            ))}
          </ul>
          {refs.length > SHOWN && (
            <button
              type="button"
              className="justify-self-start text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setAll((v) => !v)}
            >
              {all ? '收起' : `展开其余 ${refs.length - SHOWN} 处`}
            </button>
          )}
        </div>
      )}
    </Section>
  )
}
