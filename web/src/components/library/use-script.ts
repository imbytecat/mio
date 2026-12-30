// The script of a source that is being edited: what it did when it ran last, and
// what that says about how it is now.
import { useQuery } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useState } from 'react'

import { api } from '@/lib/api'
import { downloading } from '@/lib/library'
import { queryClient } from '@/lib/query'
import type { ScriptRun, SourceContent, SourceSpec } from '@/lib/types'
import { useLast } from '@/lib/use-last'

import { specOf, type ScriptError, type SourceForm } from './model'
import { addressIn, exampleFor, isExample } from './script'
import { answer, originOf, question, type Preview } from './use-preview'

/** What a script gets its nodes with. The rest of a form is about what becomes of them. */
type Inputs = Pick<SourceForm, 'script' | 'variables' | 'proxy'>

/** The runs of a script that is being edited. */
export interface Runs {
  /** How many there were. */
  count: number
  /** One is about to begin. */
  starting: boolean
  /** A form as it was for the last one, which is what there is to see; null before there was any. */
  ofLast: (form: SourceForm) => SourceForm | null
  /** Whether it was with something else than a form has by now, or there was none. */
  outdated: (form: SourceForm) => boolean
  /** Has the script of a form run, which goes on behind this. */
  start: (form: SourceForm) => Promise<void>
  /** Says that the server had it run, as it does before it saves one. */
  add: (form: SourceForm) => void
}

/**
 * Runs the script of a source, which is only done when someone wants that: it may well do something
 * wherever it goes. The nodes of a `saved` one are there already.
 */
export function useRuns(id: string, saved: SourceForm | null): Runs {
  const [last, setLast] = useState<Inputs | null>(saved?.kind === 'script' ? saved : null)
  const [count, setCount] = useState(0)
  const [starting, setStarting] = useState(false)
  const ofLast = (form: SourceForm) =>
    last && { ...form, script: last.script, variables: last.variables, proxy: last.proxy }
  const add = (form: SourceForm) => {
    setLast(form)
    setCount((n) => n + 1)
  }
  return {
    count,
    starting,
    ofLast,
    outdated: (form) => {
      const before = ofLast(form)
      return !before || originOf(specOf(before)) !== originOf(specOf(form))
    },
    start: async (form) => {
      const spec = specOf(form)
      const { queryKey } = answer(id, question(spec))
      setStarting(true)
      try {
        const started = await api.runScript(id, spec)
        // One that was asked for before knows nothing of it.
        await queryClient.cancelQueries({ queryKey })
        queryClient.setQueryData(queryKey, started)
        add(form)
      } finally {
        setStarting(false)
      }
    },
    add,
  }
}

/** A run of a script, for what came of it. */
export interface Ran {
  id: string
  /** What it was with; null before there was one. */
  spec: SourceSpec | null
  /** See Runs. */
  count: number
  /** It is not over, so that there is only what the one before left. */
  running: boolean
}

/** What came for one of the requests of a script, by its place; null while there is nothing. */
export function useContent(
  { id, spec, count, running }: Ran,
  request: number,
): { content: SourceContent | null; error: Error | null } {
  const origin = spec ? originOf(spec) : ''
  const { data, error } = useQuery({
    queryKey: ['source-content', id, origin, count, request],
    queryFn: ({ signal }) => api.sourceContent(id, spec!, request, signal),
    enabled: spec !== null && request >= 0 && !running,
    staleTime: Infinity,
    gcTime: 60_000,
  })
  return { content: useLast(data, `${origin}\n${request}`), error }
}

/** How the script of a form is, by its last run. */
export interface ScriptState {
  /** What it did then. */
  did: ScriptRun | undefined
  /** Something it goes by has changed since, or there was no run. */
  outdated: boolean
  /** It is at it as it is written now. */
  running: boolean
  /** It is an example, which is not expected to find any nodes yet. */
  example: boolean
  /** What is wrong with the script as it is now, and not with where it gets to. */
  flaw: ScriptError | undefined
  /** For what came of it. */
  ran: Ran
}

/** Tells how the script of a `form` is; `seen` is what the `preview` is of, see Runs. */
export function stateOf(
  id: string,
  form: SourceForm,
  seen: SourceForm | null,
  runs: Runs,
  { data }: Preview,
): ScriptState {
  // Mio may have forgotten what it did before anyone saved it.
  const untried = !seen || data?.state.status === 'untried'
  const outdated = untried || runs.outdated(form)
  const underway = runs.starting || downloading(data?.state)
  const did = data?.script
  return {
    did,
    outdated,
    running: underway && (runs.starting || !outdated),
    example: isExample(form.script),
    flaw:
      did?.error && !did.temporary && !outdated ? { error: did.error, line: did.line } : undefined,
    ran: { id, spec: untried ? null : specOf(seen), count: runs.count, running: underway },
  }
}

/**
 * Has an example that finds nothing make room for the one for what there is at its address, once for
 * each. Reports whether that is about to happen.
 */
export function useFitting(
  script: string,
  state: ScriptState | null,
  onFit: (script: string) => void,
): boolean {
  const { did, example, flaw, ran } = state ?? {}
  const { content } = useContent(
    { id: '', count: 0, running: false, ...ran, spec: (example && flaw && ran?.spec) || null },
    (did?.requests.length ?? 0) - 1,
  )
  const address = addressIn(script)
  const fitting = content ? exampleFor(address, content.text) : script
  const [fitted, setFitted] = useState('')
  const due = fitting !== script && fitted !== address
  const fit = useEffectEvent(() => {
    setFitted(address)
    onFit(fitting)
  })
  useEffect(() => {
    if (due) fit()
  }, [due])
  return due
}
