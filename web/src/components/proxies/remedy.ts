import { toast } from 'sonner'

import { switchesUDP } from '@/components/library/node'
import { switchSource } from '@/components/library/use-library'
import { providersNow } from '@/components/library/use-providers'
import { complain } from '@/lib/complain'
import { isAbsence } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import type { Diagnostic } from '@/lib/types'
import { quotedFew } from '@/lib/utils'
import { change, undoable, useEditor } from '@/store/editor'

import { setRefinement } from './refinement'
import { drop } from './use-source'

/** Turns UDP on for the sources with nodes that could take it and do not. */
function turnOnUDP() {
  const nodes = useEditor.getState().inspection?.nodes ?? []
  const off = new Set(nodes.filter((n) => !n.udp && switchesUDP(n.type)).map((n) => n.provider))
  const on = providersNow().filter(({ key }) => off.has(key))
  const edited = change('开启 UDP', (d) => {
    for (const { key } of on) setRefinement(d, key, { set: { udp: true } })
  })
  const names = on.map(({ name }) => name)
  if (edited && on.length > 0)
    toast.success(`已为${quotedFew(names, '个来源')}开启 UDP`, undoable())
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
  const [section, key] = problem.path
  if (section !== 'proxy-providers' || problem.level !== 'error' || !isAbsence(problem))
    return undefined
  const provider = providersNow().find((p) => p.key === key)
  if (!provider) return undefined
  if (problem.code === 'switched-off') {
    const { id } = provider
    const state = useEditor.getState().inspection?.providers[provider.key]
    // Nodes that are off one by one take a look at them.
    if (!id || state?.status !== 'disabled') return undefined
    return { label: '在节点库中启用', run: () => void switchOn(id) }
  }
  return { label: '从配置中移除', run: () => void drop(provider) }
}
