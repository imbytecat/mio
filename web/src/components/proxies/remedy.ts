import { toast } from 'sonner'

import { providersOf } from '@/components/library/model'
import { switchesUDP } from '@/components/library/node'
import { switchSource } from '@/components/library/use-library'
import { complain } from '@/lib/complain'
import { isAbsence } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import type { Diagnostic } from '@/lib/types'
import { quotedFew } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { change, undoable, useEditor } from '@/store/editor'

import { setRefinement } from './refinement'
import { drop } from './use-source'

/** Turns UDP on for the sources with nodes that could take it and do not. */
function turnOnUDP() {
  const nodes = useEditor.getState().inspection?.nodes ?? []
  const off = new Set(nodes.filter((n) => !n.udp && switchesUDP(n.type)).map((n) => n.provider))
  let on: string[] = []
  const edited = change('开启 UDP', (d) => {
    on = providersOf(d).flatMap(({ name }) => (off.has(name) ? [name] : []))
    for (const name of on) setRefinement(d, name, { set: { udp: true } })
  })
  if (edited && on.length > 0) toast.success(`已为${quotedFew(on, '个来源')}开启 UDP`, undoable())
}

/** Switches a source of the library on again, for all who use it. */
async function switchOn(id: string) {
  try {
    const source = (await queryClient.ensureQueryData(queries.sources)).find((s) => s.id === id)
    if (source) await switchSource(source, false)
  } catch (err) {
    complain(err)
  }
}

/** What ends a problem at the press of a button, if anything does. */
export function remedyOf(problem: Diagnostic): { label: string; run: () => void } | undefined {
  if (problem.fix === 'udp') return { label: '开启 UDP', run: turnOnUDP }
  const [key, name] = problem.path
  if (key !== 'proxy-providers' || typeof name !== 'string') return undefined
  if (problem.level !== 'error' || !isAbsence(problem)) return undefined
  if (problem.code === 'switched-off') {
    const { text, inspection } = useEditor.getState()
    const id = providersOf(docOf(text)).find((p) => p.name === name)?.id
    // Nodes that are off one by one take a look at them.
    if (!id || inspection?.providers[name]?.status !== 'disabled') return undefined
    return { label: '在节点库中启用', run: () => void switchOn(id) }
  }
  return { label: '从配置中移除', run: () => void drop(name) }
}
