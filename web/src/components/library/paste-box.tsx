import { useQuery } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useId, useMemo, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/input'
import { Spinner } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import { isPasted } from '@/lib/pasted'
import { queries } from '@/lib/query'
import type { Skipped } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { formatCount } from '@/lib/utils'

import { nodesFromYAML, type SetNode } from './model'
import { typeLabel } from './node'
import { QuickImport } from './quick-import'
import { SkippedNodes } from './skipped'
import { joined, subscriptionsIn } from './subscription'

/** What is in the box, and in no list yet. */
export interface Box {
  text: string
  /** It is recognised at once and added without asking. */
  pasted: boolean
}

export const EMPTY: Box = { text: '', pasted: false }

/** What a box has turned out to hold. */
export interface Read {
  found: { nodes: SetNode[]; skipped: Skipped[]; format: string } | null
  error: Error | null
  /** The server is at it. */
  busy: boolean
  /** It is not known yet. */
  pending: boolean
}

/** The beginning of a link that someone is typing, which says nothing yet. */
const BEGUN = /^[a-z][\w+.-]{0,15}(:\/{0,2})?$/i

/**
 * The nodes in a box, named apart from those that are `taken`: at once for what is pasted, and as
 * soon as someone stops typing. Links to subscriptions are none.
 */
export function useNodesIn({ text, pasted }: Box, taken: string[]): Read {
  const input = text.trim()
  const settled = useDebounced(input, 350)
  const asked = pasted ? input : settled
  const current = asked === input
  const mayBe =
    asked !== '' && subscriptionsIn(asked).length === 0 && (pasted || !BEGUN.test(asked))
  const query = useQuery({ ...queries.convertedNodes(asked), enabled: mayBe })
  // Only what the box holds now counts.
  const answered = mayBe && current
  const data = answered ? query.data : undefined
  const found = useMemo(
    () =>
      data
        ? {
            nodes: nodesFromYAML(
              data.proxies.map((p) => ({ yaml: p.yaml, name: p.name.trim() || typeLabel(p.type) })),
              taken,
            ),
            skipped: data.skipped,
            format: data.format,
          }
        : null,
    [data, taken],
  )
  const busy = answered && query.isFetching
  return { found, error: answered ? query.error : null, busy, pending: busy || !current }
}

/**
 * Takes links to nodes, Base64 subscriptions or Clash nodes. What is pasted
 * is added as soon as it is recognised, with a way back; what is typed
 * waits for the button.
 */
export function PasteBox({
  box,
  read: { found, error, busy },
  links,
  problem,
  autoFocus,
  label,
  placeholder,
  aside,
  onBox,
  onAdd,
  onRemove,
}: {
  box: Box
  read: Read
  /** What there is to say of the links to subscriptions in it, where they can be added. */
  links: ReactNode
  /** What is to be put right here, unless what is in the box says so. */
  problem: string | undefined
  autoFocus: boolean
  label: string
  placeholder: string
  /** Shown next to the buttons under the box. */
  aside: ReactNode
  onBox: (box: Box) => void
  onAdd: (nodes: SetNode[]) => void
  /** Takes back what the last paste added. */
  onRemove: (keys: number[]) => void
}) {
  const { text, pasted } = box
  const id = useId()
  const [added, setAdded] = useState<{
    keys: number[]
    skipped: Skipped[]
    text: string
    format: string
  } | null>(null)

  const add = () => {
    if (!found) return
    const { nodes, skipped, format } = found
    onAdd(nodes)
    setAdded({ keys: nodes.map((n) => n.key), skipped, text, format })
    onBox(EMPTY)
  }
  const recognised = useEffectEvent(add)
  useEffect(() => {
    if (pasted && found) recognised()
  }, [pasted, found])

  const undo = () => {
    if (!added) return
    onRemove(added.keys)
    onBox({ text: added.text, pasted: false })
    setAdded(null)
  }

  const from = (format: string) => format && `${format} · `
  const wrong = error
    ? errorMessage(error)
    : !links && subscriptionsIn(text).length > 0
      ? '这是订阅链接，不能与自建节点一起保存，请单独添加。'
      : problem
  let status: ReactNode = null
  if (busy || (pasted && found)) {
    status = (
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <Spinner className="size-3" />
        正在识别…
      </p>
    )
  } else if (found) {
    status = (
      <div className="grid grid-cols-1 gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="text-xs text-muted-foreground">
            {from(found.format)}识别到{' '}
            <span className="text-foreground tabular-nums">{formatCount(found.nodes.length)}</span>{' '}
            个节点
          </span>
          <Button size="xs" variant="outline" onClick={add}>
            添加到列表
          </Button>
        </div>
        <SkippedNodes skipped={found.skipped} intro="以下内容无法添加：" />
      </div>
    )
  } else if (wrong) {
    status = <p className="text-xs leading-relaxed text-destructive">{wrong}</p>
  } else if (added && !text.trim()) {
    status = (
      <div className="grid grid-cols-1 gap-2">
        <p className="text-xs text-muted-foreground">
          {from(added.format)}已添加{' '}
          <span className="text-foreground tabular-nums">{formatCount(added.keys.length)}</span>{' '}
          个节点
          <span aria-hidden> · </span>
          <button
            type="button"
            onClick={undo}
            className="text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
          >
            撤销
          </button>
        </p>
        <SkippedNodes skipped={added.skipped} intro="以下内容未添加：" />
      </div>
    )
  }

  return (
    <div className="grid grid-cols-1 gap-2">
      <Textarea
        value={text}
        autoFocus={autoFocus}
        aria-label={label}
        aria-describedby={links || status ? id : undefined}
        aria-invalid={wrong !== undefined || undefined}
        onPaste={() => onBox({ text, pasted: true })}
        onDrop={() => onBox({ text, pasted: true })}
        onChange={(e) => {
          onBox({ text: e.target.value, pasted: isPasted(e, text) })
          setAdded(null)
        }}
        placeholder={placeholder}
        className="min-h-[4.5rem] font-mono text-[12.5px] break-all"
      />
      {(links || status) && (
        <div id={id} className="grid grid-cols-1 gap-2">
          {links}
          {status}
        </div>
      )}
      <QuickImport
        onText={(next) => {
          onBox({ text: joined(text, next), pasted: true })
          setAdded(null)
        }}
      >
        {aside}
      </QuickImport>
    </div>
  )
}
