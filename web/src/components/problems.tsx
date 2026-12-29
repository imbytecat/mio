import { useQuery } from '@tanstack/react-query'
import { AlertCircleIcon, AlertTriangleIcon, ArrowRightIcon, type LucideProps } from 'lucide-react'
import { navigate } from 'wouter/use-browser-location'
import { isMap } from 'yaml'

import { remedyOf } from '@/components/proxies/remedy'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { useRest } from '@/components/ui/rest'
import { seqOf } from '@/lib/config'
import { request, type Intent } from '@/lib/intent'
import { addressOf } from '@/lib/pages'
import { queries } from '@/lib/query'
import type { Diagnostic } from '@/lib/types'
import { cn, formatCount } from '@/lib/utils'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { str } from '@/lib/yaml/values'
import { useEditor, useLocked } from '@/store/editor'

/** A place in the config, and what is known about what is there. */
type Place = Pick<Diagnostic, 'path'> & Partial<Diagnostic>

/** The name of the group or node a path leads to, undefined when there is none. */
function nameAt(doc: Doc, [key, at]: Diagnostic['path']): string | undefined {
  const item = typeof at === 'number' ? seqOf(doc, String(key))?.items[at] : null
  return isMap(item) ? str(item.get('name')) : undefined
}

/** Problems for the page of a group, which need not say whose they are. */
export const onItsPage = (doc: Doc, problems: Diagnostic[]): Diagnostic[] =>
  problems.map((d) => {
    const name = d.path[0] === 'proxy-groups' ? nameAt(doc, d.path) : ''
    const whose = `策略组“${name}”`
    if (!name || !d.message.startsWith(whose)) return d
    const message = d.message.slice(whose.length).replace(/^\s*(?:的\s*)?/, '')
    return { ...d, message: message || d.message }
  })

/** What to show first on the page that edits a place in the config. */
export function intentFor({ path, line, fix }: Place): Intent | undefined {
  const address = addressOf(path)
  if (address === 'yaml') return line ? { kind: 'line', line } : undefined
  const [key, at] = path
  if (!['proxies', 'groups', 'rules'].includes(address))
    // What moves elsewhere is not in the form, the page offers to move it.
    return fix === 'adopt' ? undefined : { kind: 'setting', path, line }
  // The page has these to read only.
  if (key === 'sub-rules') return line ? { kind: 'line', line } : undefined
  if (typeof at === 'string') {
    if (key === 'rule-providers') return { kind: 'rule-provider', name: at }
    if (key === 'proxy-providers') return { kind: 'proxy-provider', name: at }
  }
  if (typeof at !== 'number') return undefined
  if (key === 'rules') return { kind: 'rule', at: path }
  const { text, inspection } = useEditor.getState()
  const name = nameAt(docOf(text), path)
  // What a link calls its node, only the server knows.
  if (key === 'proxies') {
    const own = inspection?.nodes.find((n) => n.provider === '' && (n.index ?? 0) === at)
    return { kind: 'proxy', name: name ?? own?.name ?? '' }
  }
  // What is not even a group is not on their page.
  if (name === undefined) return line ? { kind: 'line', line } : undefined
  return { kind: 'group', name, path, line }
}

/** Whether a Geo database is missing, which is no fault of what needs it. */
const isDatabase = ({ code, path }: Place) =>
  code === 'unavailable' && !/^(proxy|rule)-providers$/.test(String(path[0]))

/** Opens the page to edit a place in the config being edited, or to mend what it needs. */
export function goTo(place: Place) {
  if (isDatabase(place)) return navigate('/rulesets/geo')
  const intent = intentFor(place)
  const page = intent?.kind === 'line' ? 'yaml' : addressOf(place.path)
  const address = `/p/${useEditor.getState().profileId}/${page}`
  if (address !== location.pathname) navigate(address)
  if (intent) request(intent)
}

/** What is wrong with the version devices get of a profile; undefined as long as that is not known. */
export const useProblems = (id: string | null): Diagnostic[] | undefined =>
  useQuery(queries.problems).data?.[id ?? '']

/** How bad the worst of some problems is. */
export const levelOf = (problems: Diagnostic[]) =>
  problems.some((d) => d.level === 'error') ? 'error' : 'warning'

/** What problems say, the same thing once. */
export const messagesOf = (problems: Diagnostic[]) => [...new Set(problems.map((d) => d.message))]

/** How many there are of the worst kind, for a line about something else. */
export function ProblemCount({ problems }: { problems: Diagnostic[] }) {
  const level = levelOf(problems)
  const count = problems.filter((d) => d.level === level).length
  return (
    <span
      className={level === 'error' ? 'text-destructive' : 'text-warning'}
      title={messagesOf(problems).join('；')}
    >
      {formatCount(count)} 个{level === 'error' ? '错误' : '警告'}
    </span>
  )
}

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

/** The button that ends a problem, where one does. */
export function Remedy({ problem }: { problem: Diagnostic }) {
  const locked = useLocked()
  const remedy = remedyOf(problem)
  if (!remedy || locked) return null
  return (
    <Button size="xs" variant="outline" onClick={remedy.run}>
      {remedy.label}
    </Button>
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
  const { shown, more } = useRest(items.length, limit, { unit: '个' })
  return (
    <>
      <ul className="grid gap-1">
        {items.slice(0, shown).map((d, i) => (
          <li
            key={i}
            className="group flex items-center gap-2 rounded-md pr-2 text-sm hover:bg-accent/60"
          >
            <button
              type="button"
              onClick={() => onPick(d)}
              className="flex min-w-0 flex-1 items-start gap-2 rounded-md py-1.5 pl-2 text-left"
            >
              <LevelIcon level={d.level} className="mt-0.5" />
              <span className="min-w-0 flex-1 wrap-anywhere">{d.message}</span>
              <ArrowRightIcon className="mt-0.5 size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover:opacity-100" />
            </button>
            <Remedy problem={d} />
          </li>
        ))}
      </ul>
      {more}
    </>
  )
}
