import type { ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useLocation } from 'wouter'

import { DiagnosticList } from '@/components/problems'
import { Card } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { request, reveal, shownAs, useIntentOf } from '@/lib/intent'
import { addressOf } from '@/lib/pages'
import type { Diagnostic } from '@/lib/types'
import { useDiagnostics } from '@/store/editor'

import { settingId } from './fields'

/** Unfolds the section around a row. Resolves once the row is where it stays. */
async function unfold(row: Element) {
  const section = row.closest('section')
  const fold = section?.querySelector<HTMLElement>('[data-fold][aria-expanded=false]')
  if (!section || !fold) return
  flushSync(() => fold.click())
  await Promise.allSettled(section.getAnimations({ subtree: true }).map((a) => a.finished))
}

/** Shows the setting that others ask for, or its line when the page has no row for it. */
export function useShownSetting() {
  const [, go] = useLocation()
  useIntentOf('setting', async ({ path, line }) => {
    // What is wrong may be deep in a setting. The row is that of the setting.
    for (let depth = path.length; depth > 0; depth--) {
      const row = shownAs('data-setting', settingId(path.slice(0, depth)))
      if (!row) continue
      await unfold(row)
      reveal(row)
      return
    }
    if (!line) return
    go('/yaml', { replace: true })
    request({ kind: 'line', line })
  })
}

/** A page of settings. */
export function FormPage({ children }: { children: ReactNode }) {
  useShownSetting()
  return <Page className="gap-5 pb-16">{children}</Page>
}

/** What is wrong with the settings a page edits. */
export function PageProblems({ address }: { address: string }) {
  const problems = useDiagnostics().filter(
    (d) => d.fix !== 'adopt' && addressOf(d.path) === address,
  )
  return <ProblemLinks problems={problems} />
}

/** Problems, each a link to the row of its setting, see useShownSetting. */
export function ProblemLinks({ problems }: { problems: Diagnostic[] }) {
  if (problems.length === 0) return null
  return (
    <Card className="p-1.5">
      <DiagnosticList
        items={problems}
        limit={6}
        onPick={({ path, line }) => request({ kind: 'setting', path, line })}
      />
    </Card>
  )
}
