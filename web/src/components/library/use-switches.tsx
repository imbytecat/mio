import { useMemo } from 'react'

import { exactly, partsOf, toggle, typedIn } from '@/lib/patterns'
import type { PreviewNode } from '@/lib/types'

import type { Switches } from './node-comparison'
import type { ByName } from './processing'

/**
 * Switches single nodes of a source off, which a filter then leaves out by their names. The list
 * of the nodes shows that, so it is not among the keywords.
 */
export function useSwitches(
  nodes: PreviewNode[],
  filter: string,
  onChange: (filter: string) => void,
): { switches: Switches; byName: ByName } {
  const patterns = useMemo(() => new Set(nodes.map((n) => exactly(n.original ?? n.name))), [nodes])
  const parts = partsOf(filter)
  const off = parts.filter((pattern) => patterns.has(pattern)).length
  return {
    switches: {
      off: (name) => parts.includes(exactly(name)),
      toggle: (name) => onChange(toggle(filter, exactly(name))),
    },
    byName: {
      patterns,
      aside: off > 0 && (
        <button
          type="button"
          className="text-xs text-brand"
          onClick={() => onChange(typedIn(filter, patterns))}
        >
          启用全部停用的节点（{off}）
        </button>
      ),
    },
  }
}
