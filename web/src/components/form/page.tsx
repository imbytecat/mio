import type { ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useLocation } from 'wouter'

import { AdoptBanner } from '@/components/adopt-banner'
import { DiagnosticList } from '@/components/problems'
import { SyntaxBanner } from '@/components/syntax-banner'
import { Card } from '@/components/ui/misc'
import { request, reveal, shownAs, useIntentOf } from '@/lib/intent'
import { addressOf } from '@/lib/pages'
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

/** A page of settings, with what applies to all of it on top. */
export function FormPage({ children }: { children: ReactNode }) {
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
  return (
    <div className="mx-auto max-w-4xl space-y-5 px-4 py-4 pb-16 md:px-6">
      <SyntaxBanner />
      <AdoptBanner scope="settings" />
      {children}
    </div>
  )
}

/** What is wrong with the settings a page edits, each a link to its row. */
export function PageProblems({ address }: { address: string }) {
  const problems = useDiagnostics().filter(
    (d) => d.fix !== 'adopt' && addressOf(d.path) === address,
  )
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
