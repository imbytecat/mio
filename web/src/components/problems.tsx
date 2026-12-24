import { AlertCircleIcon, AlertTriangleIcon, ArrowRightIcon, type LucideProps } from 'lucide-react'
import { useState } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { isMap } from 'yaml'

import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { request, type Intent } from '@/lib/intent'
import { addressOf } from '@/lib/pages'
import type { Diagnostic } from '@/lib/types'
import { cn } from '@/lib/utils'
import { seqOf, str } from '@/lib/yaml'
import { docOf, useEditor } from '@/store/editor'

/** A place in the config, and what is known about what is there. */
type Place = Pick<Diagnostic, 'path'> & Partial<Diagnostic>

/** What to show first on the page that edits a place in the config. */
export function intentFor({ path, line, fix }: Place): Intent | undefined {
  const address = addressOf(path)
  if (address === 'yaml') return line ? { kind: 'line', line } : undefined
  const [key, at] = path
  if (!['proxies', 'groups', 'rules'].includes(address))
    // What moves elsewhere is not in the form, the page offers to move it.
    return fix === 'adopt' ? undefined : { kind: 'setting', path, line }
  if (typeof at === 'string') {
    if (key === 'rule-providers') return { kind: 'rule-provider', name: at }
    if (key === 'proxy-providers') return { kind: 'proxy-provider', name: at }
  }
  if (typeof at !== 'number') return undefined
  if (key === 'rules') return { kind: 'rule', at: path }
  const item = seqOf(docOf(useEditor.getState().text), String(key))?.items[at]
  const name = isMap(item) ? str(item.get('name')) : ''
  if (name && key === 'proxy-groups') return { kind: 'group', name }
  if (name && key === 'proxies') return { kind: 'proxy', name }
  return undefined
}

/** Opens the page to edit a place in the config being edited. */
export function goTo(place: Place) {
  const address = `/p/${useEditor.getState().profileId}/${addressOf(place.path)}`
  if (address !== location.pathname) navigate(address)
  const intent = intentFor(place)
  if (intent) request(intent)
}

/** How bad the worst of some problems is. */
export const levelOf = (problems: Diagnostic[]) =>
  problems.some((d) => d.level === 'error') ? 'error' : 'warning'

/** What problems say, the same thing once. */
export const messagesOf = (problems: Diagnostic[]) => [...new Set(problems.map((d) => d.message))]

export function LevelIcon({
  level,
  className,
  ...props
}: { level: Diagnostic['level'] } & LucideProps) {
  const Icon = level === 'error' ? AlertCircleIcon : AlertTriangleIcon
  return (
    <Icon
      className={cn(
        'size-4 shrink-0',
        level === 'error' ? 'text-destructive' : 'text-warning',
        className,
      )}
      {...props}
    />
  )
}

/** Marks what problems are about, and says them on hover. */
export function ProblemMark({ problems }: { problems: Diagnostic[] }) {
  if (problems.length === 0) return null
  const text = messagesOf(problems).join('；')
  return (
    <Tooltip content={text}>
      <LevelIcon level={levelOf(problems)} aria-label={text} />
    </Tooltip>
  )
}

export function DiagnosticList({
  items,
  limit = Infinity,
  onPick,
}: {
  items: Diagnostic[]
  /** How many to show at first. */
  limit?: number
  onPick: (d: Diagnostic) => void
}) {
  const [all, setAll] = useState(false)
  return (
    <>
      <ul className="grid gap-1">
        {(all ? items : items.slice(0, limit)).map((d, i) => (
          <li key={i}>
            <button
              type="button"
              onClick={() => onPick(d)}
              className="group flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent/60"
            >
              <LevelIcon level={d.level} className="mt-0.5" />
              <span className="min-w-0 flex-1 wrap-anywhere">{d.message}</span>
              {d.line ? (
                <span className="text-xs text-muted-foreground tabular-nums">第 {d.line} 行</span>
              ) : null}
              <ArrowRightIcon className="mt-0.5 size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover:opacity-100" />
            </button>
          </li>
        ))}
      </ul>
      {items.length > limit && (
        <Button
          variant="ghost"
          size="sm"
          className="mt-1 text-muted-foreground"
          onClick={() => setAll((v) => !v)}
        >
          {all ? '收起' : `显示全部 ${items.length} 个`}
        </Button>
      )}
    </>
  )
}
