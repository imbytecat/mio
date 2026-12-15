import { ChevronRightIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { isSeq } from 'yaml'

import { request } from '@/lib/intent'
import { referencesTo, type Reference } from '@/lib/refs'
import { mapOf, namedItems, seqOf, str, type Doc } from '@/lib/yaml'
import { useDoc, useEditor } from '@/store/editor'

import { Section } from './fields'

/** The rule text behind a reference to a rule, if it is one. */
export function ruleText(doc: Doc, path: Reference['path']): string {
  const [key, a, b] = path
  if (key === 'rules' && typeof a === 'number') return str(seqOf(doc, 'rules')?.items[a])
  if (key === 'sub-rules' && typeof a === 'string' && typeof b === 'number') {
    const list = mapOf(doc, 'sub-rules')?.get(a, true)
    return isSeq(list) ? str(list.items[b]) : ''
  }
  return ''
}

/**
 * Shows where a reference points: rules and sub-rules on the rules page,
 * proxies and providers on theirs, groups on this page.
 */
export function openReference(
  doc: Doc,
  path: Reference['path'],
  selectGroup: (name: string) => void,
) {
  const base = `/p/${useEditor.getState().profileId}`
  const [key, a, b] = path
  switch (key) {
    case 'rules':
      navigate(`${base}/rules`)
      if (typeof a === 'number') request({ kind: 'rule', index: a })
      return
    case 'sub-rules':
      navigate(`${base}/rules`)
      if (typeof a === 'string' && typeof b === 'number')
        request({ kind: 'rule', index: b, list: a })
      return
    case 'proxy-groups': {
      const g = namedItems(doc, 'proxy-groups').find((x) => x.index === a)
      if (g) selectGroup(g.name)
      return
    }
    case 'proxies': {
      const p = namedItems(doc, 'proxies').find((x) => x.index === a)
      navigate(`${base}/proxies`)
      if (p) request({ kind: 'proxy', name: p.name })
      return
    }
    case 'proxy-providers':
      navigate(`${base}/proxies`)
      if (typeof a === 'string') request({ kind: 'proxy-provider', name: a })
      return
    case 'rule-providers':
      navigate(`${base}/rules`)
      if (typeof a === 'string') request({ kind: 'rule-provider', name: a })
      return
    case 'dns':
      navigate(`${base}/dns`)
      return
  }
}

const SHOWN = 8

export function UsageSection({
  name,
  onSelectGroup,
}: {
  name: string
  onSelectGroup: (name: string) => void
}) {
  const doc = useDoc()
  const refs = useMemo(() => referencesTo(doc, name), [doc, name])
  const [all, setAll] = useState(false)
  const shown = all ? refs : refs.slice(0, SHOWN)

  return (
    <Section
      title="在哪里用到"
      description={
        refs.length > 0
          ? `${refs.length} 处引用了这个策略组，点一下可以跳过去。`
          : '还没有规则或其他策略组用到它，流量不会经过这里。'
      }
    >
      {refs.length > 0 && (
        <div className="grid gap-2">
          <ul className="overflow-hidden rounded-lg border">
            {shown.map((r) => {
              const rule = ruleText(doc, r.path)
              return (
                <li key={r.path.join('/') + r.where} className="border-b last:border-b-0">
                  <button
                    type="button"
                    onClick={() => openReference(doc, r.path, onSelectGroup)}
                    className="flex min-h-9 w-full items-center gap-3 px-3 py-1.5 text-left text-sm transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50"
                  >
                    <span className="shrink-0">{r.where}</span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-muted-foreground">
                      {rule}
                    </span>
                    <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground/60" />
                  </button>
                </li>
              )
            })}
          </ul>
          {refs.length > SHOWN && (
            <button
              type="button"
              className="justify-self-start text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setAll((v) => !v)}
            >
              {all ? '收起' : `还有 ${refs.length - SHOWN} 处`}
            </button>
          )}
        </div>
      )}
    </Section>
  )
}
